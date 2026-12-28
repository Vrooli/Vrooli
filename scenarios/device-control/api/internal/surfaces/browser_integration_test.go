package surfaces

import (
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	browser "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/drivertest"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
)

func TestBrowserStoreUnavailableKeepsOtherSurfacesUsable(t *testing.T) {
	f := newFixture(t)
	root := t.TempDir()
	unavailable, err := credentialauthority.Unavailable("synthetic-provider-detail")
	require.NoError(t, err)
	var accesses atomic.Int32
	f.browsers = browser.NewWithProfileRepositoryConfig(root, session.NewManagerWithClient(nil), logrus.New(), profiles.FileRepositoryConfig{
		Authority: func() (*credentialauthority.Authority, error) {
			accesses.Add(1)
			return unavailable, nil
		},
	})
	t.Cleanup(func() { f.browsers.Flush(context.Background()) })
	// Browsing an empty inventory must not probe a keyring. Creation is the
	// first protected write, and an existing profile needs the same key to list.
	initial := f.call("alice", "", "", "", 200)
	require.Contains(t, initial.Body.String(), `"browser_available":true`)
	require.Zero(t, accesses.Load())
	for _, payload := range []string{"{}", `{"name":"Local"}`} {
		res := f.call("alice", "/browser", "", payload, 503)
		require.Contains(t, res.Body.String(), `"code":"credential_store_unavailable"`)
		require.NotContains(t, res.Body.String(), "synthetic-provider-detail")
	}
	require.Positive(t, accesses.Load())
	owners, err := os.ReadDir(filepath.Join(root, "managed-targets"))
	require.NoError(t, err)
	require.Len(t, owners, 1)
	saved := filepath.Join(root, "managed-targets", owners[0].Name(), uuid.NewString()+".json")
	require.NoError(t, os.WriteFile(saved, []byte(`{"version":1,"key_version":1,"sealed":"AQ=="}`), 0600))
	inventory := f.call("alice", "", "", "", 200).Body.String()
	require.Contains(t, inventory, `"browser_available":false`)
	require.Contains(t, inventory, `"browser_issue":"credential_store_unavailable"`)
	require.Contains(t, inventory, fixtureID)
	require.NotContains(t, inventory, "synthetic-provider-detail")
	require.NotContains(t, f.call("bob", "", "", "", 200).Body.String(), "browser_issue")
}

func TestStudioAgainstIsolatedDriver(t *testing.T) { // [REQ:DVC-P0-023]
	client := drivertest.Isolated(t)
	f := newFixture(t)
	root := t.TempDir()
	store, err := credentialauthority.OpenEncryptedFile(filepath.Join(root, "fixture.store"), uuid.NewString())
	require.NoError(t, err)
	var manager *session.Manager
	shutdown := func() {
		if manager == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		f.browsers.Flush(ctx)
		manager.CloseAll(ctx)
		manager = nil
	}
	reopen := func() {
		shutdown()
		manager = session.NewManagerWithClient(client)
		f.browsers = browser.NewWithProfileRepositoryConfig(filepath.Join(root, "targets"), manager, logrus.New(), profiles.FileRepositoryConfig{
			Authority: func() (*credentialauthority.Authority, error) { return store, nil },
		})
	}
	var clicks, restored atomic.Int32
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/clicked":
			clicks.Add(1)
		case "/restored":
			restored.Add(1)
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<!doctype html><title>Fixture</title>
            <button data-testid="continue" style="position:absolute;left:0;top:0;width:250px;height:120px"
                onclick="localStorage.setItem('progress','continued');fetch('/clicked')">Continue</button>
            <script>if(localStorage.getItem('progress')==='continued')fetch('/restored')</script>`)
		}
	}))
	t.Cleanup(page.Close)
	t.Cleanup(shutdown)
	reopen()
	opened := decodeResponse[Surface](t, f.call("alice", "/browser", "", "{}", 200))
	require.True(t, opened.Default)
	require.Equal(t, "managed", opened.Provider)
	f.call("alice", "/browser", "", `{"provider":"unknown"}`, 400)
	f.call("alice", "/browser", "", `{"provider":"browserbase"}`, 400)
	require.Equal(t, "ready", opened.Availability)
	require.Contains(t, opened.Capabilities, "frame-stream")
	p := "/" + opened.ID
	f.call("bob", p+"/open", "", "{}", 404)
	lease := decodeResponse[Surface](t, f.call("alice", p+"/claim", "", "{}", 200)).LeaseID
	require.NotEmpty(t, lease)
	f.call("alice", p+"/viewport", lease, `{"width":800,"height":600}`, 200)
	f.call("alice", p+"/navigate", lease, fmt.Sprintf(`{"url":%q}`, page.URL+"/?private=test-only"), 200)
	frame := f.call("alice", p+"/frame", "", "", 200)
	_, err = jpeg.DecodeConfig(frame.Body)
	require.NoError(t, err)
	f.call("alice", p+"/recording/start", lease, "{}", 200)
	click := `{"type":"pointer","action":"click","input_id":"fixture-click","x":20,"y":20,"expected_viewport_width":800,"expected_viewport_height":600}`
	f.call("alice", p+"/input", lease, `{"type":"pointer","action":"click","x":20,"y":20,"expected_viewport_width":640,"expected_viewport_height":480}`, 409)
	f.call("alice", p+"/input", lease, click, 200)
	f.call("alice", p+"/input", lease, click, 200)
	f.call("alice", p+"/input", lease, `{"type":"keyboard","text":"test-only"}`, 200)
	require.Eventually(t, func() bool { return clicks.Load() == 1 }, 2*time.Second, 10*time.Millisecond)
	response := f.call("alice", p+"/recording/stop", lease, "{}", 200)
	record := decodeResponse[recordings.Snapshot](t, response)
	require.NotContains(t, response.Body.String(), "test-only")
	require.Len(t, record.Events, 3)
	require.Equal(t, "navigate", record.Events[0].Action)
	require.Equal(t, page.URL+"/", record.Events[0].URL)
	require.True(t, record.Events[0].Redacted)
	require.Equal(t, `[data-testid="continue"]`, record.Events[1].Selector)
	require.Equal(t, 800, record.Events[1].Width)
	require.True(t, record.Events[2].Redacted)
	// The page still remembers this input across recording boundaries.
	// A retry after stop or in the next recording must have no new effect.
	f.call("alice", p+"/input", lease, click, 200)
	f.call("alice", p+"/recording/start", lease, "{}", 200)
	f.call("alice", p+"/input", lease, click, 200)
	next := decodeResponse[recordings.Snapshot](t, f.call("alice", p+"/recording/stop", lease, "{}", 200))
	require.Len(t, next.Events, 1)
	require.Equal(t, "navigate", next.Events[0].Action)
	f.call("alice", p+"/release", lease, "{}", 204)
	f.call("alice", p+"/input", lease, click, 409)
	require.Equal(t, int32(1), clicks.Load())
	reopen()
	resumed := decodeResponse[Surface](t, f.call("alice", p+"/open", "", "{}", 200))
	require.Equal(t, opened.ID, resumed.ID)
	require.Equal(t, "idle", resumed.Driver)
	require.Eventually(t, func() bool { return restored.Load() > 0 }, 2*time.Second, 10*time.Millisecond)
	require.Equal(t, int32(1), clicks.Load())
	require.JSONEq(t, response.Body.String(), f.call("alice", p+"/recording?recording_id="+record.ID, "", "", 200).Body.String())

	// A stale last page cannot strand a healthy retained browser. A new
	// human lease must still be able to navigate to a different live page.
	shutdown()
	page.Close()
	reopen()
	recovered := decodeResponse[Surface](t, f.call("alice", p+"/open", "", "{}", 200))
	require.Equal(t, "ready", recovered.Availability)
	require.True(t, recovered.RestoreFailed)
	replacement := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<!doctype html><title>New destination</title>")
	}))
	t.Cleanup(replacement.Close)
	claim := decodeResponse[Surface](t, f.call("alice", p+"/claim", "", "{}", 200))
	f.call("alice", p+"/navigate", claim.LeaseID, fmt.Sprintf(`{"url":%q}`, replacement.URL), 200)
	current := decodeResponse[Surface](t, f.call("alice", p, "", "", 200))
	require.False(t, current.RestoreFailed)
	require.Equal(t, replacement.URL+"/", current.URL)
	f.call("alice", p+"/release", claim.LeaseID, "{}", 204)
}

func TestManagedExtensionsSurfaceProjection(t *testing.T) {
	for _, versions := range []map[string]string{nil, {}, {"example": "1.2"}} {
		target := browser.Target{Availability: "ready", ManagedExtensions: versions}
		data, err := json.Marshal(browserView(target))
		require.NoError(t, err)
		var view struct {
			Versions map[string]string `json:"managed_extensions"`
		}
		require.NoError(t, json.Unmarshal(data, &view))
		require.Equal(t, versions, view.Versions)
	}
}
