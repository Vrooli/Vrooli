package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/workspaceipc"
	sessionsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions/sessions_v1connect"
)

const workspaceProof = "X-Web-Console-Local-Workspace"

func installLocalWorkspace(router *mux.Router) {
	if !workspaceipc.PrivateEnabled() || os.Getenv("VROOLI_AUTH_MODE") != "personal_local" {
		return
	}
	port := os.Getenv("UI_PORT")
	if port == "" {
		return
	}
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		router.Use(desktopWorkspaceAccess(port))
		return
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return
	}
	dir := filepath.Join(root, "vrooli", "web-console")
	owner, err := workspaceipc.PersonalOwner()
	if err != nil {
		log.Print("Invalid browser-access.json, requiring sign-in")
		return
	}
	if owner == "" {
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
	router.Use(localWorkspaceAccess(port, proof, owner))
}

// A desktop bundle authenticates its renderer with the runtime's session
// token. Only these workspace handlers inherit the local read/write defaults.
// Preserve explicit account scopes and the token's existing owner identity.
func desktopWorkspaceAccess(port string) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Del(workspaceProof)
			credentials := r.Header.Values("X-Vrooli-Local-Session")
			if len(credentials) == 1 && strings.TrimSpace(credentials[0]) != "" && workspaceOrigin(r, port, false) {
				p, err := authn.RequireIndependentHuman(r.Context())
				if err == nil && p.Source == identity.SourcePersonalLocal && validPaneHuman(p) && len(p.Scopes) == 0 {
					p.Scopes = []string{"web-console:read", "web-console:write"}
					r = r.WithContext(identity.WithPrincipal(r.Context(), p))
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func localWorkspaceAccess(port, proof, owner string) mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			supplied := r.Header.Get(workspaceProof)
			r.Header.Del(workspaceProof)
			if supplied != "" && subtle.ConstantTimeCompare([]byte(supplied), []byte(proof)) == 1 && workspaceRequest(r, port) {
				// Use the same local owner when creating a conversation and approving its tab.
				p := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: owner, Source: "local_workspace", Scopes: []string{"web-console:read", "web-console:write"}, ExpiresAt: time.Now().Add(time.Hour)}
				r = r.WithContext(identity.WithPrincipal(r.Context(), p))
			}
			next.ServeHTTP(w, r)
		})
	}
}

func workspaceRequest(r *http.Request, port string) bool {
	if p, ok := identity.PrincipalFromContext(r.Context()); ok && p.Source != identity.SourceUIFailOpen {
		return false
	}
	return r.Header.Get("X-Vrooli-Local-Session") == "" && workspaceOrigin(r, port, true)
}

func workspaceOrigin(r *http.Request, port string, bindConversation bool) bool {
	route := mux.CurrentRoute(r)
	if route == nil {
		return false
	}
	path, err := route.GetPathTemplate()
	if err != nil {
		return false
	}
	switch path {
	case "/api/v1/desktop/{nodeID}/", "/api/v1/desktop-bridge/":
	case chromeHostsPath, chromeHostsPath + "/access", chromeHostsPath + "/offer", chromeHostsPath + "/request", chromeHostsPath + "/forget", chromeHostsPath + "/reload", chromeHostsPath + "/pending", chromeHostsPath + "/tabs", chromeExtensionPath, workspaceConversationTargetPath, "/api/v1/browser/stream", "/api/v1/browser/pane/sessions", "/api/v1/browser/pane/pair", "/api/v1/browser/pane/return":
	case "/" + sessionsconnect.SessionsServiceName + "/":
		// Connect mounts the entire service under one mux prefix. Restrict the
		// proxy identity to exactly the two stable-create owner procedures.
		if !bindConversation || r.Method != http.MethodPost ||
			(r.URL.Path != sessionsconnect.SessionsServiceCreateProcedure && r.URL.Path != sessionsconnect.SessionsServiceListProcedure) {
			return false
		}
	default:
		if path != browserTargetsPath && path != deviceTargetsPath && !strings.HasPrefix(path, browserTargetsPath+"/") && !strings.HasPrefix(path, deviceTargetsPath+"/") {
			return false
		}
	}
	return localUIOrigin(r, port, path == "/api/v1/browser/stream" || (path == "/api/v1/desktop-bridge/" && r.URL.Path == macLoginPath+"/stream"), path == chromeHostsPath || strings.HasPrefix(path, chromeHostsPath+"/"))
}

// Both the compact workspace and the Studio launcher require a browser request
// through this installation's UI. A native token alone is insufficient.
func localUIOrigin(r *http.Request, port string, stream bool, allowAgent bool) bool {
	if port == "" {
		return false
	}
	if s, ok := identity.StatusFromContext(r.Context()); ok && s.FailureClass != "" && s.FailureClass != identity.FailureMissing {
		return false
	}
	if (!allowAgent && provenance.FromContext(r.Context()).IsAgent()) || !localOperatorTransport(r) {
		return false
	}
	for _, h := range []string{"Authorization", "X-Forwarded-Proto"} {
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
	if stream {
		// Chrome omits Fetch Metadata on WebSocket handshakes. Require an
		// exact browser origin even on clients that send Fetch Metadata.
		return r.Method == "GET" && websocket.IsWebSocketUpgrade(r) && exactOrigin && (len(sites) == 0 || sameOrigin)
	}
	return sameOrigin && (exactOrigin || (r.Method == "GET" && len(origins) == 0))
}
