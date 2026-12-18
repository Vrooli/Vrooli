package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/workspaceipc"
)

const workspaceProof = "X-Web-Console-Local-Workspace"

type localWorkspacePolicy struct {
	RequireSignIn bool   `json:"requireSignIn"`
	Owner         string `json:"owner"`
}

func installLocalWorkspace(router *mux.Router) {
	if !workspaceipc.PrivateEnabled() || os.Getenv("VROOLI_AUTH_MODE") != "personal_local" || os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		return
	}
	port := os.Getenv("UI_PORT")
	root, err := os.UserConfigDir()
	if err != nil || port == "" {
		return
	}
	dir := filepath.Join(root, "vrooli", "web-console")
	policy := localWorkspacePolicy{Owner: "local-workspace"}
	data, err := os.ReadFile(filepath.Join(dir, "browser-access.json"))
	if err == nil {
		err = json.Unmarshal(data, &policy)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Print("Invalid browser-access.json, requiring sign-in")
		return
	}
	if policy.RequireSignIn || strings.TrimSpace(policy.Owner) == "" {
		return
	}
	// Rotate the private UI proxy proof on each API start. It never goes to the renderer.
	var key [32]byte
	if _, err = rand.Read(key[:]); err != nil {
		return
	}
	proof := hex.EncodeToString(key[:])
	if err = os.MkdirAll(dir, 0700); err == nil {
		err = os.WriteFile(filepath.Join(dir, "proxy-"+port+".key"), []byte(proof), 0600)
	}
	if err != nil {
		log.Print("Local browser proxy unavailable, requiring sign-in")
		return
	}
	router.Use(localWorkspaceAccess(port, proof, policy.Owner))
}

func localWorkspaceAccess(port, proof, owner string) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			supplied := r.Header.Get(workspaceProof)
			r.Header.Del(workspaceProof)
			if supplied != "" && subtle.ConstantTimeCompare([]byte(supplied), []byte(proof)) == 1 && workspaceRequest(r, port) {
				// Only the matched browser and device handlers receive this local authority.
				p := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: owner, Source: "local_workspace", Scopes: []string{"web-console:read", "web-console:write"}, ExpiresAt: time.Now().Add(time.Hour)}
				r = r.WithContext(identity.WithPrincipal(r.Context(), p))
			}
			next.ServeHTTP(w, r)
		})
	}
}

func workspaceRequest(r *http.Request, port string) bool {
	route := mux.CurrentRoute(r)
	if route == nil {
		return false
	}
	path, err := route.GetPathTemplate()
	if err != nil {
		return false
	}
	switch path {
	case chromeHostsPath, chromeHostsPath + "/offer", chromeHostsPath + "/request", chromeHostsPath + "/forget", chromeExtensionPath, workspaceConversationTargetPath, "/api/v1/browser/stream", "/api/v1/browser/pane/sessions", "/api/v1/browser/pane/pair", "/api/v1/browser/pane/return":
	default:
		if path != browserTargetsPath && path != deviceTargetsPath && !strings.HasPrefix(path, browserTargetsPath+"/") && !strings.HasPrefix(path, deviceTargetsPath+"/") {
			return false
		}
	}
	if p, ok := identity.PrincipalFromContext(r.Context()); ok && p.Source != identity.SourceUIFailOpen {
		return false
	}
	if s, ok := identity.StatusFromContext(r.Context()); ok && s.FailureClass != "" && s.FailureClass != identity.FailureMissing {
		return false
	}
	if provenance.FromContext(r.Context()).IsAgent() || !localOperatorTransport(r) {
		return false
	}
	for _, h := range []string{"Authorization", "X-Vrooli-Local-Session", "X-Forwarded-Proto"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	hosts := r.Header.Values("X-Forwarded-Host")
	if len(hosts) != 1 || (hosts[0] != "localhost:"+port && hosts[0] != "127.0.0.1:"+port) {
		return false
	}
	origins := r.Header.Values("Origin")
	exactOrigin := len(origins) == 1 && origins[0] == "http://"+hosts[0]
	sites := r.Header.Values("Sec-Fetch-Site")
	sameOrigin := len(sites) == 1 && sites[0] == "same-origin"
	if path == "/api/v1/browser/stream" {
		// Chrome omits Fetch Metadata on WebSocket handshakes. Require an
		// exact browser origin even on clients that send Fetch Metadata.
		return r.Method == "GET" && websocket.IsWebSocketUpgrade(r) && exactOrigin && (len(sites) == 0 || sameOrigin)
	}
	return sameOrigin && (exactOrigin || (r.Method == "GET" && len(origins) == 0))
}
