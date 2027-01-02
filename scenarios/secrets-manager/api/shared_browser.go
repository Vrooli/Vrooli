package main

import (
	"context"

	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

const sharedBrowserPath = "/shared/browser"

func sharedBrowserRequest(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/v1"+sharedBrowserPath
}

// Only the saved login chooses the target. The public caller gets control of
// this protected form for two minutes, never a vault session or a browser handle.
type sharedBrowserInput struct {
	Action  string `json:"action"`
	ItemID  string `json:"item_id"`
	Origin  string `json:"origin"`
	Session string `json:"session"`
}

func (h *passwordManagerHandlers) sharedBrowser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in sharedBrowserInput
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" || decodeBoundedJSON(r, &in, 2048) != nil || !workspaceAllowed("local") {
		writeVaultError(w, errAccessDenied)
		return
	}
	result, err := h.manager.sharedBrowser(r.Context(), in)
	if err != nil {
		writeVaultError(w, errAccessDenied)
		return
	}
	writeJSON(w, 200, result)
}

func (p *PasswordManager) sharedBrowser(ctx context.Context, in sharedBrowserInput) (map[string]string, error) {
	const ws = "local"
	const vault = "personal"
	if in.Action == "submit" || in.Action == "clear" {
		if in.ItemID != "" || in.Origin != "" || in.Session == "" {
			return nil, errAccessDenied
		}
		id, key, ok := strings.Cut(in.Session, ".")
		if !ok || key == "" {
			return nil, errAccessDenied
		}
		// Atomically claim the single terminal action. Session IDs alone are not capabilities.
		p.mu.Lock()
		session, found := p.browsers[id]
		if !found || session.sharedKey != key || session.Workspace != ws || session.VaultID != vault {
			p.mu.Unlock()
			return nil, errAccessDenied
		}
		session.sharedKey = ""
		p.browsers[id] = session
		p.mu.Unlock()
		defer p.closeBrowserSession(context.WithoutCancel(ctx), ws, session.Actor, session.ID, "run_complete")
		result, err := p.browserAction(ctx, ws, session.Actor, session.ID, browserActionInput{Action: in.Action})
		if err != nil {
			return nil, err
		}
		return map[string]string{"status": result.OperationClass}, nil
	}
	if in.Action != "fill" || in.Session != "" || in.ItemID == "" || !strings.HasPrefix(in.Origin, "https://") {
		return nil, errAccessDenied
	}
	item, err := p.metadata(ctx, ws, vault, in.ItemID)
	if err != nil || item.Trashed || item.Who != itemWhoEveryAgent || !permitsAutomatic(item, "inject", "inherit") || p.checkVaultRead(ctx, ws, vault) != nil {
		return nil, errAccessDenied
	}
	origin, err := browserTargetOrigin(item.URI)
	if err != nil || origin != in.Origin {
		return nil, errAccessDenied
	}
	if !p.sharedBrowserMu.TryLock() {
		return nil, errAccessDenied
	}
	defer p.sharedBrowserMu.Unlock()
	p.mu.RLock()
	busy := false
	for _, active := range p.browsers {
		if active.sharedKey != "" && active.ItemID == item.ID && active.Status == "active" && active.Expires.After(time.Now()) {
			busy = true
			break
		}
	}
	available := p.browserExec != nil
	p.mu.RUnlock()
	if busy || !available {
		return nil, errAccessDenied
	}
	actor := "shared:" + uuid.NewString()
	grant, err := p.createGrant(ctx, ws, "access-rule", createGrantInput{VaultID: vault, ItemID: item.ID, PrincipalType: "agent", PrincipalID: actor, SelectorMode: "current_snapshot", Members: []string{actor}, Operations: []string{"inject"}, Target: origin, OneUse: true, ExpiresAt: time.Now().Add(2 * time.Minute)})
	if err != nil {
		return nil, err
	}
	session, err := p.createBrowserSession(ctx, ws, actor, browserUseInput{
		GrantID: grant.ID, ItemID: item.ID, Origin: origin, Account: item.Username, TargetURL: item.URI,
		Selectors:      map[string]string{"username": `input[autocomplete=username],input[type=email],input[name=username]`, "password": `input[type=password]`},
		SubmitSelector: `button[type=submit],input[type=submit]`, Allowed: []string{"login", "submit"},
	})
	if err != nil {
		return nil, err
	}
	if _, err = p.browserAction(ctx, ws, actor, session.ID, browserActionInput{Action: "fill"}); err != nil {
		_, _ = p.closeBrowserSession(context.WithoutCancel(ctx), ws, actor, session.ID, "fill_failed")
		return nil, err
	}
	key := uuid.NewString()
	p.mu.Lock()
	active := p.browsers[session.ID]
	active.sharedKey = key
	p.browsers[session.ID] = active
	p.mu.Unlock()
	return map[string]string{"status": "filled", "session": session.ID + "." + key}, nil
}
