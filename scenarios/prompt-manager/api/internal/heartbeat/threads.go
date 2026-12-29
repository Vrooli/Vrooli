package heartbeat

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/owneridentity"
	"prompt-manager/internal/store"
	"prompt-manager/internal/threads"
)

var ErrThreadCaller = errors.New("verify your operator identity to open server history")
var ErrThreadMember = errors.New("conversation member unavailable")

func (h *Handlers) threadOwner(ctx context.Context, header http.Header) (string, error) {
	qualified, err := owneridentity.AuthorizeCreateRunCaller(ctx, header, h.runCallerValidator, time.Now(), true)
	if err != nil {
		return "", ErrThreadCaller
	}
	binding, err := owneridentity.CreateRunCallerBinding(qualified)
	if err != nil {
		return "", ErrThreadCaller
	}
	return binding, nil
}

func (h *Handlers) threadMember(ctx context.Context, agent, team string) *store.Agent {
	if h.agentStore == nil || strings.TrimSpace(agent) == "" {
		return nil
	}
	member, err := h.agentStore.Get(ctx, agent)
	if err != nil || (team != "" && h.requireMember(ctx, team, agent) != nil) {
		return nil
	}
	return member
}

func (h *Handlers) ListConversationThreads(ctx context.Context, header http.Header, agent, team string) ([]threads.Thread, error) {
	if h.threads == nil {
		return nil, errors.New("thread index unavailable")
	}
	owner, err := h.threadOwner(ctx, header)
	if err != nil {
		return nil, err
	}
	if h.threadMember(ctx, agent, team) == nil {
		return nil, ErrThreadMember
	}
	return h.threads.List(ctx, owner, agent, team)
}

// Apply the same check to reads after the initial verified page and to
// continuations without an explicit target. Legacy unrelated runs stay under
// their existing owner admission rules.
func (h *Handlers) allowThreadRun(w http.ResponseWriter, r *http.Request, run string) bool {
	err := h.checkThreadRun(r.Context(), r.Header, run)
	if err == nil {
		return true
	}
	status := http.StatusServiceUnavailable
	switch err {
	case ErrThreadCaller:
		status = http.StatusUnauthorized
	case ErrThreadMember:
		status = http.StatusForbidden
	}
	http.Error(w, err.Error(), status)
	return false
}

func (h *Handlers) checkThreadRun(ctx context.Context, header http.Header, run string) error {
	if h.threads == nil {
		return nil
	}
	owner, t, err := h.threads.Lookup(ctx, run)
	if err != nil {
		return errors.New("thread lookup unavailable")
	}
	if owner == "" {
		return nil
	}
	caller, err := h.threadOwner(ctx, header)
	if err != nil {
		return ErrThreadCaller
	}
	if owner != caller || h.threadMember(ctx, t.AgentID, t.TeamID) == nil {
		return ErrThreadMember
	}
	return nil
}
