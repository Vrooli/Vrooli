package agentaccess

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
)

func TestBrowserEventsFollowsManagedSessionSSE(t *testing.T) {
	var gotMethod, gotPath, gotToken, gotGrant string
	var gotModalities []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotToken = r.Header.Get("X-Agent-Identity-Token")
		gotGrant = r.Header.Get("X-Vrooli-Browser-Grant-Receipt")
		gotModalities = r.URL.Query()["modality"]
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprintln(w, `data: {"session_id":"session-123","modality":"console","kind":"console","observed_at":"2026-12-22T00:00:00Z","data":{"type":"log","values":["hello"]}}`)
		if flusher != nil {
			flusher.Flush()
		}
		_, _ = fmt.Fprintln(w, `data: {"session_id":"session-123","modality":"network","kind":"request","observed_at":"2026-12-22T00:00:01Z","data":{"method":"GET","url":"https://allowed.test/a"}}`)
		if flusher != nil {
			flusher.Flush()
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv(identityTokenEnv, "trusted-token")
	t.Setenv(grantReceiptEnv, "trusted-grant")
	t.Setenv("VROOLI_HOME", t.TempDir())
	t.Setenv("DEVICE_CONTROL_BROWSER_CLI_TEST_CONFIG", t.TempDir())
	app, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name: "device-control-browser-events-test", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true,
		ConfigDirEnvVars: []string{"DEVICE_CONTROL_BROWSER_CLI_TEST_CONFIG"},
	})
	require.NoError(t, err)
	commands := browserCommands(t, app)
	command, ok := commands["events"]
	require.True(t, ok, "events command must be registered from the manifest")
	var out bytes.Buffer
	rc, err := cliapp.NewTestRunContextFromArgs(command.Args, []string{"--session", "session-123", "--modality", "console"}, app, &out, io.Discard)
	require.NoError(t, err)
	require.NoError(t, command.RunCtx(rc))
	require.Equal(t, http.MethodGet, gotMethod)
	require.Equal(t, "/api/v1/browser/sessions/session-123/observations/stream", gotPath)
	require.Equal(t, "trusted-token", gotToken)
	require.Equal(t, "trusted-grant", gotGrant)
	require.Equal(t, []string{"console"}, gotModalities)
	require.Contains(t, out.String(), `"modality":"console"`)
	require.Contains(t, out.String(), `"modality":"network"`)
	require.NotContains(t, out.String(), "data:")
}
