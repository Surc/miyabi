package drive

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/ppxb/miyabi/internal/domain"
	"github.com/ppxb/miyabi/internal/pan"
	"golang.org/x/sync/singleflight"
)

const (
	loginLifetime                         = 10 * time.Minute
	loginVerificationDelay                = time.Minute
	loginRateLimited       pan.LoginState = "rate_limited"
)

var loginPollWindow = 30 * time.Second

// qrLogin owns the QR login state machine. Its session is guarded by drive.mu;
// replacing or accepting a session also holds drive.commit so disconnects and
// credential writes cannot race with a new login.
type qrLogin struct {
	drive   *Drive
	session *loginSession
}

// LoginSession represents an active QR code login attempt.
type LoginSession struct {
	ID     string `json:"id"`
	QRCode string `json:"qr_code,omitempty"`
}

// LoginStatus represents the current state of a QR login session.
type LoginStatus struct {
	State             pan.LoginState `json:"state"`
	AccountID         string         `json:"account_id,omitempty"`
	RetryAfterSeconds int64          `json:"retry_after_seconds,omitempty"`
}

type loginSession struct {
	id        string
	accountID string
	login     *pan.Login
	tokens    pan.Tokens
	state     pan.LoginState
	err       error
	startedAt time.Time
	retryAt   time.Time
	work      singleflight.Group
}

func (d *Drive) BeginLogin(ctx context.Context) (LoginSession, error) {
	return d.login.begin(ctx)
}

func (d *Drive) LoginStatus(ctx context.Context, id string) (LoginStatus, error) {
	return d.login.status(ctx, id)
}

func (l *qrLogin) begin(ctx context.Context) (LoginSession, error) {
	d := l.drive
	if err := d.commit.Lock(ctx); err != nil {
		return LoginSession{}, err
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		d.commit.Unlock()
		return LoginSession{}, context.Canceled
	}
	if session := l.session; session != nil && session.state == loginRateLimited && session.err == nil {
		d.mu.Unlock()
		d.commit.Unlock()
		return LoginSession{ID: session.id}, nil
	}
	session := &loginSession{id: uuid.NewString(), state: pan.LoginWaiting, startedAt: d.now()}
	l.session = session
	d.mu.Unlock()
	d.commit.Unlock()

	login, err := d.client.BeginLogin(ctx)
	d.mu.Lock()
	defer d.mu.Unlock()
	if l.session != session || d.closed {
		return LoginSession{}, domain.E(domain.KindConflict, "115 登录会话已变更，请重新扫码", nil)
	}
	if err != nil {
		l.session = nil
		return LoginSession{}, fmt.Errorf("start 115 login: %w", err)
	}
	session.login = login
	return LoginSession{
		ID: session.id, QRCode: "data:image/png;base64," + base64.StdEncoding.EncodeToString(login.QRCode),
	}, nil
}

func (l *qrLogin) status(ctx context.Context, id string) (LoginStatus, error) {
	d := l.drive
	if err := ctx.Err(); err != nil {
		return LoginStatus{}, err
	}
	d.mu.Lock()
	session := l.session
	if session == nil || session.id != id || session.login == nil && session.err == nil && session.state == pan.LoginWaiting {
		d.mu.Unlock()
		return LoginStatus{State: pan.LoginExpired}, nil
	}
	d.mu.Unlock()
	result := session.work.DoChan("status", func() (any, error) {
		done, ok := d.StartWork()
		if !ok {
			return LoginStatus{}, context.Canceled
		}
		defer done()
		return l.poll(ctx, session)
	})
	select {
	case <-ctx.Done():
		return LoginStatus{}, ctx.Err()
	case completed := <-result:
		if completed.Err != nil {
			return LoginStatus{}, completed.Err
		}
		return completed.Val.(LoginStatus), nil
	}
}

func (l *qrLogin) poll(ctx context.Context, session *loginSession) (LoginStatus, error) {
	d := l.drive
	d.mu.Lock()
	if l.session != session {
		d.mu.Unlock()
		return LoginStatus{State: pan.LoginExpired}, nil
	}
	if session.err != nil || session.state != pan.LoginWaiting && session.state != pan.LoginScanned && session.state != loginRateLimited {
		status, err := LoginStatus{State: session.state, AccountID: session.accountID}, session.err
		d.mu.Unlock()
		return status, err
	}
	now := d.now()
	if session.login != nil && now.Sub(session.startedAt) > loginLifetime {
		session.state = pan.LoginExpired
		session.login = nil
		d.mu.Unlock()
		return LoginStatus{State: pan.LoginExpired}, nil
	}
	if session.state == loginRateLimited {
		delay := session.retryAt.Sub(now)
		d.mu.Unlock()
		if delay > 0 {
			return rateLimitedLoginStatus(delay), nil
		}
		return l.complete(ctx, session)
	}
	login := session.login
	d.mu.Unlock()

	pollContext, stopPoll := context.WithTimeout(context.WithoutCancel(ctx), loginPollWindow)
	state, err := d.client.LoginStatus(pollContext, login)
	elapsed := errors.Is(pollContext.Err(), context.DeadlineExceeded)
	stopPoll()
	if err != nil {
		if !elapsed {
			return LoginStatus{}, fmt.Errorf("poll 115 login: %w", err)
		}
		state, err = pan.LoginWaiting, nil
	}
	if state == pan.LoginAuthorized {
		return l.complete(ctx, session)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if l.session != session {
		return LoginStatus{State: pan.LoginExpired}, nil
	}
	if state == pan.LoginWaiting && session.state == pan.LoginScanned {
		state = pan.LoginScanned
	}
	session.state = state
	if state != pan.LoginWaiting && state != pan.LoginScanned {
		session.login = nil
	}
	return LoginStatus{State: state}, nil
}

func rateLimitedLoginStatus(delay time.Duration) LoginStatus {
	return LoginStatus{State: loginRateLimited, RetryAfterSeconds: int64((delay-1)/time.Second) + 1}
}

func (l *qrLogin) complete(ctx context.Context, session *loginSession) (LoginStatus, error) {
	d := l.drive
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), upstreamTimeout)
	defer cancel()
	if err := d.commit.Lock(ctx); err != nil {
		return LoginStatus{}, err
	}
	defer d.commit.Unlock()
	d.mu.Lock()
	if l.session != session {
		d.mu.Unlock()
		return LoginStatus{State: pan.LoginExpired}, nil
	}
	login, tokens := session.login, session.tokens
	d.mu.Unlock()

	var err error
	if login != nil {
		tokens, err = d.client.ExchangeToken(ctx, login)
		if err != nil {
			err = fmt.Errorf("complete 115 login: %w", err)
		} else {
			login = nil
		}
	} else if !tokens.ExpiresAt.IsZero() && !d.now().Before(tokens.ExpiresAt) {
		var refreshed pan.Tokens
		refreshed, err = d.client.RefreshToken(ctx, tokens.RefreshToken)
		if err != nil {
			err = fmt.Errorf("refresh 115 login credentials: %w", err)
		} else {
			tokens = refreshed
		}
	}

	var accountID string
	if err == nil {
		accountID, err = d.acceptLogin(ctx, tokens)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	retryAfter, retryable := domain.RetryDelay(err)
	if errors.Is(err, pan.ErrRateLimited) || session.state == loginRateLimited && retryable {
		delay := max(loginVerificationDelay, retryAfter)
		session.state = loginRateLimited
		session.login, session.tokens = login, tokens
		session.retryAt = d.now().Add(delay)
		return rateLimitedLoginStatus(delay), nil
	}
	session.login, session.tokens = nil, pan.Tokens{}
	if err != nil {
		if session.state == loginRateLimited && errors.Is(err, pan.ErrUnauthorized) {
			session.state = pan.LoginExpired
			return LoginStatus{State: pan.LoginExpired}, nil
		}
		session.err = err
		return LoginStatus{}, err
	}
	session.state, session.accountID = pan.LoginAuthorized, accountID
	return LoginStatus{State: session.state, AccountID: accountID}, nil
}
