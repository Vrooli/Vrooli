package surfaces

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/browserbase"
	"github.com/vrooli/api-core/localhttp"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	browser "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

type browserbaseRoundTrip func(*http.Request) (*http.Response, error)

func (fn browserbaseRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func browserbaseResponse(code int, data string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(data))}
}

// Exercise the actual private Studio transport, operator partition, in-memory
// DB, encrypted throwaway authority and grant client. The provider and Hub
// transports can only return canned responses. The driver is never started.
func TestBrowserbasePrivateStudioConsentAndRevoke(t *testing.T) {
	t.Setenv("PLAYWRIGHT_DRIVER_URL", "")
	t.Setenv("BROWSERBASE_API_KEY", "")
	t.Setenv("BROWSERBASE_PROJECT_ID", "")
	t.Setenv("DEVICE_CONTROL_BROWSERBASE_MAX_SECONDS", "")
	f := newFixture(t)
	root := t.TempDir()
	store, err := credentialauthority.OpenEncryptedFile(filepath.Join(root, "keys"), uuid.NewString())
	require.NoError(t, err)
	grant := browserbase.Grant{ID: strings.Repeat("a", 32), OwnerDigest: strings.Repeat("b", 32), ConnectionID: "cloud-work", Version: "initial"}
	ref, err := grant.Reference()
	require.NoError(t, err)
	address, err := credentialauthority.ParseIdentity(ref)
	require.NoError(t, err)
	require.NoError(t, store.Put(address, "api-key", "synthetic-credential"))
	grant.Version = store.Status(address, "api-key").Version
	require.NotEmpty(t, grant.Version)
	project := uuid.NewString()
	var read, lookup, checked, paid atomic.Int32
	var revoked atomic.Bool
	authority := func() (*credentialauthority.Authority, error) { return store, nil }
	f.browsers = browser.NewWithProfileRepositoryConfig(filepath.Join(root, "profiles"), session.NewManagerWithClient(nil), logrus.New(), profiles.FileRepositoryConfig{Authority: authority})
	t.Cleanup(func() { f.browsers.Flush(context.Background()) })
	f.cloud = newBrowserbaseSettings(f.db)
	f.cloud.integrations = func(context.Context) string { return "http://localhost:12345/settings/integrations?setup=browserbase" }
	f.cloud.authority = func() (*credentialauthority.Authority, error) { read.Add(1); return store, nil }
	resolver := browserbase.Resolver{Transport: browserbaseRoundTrip(func(r *http.Request) (*http.Response, error) {
		lookup.Add(1)
		var in browserbase.Request
		if r.URL.String() != localhttp.BaseURL+browserbase.Path || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil || in.ConnectionID != grant.ConnectionID || len(r.Header.Values("Authorization")) != 0 {
			t.Error("unexpected grant request")
		}
		if revoked.Load() {
			return browserbaseResponse(404, ""), nil
		}
		data, _ := json.Marshal(grant)
		return browserbaseResponse(200, string(data)), nil
	})}
	f.cloud.resolve = resolver.Resolve
	f.cloud.transport = browserbaseRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("X-BB-API-Key") != "synthetic-credential" {
			t.Error("unbound credential")
		}
		switch {
		case r.Method == "GET" && r.URL.String() == "https://api.browserbase.com/v1/projects/"+project:
			checked.Add(1)
			return browserbaseResponse(200, `{"id":"`+project+`","sensitive":"synthetic-credential"}`), nil
		case r.Method == "POST" && r.URL.String() == "https://api.browserbase.com/v1/sessions":
			paid.Add(1)
			var request struct {
				Timeout int    `json:"timeout"`
				Project string `json:"projectId"`
			}
			if json.NewDecoder(r.Body).Decode(&request) != nil || request.Timeout != 120 || request.Project != project {
				t.Error("wrong session cap or project")
			}
			return browserbaseResponse(403, `{"error":"synthetic-credential"}`), nil
		default:
			t.Error("unexpected external request")
			return browserbaseResponse(500, ""), nil
		}
	})
	call := privateStudioFixture(t, f.router, "synthetic-credential", grant.Version, grant.ID, grant.OwnerDigest, ref)
	setup := fmt.Sprintf(`{"connection_id":"cloud-work","project_id":"%s","max_seconds":120}`, project)
	f.call("", "/browserbase/test", "", setup, 403)
	f.call("other-signed-human", "/browserbase/test", "", setup, 409)
	f.call("device-control:local-owner", "/browserbase/test", "", setup, 409)
	require.Contains(t, call("/browserbase", "", 200), "/settings/integrations?setup=browserbase")
	require.Contains(t, call("", "", 200), `"browser_providers":["managed"]`)
	call("/browserbase/test", strings.Replace(setup, "120}", "4000}", 1), 400)
	call("/browserbase/test", strings.Replace(setup, "120}", "119, \"key\":\"never\"}", 1), 400)
	require.Zero(t, lookup.Load())
	var view browserbaseView
	require.NoError(t, json.Unmarshal([]byte(call("/browserbase/test", setup, 200)), &view))
	require.NotEmpty(t, view.ApprovalID)
	require.True(t, view.Ready)
	require.Contains(t, call("", "", 200), `"browser_providers":["managed","browserbase"]`)
	require.Equal(t, int32(1), checked.Load())
	require.Equal(t, int32(1), read.Load())
	consent := fmt.Sprintf(`{"provider":"browserbase","name":"Billing","consent":{"approved":true,"max_seconds":120,"approval_id":"%s"}}`, view.ApprovalID)
	call("/browser", `{"provider":"browserbase"}`, 400)
	call("/browser", strings.Replace(consent, "true", "false", 1), 400)
	call("/browser", strings.Replace(consent, "120,", "600,", 1), 400)
	call("/browser", strings.Replace(consent, view.ApprovalID, "stale", 1), 400)
	call("/browser", strings.Replace(consent, "browserbase", "managed", 1), 400)
	require.Zero(t, paid.Load())
	require.Equal(t, int32(1), read.Load())
	call("/browser", consent, 503)
	require.Equal(t, int32(1), paid.Load())
	require.Contains(t, call("/browser", consent, 200), `"availability":"offline"`)
	require.Equal(t, int32(1), paid.Load())
	revoked.Store(true)
	require.Contains(t, call("", "", 200), `"browser_providers":["managed"]`)
	call("/browser", consent, 503)
	call("/browserbase/disconnect", `{"approval_id":"stale"}`, 400)
	call("/browserbase/disconnect", `{"approval_id":"`+view.ApprovalID+`"}`, 200)
	revoked.Store(false)
	call("/browser", consent, 400)
	require.NotContains(t, call("/browserbase", "", 200), "cloud-work")
	require.NoError(t, store.Put(address, "api-key", "rotated"))
	call("/browserbase/test", setup, 503)
	require.Equal(t, int32(1), paid.Load())
	require.Equal(t, int32(1), checked.Load())
}

func privateStudioClient(t *testing.T, handler http.Handler) *http.Client {
	t.Helper()
	ns := "dc-bb-" + uuid.NewString()
	listener, err := localhttp.Listen(ns)
	require.NoError(t, err)
	server := http.Server{Handler: handler}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(&server, listener) }()
	client := http.Client{Transport: localhttp.NewScenarioBrowserTransport(ns)}
	t.Cleanup(func() {
		client.CloseIdleConnections()
		_ = server.Close()
		_ = listener.Close()
		require.ErrorIs(t, <-done, http.ErrServerClosed)
		_ = os.Remove(listener.Addr().String() + ".lock")
	})
	return &client
}

func privateStudioFixture(t *testing.T, handler http.Handler, hidden ...string) func(string, string, int) string {
	t.Helper()
	client := privateStudioClient(t, handler)
	return func(path, body string, want int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(t.Context(), method, localhttp.BaseURL+Path+path, bytes.NewBufferString(body))
		require.NoError(t, err)
		if path == "/browser" {
			req.Header.Set("Idempotency-Key", "confirm-once")
		}
		req.Header.Set("X-Surface-Client", "studio")
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		text := string(data)
		for _, hidden := range hidden {
			require.NotContains(t, text, hidden)
		}
		require.Equal(t, want, resp.StatusCode, "%s %s", path, text)
		require.Contains(t, resp.Header.Get("Cache-Control"), "no-store")
		return text
	}
}

func TestBrowserbaseDeploymentPauseSurvivesRestartAndNeverFallsBack(t *testing.T) {
	t.Setenv("PLAYWRIGHT_DRIVER_URL", "")
	t.Setenv("BROWSERBASE_API_KEY", "fixture-credential")
	t.Setenv("BROWSERBASE_PROJECT_ID", "")
	t.Setenv("DEVICE_CONTROL_BROWSERBASE_MAX_SECONDS", "180")
	f := newFixture(t)
	project := uuid.NewString()
	var checks atomic.Int32
	initialize := func() func(string, string, int) string {
		settings := newBrowserbaseSettings(f.db)
		settings.resolve = func(context.Context, string) (browserbase.Grant, error) {
			t.Error("deployment switched to a personal credential")
			return browserbase.Grant{}, browserbase.ErrUnavailable
		}
		if settings.deployment != nil {
			settings.deployment = browser.NewBrowserbase(project, "fixture-credential", 180, browserbaseRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.Header.Get("X-BB-API-Key") != "fixture-credential" || r.URL.String() != "https://api.browserbase.com/v1/projects/"+project {
					t.Error("unexpected provider request")
					return browserbaseResponse(500, ""), nil
				}
				checks.Add(1)
				return browserbaseResponse(200, `{"id":"`+project+`"}`), nil
			}))
		}
		router := mux.NewRouter()
		(&service{cloud: settings, native: f.native, browsers: &browser.Service{}}).module().Mount(router)
		return privateStudioFixture(t, router, "fixture-credential", project)
	}
	fetch := func(body string) browserbaseView {
		var view browserbaseView
		require.NoError(t, json.Unmarshal([]byte(body), &view))
		require.True(t, view.Deployment)
		require.Empty(t, view.Integrations)
		return view
	}
	call := initialize()
	partial := fetch(call("/browserbase", "", 200))
	require.False(t, partial.Ready)
	call("/browserbase/test", `{"approval_id":"`+partial.ApprovalID+`","connection_id":"cloud-work"}`, 400)
	call("/browserbase/test", `{"approval_id":"`+partial.ApprovalID+`"}`, 503)
	t.Setenv("BROWSERBASE_PROJECT_ID", project)
	call = initialize()
	first := fetch(call("/browserbase", "", 200))
	require.True(t, first.Ready)
	require.Equal(t, 180, first.MaxSeconds)
	again := fetch(call("/browserbase/test", `{"approval_id":"`+first.ApprovalID+`"}`, 200))
	require.Equal(t, first.ApprovalID, again.ApprovalID)
	paused := fetch(call("/browserbase/disconnect", `{"approval_id":"`+first.ApprovalID+`"}`, 200))
	require.True(t, paused.Paused)
	require.False(t, paused.Ready)
	call = initialize()
	reopened := fetch(call("/browserbase", "", 200))
	require.True(t, reopened.Paused)
	require.False(t, reopened.Ready)
	require.NotEqual(t, reopened.ApprovalID, paused.ApprovalID)
	call("/browserbase/test", `{"approval_id":"`+first.ApprovalID+`"}`, 400)
	enabled := fetch(call("/browserbase/test", `{"approval_id":"`+reopened.ApprovalID+`"}`, 200))
	require.True(t, enabled.Ready)
	require.False(t, enabled.Paused)
	require.NotEqual(t, enabled.ApprovalID, reopened.ApprovalID)
	require.Equal(t, int32(2), checks.Load())
}

func TestBrowserbasePendingProjectCheckCannotUndoDisconnect(t *testing.T) { // [REQ:DVC-HOSTED]
	f := newFixture(t)
	project := uuid.NewString()
	started, proceed := make(chan struct{}), make(chan struct{})
	deployment := browser.NewBrowserbase(project, "fixture", 120, browserbaseRoundTrip(func(r *http.Request) (*http.Response, error) {
		close(started)
		select {
		case <-proceed:
			return browserbaseResponse(200, `{"id":"`+project+`"}`), nil
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}))
	f.browsers = &browser.Service{}
	f.cloud = &browserbaseSettings{incarnation: uuid.NewString(), db: f.db, deployed: true, deployment: deployment}
	client := privateStudioClient(t, f.router)
	call := privateStudioFixture(t, f.router)
	var view browserbaseView
	require.NoError(t, json.Unmarshal([]byte(call("/browserbase", "", 200)), &view))
	require.True(t, view.Ready)
	body := `{"approval_id":"` + view.ApprovalID + `"}`
	send := func(ctx context.Context, operation string) (int, error) {
		req, err := http.NewRequestWithContext(ctx, "POST", localhttp.BaseURL+Path+"/browserbase/"+operation, strings.NewReader(body))
		if err != nil {
			return 0, err
		}
		response, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer response.Body.Close()
		return response.StatusCode, nil
	}
	result := make(chan int, 1)
	go func() { status, _ := send(t.Context(), "test"); result <- status }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("project check did not start")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	code, err := send(ctx, "disconnect")
	close(proceed)
	require.NoError(t, err, "disconnect must not queue behind an external project lookup")
	require.Equal(t, 200, code)
	select {
	case status := <-result:
		require.Equal(t, 400, status)
	case <-time.After(3 * time.Second):
		t.Fatal("test did not complete")
	}
	require.NoError(t, json.Unmarshal([]byte(call("/browserbase", "", 200)), &view))
	require.True(t, view.Paused)
	require.False(t, view.Ready)
}
