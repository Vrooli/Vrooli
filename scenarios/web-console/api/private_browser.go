package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp/browserbridge"
)

const privateBrowserPath = "/api/v1/private-browser/{scenario}"

var privateBrowserTargets = map[string]browserbridge.Options{
	"source-ledger": {Scenario: "source-ledger", RPCPrefix: "/vrooli.source_ledger."},
	"vrooli-memory": {Scenario: "vrooli-memory", RPCPrefix: "/vrooli.vrooli_memory."},
}

// Each supported scenario owns one lease. A new link replaces its previous
// lease, including a link requested and never opened by the renderer.
type privateBrowserLaunches struct {
	mu       sync.Mutex
	active   map[string]*browserbridge.Session
	quiesced bool
}

func (p *privateBrowserLaunches) mount(router *mux.Router) {
	router.HandleFunc(privateBrowserPath, p.launch).Methods(http.MethodPost)
}

func (p *privateBrowserLaunches) launch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	principal, err := authn.RequireIndependentHuman(r.Context())
	localCredentials := r.Header.Values("X-Vrooli-Local-Session")
	if os.Getenv("VROOLI_DESKTOP_MODE") != "true" || database.IsTestMode(r.Context()) || err != nil || principal.Source != identity.SourcePersonalLocal ||
		len(localCredentials) != 1 || strings.TrimSpace(localCredentials[0]) == "" {
		http.Error(w, "A verified local desktop session is required", http.StatusForbidden)
		return
	}
	if !privateDesktopOrigin(w, r) {
		return
	}
	options, ok := privateBrowserTargets[mux.Vars(r)["scenario"]]
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	link, err := p.open(ctx, options)
	if err != nil {
		http.Error(w, "Private browser session unavailable. Check that the local scenario is running.", http.StatusServiceUnavailable)
		return
	}
	writeCredentialJSON(w, http.StatusCreated, map[string]string{"url": link})
}

func privateDesktopOrigin(w http.ResponseWriter, r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	// The native renderer is loopback. Check its exact lifecycle UI port in
	// addition to matching the authority preserved by the colocated UI proxy.
	if err != nil || origin.Scheme != "http" || origin.Port() != os.Getenv("UI_PORT") || origin.Port() == "" ||
		(origin.Hostname() != "localhost" && origin.Hostname() != "127.0.0.1") || r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		http.Error(w, "Same-origin desktop request required", http.StatusForbidden)
		return false
	}
	return webConsoleSameOrigin(w, r)
}

func (p *privateBrowserLaunches) open(ctx context.Context, options browserbridge.Options) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.quiesced {
		return "", errors.New("private browser launches are paused")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if earlier := p.active[options.Scenario]; earlier != nil {
		_ = earlier.Close()
		delete(p.active, options.Scenario)
	}
	session, err := browserbridge.Open(ctx, context.Background(), options)
	if err != nil {
		return "", err
	}
	if p.active == nil {
		p.active = make(map[string]*browserbridge.Session)
	}
	p.active[options.Scenario] = session
	return session.URL(), nil
}

func (p *privateBrowserLaunches) setQuiesced(quiesced bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.quiesced = quiesced
	if quiesced {
		for _, session := range p.active {
			_ = session.Close()
		}
		clear(p.active)
	}
}
