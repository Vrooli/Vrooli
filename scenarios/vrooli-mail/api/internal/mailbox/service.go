package mailbox

import (
	"context"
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
	if _, err := s.authorize(ctx, account, "mail.sync.start"); err != nil {
		return State{}, err
	}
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
