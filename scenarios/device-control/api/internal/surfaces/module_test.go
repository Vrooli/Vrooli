package surfaces

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/handlers/deviceworkspace"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
)

const fixtureID = "android-fixture"
const touch = `{"type":"tap","x":0,"y":1,"width":2,"height":2}`

type phone struct{ *fakes.Strategy }

func (f *phone) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{ID: fixtureID, Serial: "emulator-avd-0123456789abcdef0123456789abcdef", Endpoint: "emulator-1234", Model: "Fixture", StrategyID: f.ID(), Transport: "emulator", Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC()}}, nil
}
func (f *phone) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}
func (f *phone) ReadDisplayRotation(context.Context) (string, error) { return "0", nil }

type fixture struct {
	t *testing.T
	*service
	phone  *phone
	db     *sql.DB
	router *mux.Router
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return newAdapterFixture(t, &phone{fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)})
}

func newAdapterFixture(t *testing.T, adapter strategy.Strategy) *fixture {
	t.Helper()
	native, err := control.NewWithDB(strategyregistry.New(adapter), nil, filerouting.New(storage.Paths{DataDir: t.TempDir()}))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, native.QuiesceObservers(context.Background())) })
	native.Devices(t.Context())
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	s := &service{native: native, viewers: deviceworkspace.NewViewers(native), recordings: &recorder{db: db}}
	router := mux.NewRouter()
	s.module().Mount(router)
	phoneAdapter, _ := adapter.(*phone)
	return &fixture{t, s, phoneAdapter, db, router}
}

func scoped(r *http.Request, who string) *http.Request {
	if who == "" {
		return r
	}
	p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: who, Scopes: []string{"device-control:read", "device-control:write"}}
	return r.WithContext(identity.WithPrincipal(r.Context(), p))
}

func (f *fixture) call(who, path, lease, body string, status int) *httptest.ResponseRecorder {
	f.t.Helper()
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	r := scoped(httptest.NewRequest(method, Path+path, strings.NewReader(body)), who)
	if lease != "" {
		r.Header.Set(LeaseHeader, lease)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	require.Equal(f.t, status, w.Code, "%s %s -> %s", method, path, w.Body.String())
	require.Equal(f.t, "private, no-store", w.Header().Get("Cache-Control"))
	return w
}
func decodeResponse[T any](t *testing.T, resp *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &value))
	return value
}
func (f *fixture) claim() Surface {
	f.t.Helper()
	result := decodeResponse[Surface](f.t, f.call("alice", "/"+fixtureID+"/claim", "", "{}", 200))
	require.NotEmpty(f.t, result.LeaseID)
	require.NotEqual(f.t, result.ControlID, result.LeaseID)
	return result
}

func TestSurfaceScopeBindsTabPreviewsToCurrentAuthority(t *testing.T) {
	f := newFixture(t)
	scope := func(user, path string, status int) string {
		return f.call(user, path, "", "", status).Header().Get("X-Surface-Scope")
	}
	alice := scope("alice", "", 200)
	require.Len(t, alice, 32)
	require.Equal(t, alice, scope("alice", "/"+fixtureID, 200))
	require.NotEqual(t, alice, scope("bob", "", 200))
	require.Empty(t, scope("", "", 403))
	f.router = mux.NewRouter()
	f.module().Mount(f.router)
	require.NotEqual(t, alice, scope("alice", "", 200))
}

func TestStudioGuestRequiresCurrentHumanTurnToOfferSharing(t *testing.T) {
	target := control.NativeSurface{
		DeviceTarget: control.DeviceTarget{Driver: "human", ControlID: "turn"},
		Android:      true, Actions: []string{"frame", "tap", "key"}, Transports: map[string][]string{"input": {"emulator"}},
	}
	guest := &deviceworkspace.Guest{Pending: &control.TurnRequest{ID: "requested"}}
	offline := nativeView(target, guest)
	require.Equal(t, []string{"close"}, offline.Capabilities)
	require.Empty(t, offline.Transports)
	target.CanObserve = true
	require.ElementsMatch(t, []string{"frame", "close"}, nativeView(target, guest).Capabilities)
	target.CanControl = true
	require.Contains(t, nativeView(target, guest).Capabilities, "share")
	target.ReturnToRunID = "suspended"
	require.NotContains(t, nativeView(target, guest).Capabilities, "share")
	target.ReturnToRunID, target.ControlID = "", ""
	require.NotContains(t, nativeView(target, guest).Capabilities, "share")
}

func TestNativeViewerControlAndRedactedRecording(t *testing.T) { // [REQ:DVC-P0-024]
	f := newFixture(t)
	p := "/" + fixtureID
	f.call("", "", "", "", 403)
	f.call("", p+"/claim", "", "{}", 403)
	inventory := decodeResponse[struct {
		Surfaces []Surface `json:"surfaces"`
	}](t, f.call("alice", "", "", "", 200))
	require.Len(t, inventory.Surfaces, 1)
	target := inventory.Surfaces[0]
	require.Equal(t, "emulator", target.Kind)
	require.Contains(t, target.Capabilities, "tap")
	require.Contains(t, target.Capabilities, "record")
	require.Empty(t, target.LeaseID)
	screen := f.call("alice", p+"/frame", "", "", 200)
	img, err := png.Decode(screen.Body)
	require.NoError(t, err)
	require.Equal(t, 2, img.Bounds().Dx())
	f.call("alice", p+"/input", "", touch, 409)
	f.call("alice", p+"/claim", "", "null", 400)
	human := f.claim()
	lease := human.LeaseID
	f.call("bob", p+"/input", lease, touch, 409)
	f.call("bob", p+"/release", lease, "{}", 409)
	f.call("alice", p+"/input", lease, `{"type":"tap","key":"BACK","x":0,"y":0,"width":2,"height":2}`, 400)
	f.call("alice", p+"/input", lease, `{"type":"tap","transport":"other","x":0,"y":0,"width":2,"height":2}`, 400)
	f.call("alice", p+"/input", lease, `{"type":"tap","x":0,"y":0,"width":8,"height":2}`, 409)
	_, err = f.native.EndPublicSession(t.Context(), human.ControlID, true)
	require.Error(t, err)
	require.Error(t, f.native.ValidateLease(t.Context(), fixtureID, lease))
	require.Empty(t, f.phone.Calls())
	f.call("alice", p+"/recording/start", uuid.NewString(), "{}", 409)
	start := decodeResponse[recordings.Snapshot](t, f.call("alice", p+"/recording/start", lease, "{}", 200))
	require.Equal(t, fixtureID, start.DeviceID)
	owner, ok := operator.Authorize(scoped(httptest.NewRequest("GET", Path, nil), "alice"))
	require.True(t, ok)
	_, err = recordings.ReadStopped(t.Context(), f.db, owner, start.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
	require.Equal(t, start.ID, decodeResponse[recordings.Snapshot](t, f.call("alice", p+"/recording/start", lease, "{}", 200)).ID)
	f.call("alice", p+"/input", lease, touch, 200)
	f.call("alice", p+"/input", lease, `{"type":"text","text":"private-fixture"}`, 200)
	require.Len(t, f.phone.Calls(), 2)
	f.call("alice", p+"/claim", lease, "{}", 200)
	stopped := f.call("alice", p+"/recording/stop", lease, "{}", 200)
	rec := decodeResponse[recordings.Snapshot](t, stopped)
	require.Equal(t, "stopped", rec.State)
	require.False(t, rec.Interrupted)
	imported, err := recordings.ReadStopped(t.Context(), f.db, owner, rec.ID)
	require.NoError(t, err)
	require.Equal(t, rec, imported)
	for _, pair := range [][2]string{{"bob", rec.ID}, {owner, ""}, {owner, uuid.NewString()}} {
		_, err = recordings.ReadStopped(t.Context(), f.db, pair[0], pair[1])
		require.ErrorIs(t, err, sql.ErrNoRows)
	}
	targets := NativeTargets{Primary: f.native}
	_, ok = targets.NativeController(owner, fixtureID)
	require.True(t, ok)
	_, ok = targets.GuestController(owner, fixtureID)
	require.False(t, ok, "an admitted phone is not a disposable guest")
	require.Len(t, rec.Events, 2)
	require.Equal(t, "tap", rec.Events[0].Action)
	require.NotNil(t, rec.Events[0].X)
	require.Zero(t, *rec.Events[0].X)
	require.Equal(t, "type", rec.Events[1].Action)
	require.True(t, rec.Events[1].Redacted)
	require.NotContains(t, stopped.Body.String(), "private-fixture")
	require.NotContains(t, stopped.Body.String(), lease)
	var data string
	require.NoError(t, f.db.QueryRow("SELECT group_concat(payload) FROM surface_actions").Scan(&data))
	require.NotContains(t, data, "private-fixture")
	f.call("alice", p+"/input", lease, touch, 200)
	f.call("alice", p+"/release", lease, "{}", 204)
	f.call("alice", p+"/input", lease, touch, 409)
	require.Len(t, f.phone.Calls(), 3)
	query := p + "/recording?recording_id=" + start.ID
	require.JSONEq(t, stopped.Body.String(), f.call("alice", query, "", "", 200).Body.String())
	f.call("bob", query, "", "", 404)
	f.call("alice", "/other"+"/recording?recording_id="+start.ID, "", "", 404)
}

func TestAgentHandoffRequiresCurrentGrantAndFencesOldTurn(t *testing.T) { // [REQ:DVC-P0-021]
	f := newFixture(t)
	p := "/" + fixtureID
	human := f.claim()
	owner, ok := operator.Authorize(scoped(httptest.NewRequest("GET", Path, nil), "alice"))
	require.True(t, ok)
	binding := control.DeviceTargetRunBinding{Owner: owner, TargetID: fixtureID, RunID: uuid.New(), GrantReceipt: "fixture-grant", ExpiresAt: time.Now().Add(time.Minute)}
	started := decodeResponse[recordings.Snapshot](t, f.call("alice", p+"/recording/start", human.LeaseID, "{}", 200))
	agent, err := f.native.ShareDeviceTarget(t.Context(), binding, human.LeaseID, human.ControlID)
	require.NoError(t, err)
	require.Equal(t, "agent", agent.Driver)
	prior := decodeResponse[recordings.Snapshot](t, f.call("alice", p+"/recording", "", "", 200))
	require.Equal(t, started.ID, prior.ID)
	require.Equal(t, "stopped", prior.State)
	require.True(t, prior.Interrupted)
	require.Equal(t, started.StartedAt, *prior.StoppedAt)
	f.call("alice", p+"/input", human.LeaseID, touch, 409)
	take := fmt.Sprintf(`{"control_id":%q}`, agent.ControlID)
	f.call("bob", p+"/take-control", "", take, 409)
	interrupted := decodeResponse[Surface](t, f.call("alice", p+"/take-control", "", take, 200))
	require.Equal(t, binding.RunID.String(), interrupted.ReturnToRunID)
	require.NotEqual(t, human.LeaseID, interrupted.LeaseID)
	f.call("alice", p+"/take-control", "", take, 409)
	lease := interrupted.LeaseID
	f.call("alice", p+"/recording/start", lease, "{}", 200)
	f.call("alice", p+"/input", lease, touch, 200)
	restore := fmt.Sprintf(`{"control_id":%q,"run_id":%q}`, interrupted.ControlID, binding.RunID.String())
	active := false
	f.status = func(_ context.Context, observed control.DeviceTargetRunBinding) (bool, error) {
		require.Equal(t, binding, observed)
		return active, nil
	}
	f.call("alice", p+"/return", lease, restore, 403)
	active = true
	resumed := decodeResponse[Surface](t, f.call("alice", p+"/return", lease, restore, 200))
	require.Equal(t, "agent", resumed.Driver)
	require.NotEqual(t, agent.ControlID, resumed.ControlID)
	require.Empty(t, resumed.LeaseID)
	f.call("alice", p+"/input", lease, touch, 409)
	f.call("alice", p+"/return", lease, restore, 409)
	require.Len(t, f.phone.Calls(), 1)
	require.Equal(t, "stopped", decodeResponse[recordings.Snapshot](t, f.call("alice", p+"/recording", "", "", 200)).State)
	active = false
	require.Equal(t, "idle", decodeResponse[Surface](t, f.call("alice", p, "", "", 200)).Driver)
}

func TestRecordingRejectsSecretsAndIgnoresRetriedReceipts(t *testing.T) { // [REQ:DVC-P0-024]
	for _, s := range []string{"#button", "[data-testid=\"sign-in\"]", "main:nth-of-type(2) > button:nth-of-type(1)"} {
		require.True(t, recordings.SafeSelector(s), s)
	}
	for _, s := range []string{"text=secret", "#token?secret", "input[value='secret']", "[data-testid=\"private@example.invalid\"]"} {
		require.False(t, recordings.SafeSelector(s), s)
	}
	for _, s := range []string{"https://alice:pass@example.invalid/", "https://example.invalid/reset/secret", "https://example.invalid/?token=secret#value", "data:text/html,secret"} {
		ev := recordings.NavigationEvent(s)
		require.True(t, ev.Redacted)
		require.NotContains(t, ev.URL, "secret")
	}
	require.True(t, keyEvent("z").Redacted)
	require.Equal(t, "Enter", keyEvent("Enter").Key)
	f := newFixture(t)
	lease := f.claim().LeaseID
	p := "/" + fixtureID
	start := decodeResponse[recordings.Snapshot](t, f.call("alice", p+"/recording/start", lease, "{}", 200))
	req := scoped(httptest.NewRequest("POST", Path+p+"/input", nil), "alice")
	owner, _ := operator.Authorize(req)
	q := request{Request: req, id: fixtureID, owner: owner, token: lease}
	for i := 0; i < 2; i++ {
		_, err := f.recordings.perform(httptest.NewRecorder(), q, recordings.Event{Action: "click"}, func(e *recordings.Event, _ *cursor) (any, error) {
			if i > 0 {
				*e = recordings.Event{}
			}
			return nil, nil
		})
		require.NoError(t, err)
	}
	f.call("alice", p+"/release", lease, "{}", 204)
	rec := decodeResponse[recordings.Snapshot](t, f.call("alice", p+"/recording?recording_id="+start.ID, "", "", 200))
	require.Len(t, rec.Events, 1)
	require.Equal(t, "stopped", rec.State)
}

func TestRecordingExpiresWithoutClientDisconnect(t *testing.T) { // [REQ:DVC-P0-024]
	f := newFixture(t)
	lease := f.claim().LeaseID
	p := "/" + fixtureID
	f.call("alice", p+"/recording/start", lease, "{}", 200)
	f.call("alice", p+"/input", lease, touch, 200)
	owner, _ := operator.Authorize(scoped(httptest.NewRequest("GET", Path, nil), "alice"))
	key := recordingKey{owner, fixtureID}
	v, ok := f.recordings.active.Load(key)
	require.True(t, ok)
	c := v.(*cursor)
	c.mu.Lock()
	c.expires = time.Now().Add(-time.Second)
	c.deadline.Reset(0)
	c.mu.Unlock()
	require.Eventually(t, func() bool { _, ok := f.recordings.active.Load(key); return !ok }, time.Second, time.Millisecond)
	first := f.call("alice", p+"/recording", "", "", 200)
	rec := decodeResponse[recordings.Snapshot](t, first)
	require.True(t, rec.Interrupted)
	require.Equal(t, "stopped", rec.State)
	require.Len(t, rec.Events, 1)
	require.Equal(t, rec.Events[0].At, rec.StoppedAt)
	f.call("alice", p+"/release", lease, "{}", 204)
	require.JSONEq(t, first.Body.String(), f.call("alice", p+"/recording", "", "", 200).Body.String())
}

func TestDesktopPortalCannotFallBackToSnapshotPolling(t *testing.T) {
	target := control.DeviceTarget{Kind: "desktop", CanObserve: true}
	require.Equal(t, []string{"frame-stream", "frame"}, desktopView(target).Capabilities)
	target.DesktopPortal = true
	require.Equal(t, []string{"frame-stream"}, desktopView(target).Capabilities)
	reply := httptest.NewRecorder()
	refuse(reply, control.ErrDesktopSharingDeclined)
	require.Equal(t, http.StatusConflict, reply.Code)
	require.Contains(t, reply.Body.String(), "desktop_sharing_declined")
}

// The operator may ask Studio to wake and unlock their own physical device.
// The control service still decides: an emulator has no saved unlock route.
func TestReadyIsOfferedToTheOperatorAndRefusedWhereItCannotApply(t *testing.T) { // [REQ:DVC-P0-034]
	f := newFixture(t)
	surface := decodeResponse[Surface](t, f.call("alice", "/"+fixtureID, "", "", 200))
	require.False(t, surface.CanPrepare)
	refused := decodeResponse[map[string]string](t, f.call("alice", "/"+fixtureID+"/ready", "", "{}", 409))
	require.Equal(t, "unsupported", refused["code"])
	f.call("alice", "/"+fixtureID+"/ready", "", `{"pin":"1234"}`, 400)
	f.call("alice", "/missing/ready", "", "{}", 404)
	f.call("", "/"+fixtureID+"/ready", "", "{}", 403)
}

func TestUnlockSetupIsOwnerOnlyAndNamesWhyALockedDeviceStayedLocked(t *testing.T) { // [REQ:DVC-P0-035]
	f := newFixture(t)
	for _, body := range []string{"", `{"method":"pin","secret":"2580"}`} {
		refused := decodeResponse[map[string]string](t, f.call("alice", "/"+fixtureID+"/unlock", "", body, 409))
		require.Equal(t, "unsupported", refused["code"])
		f.call("", "/"+fixtureID+"/unlock", "", body, 403)
	}
	f.call("alice", "/"+fixtureID+"/unlock", "", `{"method":"pin","secret":"2580","show":true}`, 400)
	f.call("alice", "/missing/unlock", "", `{"method":"pin","secret":"2580"}`, 404)
	for code, err := range map[string]error{"unlock_required": control.ErrDeviceTargetLocked, "unlock_rejected": control.ErrDeviceTargetUnlockRejected, "unavailable": control.ErrDeviceTargetUnavailable} {
		recorder := httptest.NewRecorder()
		refuse(recorder, fmt.Errorf("prepare: %w", err))
		require.Equal(t, code, decodeResponse[map[string]string](t, recorder)["code"])
		require.NotContains(t, recorder.Body.String(), "2580")
	}
}

func TestLockIsOwnerOnlyAndRefusedWhereItCannotApply(t *testing.T) { // [REQ:DVC-P0-036]
	f := newFixture(t)
	for _, body := range []string{"{}", `{"restore":true}`} {
		refused := decodeResponse[map[string]string](t, f.call("alice", "/"+fixtureID+"/lock", "", body, 409))
		require.Equal(t, "unsupported", refused["code"])
		f.call("", "/"+fixtureID+"/lock", "", body, 403)
	}
	f.call("alice", "/"+fixtureID+"/lock", "", `{"restore":"yes"}`, 400)
	f.call("alice", "/missing/lock", "", "{}", 404)
}

func TestMaintenanceReleasesStreamWithoutCancellingTheControlTurn(t *testing.T) {
	closing := make(chan struct{})
	parent := lifecycle.WithClosing(t.Context(), closing)
	q := request{Request: httptest.NewRequestWithContext(parent, http.MethodGet, "/", nil)}
	wait := stream(func(_ *service, _ http.ResponseWriter, viewer request) (any, error) {
		close(closing)
		select {
		case <-viewer.Context().Done():
			return nil, viewer.Context().Err()
		case <-time.After(time.Second):
			t.Fatal("stream held maintenance open")
			return nil, nil
		}
	})
	_, err := wait(nil, httptest.NewRecorder(), q)
	require.ErrorIs(t, err, context.Canceled)
	require.NoError(t, q.Context().Err())
}
