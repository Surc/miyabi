package javdb

import (
	"context"
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	http "github.com/bogdanfinn/fhttp"
	"github.com/ppxb/miyabi/internal/domain"
	"golang.org/x/time/rate"
)

type sessionTestClient func(*http.Request) (*http.Response, error)

func (f sessionTestClient) Do(request *http.Request) (*http.Response, error) { return f(request) }
func (sessionTestClient) CloseIdleConnections()                              {}

func TestSavedSessionIsUsedOnlyByExplicitRequests(t *testing.T) {
	const token = "test.app.token"
	ctx := t.Context()
	client := &Client{limiter: rate.NewLimiter(rate.Inf, 1)}
	state, err := client.installRoute(ctx, RouteStatus{Host: bootstrapHosts[0]})
	if err != nil {
		t.Fatal(err)
	}
	route := state.transport.(*transport)
	var authorizations []string
	route.client = sessionTestClient(func(request *http.Request) (*http.Response, error) {
		var body string
		switch request.URL.Path {
		case "/api/v1/sessions":
			if err := request.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if request.Method != http.MethodPost || request.Form.Get("username") != "test@example.invalid" ||
				request.Form.Get("password") != "test + password" || request.Header.Get("authorization") != "" ||
				request.Header.Get("jdsignature") == "" {
				t.Fatal("login request did not use the signed form protocol")
			}
			body = `{"success":1,"data":{"token":"` + token + `"}}`
		case "/api/v2/search":
			authorizations = append(authorizations, request.Header.Get("authorization"))
			body = string(fixtureFile(t, "search.json"))
		case "/api/v4/movies/movie-exact":
			authorizations = append(authorizations, request.Header.Get("authorization"))
			body = string(fixtureFile(t, "movie.json"))
		default:
			t.Fatalf("unexpected path %s", request.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	session, err := route.login(ctx, "test@example.invalid", "test + password")
	if err != nil || session != token {
		t.Fatalf("login failed: %v", err)
	}
	client.SetSessionToken(session, SessionUnverified)
	if client.SessionStatus() != SessionUnverified || len(authorizations) != 0 {
		t.Fatal("reading local session status sent a request")
	}
	id, err := client.ResolveMovieID(ctx, "ABP-123")
	if err != nil || id != "movie-exact" {
		t.Fatalf("anonymous resolution = %q, %v", id, err)
	}
	detail, err := client.MovieDetail(ctx, id)
	if err != nil || detail.Rating != 4.5 {
		t.Fatalf("anonymous detail score = %v, %v", detail.Rating, err)
	}
	if err := client.sendSessionRequest(ctx, func(token string) error {
		_, err := searchMovies(ctx, "ABP-123", domain.SearchOptions{},
			func(ctx context.Context, path string, params url.Values, dest any) error {
				return route.getJSONWithToken(ctx, path, params, dest, token)
			})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(authorizations) != 3 || authorizations[0] != "" || authorizations[1] != "" ||
		authorizations[2] != "Bearer "+token {
		t.Fatalf("authorization was not scoped to the explicit request: %v", authorizations)
	}
}

func TestSessionRejectionStopsFurtherAuthenticatedRequests(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		err    error
		state  SessionStatus
	}{
		{"disabled by envelope", 200, `{"success":0,"action":"AccountDisabled"}`, ErrAccountDisabled, SessionDisabled},
		{"disabled by message", 403, "帳號已被禁用：系統檢測到該帳號的瀏覽速度遠超正常用戶", ErrAccountDisabled, SessionDisabled},
		{"expired", 401, "unauthorized", ErrLoginRequired, SessionExpired},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := &Client{limiter: rate.NewLimiter(rate.Inf, 1)}
			client.SetSessionToken("test.app.token", SessionSignedIn)
			calls := 0
			route := &transport{host: bootstrapHosts[0], client: sessionTestClient(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Header.Get("authorization") != "Bearer test.app.token" {
					t.Fatal("explicit request omitted the token")
				}
				return &http.Response{StatusCode: test.status, Body: io.NopCloser(strings.NewReader(test.body))}, nil
			})}
			check := func(token string) error {
				return route.getJSONWithToken(t.Context(), "/api/v1/users", nil, nil, token)
			}
			if err := client.sendSessionRequest(t.Context(), check); !errors.Is(err, test.err) {
				t.Fatalf("unexpected rejection: %v", err)
			}
			if err := client.sendSessionRequest(t.Context(), check); !errors.Is(err, test.err) ||
				calls != 1 || client.SessionStatus() != test.state {
				t.Fatalf("rejected session continued: calls=%d state=%q err=%v", calls, client.SessionStatus(), err)
			}
		})
	}
}

func TestSessionRetryAfterAlsoPausesAnonymousTraffic(t *testing.T) {
	client := &Client{limiter: rate.NewLimiter(rate.Inf, 1)}
	client.SetSessionToken("test.app.token", SessionSignedIn)
	delay := 5 * time.Minute
	err := client.sendSessionRequest(t.Context(), func(string) error {
		return &HTTPError{StatusCode: 429, RetryAfter: delay}
	})
	var response *HTTPError
	if !errors.As(err, &response) || response.RetryAfter != delay {
		t.Fatalf("explicit request lost Retry-After: %v", err)
	}
	for _, err := range []error{
		client.sendSessionRequest(t.Context(), func(string) error {
			t.Fatal("explicit request ignored shared cooldown")
			return nil
		}),
		client.getJSON(t.Context(), "/api/v4/movies/movie-exact", nil, nil),
	} {
		if !errors.As(err, &response) || response.StatusCode != 429 || response.RetryAfter <= maxRateLimitWait {
			t.Fatalf("shared cooldown was not enforced: %v", err)
		}
	}
}
