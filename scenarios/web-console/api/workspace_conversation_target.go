package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"

	"web-console/internal/sessionstore"
	"web-console/internal/workspaceactor"
)

const workspaceConversationTargetPath = "/api/v1/workspace/sessions/{id}/target"

// conversationTarget returns only the verified owner's last shared selector
// for this exact conversation. Providers authorize each later target read.
func (a *workspaceTargetActors) conversationTarget(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	principal, err := authn.RequireIndependentHuman(r.Context())
	if err != nil || principal.Source == identity.SourceUIFailOpen || principal.OwnerSubject() == "" ||
		(!principal.ExpiresAt.IsZero() && !time.Now().Before(principal.ExpiresAt)) ||
		r.Header.Get("Sec-Fetch-Site") == "cross-site" || (r.Header.Get("Origin") != "" && !webSocketSameOrigin(r)) {
		writeRequestCatalogError(w, r, "workspace.conversation_target", "permission_denied", "Verified human workspace access is required")
		return
	}
	if _, err := authn.RequireCapability(r.Context(), "web-console:read"); err != nil {
		writeRequestCatalogError(w, r, "workspace.conversation_target", "permission_denied", "Workspace read access is not granted")
		return
	}
	if a == nil || a.sessions == nil || a.bindings == nil {
		writeRequestCatalogError(w, r, "workspace.conversation_target", "dependency_unavailable", "Conversation target lookup is unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	id := mux.Vars(r)["id"]
	meta, err := a.sessions.Get(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeRequestCatalogFailure(w, r, "workspace.conversation_target", "dependency_unavailable", "Conversation target lookup is unavailable", err)
		return
	}
	if err != nil || meta.ID != id || meta.Owner != principal.OwnerSubject() ||
		meta.Status != sessionstore.StatusLive || !meta.ArchivedAt.IsZero() {
		writeRequestCatalogError(w, r, "workspace.conversation_target", "session_not_found", "Session unavailable")
		return
	}
	owner := sha256.Sum256([]byte(principal.OwnerSubject()))
	target, err := a.bindings.ConversationTarget(ctx, hex.EncodeToString(owner[:]), id)
	if err != nil {
		writeRequestCatalogFailure(w, r, "workspace.conversation_target", "dependency_unavailable", "Conversation target lookup is unavailable", err)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, http.StatusOK, struct {
		Target *workspaceactor.SharedTarget `json:"target"`
	}{Target: target})
}
