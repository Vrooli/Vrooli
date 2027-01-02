package mailbox

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"vrooli-mail/internal/gmail"
)

type HistoryReader interface {
	ListHistory(context.Context, string, string, string, int) (gmail.HistoryPage, error)
}

// CatchUpStep resolves each changed message to its current provider state and
// commits up to five IDs. The page cursor advances only after every staged
// ID is resolved; a process interruption resumes the remaining IDs.
func (s FullSync) CatchUpStep(ctx context.Context, account string) (State, error) {
	scope, err := s.scope(ctx, account)
	if err != nil {
		return State{}, err
	}
	state, err := s.Store.Load(ctx, account, scope.binding)
	if err != nil {
		return State{}, err
	}
	if state.Phase != "catchup" {
		return State{}, ErrConflict
	}
	ordered, staged, err := s.Store.PendingHistory(ctx, state, 5)
	if err != nil {
		return State{}, err
	}
	if !staged {
		reader, ok := s.Provider.(HistoryReader)
		if !ok {
			return State{}, ErrInvalid
		}
		page, e := reader.ListHistory(ctx, scope.binding, state.StartHistoryID, state.PageToken, 1)
		if e != nil {
			return State{}, e
		}
		if page.NextPageToken != "" && page.NextPageToken == state.PageToken {
			return State{}, ErrConflict
		}
		ids := map[string]bool{}
		for _, record := range page.History {
			for _, changes := range [][]gmail.HistoryChange{record.MessagesAdded, record.MessagesDeleted, record.LabelsAdded, record.LabelsRemoved} {
				for _, change := range changes {
					if !valid(change.Message.ID, 256) {
						return State{}, ErrConflict
					}
					ids[change.Message.ID] = true
				}
			}
		}
		all := make([]string, 0, len(ids))
		for id := range ids {
			all = append(all, id)
		}
		sort.Strings(all)
		current, e := s.scope(ctx, account)
		if e != nil || current != scope {
			return State{}, ErrConflict
		}
		state, e = s.Store.StageHistory(ctx, state, all, page.NextPageToken, page.HistoryID)
		if e != nil {
			return State{}, e
		}
		ordered, _, e = s.Store.PendingHistory(ctx, state, 5)
		if e != nil {
			return State{}, e
		}
	}
	messages := make([]gmail.Message, 0, len(ordered))
	deleted := []string{}
	var totalBytes int
	for _, id := range ordered {
		if err := checkSyncGuard(ctx); err != nil {
			return State{}, err
		}
		message, e := s.Provider.GetMessage(ctx, scope.binding, id)
		if errors.Is(e, gmail.ErrMessageGone) {
			deleted = append(deleted, id)
			continue
		}
		if e != nil {
			return State{}, e
		}
		if message.ID != id || !valid(message.ThreadID, 256) || message.Payload == nil {
			return State{}, ErrConflict
		}
		encoded, e := json.Marshal(message)
		if e != nil {
			return State{}, ErrInvalid
		}
		if totalBytes+len(encoded) > 64<<20 {
			if len(messages)+len(deleted) == 0 {
				return State{}, ErrInvalid
			}
			break
		}
		totalBytes += len(encoded)
		messages = append(messages, message)
	}
	current, err := s.scope(ctx, account)
	if err != nil || current != scope {
		return State{}, ErrConflict
	}
	return s.Store.ApplyHistoryChunk(ctx, state, messages, deleted)
}
