package browsertargets

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

type fakeChromeSharing struct {
	owner     string
	invite    ChromeInvite
	err       error
	targets   []Target
	frame     ChromeFrame
	frames    []ChromeFrame
	frameCall int
	frameErr  error
	input     InputEvent
	lease     string
}

func (f *fakeChromeSharing) Invite(owner string) (ChromeInvite, error) {
	f.owner = owner
	return f.invite, f.err
}

func (f *fakeChromeSharing) List(string) []Target { return f.targets }

func (f *fakeChromeSharing) State(_, id string) (Target, bool) {
	for _, target := range f.targets {
		if target.ID.String() == id {
			return target, true
		}
	}
	return Target{}, false
}

func (f *fakeChromeSharing) Frame(context.Context, string, string) (ChromeFrame, error) {
	if f.frameErr != nil {
		return ChromeFrame{}, f.frameErr
	}
	if f.frameCall < len(f.frames) {
		frame := f.frames[f.frameCall]
		f.frameCall++
		return frame, nil
	}
	return f.frame, nil
}

func (f *fakeChromeSharing) Claim(_, _, token string) (Target, error) {
	if len(f.targets) == 0 {
		return Target{}, ErrNotFound
	}
	target := f.targets[0]
	target.LeaseID = token
	return target, nil
}

func (f *fakeChromeSharing) Release(_, _, _ string) error { return nil }

func (f *fakeChromeSharing) Input(_ context.Context, _, _, token string, event InputEvent) error {
	f.input, f.lease = event, token
	return nil
}

func (f *fakeChromeSharing) NavigationHistory(_ context.Context, _, _, token string) (*driver.NavigationHistory, error) {
	f.lease = token
	return &driver.NavigationHistory{Entries: []driver.NavigationEntry{{ID: "7"}, {ID: "8"}}, CurrentIndex: 1}, nil
}

func (f *fakeChromeSharing) Navigate(_ context.Context, _, _, token string, destination NavigationRequest) (string, error) {
	f.lease = token
	if destination.Operation == driver.HistoryTraverse && destination.EntryID == "7" {
		return "https://example.test/earlier", nil
	}
	return destination.URL, nil
}

var chromeShareID = uuid.MustParse("11111111-2222-3333-4444-555555555555")

func chromeShare() Target {
	return Target{Provider: "chrome", ID: chromeShareID, Name: "Google Chrome", Availability: "ready", Driver: "idle"}
}

// The remote owner mints an owner-scoped studio invite through the browser
// target gateway. The owner key is taken from the gateway header, so the
// resulting tab lease matches the same owner partition as every target.
func TestPrivateChromeInviteIsOwnerScoped(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	expires := time.Now().Add(5 * time.Minute).UTC()
	chrome := &fakeChromeSharing{invite: ChromeInvite{ID: "studio-1", Origin: "http://127.0.0.1:16465", Code: "studio-code", Expires: expires}}
	router := PrivateHandler(svc, chrome)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/targets/chrome", nil)
	req.Header.Set(OwnerHeader, ownerA)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, ownerA, chrome.owner)
	require.JSONEq(t, `{"id":"studio-1","bridge_origin":"http://127.0.0.1:16465","pairing_code":"studio-code","expires_at":"`+expires.Format(time.RFC3339Nano)+`"}`, res.Body.String())
}

func TestPrivateChromeInviteRequiresOwner(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	chrome := &fakeChromeSharing{invite: ChromeInvite{ID: "studio-1"}}
	router := PrivateHandler(svc, chrome)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/targets/chrome", nil)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	require.Equal(t, http.StatusBadRequest, res.Code)
	require.Empty(t, chrome.owner)
}

func TestPrivateChromeInviteUnavailable(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	router := PrivateHandler(svc, &fakeChromeSharing{err: ErrUnavailable})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/targets/chrome", nil)
	req.Header.Set(OwnerHeader, ownerA)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)

	require.Equal(t, http.StatusServiceUnavailable, res.Code, res.Body.String())
}

// The owner's shared Chrome tab is a browser target: Web Console's own pane
// lists, streams and drives it with no agent run.
func TestPrivateChromeTargetIsServedAsABrowserTarget(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	chrome := &fakeChromeSharing{targets: []Target{chromeShare()},
		frame: ChromeFrame{JPEG: []byte{0xff, 0xd8, 0xff, 0xd9}, Width: 390, Height: 844, Revision: "doc-1/390/844"}}
	router := PrivateHandler(svc, chrome)

	list := httptest.NewRecorder()
	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/browser/targets", nil)
	listReq.Header.Set(OwnerHeader, ownerA)
	router.ServeHTTP(list, listReq)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	require.Contains(t, list.Body.String(), `"provider":"chrome"`)

	state := httptest.NewRecorder()
	stateReq := httptest.NewRequest(http.MethodGet, "/api/v1/browser/targets/"+chromeShareID.String()+"/state", nil)
	stateReq.Header.Set(OwnerHeader, ownerA)
	router.ServeHTTP(state, stateReq)
	require.Equal(t, http.StatusOK, state.Code, state.Body.String())
	require.Contains(t, state.Body.String(), `"name":"Google Chrome"`)

	frame := httptest.NewRecorder()
	frameReq := httptest.NewRequest(http.MethodGet, "/api/v1/browser/targets/"+chromeShareID.String()+"/frame", nil)
	frameReq.Header.Set(OwnerHeader, ownerA)
	router.ServeHTTP(frame, frameReq)
	require.Equal(t, http.StatusOK, frame.Code)
	require.Equal(t, "image/jpeg", frame.Header().Get("Content-Type"))
	require.Equal(t, "390", frame.Header().Get("X-Browser-Frame-Width"))
	tag := frame.Header().Get("ETag")
	require.NotEmpty(t, tag)

	// A repeat read of an unchanged frame answers 304 with the same tag, so the
	// gateway confirms "unchanged" instead of treating it as a provider failure.
	unchanged := httptest.NewRecorder()
	unchangedReq := httptest.NewRequest(http.MethodGet, "/api/v1/browser/targets/"+chromeShareID.String()+"/frame", nil)
	unchangedReq.Header.Set(OwnerHeader, ownerA)
	unchangedReq.Header.Set("If-None-Match", tag)
	router.ServeHTTP(unchanged, unchangedReq)
	require.Equal(t, http.StatusNotModified, unchanged.Code)
	require.Equal(t, tag, unchanged.Header().Get("ETag"))

	for _, tc := range []struct{ method, action, body, want string }{
		{"GET", "navigation-history", "", `"currentIndex":1`},
		{"POST", "navigate", `{"operation":"traverse","entryId":"7"}`, "https://example.test/earlier"},
	} {
		chrome.lease = ""
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "/api/v1/browser/targets/"+chromeShareID.String()+"/"+tc.action, strings.NewReader(tc.body))
		req.Header.Set(OwnerHeader, ownerA)
		req.Header.Set(LeaseHeader, "history-turn")
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Contains(t, rec.Body.String(), tc.want)
		require.Equal(t, "history-turn", chrome.lease)
	}

	input := httptest.NewRecorder()
	inputReq := httptest.NewRequest(http.MethodPost, "/api/v1/browser/targets/"+chromeShareID.String()+"/input",
		strings.NewReader(`{"type":"pointer","action":"click","x":10,"y":20,"button":"left","expected_viewport_width":390,"expected_viewport_height":844}`))
	inputReq.Header.Set(OwnerHeader, ownerA)
	inputReq.Header.Set(LeaseHeader, "lease-1")
	router.ServeHTTP(input, inputReq)
	require.Equal(t, http.StatusOK, input.Code, input.Body.String())
	require.Equal(t, "pointer", chrome.input.Type)
	require.Equal(t, "lease-1", chrome.lease)
}

// A shared Chrome tab streams on the same octet-stream contract as a managed
// browser, so Web Console's live viewer keeps its single streaming path for
// every target instead of falling back to polling and a failing stream probe.
// It must deliver every rendered change even when the document (and so the
// frame revision) is unchanged, or a mid-load frame would freeze the viewer.
func TestPrivateChromeTargetServesTheManagedFrameStream(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	first := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x11, 0xff, 0xd9}
	second := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x22, 0xff, 0xd9}
	chrome := &fakeChromeSharing{targets: []Target{chromeShare()},
		frames: []ChromeFrame{
			// Same document revision, different pixels: a progressive load.
			{JPEG: first, Width: 390, Height: 844, Revision: "doc-1/390/844"},
			{JPEG: second, Width: 390, Height: 844, Revision: "doc-1/390/844"},
		},
		frame: ChromeFrame{JPEG: second, Width: 390, Height: 844, Revision: "doc-1/390/844"}}
	server := httptest.NewServer(PrivateHandler(svc, chrome))
	defer server.Close()

	req, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/browser/targets/"+chromeShareID.String()+"/frame-stream", nil)
	require.NoError(t, err)
	req.Header.Set(OwnerHeader, ownerA)
	response, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, "application/octet-stream", response.Header.Get("Content-Type"))

	readFrame := func() []byte {
		t.Helper()
		header := make([]byte, 12)
		_, err := io.ReadFull(response.Body, header)
		require.NoError(t, err)
		length := binary.BigEndian.Uint32(header[0:4])
		require.Equal(t, uint32(390), binary.BigEndian.Uint32(header[4:8]))
		require.Equal(t, uint32(844), binary.BigEndian.Uint32(header[8:12]))
		payload := make([]byte, length)
		_, err = io.ReadFull(response.Body, payload)
		require.NoError(t, err)
		return payload
	}
	require.Equal(t, first, readFrame())
	require.Equal(t, second, readFrame())
}

type interruptedChrome struct {
	*fakeChromeSharing
	remaining int
	calls     int
	failure   error
}

func (c *interruptedChrome) Frame(context.Context, string, string) (ChromeFrame, error) {
	c.calls++
	if c.calls <= c.remaining {
		return ChromeFrame{JPEG: []byte{1, 2}, Width: 1, Height: 1}, nil
	}
	return ChromeFrame{}, c.failure
}

func TestChromeStreamStopsOnPrivacyOrDisconnection(t *testing.T) {
	for _, tc := range []struct {
		name           string
		failure        error
		frames, status int
	}{
		{"private", ErrPrivateContent, 0, http.StatusLocked},
		{"offline", ErrOffline, 0, http.StatusConflict},
		{"removed", ErrNotFound, 0, http.StatusNotFound},
		{"private after paint", ErrPrivateContent, 1, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &interruptedChrome{remaining: tc.frames, failure: tc.failure}
			w := httptest.NewRecorder()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			chromeFrameStream(w, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx), c, ownerA, chromeShareID.String())
			require.Equal(t, tc.status, w.Code)
			require.Equal(t, tc.frames+1, c.calls)
			if tc.frames > 0 {
				require.Len(t, w.Body.Bytes(), 14)
			}
		})
	}
}
