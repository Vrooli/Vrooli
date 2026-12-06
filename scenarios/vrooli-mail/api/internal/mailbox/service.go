package mailbox

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

var ErrSyncDenied = errors.New("mail synchronization unavailable")

type ReadGrant interface {
	CanRead(context.Context, identity.Principal, string) (bool, error)
}
type AccountReader interface {
	Get(context.Context, string) (accounts.Account, error)
}
type SyncEngine interface {
	Begin(context.Context, string) (State, error)
	BeginIncremental(context.Context, string) (State, error)
	Step(context.Context, string) (State, error)
	CatchUpStep(context.Context, string) (State, error)
}
type SyncStateReader interface {
	Load(context.Context, string, string) (State, error)
}

// Service is the human-authorized boundary for explicit sync control. It
// requires both a current account read grant and a live Hub binding through
// the injected binding-aware grant reader.
type Service struct {
	Accounts     AccountReader
	Grants       ReadGrant
	Engine       SyncEngine
	States       SyncStateReader
	Now          func() time.Time
	AfterAdvance func(context.Context, string)
}

type syncGuardKey struct{}
type syncGuard struct {
	check  func(context.Context) error
	commit func(context.Context, *sql.Tx, string, string) error
}

// withSyncGuard carries the caller's authorization into bounded engine work.
// The engine invokes it again before provider reads and durable writes.
func withSyncGuard(ctx context.Context, guard syncGuard) context.Context {
	return context.WithValue(ctx, syncGuardKey{}, guard)
}

func checkSyncGuard(ctx context.Context) error {
	if guard, ok := ctx.Value(syncGuardKey{}).(syncGuard); ok {
		return guard.check(ctx)
	}
	return nil
}

func checkSyncCommit(ctx context.Context, tx *sql.Tx, account, binding string) error {
	if guard, ok := ctx.Value(syncGuardKey{}).(syncGuard); ok {
		return guard.commit(ctx, tx, account, binding)
	}
	return nil
}

func (s Service) guarded(ctx context.Context, account, operation, binding string) context.Context {
	return withSyncGuard(ctx, syncGuard{check: func(ctx context.Context) error {
		current, err := s.authorize(ctx, account, operation)
		if err != nil || current.BindingID != binding {
			return ErrSyncDenied
		}
		return nil
	}, commit: func(ctx context.Context, tx *sql.Tx, actualAccount, actualBinding string) error {
		if actualAccount != account || actualBinding != binding {
			return ErrSyncDenied
		}
		human, err := authn.RequireIndependentHuman(ctx)
		if err != nil || (!human.ExpiresAt.IsZero() && !s.Now().Before(human.ExpiresAt)) {
			return ErrSyncDenied
		}
		p, err := authn.RequireOperation(ctx, "vrooli-mail:write", operation, "vrooli-mail:account/"+account)
		if err != nil || !p.IsHuman() || p.Subject != human.Subject || p.Issuer != human.Issuer || p.Source != human.Source {
			return ErrSyncDenied
		}
		var found int
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM mail_account_read_grants g JOIN mail_account_bindings b ON b.account_id=g.account_id JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id WHERE g.account_id=? AND b.binding_id=? AND b.owner_subject=? AND g.actor_kind=? AND g.actor_source=? AND g.actor_issuer=? AND g.actor_subject=? AND g.expires_at_unix>?`, account, binding, p.OwnerSubject(), string(p.Kind), string(p.Source), p.Issuer, p.Subject, s.Now().Unix()).Scan(&found)
		if err != nil {
			return ErrSyncDenied
		}
		return nil
	}})
}

func (s Service) authorize(ctx context.Context, account, operation string) (accounts.Account, error) {
	if s.Accounts == nil || s.Grants == nil || s.Now == nil || !valid(account, 128) {
		return accounts.Account{}, ErrSyncDenied
	}
	human, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !human.IsHuman() || human.Source == "" || human.Source == identity.SourceUnknown || human.Source == identity.SourceUIFailOpen || (!human.ExpiresAt.IsZero() && !s.Now().Before(human.ExpiresAt)) {
		return accounts.Account{}, ErrSyncDenied
	}
	p, err := authn.RequireOperation(ctx, "vrooli-mail:write", operation, "vrooli-mail:account/"+account)
	if err != nil || !p.IsHuman() || p.Subject != human.Subject || p.Issuer != human.Issuer || p.Source != human.Source {
		return accounts.Account{}, ErrSyncDenied
	}
	allowed, err := s.Grants.CanRead(ctx, p, account)
	if err != nil || !allowed {
		return accounts.Account{}, ErrSyncDenied
	}
	a, err := s.Accounts.Get(ctx, account)
	if err != nil || a.ID != account || strings.TrimSpace(a.BindingID) == "" {
		return accounts.Account{}, ErrSyncDenied
	}
	return a, nil
}

// Start requires explicit full or incremental mode; it never silently widens
// access or turns an expired incremental cursor into a full rescan.
func (s Service) Start(ctx context.Context, account, mode string) (State, error) {
	if s.Engine == nil {
		return State{}, ErrSyncDenied
	}
	a, err := s.authorize(ctx, account, "mail.sync.start")
	if err != nil {
		return State{}, err
	}
	ctx = s.guarded(ctx, account, "mail.sync.start", a.BindingID)
	switch mode {
	case "full":
		return s.Engine.Begin(ctx, account)
	case "incremental":
		return s.Engine.BeginIncremental(ctx, account)
	default:
		return State{}, ErrInvalid
	}
}

// Status is a read operation, available to any verified principal with an
// account grant. It never exposes
// provider cursors or a mailbox without a current binding.
func (s Service) Status(ctx context.Context, account string) (State, error) {
	if s.Accounts == nil || s.Grants == nil || s.States == nil || s.Now == nil || !valid(account, 128) {
		return State{}, ErrSyncDenied
	}
	p, err := authn.RequireCapability(ctx, "vrooli-mail:read")
	if err != nil || !p.IsVerified() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(p.OwnerSubject()) == "" || (!p.ExpiresAt.IsZero() && !s.Now().Before(p.ExpiresAt)) {
		return State{}, ErrSyncDenied
	}
	allowed, err := s.Grants.CanRead(ctx, p, account)
	if err != nil || !allowed {
		return State{}, ErrSyncDenied
	}
	a, err := s.Accounts.Get(ctx, account)
	if err != nil || a.ID != account || strings.TrimSpace(a.BindingID) == "" {
		return State{}, ErrSyncDenied
	}
	state, err := s.States.Load(ctx, account, a.BindingID)
	if errors.Is(err, ErrSyncNotStarted) {
		state = State{AccountID: account, BindingID: a.BindingID, Phase: "not_started"}
		err = nil
	}
	if err != nil {
		return State{}, err
	}
	allowed, err = s.Grants.CanRead(ctx, p, account)
	if err != nil || !allowed || (!p.ExpiresAt.IsZero() && !s.Now().Before(p.ExpiresAt)) {
		return State{}, ErrSyncDenied
	}
	return state, nil
}

// Advance performs one bounded step. Completion is determined by the stored
// phase; this operation does not loop or run in the background.
func (s Service) Advance(ctx context.Context, account string) (State, error) {
	if s.States == nil || s.Engine == nil {
		return State{}, ErrSyncDenied
	}
	a, err := s.authorize(ctx, account, "mail.sync.advance")
	if err != nil {
		return State{}, err
	}
	ctx = s.guarded(ctx, account, "mail.sync.advance", a.BindingID)
	state, err := s.States.Load(ctx, account, a.BindingID)
	if err != nil {
		return State{}, err
	}
	var next State
	switch state.Phase {
	case "full":
		next, err = s.Engine.Step(ctx, account)
	case "catchup":
		next, err = s.Engine.CatchUpStep(ctx, account)
	default:
		return State{}, ErrConflict
	}
	if err == nil && s.AfterAdvance != nil {
		s.AfterAdvance(ctx, account)
	}
	return next, err
}
