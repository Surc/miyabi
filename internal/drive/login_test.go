package drive

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ppxb/miyabi/internal/pan"
)

func TestLoginStoresAccountAndReturnsID(t *testing.T) {
	client := &stubClient{}
	d := newTestDrive(t, client)
	login, err := d.BeginLogin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	status, err := d.LoginStatus(t.Context(), login.ID)
	if err != nil || status.State != pan.LoginAuthorized || status.AccountID != testSource.AccountID {
		t.Fatalf("login status = %+v err=%v", status, err)
	}
	if got := testToken(t, d, testSource.AccountID).AccessToken; got != "login-access" {
		t.Fatalf("login token = %q", got)
	}
}

func TestLoginRejectedDoesNotStoreAccount(t *testing.T) {
	client := &stubClient{
		account: func(_ context.Context, _ string) (pan.Account, error) {
			return pan.Account{}, errors.New("bad token")
		},
	}
	d := newTestDrive(t, client)
	login, err := d.BeginLogin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.LoginStatus(t.Context(), login.ID); err == nil {
		t.Fatal("rejected login returned no error")
	}
	if accounts, err := d.Accounts(t.Context()); err != nil || len(accounts) != 0 {
		t.Fatalf("rejected login stored account: %+v err=%v", accounts, err)
	}
}

func TestLoginRateLimitKeepsAuthorizationForLaterVerification(t *testing.T) {
	tokens := testTokens("confirmed")
	now := time.Now()
	var qrPolls, exchanges, checks int
	client := &stubClient{
		loginStatus: func(context.Context, *pan.Login) (pan.LoginState, error) {
			qrPolls++
			return pan.LoginAuthorized, nil
		},
		exchangeToken: func(context.Context, *pan.Login) (pan.Tokens, error) {
			exchanges++
			return tokens, nil
		},
		account: func(_ context.Context, accessToken string) (pan.Account, error) {
			checks++
			if accessToken != tokens.AccessToken {
				t.Errorf("unexpected token during account verification")
			}
			if checks <= 2 {
				return pan.Account{}, pan.ErrRateLimited
			}
			return pan.Account{ID: testSource.AccountID}, nil
		},
	}
	d := newTestDrive(t, client)
	d.now = func() time.Time { return now }
	login, err := d.BeginLogin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	poll := func(want LoginStatus) {
		t.Helper()
		got, err := d.LoginStatus(t.Context(), login.ID)
		if err != nil || got != want {
			t.Fatalf("login status = %+v, %v; want %+v", got, err, want)
		}
	}

	waiting := LoginStatus{State: loginRateLimited, RetryAfterSeconds: 60}
	poll(waiting)
	if count, err := d.database.PanAccount.Query().Count(t.Context()); err != nil || count != 0 {
		t.Fatalf("unverified account count = %d, %v", count, err)
	}
	resumed, err := d.BeginLogin(t.Context())
	if err != nil || resumed.ID != login.ID || resumed.QRCode != "" {
		t.Fatalf("reopening login should reuse the pending session, got %+v, %v", resumed, err)
	}
	now = now.Add(15 * time.Second)
	poll(LoginStatus{State: loginRateLimited, RetryAfterSeconds: 45})
	if checks != 1 {
		t.Fatalf("account verification ran during cooldown, checks = %d", checks)
	}

	now = now.Add(loginLifetime)
	poll(waiting)
	now = now.Add(loginVerificationDelay)
	authorized := LoginStatus{State: pan.LoginAuthorized, AccountID: testSource.AccountID}
	poll(authorized)
	poll(authorized)
	if checks != 3 || exchanges != 1 || qrPolls != 1 {
		t.Fatalf("account checks = %d, token exchanges = %d, QR polls = %d", checks, exchanges, qrPolls)
	}
	if got := testToken(t, d, testSource.AccountID).AccessToken; got != tokens.AccessToken {
		t.Fatal("verified account did not store the original authorization")
	}
}

func TestPendingLoginRefreshesExpiredAccessTokenBeforeVerification(t *testing.T) {
	now := time.Now()
	tokens, refreshed := testTokens("confirmed"), testTokens("refreshed")
	tokens.ExpiresAt = now.Add(loginVerificationDelay / 2)
	client := &stubClient{
		exchangeToken: func(context.Context, *pan.Login) (pan.Tokens, error) { return tokens, nil },
		refreshToken: func(_ context.Context, token string) (pan.Tokens, error) {
			if token != tokens.RefreshToken {
				t.Errorf("unexpected refresh token")
			}
			return refreshed, nil
		},
		account: func(_ context.Context, token string) (pan.Account, error) {
			if token == refreshed.AccessToken {
				return pan.Account{ID: testSource.AccountID}, nil
			}
			return pan.Account{}, pan.ErrRateLimited
		},
	}
	d := newTestDrive(t, client)
	d.now = func() time.Time { return now }
	login, err := d.BeginLogin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := d.LoginStatus(t.Context(), login.ID); err != nil || got.State != loginRateLimited {
		t.Fatalf("first verification = %+v, %v", got, err)
	}
	now = now.Add(loginVerificationDelay)
	if got, err := d.LoginStatus(t.Context(), login.ID); err != nil || got.State != pan.LoginAuthorized {
		t.Fatalf("verification after refreshing = %+v, %v", got, err)
	}
	if got := testToken(t, d, testSource.AccountID).RefreshToken; got != refreshed.RefreshToken {
		t.Fatal("verified account did not store the refreshed authorization")
	}
}
