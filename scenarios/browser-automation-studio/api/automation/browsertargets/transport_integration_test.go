package browsertargets

import (
	"bytes"
	"encoding/json"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/browser-automation-studio/automation/driver"
	"github.com/vrooli/browser-automation-studio/automation/session"
)

// TestBrowserTargetsAgainstIsolatedDriver exercises the real HTTP driver and
// Chromium. The fixture URL must name an independently started test driver.
func TestBrowserTargetsAgainstIsolatedDriver(t *testing.T) {
	driverURL := os.Getenv("BAS_BROWSER_TARGET_TEST_DRIVER_URL")
	if driverURL == "" {
		t.Skip("BAS_BROWSER_TARGET_TEST_DRIVER_URL must name an isolated Playwright driver")
	}
	address, err := url.Parse(driverURL)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", address.Hostname(), "isolated driver must be loopback")
	log := logrus.New()
	client, err := driver.NewClientWithURL(driverURL)
	require.NoError(t, err)
	require.NoError(t, client.Health(t.Context()))
	svc, _ := newTestService(t, t.TempDir())
	runtime := New(t.TempDir(), session.NewManagerWithClient(client), log)
	runtime.repository = svc.repository

	var secondPageLoads atomic.Int32
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/second" {
			secondPageLoads.Add(1)
			_, _ = io.WriteString(w, "<!doctype html><title>Second browser target page</title>")
			return
		}
		_, _ = io.WriteString(w, `<!doctype html><title>Browser target fixture</title>
		  <button style="position:absolute;top:0;left:0;width:300px;height:140px"
		    onclick="localStorage.setItem('progress','continued'); document.title='Continued'">Continue</button>
		  <script>
		    const narrow = matchMedia('(max-width: 500px)');
		    let held = false;
		    const project = () => document.title = held ? 'Pointer held' : localStorage.getItem('progress') ? 'Continued' :
		      narrow.matches ? 'Narrow browser target fixture' : 'Browser target fixture';
		    narrow.addEventListener('change', project);
		    document.addEventListener('mousedown', () => { held = true; project(); });
		    document.addEventListener('mouseup', () => { held = false; project(); });
		    project();
		  </script>`)
	}))
	t.Cleanup(fixture.Close)

	handler := PrivateHandler(runtime)
	const targets = "/api/v1/browser/targets"
	openDefault := func() Target {
		request := httptest.NewRequest(http.MethodPost, targets+"/default/open", nil)
		request.Header.Set(OwnerHeader, ownerA)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var target Target
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &target))
		return target
	}
	ctx := t.Context()
	target := openDefault()
	targetPath := targets + "/" + target.ID.String()
	defer func() {
		for _, state := range runtime.targets {
			if state.browser != nil {
				require.NoError(t, state.browser.Close(ctx))
			}
		}
	}()
	addressBody, err := json.Marshal(openAddressRequest{
		URL: fixture.URL, ControlID: target.ControlID, Viewport: &viewportSize{Width: 1280, Height: 720},
	})
	require.NoError(t, err)
	addressReq := httptest.NewRequest(http.MethodPost, targetPath+"/open-address", bytes.NewReader(addressBody))
	addressReq.Header.Set(OwnerHeader, ownerA)
	addressResult := httptest.NewRecorder()
	handler.ServeHTTP(addressResult, addressReq)
	require.Equal(t, http.StatusOK, addressResult.Code, addressResult.Body.String())
	var first openAddressResponse
	require.NoError(t, json.Unmarshal(addressResult.Body.Bytes(), &first))
	require.Equal(t, "human", first.Driver)
	require.Equal(t, fixture.URL+"/", first.URL)
	require.Equal(t, &viewportSize{Width: 1280, Height: 720}, first.Viewport)

	secondPage := fixture.URL + "/second"
	_, err = runtime.Navigate(ctx, ownerA, target.ID, first.LeaseID, secondPage)
	require.NoError(t, err)
	navigateHistory := func(operation, token string, status int) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, targetPath+"/navigate", strings.NewReader(`{"operation":"`+operation+`"}`))
		req.Header.Set(OwnerHeader, ownerA)
		req.Header.Set(LeaseHeader, token)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, res.Body.String())
		if status == http.StatusOK {
			var receipt struct{ URL string }
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &receipt))
			return receipt.URL
		}
		return ""
	}
	navigateHistory("go-back", "wrong-lease", http.StatusConflict)
	stillSecond, err := runtime.Open(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, secondPage, stillSecond.URL)
	require.Equal(t, fixture.URL+"/", navigateHistory("go-back", first.LeaseID, http.StatusOK))
	require.Equal(t, secondPage, navigateHistory("go-forward", first.LeaseID, http.StatusOK))
	loadsBeforeReload := secondPageLoads.Load()
	require.Equal(t, secondPage, navigateHistory("reload", first.LeaseID, http.StatusOK))
	require.Greater(t, secondPageLoads.Load(), loadsBeforeReload)
	require.Equal(t, fixture.URL+"/", navigateHistory("go-back", first.LeaseID, http.StatusOK))

	request := httptest.NewRequest(http.MethodGet, targetPath+"/frame", nil)
	request.Header.Set(OwnerHeader, ownerA)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "image/jpeg", response.Header().Get("Content-Type"))
	require.Greater(t, response.Body.Len(), 100)

	resize := func(body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, targetPath+"/viewport", strings.NewReader(body))
		req.Header.Set(OwnerHeader, ownerA)
		req.Header.Set(LeaseHeader, first.LeaseID)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, res.Body.String())
		return res
	}
	_, err = runtime.Input(ctx, ownerA, target.ID, first.LeaseID,
		[]byte(`{"type":"pointer","action":"down","x":330,"y":150,"modifiers":["Shift"],"expected_viewport_width":1280,"expected_viewport_height":720}`))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		frame, err := runtime.Frame(ctx, ownerA, target.ID)
		return err == nil && frame.PageTitle == "Pointer held"
	}, 5*time.Second, 100*time.Millisecond)
	require.JSONEq(t, `{"width":390,"height":844}`, resize(`{"width":390,"height":844}`, http.StatusOK).Body.String())
	require.Eventually(t, func() bool {
		frame, err := runtime.Frame(ctx, ownerA, target.ID)
		return err == nil && frame.Width == 390 && frame.Height == 844 &&
			frame.PageTitle == "Narrow browser target fixture" && frame.PageURL == fixture.URL+"/"
	}, 5*time.Second, 100*time.Millisecond)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	pixels, err := jpeg.DecodeConfig(bytes.NewReader(response.Body.Bytes()))
	require.NoError(t, err)
	require.Equal(t, 390, pixels.Width)
	require.Equal(t, 844, pixels.Height)
	stale := httptest.NewRequest(http.MethodPost, targetPath+"/input",
		strings.NewReader(`{"type":"pointer","action":"click","x":50,"y":50,"expected_viewport_width":1280,"expected_viewport_height":720}`))
	stale.Header.Set(OwnerHeader, ownerA)
	stale.Header.Set(LeaseHeader, first.LeaseID)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, stale)
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	frame, err := runtime.Frame(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, "Narrow browser target fixture", frame.PageTitle)
	require.JSONEq(t, `{"width":1280,"height":720}`, resize(`{"width":1280,"height":720}`, http.StatusOK).Body.String())

	firstAgent := testRunBinding(target.ID, time.Now().Add(time.Minute))
	secondAgent := testRunBinding(target.ID, time.Now().Add(time.Minute))
	turn, err := runtime.Share(ctx, firstAgent, first.LeaseID, first.ControlID)
	require.NoError(t, err)
	require.Equal(t, "agent", turn.Driver)
	click := []byte(`{"type":"pointer","action":"click","x":50,"y":50,"input_id":"continue"}`)
	_, err = runtime.Input(ctx, ownerA, target.ID, first.LeaseID, click)
	require.ErrorIs(t, err, ErrLease)
	// Internal transport proof. The authorized agent API adapter is exercised
	// separately and must enforce grant action and origin checks.
	require.NoError(t, runtime.withAgentControl(ctx, firstAgent, turn.ControlID, func(state *runtimeTarget) error {
		_, err := state.browser.ForwardInput(ctx, click)
		return err
	}))
	second, err := runtime.TakeControl(ctx, ownerA, target.ID, turn.ControlID)
	require.NoError(t, err)
	require.Equal(t, "human", second.Driver)
	require.NotEqual(t, first.LeaseID, second.LeaseID)
	require.ErrorIs(t, simulateAgentInput(ctx, runtime, firstAgent, turn.ControlID), ErrLease)
	_, err = runtime.Input(ctx, ownerA, target.ID, second.LeaseID, []byte(`{"type":"pointer","action":"move","x":100,"y":100}`))
	require.NoError(t, err)
	returned, err := runtime.ReturnToAgent(ctx, firstAgent, second.LeaseID, second.ControlID)
	require.NoError(t, err)
	require.Equal(t, firstAgent.RunID.String(), returned.AgentRunID)
	require.NotEqual(t, turn.ControlID, returned.ControlID)
	require.NoError(t, runtime.RevokeAgent(ctx, firstAgent, returned.ControlID))
	idle, err := runtime.Open(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, "idle", idle.Driver)
	next, err := runtime.Share(ctx, secondAgent, "", idle.ControlID)
	require.NoError(t, err)
	require.Equal(t, target.ID, next.ID)
	require.Equal(t, secondAgent.RunID.String(), next.AgentRunID)
	require.Eventually(t, func() bool {
		frame, err := runtime.Frame(ctx, ownerA, target.ID)
		return err == nil && frame.PageTitle == "Continued"
	}, time.Second*5, time.Millisecond*100)

	state := runtime.lookup(ownerA, target.ID)
	require.NoError(t, runtime.checkpoint(ctx, state))
	driverID := state.browser.ID()
	execution, leaseID := state.browser.OwnerIdentity()
	_, err = client.CloseSessionWithLease(ctx, driverID, execution, leaseID)
	require.NoError(t, err)
	_, err = runtime.Frame(ctx, ownerA, target.ID)
	require.ErrorIs(t, err, ErrOffline)
	reopened := openDefault()
	require.Equal(t, target.ID, reopened.ID)
	require.Equal(t, "idle", reopened.Driver)
	require.ErrorIs(t, simulateAgentInput(ctx, runtime, secondAgent, next.ControlID), ErrLease)
	require.NotEqual(t, driverID, state.browser.ID())
	require.Eventually(t, func() bool {
		frame, err := runtime.Frame(ctx, ownerA, target.ID)
		return err == nil && frame.PageTitle == "Continued"
	}, time.Second*5, time.Millisecond*100)
	other, err := runtime.Create(ctx, ownerA, "Another Browser", "transport-test")
	require.NoError(t, err)
	require.NotEqual(t, target.ID, other.ID)
	require.True(t, strings.HasPrefix(other.URL, "about:"))

	request = httptest.NewRequest(http.MethodPost, targets, strings.NewReader(
		`{"name":"From saved profile","session_profile_id":"`+target.ID.String()+`"}`))
	request.Header.Set(OwnerHeader, ownerA)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var copied Target
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &copied))
	require.NotEqual(t, target.ID, copied.ID)
	require.Equal(t, target.Name, copied.SessionProfileName)
	require.Equal(t, fixture.URL+"/", copied.URL)
	require.Equal(t, "ready", copied.Availability)
	require.NotEqual(t, state.browser.ID(), runtime.lookup(ownerA, copied.ID).browser.ID())
	require.Eventually(t, func() bool {
		frame, err := runtime.Frame(ctx, ownerA, copied.ID)
		return err == nil && frame.PageTitle == "Continued"
	}, 5*time.Second, 100*time.Millisecond)
}
