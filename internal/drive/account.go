package drive

import (
	"context"
	"fmt"
	"time"

	"github.com/ppxb/miyabi/internal/domain"
	"github.com/ppxb/miyabi/internal/pan"
)

const (
	// upstreamTimeout bounds shared upstream work that outlives an individual caller.
	upstreamTimeout = 45 * time.Second
)

// AccountStatus describes one cloud account and its mounted library directory.
type AccountStatus struct {
	AccountID string                   `json:"account_id,omitempty"`
	Provider  string                   `json:"provider,omitempty"`
	Connected bool                     `json:"connected"`
	Account   *pan.Account             `json:"account,omitempty"`
	Directory *domain.LibraryDirectory `json:"directory,omitempty"`
}

// acceptLogin stores a freshly authorized account into the account registry. A
// later directory selection is separate. The caller holds d.commit.
func (d *Drive) acceptLogin(ctx context.Context, tokens pan.Tokens) (string, error) {
	account, err := d.client.Account(ctx, tokens.AccessToken)
	if err != nil {
		return "", fmt.Errorf("verify 115 login account: %w", err)
	}
	if err := d.saveAccountTokens(ctx, account.ID, tokens, Provider115); err != nil {
		return "", err
	}
	d.bumpAccountCredential(account.ID)
	d.bumpAccountAuthorization(account.ID)
	return account.ID, nil
}
