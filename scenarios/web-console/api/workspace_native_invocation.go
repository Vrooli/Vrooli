package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"web-console/backends/codex"
	"web-console/internal/sessionstore"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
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
			writeRequestCatalogFailure(w, r, "workspace.native_invocation", "permission_denied", "Agent Manager service access is required", err)
			return
		}
		w.Header().Set(workspaceNativeInvocationProtocolHeader, "1")
		id := mux.Vars(r)["id"]
		parsed, err := uuid.Parse(id)
		if err != nil || parsed == uuid.Nil || parsed.String() != id {
			writeRequestCatalogError(w, r, "workspace.native_invocation", "resource_not_found", "Native invocation was not found")
			return
		}
		if store == nil || read == nil {
			writeRequestCatalogFailure(w, r, "workspace.native_invocation", "dependency_unavailable", "Native invocation owner is unavailable", errors.New("native invocation dependencies are unavailable"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		meta, err := store.Get(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			writeRequestCatalogError(w, r, "workspace.native_invocation", "resource_not_found", "Native invocation was not found")
			return
		}
		if err != nil {
			writeRequestCatalogFailure(w, r, "workspace.native_invocation", "dependency_unavailable", "Native invocation owner is unavailable", err)
			return
		}
		if !workspaceNativeMetadata(meta, id) {
			writeRequestCatalogError(w, r, "workspace.native_invocation", "resource_not_found", "Native invocation was not found")
			return
		}
		invocation, err := read(ctx, meta)
		if errors.Is(err, codex.ErrGenerationChanged) {
			writeRequestCatalogFailure(w, r, "workspace.native_invocation", "conflict", "Native invocation changed; refresh and try again", err)
			return
		}
		if err != nil {
			writeRequestCatalogFailure(w, r, "workspace.native_invocation", "dependency_unavailable", "Native invocation owner is unavailable", err)
			return
		}
		// There can be an archive, recovery or fork while the stdio query
		// runs. Do not publish a result for an owner tuple that has changed.
		current, err := store.Get(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			writeRequestCatalogError(w, r, "workspace.native_invocation", "conflict", "Native invocation changed; refresh and try again")
			return
		}
		if err != nil {
			writeRequestCatalogFailure(w, r, "workspace.native_invocation", "dependency_unavailable", "Native invocation owner is unavailable", err)
			return
		}
		if !workspaceNativeMetadata(current, id) || current.NativeOwner != meta.NativeOwner ||
			current.NativeThreadID != meta.NativeThreadID || current.Owner != meta.Owner {
			writeRequestCatalogError(w, r, "workspace.native_invocation", "conflict", "Native invocation changed; refresh and try again")
			return
		}
		proof := workspaceNativeInvocation{SessionID: id, Owner: meta.Owner,
			ThreadID: meta.NativeThreadID, Generation: meta.NativeOwner, TurnID: invocation.TurnID}
		if invocation.TurnID != "" {
			proof.Process = &invocation.Process
		}
		writeJSON(w, http.StatusOK, proof)
	}
}

func workspaceNativeMetadata(meta sessionstore.Metadata, id string) bool {
	return meta.ID == id && meta.Status == sessionstore.StatusLive && meta.ArchivedAt.IsZero() &&
		meta.Origin == sessionstore.OriginUI && meta.LaunchMode == sessionstore.LaunchModeCodexAppServer &&
		meta.ControlMode == sessionstore.ControlModeNativeCapable && strings.TrimSpace(meta.Owner) != "" &&
		meta.NativeOwner != "" && meta.NativeThreadID != ""
}
