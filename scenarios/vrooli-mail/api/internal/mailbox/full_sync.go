package mailbox

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
)

// FullReader is the provider's read-only page and message boundary.
type FullReader interface {
	GetProfile(context.Context, string) (gmail.Profile, error)
	ListMessages(context.Context, string, string, int) (gmail.MessagePage, error)
	GetMessage(context.Context, string, string) (gmail.Message, error)
}
type ScopeReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}
type FullSync struct {
	DB       ScopeReader
	Store    Store
	Bindings accounts.BindingResolver
	Provider FullReader
}
type syncScope struct{ account, owner, connection, binding, providerAccount, address string }

// scope is derived from local binding evidence, never caller-supplied owner or
// provider identity. Each use rechecks the exact active Hub binding.
func (s FullSync) scope(ctx context.Context, account string) (syncScope, error) {
	var v syncScope
	if err := checkSyncGuard(ctx); err != nil {
		return v, err
	}
	if s.DB == nil || s.Bindings == nil || s.Provider == nil || !valid(account, 128) {
		return v, ErrInvalid
	}
	var provider string
	err := s.DB.QueryRowContext(ctx, `SELECT a.id,b.owner_subject,b.connection_id,a.binding_id,a.provider,a.provider_account_id,a.address FROM mail_accounts a JOIN mail_account_bindings b ON b.account_id=a.id AND b.binding_id=a.binding_id WHERE a.id=?`, account).Scan(&v.account, &v.owner, &v.connection, &v.binding, &provider, &v.providerAccount, &v.address)
	if err != nil || provider != "gmail" || !valid(v.owner, 512) || !valid(v.connection, 128) || !valid(v.binding, 128) || !valid(v.providerAccount, 512) || !valid(v.address, 512) {
		return syncScope{}, ErrConflict
	}
	actual, err := s.Bindings.Resolve(ctx, v.owner, v.connection, v.binding)
	if err != nil || actual.OwnerSubject != v.owner || actual.ConnectionID != v.connection || actual.BindingID != v.binding || actual.Provider != provider || actual.ProviderAccountID != v.providerAccount || !strings.EqualFold(actual.Address, v.address) {
		return syncScope{}, ErrConflict
	}
	if err := checkSyncGuard(ctx); err != nil {
		return syncScope{}, err
	}
	return v, nil
}

// Begin records a history position before scanning, so changes during the scan
// can later be replayed. It does not complete or schedule synchronization.
func (s FullSync) Begin(ctx context.Context, account string) (State, error) {
	scope, err := s.scope(ctx, account)
	if err != nil {
		return State{}, err
	}
	profile, err := s.Provider.GetProfile(ctx, scope.binding)
	if err != nil {
		return State{}, err
	}
	if !strings.EqualFold(profile.EmailAddress, scope.address) || !valid(profile.HistoryID, 256) {
		return State{}, ErrConflict
	}
	current, err := s.scope(ctx, account)
	if err != nil || current != scope {
		return State{}, ErrConflict
	}
	return s.Store.BeginFull(ctx, account, scope.binding, profile.HistoryID)
}

// Step performs at most one page and five message reads. It leaves the durable
// cursor unchanged on any uncertain or unauthorized response. A 404 for an
// individual message is safe to omit because catch-up starts before the scan.
func (s FullSync) Step(ctx context.Context, account string) (State, error) {
	scope, err := s.scope(ctx, account)
	if err != nil {
		return State{}, err
	}
	state, err := s.Store.Load(ctx, account, scope.binding)
	if err != nil {
		return State{}, err
	}
	if state.Phase != "full" {
		return State{}, ErrConflict
	}
	const pageLimit = 5
	page, err := s.Provider.ListMessages(ctx, scope.binding, state.PageToken, pageLimit)
	if err != nil {
		return State{}, err
	}
	if len(page.Messages) > pageLimit || (page.NextPageToken != "" && page.NextPageToken == state.PageToken) {
		return State{}, ErrConflict
	}
	messages := make([]gmail.Message, 0, len(page.Messages))
	seen := make(map[string]bool, len(page.Messages))
	for _, ref := range page.Messages {
		if err := checkSyncGuard(ctx); err != nil {
			return State{}, err
		}
		if !valid(ref.ID, 256) || !valid(ref.ThreadID, 256) || seen[ref.ID] {
			return State{}, ErrConflict
		}
		seen[ref.ID] = true
		message, e := s.Provider.GetMessage(ctx, scope.binding, ref.ID)
		if errors.Is(e, gmail.ErrMessageGone) {
			continue
		}
		if e != nil {
			return State{}, e
		}
		if message.ID != ref.ID || message.ThreadID != ref.ThreadID || message.Payload == nil {
			return State{}, ErrConflict
		}
		messages = append(messages, message)
	}
	current, err := s.scope(ctx, account)
	if err != nil || current != scope {
		return State{}, ErrConflict
	}
	return s.Store.CapturePage(ctx, state, messages, page.NextPageToken)
}

// RecentReader exposes the newest messages without advancing the full-scan
// cursor. The provider lists messages newest-first, so a full scan that began
// earlier would otherwise hide mail that arrives while the scan is running
// until the scan and its catch-up complete.
type RecentSync interface {
	CaptureRecent(context.Context, string) error
}

const recentMessageLimit = 5

// CaptureRecent persists the newest provider messages even while a long full
// scan is in progress. It never moves the scan cursor, never marks messages
// deleted, and reuses the same owner/binding authorization and commit guard.
func (s FullSync) CaptureRecent(ctx context.Context, account string) error {
	scope, err := s.scope(ctx, account)
	if err != nil {
		return err
	}
	state, err := s.Store.Load(ctx, account, scope.binding)
	if err != nil {
		return err
	}
	if state.AccountID != account || state.BindingID != scope.binding {
		return ErrConflict
	}
	page, err := s.Provider.ListMessages(ctx, scope.binding, "", recentMessageLimit)
	if err != nil {
		return err
	}
	if len(page.Messages) > recentMessageLimit {
		return ErrConflict
	}
	ids := make([]string, 0, len(page.Messages))
	refs := make(map[string]gmail.MessageRef, len(page.Messages))
	for _, ref := range page.Messages {
		if !valid(ref.ID, 256) || !valid(ref.ThreadID, 256) {
			return ErrConflict
		}
		if _, duplicate := refs[ref.ID]; duplicate {
			continue
		}
		refs[ref.ID] = ref
		ids = append(ids, ref.ID)
	}
	captured, err := s.Store.CapturedIDs(ctx, account, ids)
	if err != nil {
		return err
	}
	messages := make([]gmail.Message, 0, len(ids))
	for _, id := range ids {
		if captured[id] {
			continue
		}
		if err := checkSyncGuard(ctx); err != nil {
			return err
		}
		message, e := s.Provider.GetMessage(ctx, scope.binding, id)
		if errors.Is(e, gmail.ErrMessageGone) {
			continue
		}
		if e != nil {
			return e
		}
		ref := refs[id]
		if message.ID != id || message.ThreadID != ref.ThreadID || !valid(message.ThreadID, 256) || message.Payload == nil {
			return ErrConflict
		}
		messages = append(messages, message)
	}
	if len(messages) == 0 {
		return nil
	}
	current, err := s.scope(ctx, account)
	if err != nil || current != scope {
		return ErrConflict
	}
	return s.Store.CaptureMessages(ctx, state, messages)
}

// BeginIncremental starts history replay from the last committed checkpoint;
// an expired provider cursor must be recovered by an explicit new full scan.
func (s FullSync) BeginIncremental(ctx context.Context, account string) (State, error) {
	scope, err := s.scope(ctx, account)
	if err != nil {
		return State{}, err
	}
	return s.Store.BeginIncremental(ctx, account, scope.binding)
}
