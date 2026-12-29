package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/discovery"
)

// Only an owner-offered Studio share can be selected. No agent-supplied host, conversation, owner, URL or pairing code. Only AM can
// derive this binding from the signature and current process lease.
type chromeRun struct {
	ID      string `json:"run_id"`
	Session string `json:"web_console_session_id"`
	Caller  string `json:"caller_id"`
}

func (r *webConsoleBrowserPaneReceiptResolver) chromeRun(ctx context.Context, token string) (chromeRun, error) {
	var run chromeRun
	base, err := r.resolve(ctx)
	if err != nil {
		return run, err
	}
	origin, err := discovery.ParseHTTPOrigin(base)
	if err != nil {
		return run, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(origin.String(), "/")+"/api/v1/browser/resolve-context?profile_mode=user_attached", nil)
	if err != nil {
		return run, err
	}
	req.Header.Set("X-Agent-Identity-Token", token)
	resp, err := r.client.Do(req)
	if err != nil {
		return run, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&run) != nil || run.ID == "" || run.Caller != "run:"+run.ID || run.Session == "" {
		return chromeRun{}, errors.New("invalid Chrome run")
	}
	return run, nil
}

func (r *webConsoleBrowserPaneReceiptResolver) chromeSessions(ctx context.Context, run chromeRun) ([]paneSessionInternal, string, error) {
	resp, thread, owner, err := r.requestBoundPane(ctx, run.Session, "/api/v1/browser/pane/sessions", "", run.ID)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	var list paneSessionInternalResponse
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&list) != nil || list.RunID != run.ID || list.ThreadID != thread {
		return nil, "", errors.New("Chrome run mismatch")
	}
	return list.Sessions, chromeDigest(owner), nil
}

type chromePairGrant struct {
	panePairResponse
	SessionID string `json:"session_id"`
}

func (r *webConsoleBrowserPaneReceiptResolver) chromePair(ctx context.Context, run chromeRun, subject, owner string) (chromePairGrant, error) {
	resp, _, bound, err := r.requestBoundPane(ctx, run.Session, "/api/v1/browser/pane/pair", subject, run.ID)
	if err != nil {
		return chromePairGrant{}, err
	}
	defer resp.Body.Close()
	var grant chromePairGrant
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if resp.StatusCode != 200 || chromeDigest(bound) != owner || err != nil || len(data) > 4096 || json.Unmarshal(data, &grant) != nil || !validBrowserSessionSelector(grant.SessionID) || grant.PairingCode == "" || grant.BridgeOrigin == "" || !grant.ExpiresAt.After(time.Now()) {
		return chromePairGrant{}, errors.New("Chrome pairing unavailable")
	}
	// Only Web Console can issue a route back to this local Chrome instance.
	grant.Return = nil
	return grant, nil
}

// A dedicated tab must appear in both inventories. The extension confirms
// provenance and Device Control confirms the live run and its current control grant.
func (h *chromeHosts) chromeTarget(ctx context.Context, owner string, sessions []paneSessionInternal) (id, session, problem string) {
	rows, err := h.db.QueryContext(ctx, "SELECT id FROM chrome_hosts WHERE owner_key=?", owner)
	if err != nil {
		return "", "", "chrome_unavailable"
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var key string
		if rows.Scan(&key) != nil {
			return "", "", "chrome_unavailable"
		}
		ids = append(ids, key)
	}
	if rows.Err() != nil {
		return "", "", "chrome_unavailable"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range sessions {
		if s.Mode != "user_attached" {
			continue
		}
		for _, key := range ids {
			if s.SessionID != "" && h.ready[key] == s.SessionID && s.CanControl {
				if session != "" {
					return "", "", "chrome_busy"
				}
				id, session = key, s.SessionID
			}
		}
		if session == "" {
			return "", "", "chrome_busy"
		}
	}
	if session != "" {
		return id, session, ""
	}
	problem = "chrome_opt_in_required"
	for _, key := range ids {
		if h.agentListeners[key] != nil {
			if id != "" {
				return "", "", "chrome_busy"
			}
			id = key
		} else if h.listeners[key] == nil {
			problem = "chrome_offline"
		}
	}
	if id != "" {
		problem = ""
	}
	return
}

// agentStatus lets the CLI prefer the user's Chrome tab without creating a
// pending share prompt or opening a tab during the availability check.
func (h *chromeHosts) agentStatus(resolver *webConsoleBrowserPaneReceiptResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		unavailable := func(reason string) {
			writeNoStoreJSON(w, http.StatusOK, map[string]any{"available": false, "reason": reason})
		}
		token := req.Header.Get("X-Agent-Identity-Token")
		if resolver == nil || token == "" || len(req.Header.Values("X-Agent-Identity-Token")) != 1 || req.Header.Get("Origin") != "" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			failJSON(w, http.StatusForbidden, "chrome_identity_required")
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
		defer cancel()
		run, err := resolver.chromeRun(ctx, token)
		if err != nil {
			failJSON(w, http.StatusForbidden, "chrome_identity_required")
			return
		}
		sessions, owner, err := resolver.chromeSessions(ctx, run)
		if err != nil {
			failJSON(w, http.StatusForbidden, "chrome_identity_required")
			return
		}
		for _, session := range sessions {
			if session.Controller {
				unavailable("chrome_busy")
				return
			}
		}
		success := func(session string, reused bool) {
			payload := map[string]any{"available": true, "mode": "user_attached", "reused": reused}
			if session != "" {
				payload["session_id"] = session
			}
			writeNoStoreJSON(w, http.StatusOK, payload)
		}
		if tab, waiting := h.approvedTab(run, owner, sessions); tab != "" {
			success(tab, true)
			return
		} else if waiting {
			unavailable("chrome_opt_in_required")
			return
		}
		if len(sessions) == 1 && sessions[0].UserSelected && sessions[0].Mode == "user_attached" &&
			sessions[0].CanControl && validBrowserSessionSelector(sessions[0].SessionID) {
			success(sessions[0].SessionID, true)
			return
		}
		h.mu.Lock()
		reminder := h.returns[run.Session]
		h.mu.Unlock()
		selected := reminder.owner == owner && reminder.run == run.ID && reminder.until.After(time.Now())
		if selected && (reminder.available || reminder.pairingUntil.After(time.Now())) {
			unavailable("chrome_opt_in_required")
			return
		}
		host, session, problem := h.chromeTarget(ctx, owner, sessions)
		if selected && session == "" && host != "" && problem == "" {
			problem = "chrome_opt_in_required"
		}
		if session != "" {
			success(session, true)
			return
		}
		if problem != "" {
			unavailable(problem)
			return
		}
		if host != "" {
			success("", false)
			return
		}
		unavailable("chrome_offline")
	}
}

func failJSON(w http.ResponseWriter, status int, code string) {
	writeNoStoreJSON(w, status, map[string]string{"error": code})
}

func (h *chromeHosts) agent(resolver *webConsoleBrowserPaneReceiptResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fail := func(status int, code string) { writeNoStoreJSON(w, status, map[string]string{"error": code}) }
		token := req.Header.Get("X-Agent-Identity-Token")
		if resolver == nil || token == "" || len(req.Header.Values("X-Agent-Identity-Token")) != 1 || req.Header.Get("Origin") != "" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			fail(403, "chrome_identity_required")
			return
		}
		var selection struct {
			SharedTab string `json:"shared_tab"`
		}
		if !decodeChromeBody(w, req, &selection) {
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), 35*time.Second)
		defer cancel()
		run, err := resolver.chromeRun(ctx, token)
		if err != nil {
			fail(403, "chrome_identity_required")
			return
		}
		h.mu.Lock()
		if h.launching[run.ID] {
			h.mu.Unlock()
			fail(409, "chrome_busy")
			return
		}
		h.launching[run.ID] = true
		h.mu.Unlock()
		defer func() { h.mu.Lock(); delete(h.launching, run.ID); h.mu.Unlock() }()
		sessions, owner, err := resolver.chromeSessions(ctx, run)
		if err != nil {
			fail(403, "chrome_identity_required")
			return
		}
		h.confirmTab(run, owner, sessions)
		success := func(id string, reused bool) {
			h.mu.Lock()
			request, ok := h.access[run.Session]
			clear := ok && request.run == run.ID && request.owner == owner
			if clear {
				delete(h.access, run.Session)
			}
			h.mu.Unlock()
			if clear {
				h.accessChanged(run.Session)
			}
			payload := map[string]any{"mode": "user_attached", "session_id": id, "reused": reused}
			if selection.SharedTab != "" {
				payload["shared_tab"] = selection.SharedTab
			}
			writeNoStoreJSON(w, 200, payload)
		}
		// Recheck the current owner on every retry. The initial approval
		// prompt disappears after delivery, but the same signed run still owns
		// its exact shared tab until Device Control expires or revokes it.
		for _, session := range sessions {
			if session.Controller {
				fail(http.StatusConflict, "chrome_busy")
				return
			}
		}
		var host, subject string
		destination := "agent-tab"
		if selection.SharedTab != "" {
			if len(sessions) != 0 {
				fail(409, "chrome_busy")
				return
			}
			meta, lookup := resolver.store.Get(ctx, run.Session)
			if lookup != nil || chromeDigest(meta.Owner) != owner {
				fail(403, "chrome_identity_required")
				return
			}
			subject = meta.Owner
			host = h.consumeSharedTab(selection.SharedTab, owner)
			if host == "" {
				fail(409, "chrome_share_unavailable")
				return
			}
			destination = "shared-tab"
		} else {
			if tab, waiting := h.approvedTab(run, owner, sessions); tab != "" {
				success(tab, true)
				return
			} else if waiting {
				writeNoStoreJSON(w, 409, map[string]any{"error": "chrome_opt_in_required", "approval_pending": true})
				return
			}
			if len(sessions) == 1 && sessions[0].UserSelected && sessions[0].Mode == "user_attached" &&
				sessions[0].CanControl && validBrowserSessionSelector(sessions[0].SessionID) {
				success(sessions[0].SessionID, true)
				return
			}
			h.mu.Lock()
			reminder := h.returns[run.Session]
			h.mu.Unlock()
			selected := reminder.owner == owner && reminder.run == run.ID && reminder.until.After(time.Now())
			if selected && (reminder.available || reminder.pairingUntil.After(time.Now())) {
				writeNoStoreJSON(w, 409, map[string]any{"error": "chrome_opt_in_required", "approval_pending": true})
				return
			}
			var session, problem string
			host, session, problem = h.chromeTarget(ctx, owner, sessions)
			if selected && session == "" && host != "" && problem == "" {
				// Chrome may have just disconnected and not yet announced the
				// dormant locator. A retry cannot replace it with a new tab.
				problem = "chrome_opt_in_required"
			}
			if problem == "chrome_offline" || problem == "chrome_opt_in_required" {
				writeNoStoreJSON(w, 409, map[string]any{"error": problem, "approval_pending": h.requestAccess(run, owner)})
				return
			}
			if problem != "" {
				fail(409, problem)
				return
			}
			if session != "" {
				success(session, true)
				return
			}

		}
		grant, err := resolver.chromePair(ctx, run, subject, owner)
		if err != nil {
			fail(503, "chrome_unavailable")
			return
		}
		h.mu.Lock()
		sent := false
		ch := h.agentListeners[host]
		if selection.SharedTab != "" {
			ch = h.listeners[host]
			if h.hosts[host].StudioID != selection.SharedTab {
				ch = nil
			}
		}
		if ch != nil && ctx.Err() == nil {
			select {
			case ch <- chromeRequest{panePairResponse: grant.panePairResponse, RequestID: run.Session, Destination: destination, StudioID: selection.SharedTab}:
				sent = true
			default:
			}
		}
		h.mu.Unlock()
		if !sent {
			fail(409, "chrome_offline")
			return
		}
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				fail(504, "chrome_timeout")
				return
			case <-tick.C:
				h.mu.Lock()
				ready := h.ready[host] == grant.SessionID
				h.mu.Unlock()
				if !ready {
					continue
				}
				sessions, current, err := resolver.chromeSessions(ctx, run)
				if err != nil || current != owner {
					fail(403, "chrome_identity_required")
					return
				}
				key, id, _ := h.chromeTarget(ctx, owner, sessions)
				if key == host && id == grant.SessionID {
					success(id, false)
					return
				}
			}
		}
	}
}

// The operator's existing Share action offers just the current tab. The
// identifier alone never authorizes a turn. A signed run from the same owner
// consumes the offer once and pairs through the normal selected-tab broker.
func (h *chromeHosts) offerSharedTab(w http.ResponseWriter, r *http.Request, owner string) {
	var body struct {
		Target string `json:"target_id"`
	}
	if !decodeChromeBody(w, r, &body) {
		return
	}
	id, err := uuid.Parse(body.Target)
	if err != nil || id == uuid.Nil || id.String() != body.Target {
		w.WriteHeader(400)
		return
	}
	rows, err := h.db.QueryContext(r.Context(), "SELECT id FROM chrome_hosts WHERE owner_key=?", owner)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer rows.Close()
	var hosts []string
	for rows.Next() {
		var host string
		if rows.Scan(&host) != nil {
			w.WriteHeader(503)
			return
		}
		hosts = append(hosts, host)
	}
	if rows.Err() != nil {
		w.WriteHeader(503)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	for key, offer := range h.shared {
		if !now.Before(offer.expires) {
			delete(h.shared, key)
		}
	}
	for _, host := range hosts {
		if h.hosts[host].StudioID == body.Target && h.listeners[host] != nil {
			h.shared[body.Target] = chromePending{owner: owner, host: host, expires: now.Add(15 * time.Minute)}
			w.WriteHeader(204)
			return
		}
	}
	failJSON(w, 409, "chrome_share_unavailable")
}
func (h *chromeHosts) consumeSharedTab(target, owner string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	offer, ok := h.shared[target]
	if !ok || offer.owner != owner || !time.Now().Before(offer.expires) || h.hosts[offer.host].StudioID != target || h.listeners[offer.host] == nil {
		return ""
	}
	delete(h.shared, target)
	return offer.host
}
