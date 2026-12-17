package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// No agent-supplied host, session, owner, URL or pairing code. Only AM can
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/browser/resolve-context?profile_mode=user_attached", nil)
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

// A dedicated tab must appear in both inventories. The extension confirms
// provenance and BAS confirms the live run and its current control grant.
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

func (h *chromeHosts) agent(resolver *webConsoleBrowserPaneReceiptResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fail := func(status int, code string) { writeNoStoreJSON(w, status, map[string]string{"error": code}) }
		success := func(id string, reused bool) {
			writeNoStoreJSON(w, 200, map[string]any{"mode": "user_attached", "session_id": id, "reused": reused})
		}
		token := req.Header.Get("X-Agent-Identity-Token")
		if resolver == nil || token == "" || len(req.Header.Values("X-Agent-Identity-Token")) != 1 || req.Header.Get("Origin") != "" || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			fail(403, "chrome_identity_required")
			return
		}
		if !decodeChromeBody(w, req, &struct{}{}) {
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), 25*time.Second)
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
		host, session, problem := h.chromeTarget(ctx, owner, sessions)
		if problem != "" {
			fail(409, problem)
			return
		}
		if session != "" {
			success(session, true)
			return
		}

		resp, _, subject, err := resolver.requestBoundPane(ctx, run.Session, "/api/v1/browser/pane/pair", "", run.ID)
		if err != nil {
			fail(503, "chrome_unavailable")
			return
		}
		defer resp.Body.Close()
		var grant struct {
			panePairResponse
			SessionID string `json:"session_id"`
		}
		if resp.StatusCode != 200 || chromeDigest(subject) != owner || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&grant) != nil || grant.SessionID == "" || grant.PairingCode == "" || grant.BridgeOrigin == "" || !grant.ExpiresAt.After(time.Now()) {
			fail(503, "chrome_unavailable")
			return
		}
		h.mu.Lock()
		sent := false
		if ch := h.agentListeners[host]; ch != nil && ctx.Err() == nil {
			select {
			case ch <- chromeRequest{grant.panePairResponse, run.Session, "agent-tab"}:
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
