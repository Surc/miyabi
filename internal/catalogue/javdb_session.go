package catalogue

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/ppxb/miyabi/internal/atomicfile"
	"github.com/ppxb/miyabi/internal/domain"
	"github.com/ppxb/miyabi/internal/javdb"
)

func (service *Service) JavDBSessionStatus(context.Context) javdb.SessionStatus {
	client, ok := service.javdb.(*javdb.Client)
	if !ok {
		return javdb.SessionSignedOut
	}
	return client.SessionStatus()
}

func (service *Service) CheckJavDBSession(ctx context.Context) (javdb.SessionStatus, error) {
	client, ok := service.javdb.(*javdb.Client)
	if !ok {
		return javdb.SessionSignedOut, nil
	}
	service.javdbSessionMu.Lock()
	defer service.javdbSessionMu.Unlock()
	status, err := client.CheckSession(ctx)
	return status, errors.Join(err, service.clearRejectedJavDBSession(status))
}

func (service *Service) SearchWithJavDBSession(ctx context.Context, query string, options domain.SearchOptions) ([]Movie, error) {
	client, ok := service.javdb.(*javdb.Client)
	if !ok {
		return nil, domain.E(domain.KindUpstream, "JavDB 登录不可用", nil)
	}
	service.javdbSessionMu.Lock()
	defer service.javdbSessionMu.Unlock()
	movies, err := client.SearchWithSession(ctx, query, options)
	if err := errors.Join(err, service.clearRejectedJavDBSession(client.SessionStatus())); err != nil {
		return nil, err
	}
	return projectSearchMovies(ctx, movies), nil
}

func (service *Service) LoginJavDBSession(ctx context.Context, username, password string) error {
	client, ok := service.javdb.(*javdb.Client)
	if !ok || service.javdbSessionPath == "" {
		return domain.E(domain.KindUpstream, "JavDB 登录不可用", nil)
	}
	service.javdbSessionMu.Lock()
	defer service.javdbSessionMu.Unlock()
	token, err := client.Login(ctx, username, password)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := atomicfile.WriteFile(service.javdbSessionPath, []byte(token), 0o600); err != nil {
		return fmt.Errorf("save JavDB session: %w", err)
	}
	client.SetSessionToken(token, javdb.SessionSignedIn)
	return nil
}

func (service *Service) LogoutJavDB(ctx context.Context) error {
	client, ok := service.javdb.(*javdb.Client)
	if !ok || service.javdbSessionPath == "" {
		return nil
	}
	service.javdbSessionMu.Lock()
	defer service.javdbSessionMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := service.removeJavDBSession(); err != nil {
		return err
	}
	client.SetSessionToken("", javdb.SessionSignedOut)
	return nil
}

func (service *Service) clearRejectedJavDBSession(status javdb.SessionStatus) error {
	if status == javdb.SessionDisabled || status == javdb.SessionExpired {
		return service.removeJavDBSession()
	}
	return nil
}

func (service *Service) removeJavDBSession() error {
	if err := os.Remove(service.javdbSessionPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove JavDB session: %w", err)
	}
	return nil
}
