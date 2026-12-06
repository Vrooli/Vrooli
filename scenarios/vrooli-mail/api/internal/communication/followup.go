package communication

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/accounts"
)

var ErrFollowUpUnavailable = errors.New("sent follow-up context unavailable")

type FollowUp struct {
	ProposalID, MessageID, ThreadID, InternetMessageID string
	Owner, OnReply, OnSilence                          string
	AgentRunID                                         string
	NotifyAccountOwner                                 bool
}

// FollowUpReader joins only a verified sent command to its immutable decision
// terms. Account read authority and the current provider binding are rechecked;
// a message in a thread is not itself evidence of a reply.
type FollowUpReader struct {
	Recovery   SendReconciler
	Proposals  ProposalReader
	Candidates ReplyCandidateCounter
}

type FollowUpEntry struct {
	CommandID              string
	FollowUp               FollowUp
	PossibleReplyCount     int64
	ReplyEvidenceAvailable bool
}
type ReplyCandidateCounter interface {
	Count(context.Context, ProposalScope, string) (int64, error)
}
type sentIDReader interface {
	ListSentIDs(context.Context, ProposalScope, string, int) ([]string, string, error)
}

// ListAssigned returns only the reviewed target matching the verified caller's
// exact run. The account grant remains required by List. Filtering occurs after
// paging, so callers must follow a cursor even when a page has no entries.
func (s FollowUpReader) ListAssigned(ctx context.Context, accountID, after string, limit int) ([]FollowUpEntry, string, error) {
	p, err := accounts.RequireAccountCapability(ctx, "vrooli-mail:read", "mail.message.read", accountID)
	if err != nil || !p.IsVerified() || p.Kind != identity.ActorAgent || p.Source != identity.SourceAgentProvenance || !validFollowUpRunID(p.Subject) || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
		return nil, "", ErrFollowUpUnavailable
	}
	entries, next, err := s.List(ctx, accountID, after, limit)
	if err != nil {
		return nil, "", err
	}
	assigned := make([]FollowUpEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.FollowUp.AgentRunID == p.Subject {
			assigned = append(assigned, entry)
		}
	}
	if !p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt) {
		return nil, "", ErrFollowUpUnavailable
	}
	return assigned, next, nil
}

// List discovers verified sent commands without assuming the descriptive owner
// is an address or authenticated destination. No notification is dispatched.
func (s FollowUpReader) List(ctx context.Context, accountID, after string, limit int) ([]FollowUpEntry, string, error) {
	if !validLocalAccountID(accountID) || limit < 1 || limit > 100 || len(after) > 256 {
		return nil, "", ErrFollowUpUnavailable
	}
	ids, ok := s.Recovery.Commands.(sentIDReader)
	if !ok || s.Proposals == nil || s.Recovery.Grants == nil || s.Recovery.Accounts == nil {
		return nil, "", ErrFollowUpUnavailable
	}
	scope, err := s.Recovery.authorize(ctx, accountID)
	if err != nil {
		return nil, "", ErrFollowUpUnavailable
	}
	account, err := s.Recovery.Accounts.Get(ctx, accountID)
	if err != nil || account.ID != accountID || strings.TrimSpace(account.BindingID) == "" {
		return nil, "", ErrFollowUpUnavailable
	}
	commands, next, err := ids.ListSentIDs(ctx, scope, after, limit)
	if err != nil {
		return nil, "", ErrFollowUpUnavailable
	}
	entries := make([]FollowUpEntry, 0, len(commands))
	for _, id := range commands {
		follow, e := s.Get(ctx, accountID, id)
		if e != nil {
			return nil, "", ErrFollowUpUnavailable
		}
		entry := FollowUpEntry{CommandID: id, FollowUp: follow}
		if s.Candidates != nil {
			count, e := s.Candidates.Count(ctx, scope, id)
			if e != nil || count < 0 {
				return nil, "", ErrFollowUpUnavailable
			}
			entry.PossibleReplyCount, entry.ReplyEvidenceAvailable = count, true
		}
		entries = append(entries, entry)
	}
	current, err := s.Recovery.authorize(ctx, accountID)
	if err != nil || current != scope {
		return nil, "", ErrFollowUpUnavailable
	}
	again, err := s.Recovery.Accounts.Get(ctx, accountID)
	if err != nil || again != account {
		return nil, "", ErrFollowUpUnavailable
	}
	return entries, next, nil
}

func (s FollowUpReader) Get(ctx context.Context, accountID, commandID string) (FollowUp, error) {
	return s.get(ctx, accountID, commandID, s.Recovery.authorize)
}

type BackgroundNoticeAuthority interface {
	Authorize(context.Context, string, string) (accounts.BackgroundScope, error)
}

// ReplyWaitAuthority verifies the service and the saved run's current grant.
// It is deliberately separate from an agent identity or background notice grant.
type ReplyWaitAuthority interface {
	AuthorizeWait(context.Context, string, string) (accounts.BackgroundScope, error)
}

func (s FollowUpReader) GetForReplyWait(ctx context.Context, accountID, commandID, handle, runID string, authority ReplyWaitAuthority) (FollowUp, error) {
	if authority == nil {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	authorize := func(ctx context.Context, account string) (ProposalScope, error) {
		scope, err := authority.AuthorizeWait(ctx, handle, runID)
		if err != nil || scope.AccountID != account {
			return ProposalScope{}, ErrFollowUpUnavailable
		}
		current, err := s.Recovery.Accounts.Get(ctx, account)
		if err != nil || current.BindingID != scope.BindingID {
			return ProposalScope{}, ErrFollowUpUnavailable
		}
		return ProposalScope{OwnerSubject: scope.OwnerSubject, AccountID: scope.AccountID}, nil
	}
	follow, err := s.get(ctx, accountID, commandID, authorize)
	if err != nil || follow.AgentRunID != runID {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	return follow, nil
}

// GetForBackground reads immutable sent follow-up terms using the exact
// standing notice grant, rather than borrowing an owner session.
func (s FollowUpReader) GetForBackground(ctx context.Context, accountID, commandID, grantID string, authority BackgroundNoticeAuthority) (FollowUp, error) {
	if authority == nil {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	authorize := func(ctx context.Context, account string) (ProposalScope, error) {
		scope, err := authority.Authorize(ctx, grantID, accounts.BackgroundNoticeOperation)
		if err != nil || scope.AccountID != account {
			return ProposalScope{}, ErrFollowUpUnavailable
		}
		current, err := s.Recovery.Accounts.Get(ctx, account)
		if err != nil || current.BindingID != scope.BindingID {
			return ProposalScope{}, ErrFollowUpUnavailable
		}
		return ProposalScope{OwnerSubject: scope.OwnerSubject, AccountID: scope.AccountID}, nil
	}
	return s.get(ctx, accountID, commandID, authorize)
}

func (s FollowUpReader) get(ctx context.Context, accountID, commandID string, authorize func(context.Context, string) (ProposalScope, error)) (FollowUp, error) {
	r := s.Recovery
	if s.Proposals == nil || r.Commands == nil || r.Grants == nil || r.Accounts == nil || !validLocalAccountID(accountID) || strings.TrimSpace(commandID) == "" {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	scope, err := authorize(ctx, accountID)
	if err != nil {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	command, err := r.Commands.Get(ctx, scope, commandID)
	if err != nil || command.State != "sent" || strings.TrimSpace(command.ProviderMessageID) == "" || strings.TrimSpace(command.ProviderThreadID) == "" || !messageIDPattern.MatchString(command.MessageID) || command.BindingID == "" || command.BindingID != command.Snapshot.BindingID {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	account, err := r.Accounts.Get(ctx, accountID)
	if err != nil || account.ID != accountID || strings.TrimSpace(account.BindingID) == "" || account.Provider != command.Snapshot.ProviderID || account.ProviderAccountID != command.Snapshot.ProviderAccountID {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	proposal, err := s.Proposals.Get(ctx, scope, command.ProposalID)
	if err != nil || proposal.Status != "ready" || proposal.AskID != command.AskID || proposal.Request == nil || proposal.Request.TemplateData == nil {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	key, err := decisionIdempotencyKey(command.ProposalID, proposal.Request)
	if err != nil || key != proposal.Request.IdempotencyKey || !snapshotMatchesDecision(command.Snapshot, proposal.Request.TemplateData) {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	data := proposal.Request.TemplateData.AsMap()
	follow, ok := data["followUp"].(map[string]any)
	if !ok {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	owner, okOwner := follow["owner"].(string)
	onReply, okReply := follow["onReply"].(string)
	onSilence, okSilence := follow["onSilence"].(string)
	if !okOwner || !okReply || !okSilence || strings.TrimSpace(owner) == "" || strings.TrimSpace(onReply) == "" || strings.TrimSpace(onSilence) == "" {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	agentRun := ""
	if value, exists := follow["agentRunId"]; exists {
		var ok bool
		agentRun, ok = value.(string)
		if !ok || !validFollowUpRunID(agentRun) {
			return FollowUp{}, ErrFollowUpUnavailable
		}
	}
	current, err := authorize(ctx, accountID)
	if err != nil || current != scope {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	again, err := r.Accounts.Get(ctx, accountID)
	if err != nil || again != account {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	notify, _ := follow["notifyAccountOwner"].(bool)
	return FollowUp{ProposalID: command.ProposalID, MessageID: command.ProviderMessageID, ThreadID: command.ProviderThreadID, InternetMessageID: command.MessageID, Owner: owner, AgentRunID: agentRun, OnReply: onReply, OnSilence: onSilence, NotifyAccountOwner: notify}, nil
}
