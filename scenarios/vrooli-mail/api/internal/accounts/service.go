package accounts

import (
	"context"
	"database/sql"
	"errors"
)

// ReadAuthorizer must resolve authority from a verified request identity, not
// account IDs supplied by the caller. A nil authorizer denies all access.
type ReadAuthorizer interface {
	CanReadAccount(context.Context, string) (bool, error)
}

var ErrDenied = errors.New("account access denied")

type Service struct {
	repo       Repository
	authorizer ReadAuthorizer
}

func NewService(repo Repository, authorizer ReadAuthorizer) *Service {
	return &Service{repo: repo, authorizer: authorizer}
}

func (s *Service) allowed(ctx context.Context, id string) (bool, error) {
	if s.authorizer == nil {
		return false, ErrDenied
	}
	return s.authorizer.CanReadAccount(ctx, id)
}

// Get checks authority before reading the account, so denied and nonexistent
// IDs do not disclose account existence.
func (s *Service) Get(ctx context.Context, id string) (Account, error) {
	allowed, err := s.allowed(ctx, id)
	if err != nil {
		return Account{}, err
	}
	if !allowed {
		return Account{}, ErrDenied
	}
	a, err := s.repo.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrDenied
	}
	return a, err
}

// List filters every account against the verified caller's current grants.
// A known unavailable binding is omitted and marks the result incomplete; other
// authorization errors fail the whole request without disclosing partial data.
func (s *Service) List(ctx context.Context) ([]Account, bool, error) {
	if s.authorizer == nil {
		return nil, false, ErrDenied
	}
	all, err := s.repo.List(ctx)
	if err != nil {
		return nil, false, err
	}
	visible := make([]Account, 0, len(all))
	incomplete := false
	for _, a := range all {
		allowed, err := s.allowed(ctx, a.ID)
		if errors.Is(err, ErrBindingUnavailable) {
			incomplete = true
			continue
		}
		if err != nil {
			return nil, false, err
		}
		if allowed {
			visible = append(visible, a)
		}
	}
	return visible, incomplete, nil
}
