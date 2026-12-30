// Package acceptance exercises a dedicated Device Control instance. It never
// opens the operator's default browser or reuses a personal profile.
package acceptance_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
)

type surface struct {
	ID     string `json:"id"`
	Lease  string `json:"lease_id"`
	Driver string `json:"driver"`
	URL    string `json:"url"`
}

type fixture struct {
	t                       *testing.T
	client                  *http.Client
	id, lease, key, address string
	clicks, loads           atomic.Int32
}

func openFixture(t *testing.T) *fixture {
	t.Helper()
	if os.Getenv("DEVICE_CONTROL_SURFACE_PROBE") != "1" {
		t.Skip("requires a dedicated longevity instance")
	}
	require.Equal(t, "device-control@longevity", cliutil.ResolveShadowTarget("device-control"), "refusing to test against a shared or live deployment")
	f := &fixture{t: t, key: uuid.NewString(), client: &http.Client{Transport: localhttp.NewScenarioTransport("device-control", false), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 60 * time.Second}}
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			f.loads.Add(1)
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Cache-Control", "no-store")
			io.WriteString(w, `<!doctype html><title>Release check</title><style>
 html,body,button{width:100%;height:100%;padding:0;margin:0;border:0}
 button{background:#fff;color:#333}button[aria-pressed=true]{background:#142639;color:white}
 </style><button aria-pressed="false" id="change">Toggle</button>
 <script>let n=0;change.onclick=()=>{change.setAttribute('aria-pressed',String(++n%2===1));change.textContent=String(n);fetch('/clicked',{method:'POST'})}</script>`)
		case "/clicked":
			f.clicks.Add(1)
			w.WriteHeader(204)
		default:
			w.WriteHeader(204)
		}
	}))
	t.Cleanup(app.Close)
	f.address = app.URL + "/"
	body := fmt.Sprintf(`{"name":"Private check %s","provider":"managed"}`, f.key)
	opened := f.call("/browser", body, false)
	require.NotEmpty(t, opened.ID)
	require.Equal(t, opened.ID, f.call("/browser", body, false).ID, "a lost open response cannot create a second browser")
	f.id = "/" + opened.ID
	f.claim()
	t.Cleanup(f.client.CloseIdleConnections)
	t.Cleanup(f.release)
	f.call(f.id+"/viewport", `{"width":1024,"height":720}`, true)
	f.call(f.id+"/navigate", fmt.Sprintf(`{"url":%q}`, f.address), true)
	return f
}

func (f *fixture) request(ctx context.Context, path, body string, leased bool) *http.Response {
	f.t.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	req, err := http.NewRequestWithContext(ctx, method, localhttp.BaseURL+"/api/v1/surfaces"+path, bytes.NewBufferString(body))
	require.NoError(f.t, err)
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	if path == "/browser" {
		req.Header.Set("Idempotency-Key", f.key)
	}
	if leased {
		req.Header.Set("X-Surface-Lease", f.lease)
	}
	resp, err := f.client.Do(req)
	require.NoError(f.t, err, "%s %s", method, path)
	return resp
}

func (f *fixture) call(path, body string, leased bool) surface {
	f.t.Helper()
	parent := f.t.Context()
	// Go cancels the test context before cleanup. Keep the release bounded
	// and independent of the completed viewer connection.
	if path == f.id+"/release" {
		parent = context.WithoutCancel(parent)
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	res := f.request(ctx, path, body, leased)
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	require.NoError(f.t, err)
	require.True(f.t, res.StatusCode/100 == 2, "%s returned HTTP %d", path, res.StatusCode)
	var s surface
	if len(raw) != 0 {
		require.NoError(f.t, json.Unmarshal(raw, &s))
	}
	return s
}

func (f *fixture) claim() {
	f.t.Helper()
	f.lease = f.call(f.id+"/claim", "{}", false).Lease
	require.NotEmpty(f.t, f.lease)
}
func (f *fixture) release() {
	f.t.Helper()
	if f.lease == "" {
		return
	}
	f.call(f.id+"/release", "{}", true)
	f.lease = ""
}
func (f *fixture) click(id string) {
	f.t.Helper()
	f.call(f.id+"/input", fmt.Sprintf(`{"type":"pointer","action":"click","input_id":%q,"x":48,"y":48,"expected_viewport_width":1024,"expected_viewport_height":720}`, id), true)
}

func (f *fixture) stream(ctx context.Context) io.ReadCloser {
	f.t.Helper()
	res := f.request(ctx, f.id+"/frame-stream", "", false)
	require.Equal(f.t, http.StatusOK, res.StatusCode)
	return res.Body
}

// waitFrame decodes the actual delivered JPEG. The probe samples a large patch
// outside both the pointer overlay and the button's label. Returning from the
// input endpoint is insufficient evidence that the new state was displayed.
func (f *fixture) waitFrame(stream io.Reader, dark bool) int {
	f.t.Helper()
	total := 0
	for {
		var h [3]uint32
		require.NoError(f.t, binary.Read(stream, binary.BigEndian, &h))
		if h[0] == 0 {
			continue
		}
		require.LessOrEqual(f.t, h[0], uint32(8<<20))
		require.Equal(f.t, uint32(1024), h[1])
		require.Equal(f.t, uint32(720), h[2])
		data := make([]byte, h[0])
		_, err := io.ReadFull(stream, data)
		require.NoError(f.t, err)
		total += len(data) + 12
		im, err := jpeg.Decode(bytes.NewReader(data))
		require.NoError(f.t, err)
		r, g, b, _ := im.At(im.Bounds().Dx()/4, im.Bounds().Dy()/3).RGBA()
		if dark && r+g+b < 60000 || !dark && r+g+b > 165000 {
			return total
		}
	}
}

func TestBrowserStreamLatency(t *testing.T) { // [REQ:DVC-P0-023]
	f := openFixture(t)

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	start := time.Now()
	frames := f.stream(ctx)
	defer frames.Close()
	f.waitFrame(frames, false)
	first := time.Since(start)
	// This spectator holds a second subscription without consuming the body.
	stalled := f.stream(ctx)
	defer stalled.Close()
	var visible, acks []time.Duration
	total := 0
	for i := 1; i <= 40; i++ {
		if i == 21 {
			stalled.Close()
			frames.Close()
			frames = f.stream(ctx)
			defer frames.Close()
			f.waitFrame(frames, false)
		}
		start = time.Now()
		f.click(uuid.NewString())
		acks = append(acks, time.Since(start))
		total += f.waitFrame(frames, i%2 != 0)
		visible = append(visible, time.Since(start))
	}
	require.Eventually(t, func() bool { return f.clicks.Load() == 40 }, 2*time.Second, 10*time.Millisecond)
	require.EqualValues(t, 1, f.loads.Load())
	slices.Sort(visible)
	slices.Sort(acks)
	t.Logf("clicks=%d first_frame=%v response_p95=%v decoded_p50=%v decoded_p95=%v max=%v bytes=%d", len(visible), first, acks[37], visible[19], visible[37], visible[39], total)
	require.Less(t, first, time.Second)
	require.Less(t, visible[37], 150*time.Millisecond)
}

func TestPageSurvivesViewerSleep(t *testing.T) { // [REQ:DVC-P0-022]
	duration, err := time.ParseDuration(os.Getenv("DEVICE_CONTROL_VIEWER_SLEEP"))
	if os.Getenv("DEVICE_CONTROL_VIEWER_SLEEP") == "" {
		t.Skip("set an explicit viewer sleep interval")
	}
	require.NoError(t, err)
	require.Positive(t, duration)
	require.Less(t, duration, 12*time.Hour)
	f := openFixture(t)

	f.click("initial")
	streamCtx, stop := context.WithTimeout(t.Context(), 12*time.Second)
	stream := f.stream(streamCtx)
	f.waitFrame(stream, true)
	stream.Close()
	stop()
	old := f.lease
	f.release()
	start := time.Now()
	t.Logf("viewer disconnected %s, returning after %s", start.UTC().Format(time.RFC3339), duration)
	// No application traffic to the target during sleep.
	select {
	case <-time.After(duration):
	case <-t.Context().Done():
		t.Fatal("interrupted")
	}
	opened := f.call(f.id+"/open", "{}", false)
	require.Equal(t, f.id, "/"+opened.ID)
	require.Equal(t, "idle", opened.Driver)
	require.Equal(t, f.address, opened.URL)
	require.EqualValues(t, 1, f.loads.Load(), "reopening the URL lost the page's in-memory state")
	f.claim()
	require.NotEqual(t, old, f.lease)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	stream = f.stream(ctx)
	defer stream.Close()
	f.waitFrame(stream, true)
	f.click("after-sleep")
	f.waitFrame(stream, false)
	require.Eventually(t, func() bool { return f.clicks.Load() == 2 }, 2*time.Second, 10*time.Millisecond)
	require.EqualValues(t, 1, f.loads.Load())
	t.Logf("retained=%s page_loads=%d clicks=%d", time.Since(start), f.loads.Load(), f.clicks.Load())
}

// The first input can precede the first viewer. Exercise both initial
// navigation and reload while the page's image deliberately cannot finish.
func TestControlAfterNavigation(t *testing.T) { // [REQ:DVC-P0-023]
	f := openFixture(t)
	releaseImage := make(chan struct{})
	requested := make(chan struct{}, 2)
	clicked := make(chan struct{}, 3)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!doctype html><style>button {position: fixed; inset: 0; width: 100%; height: 100%}</style>
<img src="/held"><button>Send</button><script defer src="/ready.js"></script>`)
		case "/held":
			select {
			case requested <- struct{}{}:
			case <-r.Context().Done():
				return
			}
			select {
			case <-releaseImage:
			case <-r.Context().Done():
			}
		case "/ready.js":
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, `document.querySelector('button').onclick = () => fetch('/clicked', { method: 'POST' });`)
		case "/clicked":
			select {
			case clicked <- struct{}{}:
			case <-r.Context().Done():
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer site.Close()
	defer close(releaseImage)
	for _, body := range []string{fmt.Sprintf(`{"url":%q}`, site.URL+"/"), `{"operation":"reload"}`} {
		f.call(f.id+"/navigate", body, true)
		f.click(uuid.NewString())
		select {
		case <-clicked:
		case <-time.After(2 * time.Second):
			t.Fatal("first click after navigation did not reach the page")
		}
		select {
		case <-requested:
		case <-time.After(2 * time.Second):
			t.Fatal("fixture did not start the held image")
		}
	}
}
