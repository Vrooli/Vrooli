package communication

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

var ErrSendReconciliation = errors.New("sent evidence unavailable or inconclusive")

type SentFinder interface {
	FindSent(context.Context, string, string, Snapshot) (ProviderReceipt, error)
}
type ReconciliationStore interface {
	Get(context.Context, ProposalScope, string) (SendCommand, error)
	RecordSent(context.Context, ProposalScope, string, string, string) error
}
type ReadGrants interface {
	CanRead(context.Context, identity.Principal, string) (bool, error)
}
type SendReconciler struct {
	Commands  ReconciliationStore
	Finder    SentFinder
	Grants    ReadGrants
	Accounts  AccountLookup
	AfterSent func(context.Context, ProposalScope)
}

// Reconcile only observes a previously uncertain command. It never sends or
// makes an uncertain command retryable. Live submitting workers are untouched.
func (r SendReconciler) Reconcile(ctx context.Context, accountID, commandID string) (ProviderReceipt, error) {
	if r.Commands == nil || r.Finder == nil || r.Grants == nil || r.Accounts == nil || !validLocalAccountID(accountID) || strings.TrimSpace(commandID) == "" {
		return ProviderReceipt{}, ErrSendReconciliation
	}
	scope, err := r.authorize(ctx, accountID)
	if err != nil {
		return ProviderReceipt{}, ErrSendReconciliation
	}
	command, err := r.Commands.Get(ctx, scope, commandID)
	if err != nil || (command.State != "uncertain" && command.State != "sent") || command.BindingID == "" || command.BindingID != command.Snapshot.BindingID {
		return ProviderReceipt{}, ErrSendReconciliation
	}
	account, err := r.Accounts.Get(ctx, accountID)
	if err != nil || account.ID != accountID || account.BindingID != command.BindingID || account.Provider != command.Snapshot.ProviderID || account.ProviderAccountID != command.Snapshot.ProviderAccountID {
		return ProviderReceipt{}, ErrSendReconciliation
	}
	if command.State == "sent" {
		if strings.TrimSpace(command.ProviderMessageID) == "" {
			return ProviderReceipt{}, ErrSendReconciliation
		}
		if r.AfterSent != nil {
			r.AfterSent(ctx, scope)
		}
		return ProviderReceipt{MessageID: command.ProviderMessageID, ThreadID: command.ProviderThreadID}, nil
	}
	receipt, err := r.Finder.FindSent(ctx, command.BindingID, command.MessageID, command.Snapshot)
	if err != nil || receipt.Rejected || strings.TrimSpace(receipt.MessageID) == "" || strings.TrimSpace(receipt.ThreadID) == "" {
		return ProviderReceipt{}, ErrSendReconciliation
	}
	current, err := r.authorize(ctx, accountID)
	if err != nil || current != scope {
		return ProviderReceipt{}, ErrSendReconciliation
	}
	again, err := r.Accounts.Get(ctx, accountID)
	if err != nil || again != account {
		return ProviderReceipt{}, ErrSendReconciliation
	}
	if err = r.Commands.RecordSent(ctx, scope, commandID, receipt.MessageID, receipt.ThreadID); err != nil {
		return ProviderReceipt{}, ErrSendReconciliation
	}
	if r.AfterSent != nil {
		r.AfterSent(ctx, scope)
	}
	return receipt, nil
}
func (r SendReconciler) authorize(ctx context.Context, accountID string) (ProposalScope, error) {
	p, err := accounts.RequireAccountCapability(ctx, "vrooli-mail:read", "mail.message.read", accountID)
	if err != nil || !p.IsVerified() || p.Source == "" || p.Source == identity.SourceUnknown || p.Source == identity.SourceUIFailOpen || strings.TrimSpace(p.OwnerSubject()) == "" || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
		return ProposalScope{}, ErrSendReconciliation
	}
	ok, err := r.Grants.CanRead(ctx, p, accountID)
	if err != nil || !ok {
		return ProposalScope{}, ErrSendReconciliation
	}
	return ProposalScope{OwnerSubject: p.OwnerSubject(), AccountID: accountID}, nil
}
