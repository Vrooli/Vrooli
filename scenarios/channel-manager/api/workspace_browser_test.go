//go:build e2e

package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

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
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(core.Schema())
	require.NoError(t, err)
	platforms, programs, err := core.LoadDescriptors("../data")
	require.NoError(t, err)
	service, err := core.New(platforms, programs)
	require.NoError(t, err)
	router := mux.NewRouter()
	channels.Module(service, core.NewStore(db)).Mount(router)
	settings.Module().Mount(router)
	assistance.Module().Mount(router)
	router.PathPrefix("/").Handler(http.FileServer(http.Dir("../ui/dist")))
	server := httptest.NewServer(router)
	defer server.Close()
	cmd := exec.Command("python3", "../bas/campaign_browser.py", server.URL)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	require.NoError(t, cmd.Run())
}
