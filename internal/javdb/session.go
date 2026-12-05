package javdb

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	http "github.com/bogdanfinn/fhttp"
	"github.com/ppxb/miyabi/internal/domain"
)

var ErrLoginRequired = errors.New("JavDB login required")
var ErrAccountDisabled = domain.E(domain.KindUpstream, "JavDB 账号已被禁用", nil)

const loginRequiredMessage = "JavDB 要求登录才能访问此内容"

type SessionStatus string

const (
	SessionSignedOut  SessionStatus = "signed_out"
	SessionSignedIn   SessionStatus = "signed_in"
	SessionExpired    SessionStatus = "expired"
	SessionUnverified SessionStatus = "unverified"
	SessionDisabled   SessionStatus = "disabled"
)

type sessionState struct {
	token  string
	status SessionStatus
}

func disabledMessage(message string) bool {
	return strings.Contains(message, "帳號已被禁用") || strings.Contains(message, "账号已被禁用")
}

func accountDisabled(body []byte) bool {
	if disabledMessage(string(body)) {
		return true
	}
	var envelope wireEnvelope
	return json.Unmarshal(body, &envelope) == nil &&
		(&APIError{Action: envelope.Action, Message: envelope.Message}).Is(ErrAccountDisabled)
}

func trustedSessionHost(host string) bool {
	return strings.HasPrefix(host, "https://") && slices.Contains(bootstrapHosts, host)
}

func (c *Client) SetSessionToken(token string, status SessionStatus) {
	if token == "" {
		c.session.Store(nil)
		return
	}
	c.session.Store(&sessionState{token: token, status: status})
}

func (c *Client) SessionStatus() SessionStatus {
	if state := c.session.Load(); state != nil {
		return state.status
	}
	return SessionSignedOut
}

func (c *Client) CheckSession(ctx context.Context) (SessionStatus, error) {
	state := c.session.Load()
	if state == nil || state.token == "" {
		return c.SessionStatus(), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var data struct {
		User *struct{} `json:"user"`
	}
	err := c.getSessionJSON(ctx, "/api/v1/users", nil, &data)
	if errors.Is(err, ErrAccountDisabled) || errors.Is(err, ErrLoginRequired) {
		return c.SessionStatus(), nil
	}
	status := SessionUnverified
	if err == nil && data.User != nil {
		status = SessionSignedIn
	}
	c.session.CompareAndSwap(state, &sessionState{token: state.token, status: status})
	return c.SessionStatus(), err
}

// Account requests are explicit, share the anonymous cooldown, and never
// retry or switch routes after receiving an authenticated response.
func (c *Client) getSessionJSON(ctx context.Context, path string, params url.Values, destination any) error {
	return c.sendSessionRequest(ctx, func(token string) error {
		transport, err := c.sessionTransport(ctx)
		if err != nil {
			return err
		}
		defer transport.closeIdleConnections()
		if err := c.waitCooldown(ctx, time.Now().Add(maxRateLimitWait)); err != nil {
			return err
		}
		return transport.getJSONWithToken(ctx, path, params, destination, token)
	})
}

func (c *Client) sendSessionRequest(ctx context.Context, send func(string) error) error {
	state := c.session.Load()
	if state != nil && state.status == SessionDisabled {
		return ErrAccountDisabled
	}
	if state == nil || state.token == "" {
		return domain.E(domain.KindUpstream, "请先在设置中登录 JavDB", ErrLoginRequired)
	}
	if err := c.waitRequest(ctx, time.Now().Add(maxRateLimitWait)); err != nil {
		return err
	}
	if c.session.Load() != state {
		return domain.E(domain.KindUpstream, "JavDB 会话已变更，请重新操作", nil)
	}
	err := send(state.token)
	switch {
	case errors.Is(err, ErrAccountDisabled):
		c.session.CompareAndSwap(state, &sessionState{status: SessionDisabled})
	case errors.Is(err, ErrLoginRequired):
		c.session.CompareAndSwap(state, &sessionState{status: SessionExpired})
	default:
		c.deferRateLimit(err)
	}
	return err
}

// Login submits credentials once and returns the session token without installing it.
func (c *Client) Login(ctx context.Context, username, password string) (string, error) {
	username = strings.TrimSpace(username)
	if username == "" || len(username) > 254 || password == "" || len(password) > 1024 {
		return "", domain.E(domain.KindInvalid, "请输入有效的 JavDB 账号和密码", nil)
	}
	deadline := time.Now().Add(maxRateLimitWait)
	if err := c.waitCooldown(ctx, deadline); err != nil {
		return "", err
	}
	transport, err := c.sessionTransport(ctx)
	if err != nil {
		return "", err
	}
	defer transport.closeIdleConnections()
	if err := c.waitRequest(ctx, deadline); err != nil {
		return "", err
	}
	token, err := transport.login(ctx, username, password)
	c.deferRateLimit(err)
	return token, err
}

func (c *Client) sessionTransport(ctx context.Context) (*transport, error) {
	var host string
	if current := c.current.Load(); current != nil && trustedSessionHost(current.host) {
		host = current.host
	} else {
		probeCtx, cancel := context.WithTimeout(ctx, 3*c.options.Timeout)
		defer cancel()
		status, err := selectRoute(probeCtx, routeSelection{bootstrapOnly: true}, c.probe)
		if err != nil {
			return nil, err
		}
		host = status.Host
	}
	if !trustedSessionHost(host) {
		return nil, domain.E(domain.KindUpstream, "没有可用于登录的 JavDB HTTPS 入口", nil)
	}
	// Keep any response cookies out of the anonymous client's cookie jar.
	return newTransport(host, c.proxyURL(), c.options)
}

func (t *transport) login(ctx context.Context, username, password string) (string, error) {
	form := url.Values{"username": {username}, "password": {password}}
	request, err := t.newRequest(ctx, http.MethodPost, "/api/v1/sessions", nil, strings.NewReader(form.Encode()), time.Now().Unix())
	if err != nil {
		return "", err
	}
	request.Header.Set("content-type", "application/x-www-form-urlencoded")
	var data struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := t.doJSON(request, &data); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		var response *HTTPError
		if errors.Is(err, ErrAccountDisabled) {
			return "", ErrAccountDisabled
		}
		if errors.As(err, &response) && response.StatusCode == http.StatusTooManyRequests {
			return "", response
		}
		// The response to a credential submission can contain sensitive values.
		return "", domain.E(domain.KindUpstream, "JavDB 登录失败，请检查账号、密码和网络后重试", nil)
	}
	token := data.Token
	if token == "" {
		token = data.AccessToken
	}
	if token == "" || len(token) > 8192 || strings.IndexFunc(token, func(r rune) bool { return r <= ' ' || r >= 127 }) >= 0 {
		return "", domain.E(domain.KindUpstream, "JavDB 登录响应缺少有效会话", nil)
	}
	return token, nil
}
