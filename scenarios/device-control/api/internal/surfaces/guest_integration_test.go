package surfaces

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/surfaceactivity"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/handlers/deviceworkspace"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidvideo"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/workbench"
)

// The owner inventory in this opt-in test is a synthetic phone. Guest
// transports, images, inputs, recorder, workbench and turn fences are real.
func TestStudioAgainstIsolatedAndroid(t *testing.T) {
	sdk, resource := os.Getenv("DEVICE_CONTROL_TEST_ANDROID_SDK_ROOT"), os.Getenv("DEVICE_CONTROL_TEST_ANDROID_SDK_CLI")
	if sdk == "" || resource == "" {
		t.Skip("requires explicit Android SDK and resource CLI")
	}
	first, other := uuid.NewString(), uuid.NewString()
	expiry := time.Now().Add(time.Hour).Unix()
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Token string `json:"token"`
		}
		if r.URL.Path != provenance.VerifyPath || json.NewDecoder(r.Body).Decode(&req) != nil || (req.Token != first && req.Token != other) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(cliutil.VerifyResult{Valid: true, RunStatus: "running", Claims: &cliutil.VerifiedClaims{RunID: req.Token, Subject: "fixture-owner", ExpiresAt: expiry}})
	}))
	defer am.Close()
	runStudioGuestJourney(t, sdk, resource, am.URL, first, first, other)
}

// runStudioGuestJourney also accepts two independent ordinary identities
// from a disposable Agent Manager. Credentials stay in memory.
func runStudioGuestJourney(t *testing.T, sdk, resource, authority, runID, first, other string) {
	t.Helper()
	root := t.TempDir()
	for k, v := range map[string]string{
		"HOME": root, "TMPDIR": root, "JAVA_HOME": filepath.Join(sdk, "toolchains/jdk-17"),
		"PATH":             filepath.Dir(resource) + ":" + filepath.Join(sdk, "platform-tools") + ":" + filepath.Join(sdk, "toolchains/jdk-17/bin") + ":/usr/bin:/bin",
		"ANDROID_SDK_ROOT": sdk, "ANDROID_AVD_HOME": filepath.Join(root, "avd"), "ANDROID_EMULATOR_HOME": filepath.Join(root, ".android"),
		"ADB_LOCAL_TRANSPORT_MAX_PORT": "5553", "ANDROID_EMULATOR_CONSOLE_PORT": "5680",
	} {
		t.Setenv(k, v)
	}
	a := deviceworkspace.AgentManagerAuthority(func(context.Context) (string, error) { return authority, nil })
	defer a.Close()
	f := newFixture(t)
	f.guests = a.Guests()
	f.status = a.DeviceTargetGrantActive
	deviceworkspace.AgentModule(f.native, a).Mount(f.router)
	_, err := f.db.Exec(workbench.Schema())
	require.NoError(t, err)
	targets := NativeTargets{Primary: f.native, Viewers: f.viewers, Guests: f.guests}
	workbench.Module(f.db, targets, nil, authn.Config{}).Mount(f.router)
	owner := func(user string) string {
		key, ok := operator.Authorize(scoped(httptest.NewRequest("GET", Path, nil), user))
		require.True(t, ok)
		return key
	}
	inventory := decodeResponse[struct {
		Guest deviceworkspace.GuestAvailability `json:"android_guest"`
	}](t, f.call("alice", "", "", "", 200))
	require.True(t, inventory.Guest.Available, inventory.Guest.Reason)
	start := func() Surface {
		t.Helper()
		before := time.Now()
		key := uuid.NewString()
		begin := func() string {
			r := scoped(httptest.NewRequest("POST", Path+"/emulators", nil), "alice")
			r.Header.Set("Idempotency-Key", key)
			w := httptest.NewRecorder()
			f.router.ServeHTTP(w, r)
			require.Equal(t, 200, w.Code)
			return decodeResponse[struct{ ID string }](t, w).ID
		}
		boot := begin()
		require.NotEmpty(t, boot)
		require.Equal(t, boot, begin())
		f.call("bob", "/emulators/"+boot, "", "", 404)
		type receipt struct {
			State, Code string
			Target      Surface
		}
		var b receipt
		deadline := time.Now().Add(150 * time.Second)
		for {
			b = decodeResponse[receipt](t, f.call("alice", "/emulators/"+boot, "", "", 200))
			if b.State != "starting" || time.Now().After(deadline) {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		require.Equal(t, "ready", b.State, b.Code)
		target := b.Target
		require.True(t, target.Isolated)
		require.Equal(t, "idle", target.Driver)
		require.Contains(t, target.Capabilities, "frame-stream")
		require.Contains(t, target.Capabilities, "h264-stream")
		require.Contains(t, target.Capabilities, "controller")
		require.NotNil(t, target.ControllerProfile)
		require.Empty(t, target.ControllerProfile.Axes)
		require.NotContains(t, target.Capabilities, "history")
		require.Equal(t, target.ID, target.Device.ID)
		require.Empty(t, target.Device.Endpoint)
		require.NotEmpty(t, target.ID)
		t.Logf("clean Android ready in %s", time.Since(before).Round(time.Millisecond))
		controller, ok := targets.NativeController(owner("alice"), target.ID)
		require.True(t, ok)
		guestController, ok := targets.GuestController(owner("alice"), target.ID)
		require.True(t, ok)
		require.Same(t, controller, guestController)
		_, ok = targets.GuestController(owner("bob"), target.ID)
		require.False(t, ok)
		_, ok = targets.NativeController(owner("bob"), target.ID)
		require.False(t, ok)
		f.call("bob", "/"+target.ID, "", "", 404)
		require.NotContains(t, f.call("bob", "", "", "", 200).Body.String(), target.ID)
		require.Contains(t, f.call("alice", "", "", "", 200).Body.String(), target.ID)
		return target
	}
	closeGuest := func(id string) {
		t.Helper()
		before := time.Now()
		f.call("alice", "/"+id+"/close", "", "{}", 204)
		_, ok := targets.NativeController(owner("alice"), id)
		require.False(t, ok)
		f.call("alice", "/"+id, "", "", 404)
		profiles, err := filepath.Glob(filepath.Join(root, "agent-avd-*"))
		require.NoError(t, err)
		require.Empty(t, profiles)
		t.Logf("guest profile retired in %s", time.Since(before).Round(time.Millisecond))
	}

	firstGuest := start()
	path := "/" + firstGuest.ID
	f.measureFirstVideo(path)
	claim := decodeResponse[Surface](t, f.call("alice", path+"/claim", "", "{}", 200))
	lease := claim.LeaseID
	f.call("alice", path+"/close", "", "{}", 409)
	key := `{"type":"key","key":"KEYCODE_HOME"}`
	// A cold AOSP launcher can be rendering its startup animation after
	// reporting boot completion. Wait for a stable baseline before recording.
	f.call("alice", path+"/input", lease, key, 200)
	idle, err := png.Decode(f.call("alice", path+"/frame", "", "", 200).Body)
	require.NoError(t, err)
	quietSince := time.Now()
	readyBy := quietSince.Add(15 * time.Second)
	for time.Since(quietSince) < 2*time.Second {
		require.True(t, time.Now().Before(readyBy), "launcher did not settle")
		time.Sleep(250 * time.Millisecond)
		next, err := png.Decode(f.call("alice", path+"/frame", "", "", 200).Body)
		require.NoError(t, err)
		if pixelChange(idle, next) > .02 {
			quietSince = time.Now()
		}
		idle = next
	}
	f.call("alice", path+"/recording/start", lease, "{}", 200)
	before := time.Now()
	f.call("alice", path+"/input", lease, key, 200)
	t.Logf("Home acknowledged in %s", time.Since(before).Round(time.Millisecond))
	before = time.Now()
	screen, err := png.Decode(f.call("alice", path+"/frame", "", "", 200).Body)
	require.NoError(t, err)
	w, h := screen.Bounds().Dx(), screen.Bounds().Dy()
	t.Logf("native PNG %dx%d in %s", w, h, time.Since(before).Round(time.Millisecond))
	swipe := fmt.Sprintf(`{"type":"swipe","x":%d,"y":%d,"x2":%d,"y2":%d,"width":%d,"height":%d,"duration_ms":250}`, w/2, h*3/4, w/2, h/4, w, h)
	f.measureMirror(path, lease, swipe)
	// Wait for the app drawer to settle before testing the controller. Comparing
	// two intermediate swipe frames could falsely prove BACK was delivered.
	drawer, err := png.Decode(f.call("alice", path+"/frame", "", "", 200).Body)
	require.NoError(t, err)
	settle := time.Now().Add(5 * time.Second)
	for {
		next, err := png.Decode(f.call("alice", path+"/frame", "", "", 200).Body)
		require.NoError(t, err)
		if pixelChange(drawer, next) < .02 && pixelChange(screen, next) > .08 {
			drawer = next
			break
		}
		require.True(t, time.Now().Before(settle), "app drawer did not settle")
		drawer = next
	}
	f.call("alice", path+"/input", lease, `{"type":"controller","buttons":["unknown"],"duration_ms":80}`, 400)
	before = time.Now()
	held := decodeResponse[control.ControllerStateResult](t, f.call("alice", path+"/input", lease, `{"type":"controller","buttons":["BACK"],"duration_ms":80}`, 200))
	require.True(t, held.ReleaseOK)
	f.call("alice", path+"/input", lease, `{"type":"clear"}`, 200)
	for {
		home, err := png.Decode(f.call("alice", path+"/frame", "", "", 200).Body)
		require.NoError(t, err)
		if changed := pixelChange(drawer, home); changed > .08 {
			t.Logf("controller BACK released and changed %.0f%% of sampled pixels in %s", changed*100, time.Since(before).Round(time.Millisecond))
			break
		}
		require.Less(t, time.Since(before), 5*time.Second, "controller BACK did not dismiss the app drawer")
	}
	recorded := decodeResponse[recordings.Snapshot](t, f.call("alice", path+"/recording/stop", lease, "{}", 200))
	require.Len(t, recorded.Events, 3)
	require.Equal(t, "KEYCODE_HOME", recorded.Events[0].Key)
	require.Equal(t, "swipe", recorded.Events[1].Action)
	require.Equal(t, "controller", recorded.Events[2].Action)
	require.Equal(t, []string{"BACK"}, recorded.Events[2].Buttons)
	require.Equal(t, 80, recorded.Events[2].DurationMS)
	f.verifyGuestTurn(firstGuest, claim, runID, first, other)
	// A viewer joining an idle launcher must not need to send another
	// input to make its first picture decodable.
	f.measureFirstVideo(path)
	f.measureMirror(path, "", "")
	closeGuest(firstGuest.ID)
	f.call("alice", path+"/recording?recording_id="+recorded.ID, "", "", 200)
	second := start()
	require.NotEqual(t, firstGuest.ID, second.ID)
	f.replayGuest(recorded, second.ID)
	closeGuest(second.ID)
}

func (f *fixture) verifyGuestTurn(target, human Surface, run, first, other string) {
	t := f.t
	agent := func(user, action, epoch string, code int, payload ...string) *httptest.ResponseRecorder {
		t.Helper()
		method := "POST"
		if action == "frame" {
			method = "GET"
		}
		r := httptest.NewRequest(method, deviceworkspace.Path+"/"+target.ID+"/agent/"+action, strings.NewReader(strings.Join(payload, "")))
		r.Header.Set(cliutil.HeaderAgentIdentityToken, user)
		if epoch != "" {
			r.Header.Set(deviceworkspace.ControlHeader, epoch)
		}
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, r)
		require.Equal(t, code, w.Code)
		return w
	}
	pending := agent(first, "attach", "", 403).Body.String()
	require.Contains(t, pending, "owner_approval_pending")
	require.Contains(t, pending, run)
	p := "/" + target.ID
	state := decodeResponse[Surface](t, f.call("alice", p, "", "", 200))
	require.Contains(t, state.Capabilities, "share")
	require.NotNil(t, state.Pending)
	require.Equal(t, run, state.Pending.RunID)
	agent(other, "attach", "", 403)
	body := fmt.Sprintf(`{"control_id":%q,"request_id":%q}`, human.ControlID, state.Pending.ID)
	f.call("bob", p+"/share", human.LeaseID, body, 404)
	f.call("alice", p+"/share", uuid.NewString(), body, 409)
	granted := decodeResponse[Surface](t, f.call("alice", p+"/share", human.LeaseID, body, 200))
	require.Equal(t, run, granted.AgentRunID)
	agent(other, "attach", "", 403)
	attached := decodeResponse[control.DeviceTarget](t, agent(first, "attach", "", 200))
	require.Equal(t, granted.ControlID, attached.ControlID)
	agent(other, "frame", granted.ControlID, 403)
	agent(other, "release", granted.ControlID, 403)
	frame, err := png.DecodeConfig(agent(first, "frame", granted.ControlID, 200).Body)
	require.NoError(t, err)
	t.Log("second run could not replace request, attach, read a frame or release the approved turn")
	f.call("bob", p+"/activity", "", "", 404)
	// A real HTTP connection exercises flushes, a split client read and EOF
	// through the Studio router under the same owner as this approved guest.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.router.ServeHTTP(w, scoped(r, "alice"))
	}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 15 * time.Second
	resp, err := client.Get(server.URL + Path + p + "/activity")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	stream := bufio.NewReaderSize(resp.Body, 16)
	initial, err := stream.ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "\n", initial)
	read := func(want surfaceactivity.Event) {
		t.Helper()
		line, err := stream.ReadBytes('\n')
		require.NoError(t, err)
		event, ok := surfaceactivity.Decode(line)
		require.True(t, ok)
		require.Equal(t, want, event)
	}
	agent(other, "input", granted.ControlID, http.StatusForbidden, `{"kind":"back"}`)
	x, y, end := frame.Width/2, frame.Height*3/4, frame.Height/4
	start := time.Now()
	agent(first, "input", granted.ControlID, http.StatusNoContent, fmt.Sprintf(`{"kind":"swipe","x":%d,"y":%d,"end_x":%d,"end_y":%d,"width":%d,"height":%d,"duration_ms":250}`, x, y, x, end, frame.Width, frame.Height))
	ack := time.Now()
	read(surfaceactivity.Event{Kind: surfaceactivity.Swipe, At: &surfaceactivity.Point{X: x, Y: y}, To: &surfaceactivity.Point{X: x, Y: end}, Size: &surfaceactivity.Size{Width: frame.Width, Height: frame.Height}})
	t.Logf("approved 250 ms guest swipe acknowledged in %v, matching live contact read %v after acknowledgement", ack.Sub(start), time.Since(ack))
	agent(first, "input", granted.ControlID, http.StatusNoContent, `{"kind":"home"}`)
	read(surfaceactivity.Event{Kind: surfaceactivity.Key})

	f.call("alice", p+"/claim", human.LeaseID, "{}", 409)
	reclaimed := decodeResponse[Surface](t, f.call("alice", p+"/take-control", "", fmt.Sprintf(`{"control_id":%q}`, granted.ControlID), 200))
	require.Equal(t, run, reclaimed.ReturnToRunID)
	tail, err := io.ReadAll(stream)
	require.NoError(t, err)
	require.Empty(t, tail, "activity must end when the person takes over")
	t.Log("the activity stream omitted the refused run and closed with no queued events on takeover")
	resumed := decodeResponse[Surface](t, f.call("alice", p+"/return", reclaimed.LeaseID, fmt.Sprintf(`{"control_id":%q,"run_id":%q}`, reclaimed.ControlID, run), 200))
	require.NotEqual(t, granted.ControlID, resumed.ControlID)
	agent(first, "frame", granted.ControlID, 409)
	agent(first, "release", resumed.ControlID, 204)
	require.Equal(t, "idle", decodeResponse[Surface](t, f.call("alice", p, "", "", 200)).Driver)
	t.Log("owner approved exact run, took control, returned control and kept the guest after agent release")
}

type frameProbe struct {
	*httptest.ResponseRecorder
	samples chan framedImage
	avc     bool
}
type framedImage struct {
	data     []byte
	observed time.Time
}

func (w *frameProbe) Flush() {
	b := w.Body.Bytes()
	header := 12
	if w.avc {
		header = 21
	}
	if len(b) > header && int(binary.BigEndian.Uint32(b[:4])) == len(b)-header {
		if !w.avc {
			b = b[header:]
		}
		select {
		case w.samples <- framedImage{bytes.Clone(b), time.Now()}:
		default:
		}
	}
	w.Body.Reset()
}

// Each new viewer must receive a complete, independently decodable access
// unit before anyone sends input, including after an idle handoff.
func (f *fixture) measureFirstVideo(path string) {
	t := f.t
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	probe := &frameProbe{ResponseRecorder: httptest.NewRecorder(), samples: make(chan framedImage, 1), avc: true}
	done := make(chan struct{})
	req := scoped(httptest.NewRequestWithContext(ctx, "GET", Path+path+"/h264-stream", nil), "alice")
	start := time.Now()
	go func() { defer close(done); f.router.ServeHTTP(probe, req) }()
	defer func() { cancel(); <-done }()
	select {
	case <-ctx.Done():
		t.Fatal("no first AVC picture on an idle guest")
	case <-done:
		t.Fatalf("AVC stopped at startup, HTTP %d", probe.Code)
	case frame := <-probe.samples:
		require.Equal(t, byte(1), frame.data[4], "must begin at a keyframe")
		require.Positive(t, binary.BigEndian.Uint32(frame.data[13:17]))
		require.Positive(t, binary.BigEndian.Uint32(frame.data[17:21]))
		reader := androidvideo.NewAnnexBReader(bytes.NewReader(frame.data[21:]), 8<<20)
		seen := map[byte]bool{}
		for {
			unit, err := reader.Next()
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
			require.NotEmpty(t, unit)
			seen[unit[0]&31] = true
		}
		require.True(t, seen[7] && seen[8] && seen[5], "missing SPS, PPS or IDR")
		t.Logf("AVC keyframe with codec parameters in %s", frame.observed.Sub(start).Round(time.Millisecond))
	}
}

func (f *fixture) measureMirror(path, lease, swipe string) {
	t := f.t
	ctx, cancel := context.WithTimeout(t.Context(), 18*time.Second)
	probe := &frameProbe{ResponseRecorder: httptest.NewRecorder(), samples: make(chan framedImage, 16)}
	done := make(chan struct{})
	req := scoped(httptest.NewRequestWithContext(ctx, "GET", Path+path+"/frame-stream", nil), "alice")
	before := time.Now()
	go func() { defer close(done); f.router.ServeHTTP(probe, req) }()
	defer func() { cancel(); <-done }()
	read := func() (image.Image, time.Time) {
		select {
		case <-done:
			t.Fatalf("JPEG stream stopped, HTTP %d", probe.Code)
		case frame := <-probe.samples:
			img, err := jpeg.Decode(bytes.NewReader(frame.data))
			require.NoError(t, err)
			return img, frame.observed
		case <-ctx.Done():
			t.Fatal("no visible change within the stream deadline")
		}
		panic("unreachable")
	}
	baseline, initial := read()
	if swipe == "" {
		t.Logf("idle mirror reconnected in %s", initial.Sub(before).Round(time.Millisecond))
		return
	}
	t.Logf("first mirror frame in %s", initial.Sub(before).Round(time.Millisecond))
	start := time.Now()
	f.call("alice", path+"/input", lease, swipe, 200)
	ack := time.Since(start)
	for {
		next, seen := read()
		if seen.Before(start) {
			continue
		}
		if changed := pixelChange(baseline, next); changed >= 0.08 {
			t.Logf("250ms swipe acknowledged in %s, first visible change in %s (%.0f%% of sampled pixels)", ack.Round(time.Millisecond), seen.Sub(start).Round(time.Millisecond), changed*100)
			break
		}
	}
}

func pixelChange(before, after image.Image) float64 {
	changed, total := 0, 0
	for y := 0; y < before.Bounds().Dy(); y += 4 {
		for x := 0; x < before.Bounds().Dx(); x += 4 {
			b, _, _, _ := before.At(x, y).RGBA()
			a, _, _, _ := after.At(x, y).RGBA()
			if a+7700 < b || b+7700 < a {
				changed++
			}
			total++
		}
	}
	return float64(changed) / float64(total)
}

func (f *fixture) replayGuest(rec recordings.Snapshot, id string) {
	t := f.t
	send := func(path, body string) []byte {
		t.Helper()
		req := scoped(httptest.NewRequest("POST", "/api/v1/workbench/programs"+path, strings.NewReader(body)), "alice")
		out := httptest.NewRecorder()
		f.router.ServeHTTP(out, req)
		require.Equal(t, 200, out.Code, out.Body.String())
		return out.Body.Bytes()
	}
	key, gesture := rec.Events[0], rec.Events[1]
	action := fmt.Sprintf(`{"width":%d,"height":%d,"start_x":%f,"start_y":%f,"end_x":%f,"end_y":%f,"duration_ms":%d}`,
		gesture.Width, gesture.Height, float64(*gesture.X)/float64(gesture.Width), float64(*gesture.Y)/float64(gesture.Height), float64(*gesture.X2)/float64(gesture.Width), float64(*gesture.Y2)/float64(gesture.Height), gesture.DurationMS)
	controller := rec.Events[2]
	hold, err := json.Marshal(map[string]any{"buttons": controller.Buttons, "duration_ms": controller.DurationMS})
	require.NoError(t, err)
	draft := fmt.Sprintf(`{"kind":"device","name":"Launcher","device_id":%q,"recording_id":%q,"definition":{"steps":[{"id":"home","kind":"key","target":%q,"timeout_ms":10000},{"id":"swipe","kind":"swipe","timeout_ms":10000,"arguments":%s},{"id":"hold","kind":"controller","timeout_ms":12000,"arguments":%s}]}}`, rec.DeviceID, rec.ID, key.Key, action, hold)
	var saved struct{ ID string }
	require.NoError(t, json.Unmarshal(send("", draft), &saved))
	var review struct{ Approval json.RawMessage }
	data := send("/"+saved.ID+"/review", fmt.Sprintf(`{"device_id":%q,"version":1,"inputs":{}}`, id))
	require.NoError(t, json.Unmarshal(data, &review))
	require.NotEmpty(t, review.Approval, string(data))
	start := time.Now()
	result := send("/"+saved.ID+"/run", fmt.Sprintf(`{"device_id":%q,"version":1,"inputs":{},"confirmed":true,"approval":%s}`, id, review.Approval))
	var out struct{ Status string }
	require.NoError(t, json.Unmarshal(result, &out))
	require.Equal(t, "passed", out.Status, string(result))
	t.Logf("reviewed replay of key, swipe and controller hold passed on a fresh guest in %s", time.Since(start).Round(time.Millisecond))
}
