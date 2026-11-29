package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
	"web-console/backends/codex"
	"web-console/internal/sessionstore"
)

// Private callers use this marker to distinguish an owner-confirmed absence
// from a generic 404 on an older build or at another origin.
const workspaceNativeInvocationProtocolHeader = "X-Vrooli-Workspace-Invocation"

type workspaceNativeInvocation struct {
	SessionID  string                  `json:"session_id"`
	Owner      string                  `json:"owner_subject"`
	ThreadID   string                  `json:"thread_id"`
	Generation string                  `json:"generation"`
	TurnID     string                  `json:"turn_id,omitempty"`
	Process    *cliutil.ProcessBinding `json:"process,omitempty"`
}

// workspaceNativeInvocationHandler lets Agent Manager observe the direct
// Codex invocation it is evaluating. It supplies no authority to callers and
// never promotes caller-submitted process or thread selectors into proof.
func workspaceNativeInvocationHandler(
	store sessionstore.Store,
	read func(context.Context, sessionstore.Metadata) (codex.WorkspaceInvocation, error),
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		principal, err := authn.RequireCapability(r.Context(), "web-console:read")
		if err != nil || principal.Kind != identity.ActorService || !principal.IsVerified() ||
			principal.Subject != "agent-manager" || principal.Source != identity.SourceScenarioAuthenticator {
			http.Error(w, "Agent Manager service required", http.StatusForbidden)
			return
		}
		w.Header().Set(workspaceNativeInvocationProtocolHeader, "1")
		id := mux.Vars(r)["id"]
		parsed, err := uuid.Parse(id)
		if err != nil || parsed == uuid.Nil || parsed.String() != id {
			http.NotFound(w, r)
			return
		}
		if store == nil || read == nil {
			http.Error(w, "Native invocation owner unavailable", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		meta, err := store.Get(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "Native invocation owner unavailable", http.StatusServiceUnavailable)
			return
		}
		if !workspaceNativeMetadata(meta, id) {
			http.NotFound(w, r)
			return
		}
		invocation, err := read(ctx, meta)
		if errors.Is(err, codex.ErrGenerationChanged) {
			http.Error(w, "Native invocation changed", http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, "Native invocation owner unavailable", http.StatusServiceUnavailable)
			return
		}
		// There can be an archive, recovery or fork while the stdio query
		// runs. Do not publish a result for an owner tuple that has changed.
		current, err := store.Get(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Native invocation changed", http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, "Native invocation owner unavailable", http.StatusServiceUnavailable)
			return
		}
		if !workspaceNativeMetadata(current, id) || current.NativeOwner != meta.NativeOwner ||
			current.NativeThreadID != meta.NativeThreadID || current.Owner != meta.Owner {
			http.Error(w, "Native invocation changed", http.StatusConflict)
			return
		}
		proof := workspaceNativeInvocation{SessionID: id, Owner: meta.Owner,
			ThreadID: meta.NativeThreadID, Generation: meta.NativeOwner, TurnID: invocation.TurnID}
		if invocation.TurnID != "" {
			proof.Process = &invocation.Process
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(proof)
	}
}

func workspaceNativeMetadata(meta sessionstore.Metadata, id string) bool {
	return meta.ID == id && meta.Status == sessionstore.StatusLive && meta.ArchivedAt.IsZero() &&
		meta.Origin == sessionstore.OriginUI && meta.LaunchMode == sessionstore.LaunchModeCodexAppServer &&
		meta.ControlMode == sessionstore.ControlModeNativeCapable && strings.TrimSpace(meta.Owner) != "" &&
		meta.NativeOwner != "" && meta.NativeThreadID != ""
}
