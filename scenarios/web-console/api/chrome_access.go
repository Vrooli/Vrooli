package main

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
)

// The conversation can offer one tab only after a signed agent request. This
// short-lived state carries neither an identity token nor a pairing code. The
// extension still requires the person to select the tab and confirm sharing.
type chromeAccess struct {
	id, owner, run string
	expires        time.Time
	claimed        bool
	declined       bool
	target         string
}

func (h *chromeHosts) accessChanged(session string) {
	if h.hub != nil {
		// Subscribers only receive an invalidation. The authenticated owner
		// retrieves the request from the same-origin conversation route.
		h.hub.Publish(HubEnvelope{SessionID: session, Kind: HubKindBrowserAccessChanged, Payload: struct{}{}})
	}
}

func (h *chromeHosts) requestAccess(run chromeRun, owner string) bool {
	h.mu.Lock()
	now := time.Now()
	for session, request := range h.access {
		if !request.expires.After(now) {
			delete(h.access, session)
		}
	}
	if existing, ok := h.access[run.Session]; ok && existing.run == run.ID && existing.owner == owner {
		h.mu.Unlock()
		return !existing.declined
	}
	if len(h.access) >= 128 {
		h.mu.Unlock()
		return false
	}
	h.access[run.Session] = chromeAccess{id: uuid.NewString(), owner: owner, run: run.ID, expires: now.Add(5 * time.Minute)}
	h.mu.Unlock()
	h.accessChanged(run.Session)
	return true
}

// A retry after an explicit approval can attach to that exact tab only when
// the broker confirms the lease is live and controllable for the signed run.
func (h *chromeHosts) approvedTab(run chromeRun, owner string, sessions []paneSessionInternal) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	request, ok := h.access[run.Session]
	if !ok || request.owner != owner || request.run != run.ID || !request.expires.After(time.Now()) {
		return "", false
	}
	if request.target == "" {
		return "", request.claimed
	}
	for _, session := range sessions {
		if session.SessionID == request.target && session.Mode == "user_attached" && session.CanControl {
			return session.SessionID, false
		}
	}
	return "", true
}

func (h *chromeHosts) conversationAccess(resolver *webConsoleBrowserPaneReceiptResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		owner := chromeOwner(r)
		if owner == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var body struct {
			Session string `json:"web_console_session_id"`
			Request string `json:"request_id"`
			Action  string `json:"action"`
			Host    string `json:"host_id,omitempty"`
		}
		if !decodeChromeBody(w, r, &body) {
			return
		}
		if body.Session == "" || (body.Action != "check" && body.Action != "approve" && body.Action != "decline" && body.Action != "resume" && body.Action != "forget") ||
			(body.Action != "approve" && body.Host != "") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if (body.Action == "check" || body.Action == "resume" || body.Action == "forget") && h.tabReturn(w, r, resolver, owner, body.Session, body.Action, body.Request) {
			return
		}
		h.mu.Lock()
		request, exists := h.access[body.Session]
		pending := exists && request.owner == owner && !request.declined && request.expires.After(time.Now())
		if body.Action == "check" {
			h.mu.Unlock()
			if !pending {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			writeNoStoreJSON(w, http.StatusOK, map[string]any{"request_id": request.id, "expires_at": request.expires, "waiting_for_tab": request.target != ""})
			return
		}
		if !pending || request.target != "" || request.id != body.Request || request.claimed {
			h.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		if body.Action == "decline" {
			request.declined = true
			h.access[body.Session] = request
			h.mu.Unlock()
			h.accessChanged(body.Session)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		request.claimed = true
		h.access[body.Session] = request
		h.mu.Unlock()
		defer func() {
			h.mu.Lock()
			if current := h.access[body.Session]; current.id == request.id && current.claimed {
				current.claimed = false
				h.access[body.Session] = current
			}
			h.mu.Unlock()
		}()

		var listener chan chromeRequest
		if body.Host != "" {
			var id string
			if err := h.db.QueryRowContext(r.Context(), "SELECT id FROM chrome_hosts WHERE id=? AND owner_key=?", body.Host, owner).Scan(&id); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					w.WriteHeader(http.StatusNotFound)
				} else {
					w.WriteHeader(http.StatusServiceUnavailable)
				}
				return
			}
			h.mu.Lock()
			listener = h.listeners[id]
			h.mu.Unlock()
			if listener == nil {
				w.WriteHeader(http.StatusConflict)
				return
			}
		} else if !localOperatorTransport(r) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		principal, _ := authn.RequireIndependentHuman(r.Context()) // checked by chromeOwner
		run := chromeRun{ID: request.run, Session: body.Session}
		grant, err := resolver.chromePair(r.Context(), run, principal.OwnerSubject(), owner)
		if err != nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		h.mu.Lock()
		if current := h.access[body.Session]; current.id != request.id || !current.expires.After(time.Now()) || r.Context().Err() != nil {
			h.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		if body.Host != "" && h.listeners[body.Host] != listener {
			h.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		grant.Return = h.keepTabLocked(body.Session, owner, body.Host, grant.SessionID)
		if body.Host != "" {
			select {
			case listener <- chromeRequest{panePairResponse: grant.panePairResponse, RequestID: body.Session, Destination: "existing"}:
			default:
				h.mu.Unlock()
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		}
		request.target = grant.SessionID
		request.expires = grant.ExpiresAt
		request.claimed = false
		h.access[body.Session] = request
		h.mu.Unlock()
		h.accessChanged(body.Session)
		if body.Host != "" {
			writeNoStoreJSON(w, http.StatusOK, map[string]any{"expires_at": grant.ExpiresAt})
			return
		}
		writeNoStoreJSON(w, http.StatusOK, grant.panePairResponse)
	}
}
