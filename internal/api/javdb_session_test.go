package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ppxb/miyabi/internal/catalogue"
	"github.com/ppxb/miyabi/internal/domain"
	"github.com/ppxb/miyabi/internal/javdb"
)

type javdbSessionStub struct {
	CatalogueManager
	status      javdb.SessionStatus
	loginErr    error
	checks      int
	searches    int
	searchQuery string
	searchOpts  domain.SearchOptions
}

func (s *javdbSessionStub) JavDBSessionStatus(context.Context) javdb.SessionStatus { return s.status }

func (s *javdbSessionStub) CheckJavDBSession(context.Context) (javdb.SessionStatus, error) {
	s.checks++
	return s.status, nil
}

func (s *javdbSessionStub) SearchWithJavDBSession(_ context.Context, query string, opts domain.SearchOptions) ([]catalogue.Movie, error) {
	s.searches++
	s.searchQuery, s.searchOpts = query, opts
	return []catalogue.Movie{}, nil
}

func (s *javdbSessionStub) LoginJavDBSession(context.Context, string, string) error {
	if s.loginErr != nil {
		return s.loginErr
	}
	s.status = javdb.SessionSignedIn
	return nil
}

func (s *javdbSessionStub) LogoutJavDB(context.Context) error {
	s.status = javdb.SessionSignedOut
	return nil
}

func TestJavDBSessionRoutesRequireAppLoginAndExposeOnlyStatus(t *testing.T) {
	gate := NewAccessGateService("password", "test-signing-key")
	cookie, _, err := gate.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	service := &javdbSessionStub{status: javdb.SessionSignedOut}
	router := NewRouter(Dependencies{Access: gate, Catalogue: service, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	const path = "/api/settings/javdb/session"
	const credentials = `{"username":"account","password":"test password"}`
	unauthorized := httptest.NewRecorder()
	router.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodPost, path, strings.NewReader(credentials)))
	if unauthorized.Code != http.StatusUnauthorized || service.status != javdb.SessionSignedOut {
		t.Fatal("unauthenticated requests must not install a session")
	}
	checkAt := func(method, suffix, body string, status int, want string) {
		t.Helper()
		request := httptest.NewRequest(method, path+suffix, strings.NewReader(body))
		request.AddCookie(&http.Cookie{Name: cookieAuthToken, Value: cookie})
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != status || response.Body.String() != want || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s response: status=%d body=%q", method, response.Code, response.Body)
		}
	}
	check := func(method, body string, status int, want string) {
		t.Helper()
		checkAt(method, "", body, status, want)
	}
	check(http.MethodGet, "", http.StatusOK, `{"configured":false,"status":"signed_out"}`)
	check(http.MethodPost, credentials, http.StatusOK, `{"configured":true,"status":"signed_in"}`)
	check(http.MethodGet, "", http.StatusOK, `{"configured":true,"status":"signed_in"}`)
	if service.checks != 0 || service.searches != 0 {
		t.Fatal("local session status triggered an authenticated request")
	}
	checkAt(http.MethodPost, "/check", "", http.StatusOK, `{"configured":true,"status":"signed_in"}`)
	checkAt(http.MethodPost, "/search", `{"q":"ABP-123","page":2,"limit":20}`, http.StatusOK, "[]")
	if service.checks != 1 || service.searches != 1 || service.searchQuery != "ABP-123" ||
		service.searchOpts.Page != 2 || service.searchOpts.Limit != 20 {
		t.Fatalf("unscoped session operation: %+v", service)
	}
	service.loginErr = domain.E(domain.KindUpstream, "JavDB 登录失败", nil)
	check(http.MethodPost, credentials, http.StatusBadGateway, `{"error":"JavDB 登录失败"}`)
	check(http.MethodGet, "", http.StatusOK, `{"configured":true,"status":"signed_in"}`)
	service.status = javdb.SessionExpired
	check(http.MethodGet, "", http.StatusOK, `{"configured":true,"status":"expired"}`)
	service.status = javdb.SessionUnverified
	check(http.MethodGet, "", http.StatusOK, `{"configured":true,"status":"unverified"}`)
	service.status = javdb.SessionDisabled
	check(http.MethodGet, "", http.StatusOK, `{"configured":true,"status":"disabled"}`)
	check(http.MethodDelete, "", http.StatusOK, `{"configured":false,"status":"signed_out"}`)
}
