//go:build e2e

package main

import (
	"database/sql"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scheduletest"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"channel-manager/handlers/assistance"
	channels "channel-manager/handlers/channelmanager"
	"channel-manager/handlers/settings"
	core "channel-manager/internal/channelmanager"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// Run the built client against production handlers with a private SQLite
// database. No test data is sent to the operator's active workspace.
func TestCampaignBrowser(t *testing.T) {
	if os.Getenv("CHANNEL_BROWSER_PROOF") == "" {
		t.Skip("set CHANNEL_BROWSER_PROOF to a recording directory")
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "private-browser.db"))
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(core.Schema())
	require.NoError(t, err)
	platforms, programs, err := core.LoadDescriptors("../data")
	require.NoError(t, err)
	clock := scheduletest.New(time.Now().UTC())
	service, err := core.NewWithClock(platforms, programs, clock)
	require.NoError(t, err)
	router := mux.NewRouter()
	channels.ModuleWithClock(service, core.NewStore(db), clock).Mount(router)
	router.HandleFunc("/fixture/window", func(w http.ResponseWriter, r *http.Request) {
		at, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("at"))
		if err != nil || at.Before(clock.Now()) {
			http.Error(w, "invalid fixture time", 400)
			return
		}
		clock.SetNow(at.UTC())
		w.WriteHeader(204)
	}).Methods(http.MethodPost)
	settings.Module().Mount(router)
	assistance.Module().Mount(router)
	router.PathPrefix("/").Handler(http.FileServer(http.Dir("../ui/dist")))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A synthetic test principal inside a temporary standalone installation.
		ctx := identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "private-browser-fixture", Verified: true, Source: identity.SourceScenarioAuthenticator})
		router.ServeHTTP(w, r.WithContext(ctx))
	}))
	defer server.Close()
	cmd := exec.CommandContext(t.Context(), "python3", "../bas/campaign_browser.py", server.URL)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	require.NoError(t, cmd.Run())
}
