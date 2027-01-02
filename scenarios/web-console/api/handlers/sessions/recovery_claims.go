package sessions

import (
	"context"
	"fmt"
	"sync"

	intsessions "web-console/internal/sessions"
	"web-console/internal/sessionstore"
)

const conversationAlreadyOpen = "This conversation is already open in another pane. Continue there to keep replies together."

// Hold the source claim before reading lifecycle state, and the native
// claim until the replacement identity is visible to subsequent requests.
// A different source can name the same transcript after an earlier crash.
type recoveryClaims struct {
	sources       sync.Map
	conversations sync.Map
}

func (a *Adapter) liveConversations(ctx context.Context, rows []sessionstore.Metadata) (sessionstore.LiveConversations, error) {
	for _, row := range rows {
		if _, shared := row.SharedConversation(); shared {
			live, err := a.Store.LiveConversations(ctx)
			if err != nil {
				return nil, fmt.Errorf("check live conversations: %v: %w", err, ErrInternal)
			}
			return live, nil
		}
	}
	return nil, nil
}

func alreadyOpen(row sessionstore.Metadata, live sessionstore.LiveConversations) bool {
	_, open := live.Owner(row)
	return open
}

// Inventory and launch use the same snapshot shape. Avoid opening the
// native database for conversations that already have a live owner.
type recoveryEvidence struct {
	executables      map[sessionstore.Agent]bool
	missingAgent     map[string]bool
	live             sessionstore.LiveConversations
	openCodeMajor    map[string]int
	installedMajors  map[int]bool
	interruptedCodex func(sessionstore.Metadata) (string, bool)
	movedOwners      map[string]string
}

// Preserve the saved binding for retention. A moved shared transcript
// can identify an existing pane only after verifying its native thread.
func (h *recoveryEvidence) owner(row sessionstore.Metadata) string {
	if id, ok := h.movedOwners[row.ID]; ok {
		return id
	}
	id, _ := h.live.Owner(row)
	return id
}

// A watcher snapshot keeps listing cheap. Launch checks the actual binary
// again, since an install or upgrade can race the last discovery pass.
func (a *Adapter) inventoryEvidence(ctx context.Context, rows []sessionstore.Metadata, live sessionstore.LiveConversations) *recoveryEvidence {
	evidence := a.recoveryEvidence(ctx, rows, live)
	if len(evidence.openCodeMajor) != 0 && a.InstalledOpenCodeMajors != nil {
		evidence.installedMajors = a.InstalledOpenCodeMajors()
	}
	return evidence
}

func (a *Adapter) recoveryEvidence(ctx context.Context, rows []sessionstore.Metadata, live sessionstore.LiveConversations) *recoveryEvidence {
	evidence := &recoveryEvidence{live: live}
	if a.InterruptedCodexHistory != nil {
		evidence.interruptedCodex = a.InterruptedCodexHistory(ctx)
	}
	var pending []sessionstore.Metadata
	for _, row := range rows {
		if row.AgentType == sessionstore.AgentOpenCode && !alreadyOpen(row, live) {
			if ok, _ := intsessions.Recoverability(row); !ok {
				continue
			}
			pending = append(pending, row)
		}
	}
	if len(pending) > 0 {
		evidence.openCodeMajor = a.openCodeAvailability(ctx, pending)
	}
	return evidence
}
