package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"web-console/internal/errorcontract"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp/browserbridge"
)

const privateBrowserPath = "/api/v1/private-browser/{scenario}"

var privateBrowserTargets = map[string]browserbridge.Options{
	"device-control": {
		Scenario: "device-control", RPCPrefix: "/vrooli.device_control.v1.",
		AdditionalRPCPrefixes: []string{"/browser_automation_studio.v1."},
	},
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
	router.HandleFunc(privateBrowserPath, p.launch)
}

func (p *privateBrowserLaunches) launch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method != http.MethodPost {
		writeRequestCatalogError(w, r, "private_browser.launch", "method_not_allowed", "Private browser sessions require a POST request")
		return
	}
	principal, err := authn.RequireIndependentHuman(r.Context())
	localCredentials := r.Header.Values("X-Vrooli-Local-Session")
	if os.Getenv("VROOLI_DESKTOP_MODE") != "true" || database.IsTestMode(r.Context()) || err != nil || principal.Source != identity.SourcePersonalLocal ||
		len(localCredentials) != 1 || strings.TrimSpace(localCredentials[0]) == "" {
		writeRequestCatalogFailure(w, r, "private_browser.launch", "permission_denied", "A verified local desktop session is required", errors.New("desktop authorization requirements were not met"))
		return
	}
	if !localUIOrigin(r, os.Getenv("UI_PORT"), false, false) {
		writeRequestCatalogFailure(w, r, "private_browser.launch", "permission_denied", "Same-origin desktop request required", errors.New("desktop origin validation failed"))
		return
	}
	options, ok := privateBrowserTargets[mux.Vars(r)["scenario"]]
	if !ok {
		writeRequestCatalogError(w, r, "private_browser.launch", "endpoint_not_found", "The requested private browser target was not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	link, err := p.open(ctx, options)
	if err != nil {
		errorcontract.WriteRequestFailure(w, r, "private_browser.launch", "dependency_unavailable", "Private browser session unavailable. Check that the local scenario is running.", true, nil, err)
		return
	}
	writeNoStoreJSON(w, http.StatusCreated, map[string]string{"url": link})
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
	session, err := browserbridge.Open(ctx, context.Background(), options)
	if err != nil {
		return "", err
	}
	// Keep an already open Studio usable if its replacement cannot start.
	if earlier := p.active[options.Scenario]; earlier != nil {
		_ = earlier.Close()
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
