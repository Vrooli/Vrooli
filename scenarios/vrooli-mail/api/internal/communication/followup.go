package communication

import (
	"context"
	"errors"
	"strings"
)

var ErrFollowUpUnavailable = errors.New("sent follow-up context unavailable")

type FollowUp struct {
	ProposalID, MessageID, ThreadID, InternetMessageID string
	Owner, OnReply, OnSilence                          string
	NotifyAccountOwner                                 bool
}

// FollowUpReader joins only a verified sent command to its immutable decision
// terms. Account read authority and the current provider binding are rechecked;
// a message in a thread is not itself evidence of a reply.
type FollowUpReader struct {
	Recovery  SendReconciler
	Proposals ProposalReader
}

type FollowUpEntry struct {
	CommandID string
	FollowUp  FollowUp
}
type sentIDReader interface {
	ListSentIDs(context.Context, ProposalScope, string, int) ([]string, string, error)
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
		entries = append(entries, FollowUpEntry{CommandID: id, FollowUp: follow})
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
	r := s.Recovery
	if s.Proposals == nil || r.Commands == nil || r.Grants == nil || r.Accounts == nil || !validLocalAccountID(accountID) || strings.TrimSpace(commandID) == "" {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	scope, err := r.authorize(ctx, accountID)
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
	current, err := r.authorize(ctx, accountID)
	if err != nil || current != scope {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	again, err := r.Accounts.Get(ctx, accountID)
	if err != nil || again != account {
		return FollowUp{}, ErrFollowUpUnavailable
	}
	notify, _ := follow["notifyAccountOwner"].(bool)
	return FollowUp{ProposalID: command.ProposalID, MessageID: command.ProviderMessageID, ThreadID: command.ProviderThreadID, InternetMessageID: command.MessageID, Owner: owner, OnReply: onReply, OnSilence: onSilence, NotifyAccountOwner: notify}, nil
}
