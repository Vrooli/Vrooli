package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/health"
)

// This marker is only installed by the service after local passphrase
// authentication. No request header can introduce a private owner context.
type privateOwnerKey struct{}

type privateSettingsKey struct{}

type privateVault struct {
	modeMu     sync.RWMutex
	wasOpen    bool
	manager    *PasswordManager
	router     http.Handler
	api        http.Handler
	mu         sync.Mutex
	sessions   map[string]privateSession
	pairs      map[string]*devicePair
	ceremonies map[string]passkeyCeremony
}

func privateAPI(db *database.RoutedDB, p *PasswordManager, router *mux.Router) http.Handler {
	check := health.New("secrets-manager-api").Version("1.0.0").Check(health.Func("database", func(context.Context) error { return db.Ping() }), health.Critical).Handler()
	router.HandleFunc("/health", check).Methods(http.MethodGet)
	var agent *agentIdentityVerifier
	if strings.TrimSpace(os.Getenv("SECRETS_MANAGER_AGENT_MANAGER_URL")) != "" {
		agent = newAgentIdentityVerifierFromEnv()
	}
	return &privateVault{manager: p, router: router, api: ownerAuthBoundary(router, nil, agent, p), sessions: make(map[string]privateSession), pairs: make(map[string]*devicePair)}
}

func (v *privateVault) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Secrets-Manager-Private", "1")
	// The isolated product uses one local vault. Development leases, HTTP
	// registration, bootstrap enrollment and keyring administration stay outside.
	switch {
	case r.URL.Path == "/health" || r.URL.Path == "/api/v1/health":
		r.URL.Path = "/health"
		v.router.ServeHTTP(w, r)
		return
	case strings.HasPrefix(r.URL.Path, "/api/v1/auth/"), strings.HasPrefix(r.URL.Path, "/api/v1/enrollment/"), strings.HasPrefix(r.URL.Path, "/vrooli.dev_"), r.Method == http.MethodOptions:
		http.NotFound(w, r)
		return
	}
	v.serveVaultRequest(w, r)
}

func (v *privateVault) serveVaultRequest(w http.ResponseWriter, r *http.Request) {
	// Drain active requests before changing the authorization boundary.
	if r.Method == "PUT" && r.URL.Path == "/api/v1/settings/authorization" {
		v.modeMu.Lock()
		defer v.modeMu.Unlock()
		r = r.WithContext(context.WithValue(r.Context(), privateSettingsKey{}, v))
	} else {
		v.modeMu.RLock()
		defer v.modeMu.RUnlock()
	}
	open, err := v.refreshMode(r.Context())
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/passkeys") {
		v.passkeys(w, r, open)
		return
	}
	deviceRoute := r.URL.Path == "/api/v1/devices" || strings.HasPrefix(r.URL.Path, "/api/v1/devices/")
	if deviceRoute && v.handleDeviceSetup(w, r) {
		return
	}
	if open {
		if deviceRoute {
			v.devices(w, r)
			return
		}
		v.api.ServeHTTP(w, r)
		return
	}
	v.serveStrict(w, r, deviceRoute)
}

func (v *privateVault) serveStrict(w http.ResponseWriter, r *http.Request, deviceRoute bool) {
	if sharedItemsRequest(r) || sharedBrowserRequest(r) {
		v.router.ServeHTTP(w, r)
		return
	}
	if r.Header.Get("X-Agent-Identity-Token") != "" || r.Header.Get("X-Machine-Principal-Token") != "" {
		v.serveWorker(w, r)
		return
	}
	native := strings.HasPrefix(r.URL.Path, "/api/v1/native-host/")
	hostID := ""
	if native || r.Header.Get(nativeTransportHeader) != "" {
		hostID = v.deviceID(r.Context(), "extension", r.Header.Get(nativeTransportHeader))
		if hostID == "" {
			writeAuthBoundaryError(w, 401, `{"error":"device_pairing_required","message":"Join this browser first."}`)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), pairedHostKey{}, true))
	}
	if v.handleEmergency(w, r, hostID) {
		return
	}
	if r.Method == "POST" && r.URL.Path == "/api/v1/vaults/personal/unlock" {
		v.signIn(w, r, hostID)
		return
	}
	v.serveOwner(w, r, hostID, deviceRoute)
}

func (v *privateVault) serveOwner(w http.ResponseWriter, r *http.Request, hostID string, deviceRoute bool) {
	session, valid := v.ownerSession(r, hostID)
	if !valid {
		if r.Method == "GET" && r.URL.Path == "/api/v1/vaults/personal/status" {
			writeJSON(w, http.StatusOK, map[string]any{"vault_id": "personal", "status": "locked", "passphrase_configured": true, "passkeys_available": passkeysAvailable(r)})
			return
		}
		writeAuthBoundaryError(w, http.StatusUnauthorized, `{"error":"vault_session_required","message":"Unlock your vault to continue."}`)
		return
	}
	if session.native && !privateExtensionRoute(r) {
		writeVaultError(w, errAccessDenied)
		return
	}
	if r.Method == "POST" && r.URL.Path == "/api/v1/vaults/personal/lock" {
		v.mu.Lock()
		clear(v.sessions)
		clear(v.ceremonies)
		v.mu.Unlock()
	}
	setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: "local", PrincipalID: "local-owner", Role: "owner"})
	if deviceRoute {
		v.devices(w, r)
		return
	}
	v.router.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), privateOwnerKey{}, true)))
}

func (v *privateVault) signIn(w http.ResponseWriter, r *http.Request, device string) {
	var body struct {
		Passphrase string `json:"passphrase"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: "local", PrincipalID: "local-owner", Role: "owner"})
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.manager.verifyAndRecordProof(r, "vault.unlock", body.Passphrase); err != nil {
		writeVaultError(w, err)
		return
	}
	v.startOwnerSession(w, r, device, passkeyLabel{})
}

// Caller holds v.mu and has verified either a passphrase or an assertion.
func (v *privateVault) startOwnerSession(w http.ResponseWriter, r *http.Request, device string, passkey passkeyLabel) {
	token, _, err := randomCapability()
	if err != nil {
		writeVaultError(w, err)
		return
	}
	device, emergency, err := v.signInDevice(r, device)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if err := v.manager.lock(r.Context(), "local", "personal", false); err != nil {
		writeVaultError(w, err)
		return
	}
	now := time.Now().UTC()
	expires := now.Add(15 * time.Minute)
	for digest, until := range v.sessions {
		if !now.Before(until.expires) {
			delete(v.sessions, digest)
		}
	}
	v.sessions[ownerTokenDigest(token)] = privateSession{passkey: passkey, device: device, expires: expires, native: pairedNativeHost(r)}
	v.manager.recordAudit(r.Context(), auditEvent{WorkspaceID: "local", ActorID: "local-owner", Action: "vault.unlock", Outcome: "success", Detail: "private session started"})
	writeJSON(w, http.StatusOK, map[string]any{"vault_id": "personal", "workspace_id": "local", "status": "unlocked", "owner_token": token, "expires_at": expires, "emergency_key": emergency})
}

func privateSite(api http.Handler, assets fs.FS, host string) (http.Handler, error) {
	// A trusted HTTPS proxy may preserve one explicitly configured public
	// origin. Never derive the trusted origin from forwarded request headers.
	edge := strings.TrimSpace(os.Getenv("SECRETS_MANAGER_VAULT_HTTPS_ORIGIN"))
	if err := validatePrivateEdge(edge, host); err != nil {
		return nil, err
	}
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(index, []byte("<head>")) {
		return nil, errors.New("invalid private vault UI bundle")
	}
	index = bytes.Replace(index, []byte("<head>"), []byte(`<head><meta name="private-vault" content="true"><base href="/">`), 1)
	files := http.FileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; object-src 'none'; base-uri 'self'; form-action 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		if !privateOriginAllowed(r, host, edge) {
			http.Error(w, "private vault requires its own origin", http.StatusForbidden)
			return
		}
		target := r.URL.Path
		if target == "/health" || strings.HasPrefix(target, "/api/") || strings.HasPrefix(target, "/vrooli.") {
			api.ServeHTTP(w, withPrivateOrigin(r, host, edge))
			return
		}
		serveVaultAssets(w, r, assets, files, index)
	}), nil
}

// Caller holds v.mu. Outstanding approvals and owner sessions from testing
// must not authorize access after switching back to Strict.
func (v *privateVault) endOpenMode(ctx context.Context) error {
	clear(v.sessions)
	clear(v.ceremonies)
	clear(v.pairs)
	// Only Strict can enroll a passkey. A fresh ceremony may use that verified registration.
	if err := v.manager.lock(ctx, "local", "personal", true); err != nil {
		return err
	}
	if _, err := v.manager.db.ExecContext(ctx, `UPDATE pm_assurance_tokens SET consumed_at=CURRENT_TIMESTAMP WHERE consumed_at IS NULL`); err != nil {
		return err
	}
	v.wasOpen = false
	return nil
}

func (v *privateVault) refreshMode(ctx context.Context) (bool, error) {
	authorizationPolicy.Refresh()
	open := authorizationPolicy.Current().Open()
	v.mu.Lock()
	defer v.mu.Unlock()
	if open {
		v.wasOpen = true
		clear(v.sessions)
		clear(v.ceremonies)
	} else if v.wasOpen {
		return false, v.endOpenMode(ctx)
	}
	return open, nil
}

func (v *privateVault) handleDeviceSetup(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == "POST" {
		switch {
		case r.URL.Path == "/api/v1/devices/pair":
			v.pairing(w, r, "")
			return true
		case strings.HasPrefix(r.URL.Path, "/api/v1/devices/pair/") && strings.HasSuffix(r.URL.Path, "/claim"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/devices/pair/"), "/claim")
			if id == "" || strings.Contains(id, "/") {
				http.NotFound(w, r)
				return true
			}
			v.pairing(w, r, id)
			return true
		case r.URL.Path == "/api/v1/devices/recover":
			v.resetPassphrase(w, r)
			return true
		}
	}
	return false
}

func (v *privateVault) handleEmergency(w http.ResponseWriter, r *http.Request, hostID string) bool {
	if r.Method == "GET" && r.URL.Path == "/api/v1/access/summary" || r.Method == "POST" && r.URL.Path == "/api/v1/access/exit-all" {
		if hostID != "" {
			v.emergency(w, r, hostID)
			return true
		}
		if id := v.deviceID(r.Context(), "browser", r.Header.Get(deviceHeader)); id != "" {
			v.emergency(w, r, id)
			return true
		}
	}
	return false
}

func (v *privateVault) ownerSession(r *http.Request, hostID string) (privateSession, bool) {
	header := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(header, "Bearer ")
	v.mu.Lock()
	session := v.sessions[ownerTokenDigest(token)]
	valid := ok && token != "" && time.Now().Before(session.expires) && session.native == (hostID != "") && (!session.native || session.device == hostID)
	v.mu.Unlock()
	return session, valid
}

// The caller holds v.mu. Recheck paired devices after verifying the passphrase.
func (v *privateVault) signInDevice(r *http.Request, device string) (string, string, error) {
	if device != "" {
		if device != v.deviceID(r.Context(), "extension", r.Header.Get(nativeTransportHeader)) {
			return "", "", errAccessDenied
		}
		return device, "", nil
	}
	if id := v.deviceID(r.Context(), "browser", r.Header.Get(deviceHeader)); id != "" {
		return id, "", nil
	}
	return v.addDevice(r.Context(), "browser", "Browser · "+time.Now().UTC().Format("2 Jan 15:04"))
}

func validatePrivateEdge(edge, host string) error {
	if edge != "" {
		u, err := url.Parse(edge)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || edge != "https://"+u.Host || u.User != nil || strings.Contains(u.Host, "*") || u.Host == host {
			return errors.New("configure one exact HTTPS vault origin without a path")
		}
	}
	return nil
}

func privateOriginAllowed(r *http.Request, host, edge string) bool {
	origin := r.Header.Get("Origin")
	local := localVaultHost(r.Host, host) && (origin == "" || origin == "http://"+r.Host)
	trustedEdge := edge != "" && "https://"+r.Host == edge && (origin == "" || origin == edge)
	return (local || trustedEdge) && r.Header.Get("Sec-Fetch-Site") != "cross-site"
}

func serveVaultAssets(w http.ResponseWriter, r *http.Request, assets fs.FS, files http.Handler, index []byte) {
	target := r.URL.Path
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(target, "/assets/") || strings.HasPrefix(target, "/public/") || target == "/sw.js" {
		info, err := fs.Stat(assets, strings.TrimPrefix(target, "/"))
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
		return
	}
	if path.Ext(target) != "" && target != "/index.html" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(index)
}

func (v *privateVault) serveWorker(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "" || !agentRouteAllowed(r) {
		writeVaultError(w, errAccessDenied)
		return
	}
	v.api.ServeHTTP(w, r)
}
