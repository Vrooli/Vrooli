package main

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/database"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// The home vault already has a host key and a native credential. A browser
// gets a revocable session, never the host credential. The cookie remembers
// only a UI preference and cannot authorize a request.
type personalSessions struct {
	mu       sync.Mutex
	sessions map[string]personalSession
	store    func() (*authority.Authority, error)
}

type personalSession struct {
	expires, verifiedUntil time.Time
}

func (s *personalSessions) lookup(token string) personalSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[ownerTokenDigest(token)]
}
func (s *personalSessions) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.sessions)
}

func (p *PasswordManager) personalEntry(r *http.Request) string {
	workspace, _ := requestIdentityFromHeaders(r)
	if workspace != "local" || !workspaceAllowed(workspace) || len(p.key) != 32 || database.IsTestMode(r.Context()) ||
		strings.TrimSpace(getEnv("SECRETS_MANAGER_OWNER_BOOTSTRAP_TOKEN")) != "" || strings.TrimSpace(getEnv("SECRETS_MANAGER_OWNER_TOKEN")) != "" ||
		!personalOriginAllowed(r) {
		return ""
	}
	// A workspace with an explicit identity provider or an enrolled owner keeps
	// its existing sign-in method, even when an installation password is absent.
	if p.db == nil {
		return ""
	}
	var managed bool
	if err := p.db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM pm_workspace_enrollments WHERE workspace_id='local') OR EXISTS(SELECT 1 FROM pm_workspace_members WHERE workspace_id='local' AND status='active')`).Scan(&managed); err != nil || managed {
		return ""
	}
	if p.proofConfigured() {
		vault, err := p.ensureVault(r.Context(), "local", "personal")
		if err != nil {
			return ""
		}
		if vault.Status == "unlocked" {
			return "open"
		}
		return "unlock"
	}
	if cookie, err := r.Cookie("pherkad_later"); err == nil && cookie.Value == "1" {
		return "resume"
	}
	return "create"
}

func (p *PasswordManager) firstPassword(action, password string) error {
	open := p.personal.store
	if open == nil {
		open = authority.Default
	}
	store, err := open()
	if err != nil {
		return err
	}
	id, err := authority.ParseIdentity("vrooli/secrets-manager/owner")
	if err != nil {
		return err
	}
	if strings.TrimSpace(getEnv(proofHashEnv)) != "" {
		return errAccessDenied
	}
	if action == "skip" {
		_, err = store.Require(id, "passphrase-hash")
		if errors.Is(err, authority.ErrUnconfigured) {
			return nil
		}
		return errAccessDenied
	}
	if len(strings.TrimSpace(password)) < 12 || len(password) > 72 || strings.ContainsAny(password, "\r\n") {
		return errAssuranceRequired
	}
	hash, err := readVerifier(strings.NewReader(password))
	if err != nil {
		return err
	}
	// Generation is serialized by the project credential authority across
	// processes. A second tab cannot replace the winning password.
	saved, err := store.ResolveOrMint(id, "passphrase-hash", nil, func() (string, error) { return hash, nil })
	if err != nil {
		return err
	}
	if saved != hash {
		return errAccessDenied
	}
	p.proofMu.Lock()
	p.proofHash = []byte(saved)
	p.proofMu.Unlock()
	clear(p.personal.sessions)
	return nil
}

func (h *passwordManagerHandlers) startPersonal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		Action     string `json:"action"`
		Passphrase string `json:"passphrase"`
	}
	if err := decodeBoundedJSON(r, &input, 2048); err != nil {
		writeJSON(w, 400, map[string]string{"message": "Check your password and try again."})
		return
	}
	p := h.manager
	s := &p.personal
	s.mu.Lock()
	defer s.mu.Unlock()
	mode := p.personalEntry(r)
	switch {
	case mode == "open" && input.Action == "open":
		// A trusted browser may browse an already open vault. It cannot turn a
		// locked vault back on, and this session carries no recent password proof.
	case (mode == "unlock" || mode == "open") && input.Action == "unlock":
		if p.verifyAndRecordProof(r, "vault.unlock", input.Passphrase) != nil {
			writeJSON(w, 401, map[string]string{"message": "That password didn’t work. Try again."})
			return
		}
	case (mode == "create" || mode == "resume") && (input.Action == "create" || input.Action == "skip"):
		if err := p.firstPassword(input.Action, input.Passphrase); err != nil {
			if errors.Is(err, errAssuranceRequired) {
				writeJSON(w, 400, map[string]string{"message": "Use a password of 12 to 72 bytes."})
				return
			}
			writeJSON(w, 409, map[string]string{"message": "Couldn’t confirm the vault settings. Refresh and try again."})
			return
		}
	default:
		writeJSON(w, 403, map[string]string{"message": "This sign-in method isn’t available. Refresh the vault."})
		return
	}
	token, _, err := randomCapability()
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if input.Action != "open" {
		if err = p.lock(r.Context(), "local", "personal", false); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	token = "pv-" + token
	now := time.Now()
	if s.sessions == nil {
		s.sessions = make(map[string]personalSession)
	}
	for key, expiry := range s.sessions {
		if !now.Before(expiry.expires) {
			delete(s.sessions, key)
		}
	}
	expires := now.Add(12 * time.Hour)
	session := personalSession{expires: expires}
	if input.Action == "create" || input.Action == "unlock" {
		session.verifiedUntil = now.Add(5 * time.Minute)
	}
	s.sessions[ownerTokenDigest(token)] = session
	cookie := &http.Cookie{Name: "pherkad_later", Path: "/", HttpOnly: true, Secure: r.TLS != nil || strings.HasPrefix(r.Header.Get("Origin"), "https://"), SameSite: http.SameSiteStrictMode, MaxAge: -1}
	if input.Action == "skip" {
		cookie.Value = "1"
		cookie.MaxAge = 30 * 24 * 60 * 60
	}
	http.SetCookie(w, cookie)
	if input.Action != "open" {
		p.recordAudit(r.Context(), auditEvent{WorkspaceID: "local", ActorID: "local-owner", Action: "vault.unlock", Outcome: "success", Detail: "personal browser session started"})
	}
	writeJSON(w, 200, map[string]any{"vault_id": "personal", "workspace_id": "local", "status": "unlocked", "owner_token": token, "passphrase_configured": p.proofConfigured(), "expires_at": expires})
}

// Require recent proof for privileged changes. Operations such as reveal
// and job approval retain their own single-use, action-bound assurance.
func (h *passwordManagerHandlers) confirmPassword(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth, _ := r.Context().Value(ownerAuthContextKey{}).(ownerAuthContext)
		if auth.browserSession && !time.Now().Before(auth.passwordUntil) {
			code, message := "password_required", "Confirm your vault password."
			if !h.manager.proofConfigured() {
				code, message = "password_setup_required", "Set a vault password to continue."
			}
			writeJSON(w, http.StatusForbidden, map[string]string{"error": code, "message": message})
			return
		}
		next(w, r)
	}
}
