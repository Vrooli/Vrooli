package mailbox

import (
	"context"
	"database/sql"

	"vrooli-mail/internal/accounts"
)

// BackgroundAuthority validates a standing grant and fences its local state.
type BackgroundAuthority interface {
	Authorize(context.Context, string, string) (accounts.BackgroundScope, error)
	CheckCommit(context.Context, *sql.Tx, string, string, accounts.BackgroundScope) error
}

// AdvanceBackground performs one bounded step under an independently issued
// standing grant. It resumes an existing scan or begins incremental catch-up;
// a first full scan still requires an explicit owner decision. The caller must
// supply a verified service principal and arrange scheduling and backoff.
func (s Service) AdvanceBackground(ctx context.Context, authority BackgroundAuthority, grantID string) (State, error) {
	if authority == nil || s.States == nil || s.Engine == nil {
		return State{}, ErrSyncDenied
	}
	scope, err := authority.Authorize(ctx, grantID, accounts.BackgroundSyncOperation)
	if err != nil {
		return State{}, ErrSyncDenied
	}
	ctx = withSyncGuard(ctx, syncGuard{
		check: func(ctx context.Context) error {
			current, err := authority.Authorize(ctx, grantID, accounts.BackgroundSyncOperation)
			if err != nil || current != scope {
				return ErrSyncDenied
			}
			return nil
		},
		commit: func(ctx context.Context, tx *sql.Tx, account, binding string) error {
			if account != scope.AccountID || binding != scope.BindingID || authority.CheckCommit(ctx, tx, grantID, accounts.BackgroundSyncOperation, scope) != nil {
				return ErrSyncDenied
			}
			return nil
		},
	})
	state, err := s.States.Load(ctx, scope.AccountID, scope.BindingID)
	if err != nil {
		return State{}, err
	}
	// Keep recent mail visible while a long full scan or history replay is in
	// progress. This does not advance either cursor.
	if recent, ok := s.Engine.(RecentSync); ok && state.Phase != "" {
		if err := recent.CaptureRecent(ctx, scope.AccountID); err != nil {
			return State{}, err
		}
	}
	switch state.Phase {
	case "idle":
		return s.Engine.BeginIncremental(ctx, scope.AccountID)
	case "full":
		return s.Engine.Step(ctx, scope.AccountID)
	case "catchup":
		return s.Engine.CatchUpStep(ctx, scope.AccountID)
	default:
		return State{}, ErrConflict
	}
}
