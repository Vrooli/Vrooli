package main

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
)

// A return address routes a future owner decision to exactly one extension.
// It carries no browser, document or agent authority. The tab locator stays
// in Chrome and expires with that Chrome session, or after one day.
type chromeReturn struct {
	id, digest, owner, run, target, host string
	until                                time.Time
	available                            bool
	blocked                              bool
	notified                             bool
	// Keep a retry on the signed run waiting for its selected tab while
	// Chrome redeems a fresh pairing. Never open a second, dedicated tab.
	pairingUntil time.Time
	// A fresh, explicit human approval, consumed once at collection.
	requestedBy    string
	requestedUntil time.Time
}

func (h *chromeHosts) keepTabLocked(session, owner, host, target string) *chromeRoute {
	route := newChromeRoute()
	if route == nil || !validBrowserSessionSelector(target) {
		return nil
	}
	now := time.Now()
	for key, previous := range h.returns {
		if !previous.until.After(now) || key == session {
			delete(h.returns, key)
		}
	}
	if len(h.returns) >= 128 {
		return nil
	}
	h.returns[session] = chromeReturn{
		id: uuid.NewString(), digest: chromeDigest(route.Token), owner: owner, target: target, host: host,
		until: now.Add(24 * time.Hour),
	}
	return route
}

// Only a live selected tab observed through Agent Manager qualifies. A pending
// approval, arbitrary session identifier or dedicated agent tab never qualifies.
func (h *chromeHosts) confirmTab(run chromeRun, owner string, sessions []paneSessionInternal) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry, ok := h.returns[run.Session]
	if !ok || entry.owner != owner || !entry.until.After(time.Now()) {
		return
	}
	if entry.run != "" && entry.run != run.ID {
		delete(h.returns, run.Session)
		return
	}
	if entry.run != "" && entry.pairingUntil.IsZero() {
		return
	}
	for _, current := range sessions {
		if current.Mode == "user_attached" && current.UserSelected && current.SessionID == entry.target {
			entry.run = run.ID
			entry.pairingUntil = time.Time{}
			h.returns[run.Session] = entry
			return
		}
	}
}

func (c chromeReturn) current(ctx context.Context, resolver *webConsoleBrowserPaneReceiptResolver, session string) bool {
	if resolver == nil || c.run == "" {
		return false
	}
	sessions, owner, err := resolver.chromeSessions(ctx, chromeRun{ID: c.run, Session: session})
	if err != nil || owner != c.owner {
		return false
	}
	for _, active := range sessions {
		if active.Controller || active.Mode == "user_attached" {
			return false
		}
	}
	return true
}

// This branch is invoked only on the existing, same-origin human route.
// A notification can wake the worker but cannot approve, select or pair a tab.
func (h *chromeHosts) tabReturn(w http.ResponseWriter, r *http.Request, resolver *webConsoleBrowserPaneReceiptResolver, owner, session, action, id string) bool {
	h.mu.Lock()
	entry, ok := h.returns[session]
	h.mu.Unlock()
	if !ok || !entry.available || entry.owner != owner || !entry.until.After(time.Now()) {
		if action == "check" {
			return false
		}
		w.WriteHeader(http.StatusConflict)
		return true
	}
	if action == "check" {
		if !entry.current(r.Context(), resolver, session) {
			return false
		}
		h.mu.Lock()
		current := h.returns[session]
		h.mu.Unlock()
		if current != entry || !entry.until.After(time.Now()) {
			return false
		}
		status := "available"
		expiry := entry.until
		if entry.blocked {
			status = "private"
		}
		if entry.requestedUntil.After(time.Now()) {
			status = "waiting"
			expiry = entry.requestedUntil
		}
		writeNoStoreJSON(w, 200, map[string]any{"request_id": entry.id, "expires_at": expiry, "retained_tab": status})
		return true
	}
	if entry.id != id || (action == "resume" && (!entry.current(r.Context(), resolver, session) || entry.requestedUntil.After(time.Now()))) {
		w.WriteHeader(http.StatusConflict)
		return true
	}
	h.mu.Lock()
	if h.returns[session] != entry || !entry.until.After(time.Now()) {
		h.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		return true
	}
	if action == "forget" {
		delete(h.returns, session)
	} else {
		principal, _ := authn.RequireIndependentHuman(r.Context()) // chromeOwner checked the caller
		entry.id = uuid.NewString()
		entry.requestedBy = principal.OwnerSubject()
		entry.requestedUntil = time.Now().Add(45 * time.Second)
		if !principal.ExpiresAt.IsZero() && principal.ExpiresAt.Before(entry.requestedUntil) {
			entry.requestedUntil = principal.ExpiresAt
		}
		if entry.until.Before(entry.requestedUntil) {
			entry.requestedUntil = entry.until
		}
		entry.blocked = false
		h.returns[session] = entry
	}
	// A remembered browser can receive the wakeup even with Web Console
	// closed. The worker checks for either a decision or a forgotten tab.
	// An open local conversation uses its normal browser_access_changed event.
	if listener := h.listeners[entry.host]; listener != nil {
		select {
		case listener <- chromeRequest{RequestID: session, Destination: "resume"}:
		default:
		}
	}
	h.mu.Unlock()
	h.accessChanged(session)
	w.WriteHeader(http.StatusNoContent)
	return true
}

// The pinned loopback extension checks for a NEW owner decision. Until then
// the only information exchanged is whether the retained tab still exists.
func (h *chromeHosts) collectReturn(resolver *webConsoleBrowserPaneReceiptResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !chromeExtensionRequest(w, r) {
			return
		}
		var body struct {
			Session string `json:"request_id"`
			Token   string `json:"token"`
			Action  string `json:"action"`
		}
		if !decodeChromeBody(w, r, &body) {
			return
		}
		h.mu.Lock()
		entry, ok := h.returns[body.Session]
		if !ok || len(body.Token) != 64 || entry.digest != chromeDigest(body.Token) || !entry.until.After(time.Now()) {
			h.mu.Unlock()
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if body.Action == "drop" {
			delete(h.returns, body.Session)
			h.mu.Unlock()
			h.accessChanged(body.Session)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if body.Action == "connected" {
			// Once per pairing, wake the owner's viewer discovery instead
			// of waiting for its polling interval. Only Agent Manager's
			// current inventory can actually confirm or display the tab.
			notify := !entry.available && !entry.notified
			if notify {
				entry.notified = true
				h.returns[body.Session] = entry
			}
			h.mu.Unlock()
			if notify {
				h.accessChanged(body.Session)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if body.Action == "available" && !entry.available && entry.run != "" && entry.pairingUntil.IsZero() {
			entry.available = true
			h.returns[body.Session] = entry
			if pending := h.access[body.Session]; pending.owner == entry.owner && pending.run == entry.run && !pending.claimed {
				delete(h.access, body.Session)
			}
			h.mu.Unlock()
			h.accessChanged(body.Session)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !entry.available || !entry.requestedUntil.After(time.Now()) || entry.requestedBy == "" {
			h.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if body.Action == "available" {
			h.mu.Unlock()
			writeNoStoreJSON(w, 200, map[string]any{"requested": true, "expires_at": entry.requestedUntil})
			return
		}
		if body.Action != "claim" && body.Action != "blocked" {
			h.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		subject := entry.requestedBy
		// Consume the approval before the authority call. The same visible
		// waiting request may still be forgotten while that call is in flight.
		entry.requestedBy = ""
		entry.blocked = body.Action == "blocked"
		if entry.blocked {
			entry.requestedUntil = time.Time{}
			entry.id = uuid.NewString()
		}
		h.returns[body.Session] = entry
		h.mu.Unlock()
		defer h.accessChanged(body.Session)
		if entry.blocked {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !entry.current(r.Context(), resolver, body.Session) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		grant, err := resolver.chromePair(r.Context(), chromeRun{ID: entry.run, Session: body.Session}, subject, entry.owner)
		h.mu.Lock()
		if err != nil || h.returns[body.Session] != entry || !entry.requestedUntil.After(time.Now()) || !entry.until.After(time.Now()) || r.Context().Err() != nil {
			h.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		grant.Return = h.keepTabLocked(body.Session, entry.owner, entry.host, grant.SessionID)
		if grant.Return == nil {
			h.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		next := h.returns[body.Session]
		next.run, next.pairingUntil = entry.run, grant.ExpiresAt
		h.returns[body.Session] = next
		h.mu.Unlock()
		writeNoStoreJSON(w, 200, grant.panePairResponse)
	}
}
