package activityedge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

func TestActivityEdgeUsesPrivateUnixUpstream(t *testing.T) {
	// A checkout-specific GOTMPDIR can exceed sockaddr_un.sun_path.
	dir, err := os.MkdirTemp("/tmp", "edge-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := dir + "/upstream.sock"
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("private-backend"))
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	h := New("ollama", "127.0.0.1:0", "unix://"+socket, nil)
	proxy, _, err := h.serverWithTracker("127.0.0.1:0", "unix://"+socket, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	proxy.Handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "http://edge/api/tags", nil))
	if recorder.Code != http.StatusAccepted || recorder.Body.String() != "private-backend" {
		t.Fatalf("Unix upstream response = %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestActivityEdgeUnixUpstreamWakesAndRetriesWhenBackendReturns(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "activity-wake-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := dir + "/upstream.sock"
	h := New("whisper", "127.0.0.1:0", "unix://"+socket+"?host=127.0.0.1%3A18090", MatchPaths([]string{http.MethodPost}, "/asr"))
	wakeCalls := 0
	var backend *http.Server
	h.Wake = func(context.Context) error {
		wakeCalls++
		ln, listenErr := net.Listen("unix", socket)
		if listenErr != nil {
			return listenErr
		}
		backend = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte("awake"))
		})}
		go func() { _ = backend.Serve(ln) }()
		return nil
	}
	proxy, _, err := h.serverWithTracker("127.0.0.1:0", "unix://"+socket+"?host=127.0.0.1%3A18090", time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if backend != nil {
			_ = backend.Close()
		}
	})
	recorder := httptest.NewRecorder()
	proxy.Handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "http://edge/asr", strings.NewReader("audio")))
	if wakeCalls != 1 || recorder.Code != http.StatusAccepted || recorder.Body.String() != "awake" {
		t.Fatalf("wake/retry = calls:%d response:%d %q", wakeCalls, recorder.Code, recorder.Body.String())
	}
}

func TestIsTranscription(t *testing.T) {
	cases := []struct {
		method, path string
		want         bool
	}{
		{http.MethodPost, "/asr", true},
		{http.MethodPost, "/asr?task=transcribe", true},
		{http.MethodPost, "/detect-language", false},
		{http.MethodPost, "/asr/segment", true},
		{http.MethodGet, "/asr", false}, // GET is not work
		{http.MethodGet, "/", false},    // health/docs
		{http.MethodPost, "/", false},
	}
	for _, c := range cases {
		r, _ := http.NewRequest(c.method, "http://x"+c.path, nil)
		if got := isTranscription(r); got != c.want {
			t.Errorf("isTranscription(%s %s) = %v, want %v", c.method, c.path, got, c.want)
		}
	}
}

func TestReportAcceptsDemandSignalsButCannotReportPlacementOrRelease(t *testing.T) {
	led := newEdgeLedger(t, "whisper")
	h := &Handlers{Stdout: io.Discard, Stderr: io.Discard, Ledger: led}
	before := led.host.Stored(led.claim)

	h.report("whisper", "unloaded")
	if calls := led.recorded(); len(calls) != 0 {
		t.Fatalf("placement/release state reached the ledger: %v", calls)
	}

	h.report("whisper", "active")
	if calls := led.recorded(); len(calls) != 1 || calls[0] != "activity:active" {
		t.Fatalf("active demand signal calls = %v, want one activity report", calls)
	}
	after := led.host.Stored(led.claim)
	if after.ActivityState != "active" || after.Status != before.Status || after.AmountBytes != before.AmountBytes {
		t.Fatalf("claim = %+v, want only the activity state moved from %+v", after, before)
	}
}

func TestProxyForwardsTransparentlyAndBrackets(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Upstream", "yes")
		_, _ = io.WriteString(w, "ok:"+r.URL.Path)
	}))
	defer upstream.Close()

	led := newEdgeLedger(t, "whisper")
	mu, states := &led.mu, &led.states
	h := &Handlers{
		Stdout: io.Discard, Stderr: io.Discard,
		GetEnv:   func(string) string { return "" },
		Debounce: 30 * time.Millisecond,
		Ledger:   led,
	}
	srv, err := h.server("127.0.0.1:0", strings.TrimPrefix(upstream.URL, "http://"), 30*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(srv.Handler)
	defer front.Close()

	// GET / is transparent and does NOT bracket.
	resp, err := http.Get(front.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "ok:/" || resp.Header.Get("X-Upstream") != "yes" {
		t.Fatalf("GET / not transparent: body=%q header=%q", body, resp.Header.Get("X-Upstream"))
	}
	if got := snapshot(mu, states); len(got) != 0 {
		t.Fatalf("GET / must not report activity; got %v", got)
	}

	// POST /asr is transparent AND brackets: active now, idle after debounce.
	resp, err = http.Post(front.URL+"/asr", "audio/wav", strings.NewReader("audio"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "ok:/asr" {
		t.Fatalf("POST /asr not forwarded: body=%q", body)
	}

	if !waitForState(mu, states, "active", time.Second) {
		t.Fatalf("active never reported; states=%v", snapshot(mu, states))
	}
	if !waitForState(mu, states, "idle", time.Second) {
		t.Fatalf("idle never reported after debounce; states=%v", snapshot(mu, states))
	}
}

func TestStableAudio3CanonicalBoundaryMatchesOnlyComposeWork(t *testing.T) {
	h := fixtureHandlers(t, "stable-audio-3")
	if h.DefaultListen != "127.0.0.1:8896" || h.DefaultUpstream != "127.0.0.1:18898" || h.Native {
		t.Fatalf("wrong resource binding: %+v", h)
	}
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodPost, "/v1/compose", true},
		{http.MethodGet, "/v1/compose", false},
		{http.MethodGet, "/health", false},
		{http.MethodGet, "/v1/outputs/abc/audio", false},
		{http.MethodPost, "/v1/capacity/degrade", false},
	} {
		if got := h.Match(httptest.NewRequest(tc.method, tc.path, nil)); got != tc.want {
			t.Errorf("%s %s matched=%t want=%t", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestOllayaBoundaryDistinguishesDecisionsFromObservation(t *testing.T) {
	h := fixtureHandlers(t, "ollaya")
	if h.DefaultListen != "127.0.0.1:11435" || h.DefaultUpstream != "127.0.0.1:21435" || h.Native {
		t.Fatalf("wrong resource binding: %+v", h)
	}
	for _, tc := range []struct {
		method, path string
		work         bool
	}{
		{http.MethodPost, "/api/decide", true},
		{http.MethodGet, "/api/decide", false},
		{http.MethodGet, "/api/version", false},
		{http.MethodGet, "/api/ps", false},
		{http.MethodGet, "/api/tags", false},
		{http.MethodGet, "/", false},
		{http.MethodPost, "/api/pull", false},
	} {
		if got := h.Match(httptest.NewRequest(tc.method, tc.path, nil)); got != tc.work {
			t.Errorf("%s %s work=%t, want %t", tc.method, tc.path, got, tc.work)
		}
	}
}

func TestOllamaBoundaryTracksInferenceAndModelMutationsForDrain(t *testing.T) {
	h := fixtureHandlers(t, "ollama")
	if h.DefaultListen != "127.0.0.1:11434" || h.DefaultUpstream != "127.0.0.1:21434" {
		t.Fatalf("wrong Ollama binding: %+v", h)
	}
	for _, path := range []string{
		"/api/generate", "/api/chat", "/api/embed", "/api/embeddings", "/api/rerank", "/api/classify",
		"/api/create", "/api/copy", "/api/push",
	} {
		if !h.Match(httptest.NewRequest(http.MethodPost, path, nil)) {
			t.Errorf("POST %s did not enter the managed work fence", path)
		}
	}
	// Ollama deletes only on DELETE /api/delete (POST returns 405).
	if !h.Match(httptest.NewRequest(http.MethodDelete, "/api/delete", nil)) {
		t.Error("DELETE /api/delete did not enter the managed work fence")
	}
	if h.Match(httptest.NewRequest(http.MethodPost, "/api/pull", nil)) {
		t.Fatal("public pull was classified as supported work")
	}
	if h.Reject == nil || !h.Reject(httptest.NewRequest(http.MethodPost, "/api/pull", nil)) {
		t.Fatal("public pull did not enter the fail-closed rejection boundary")
	}
	for _, path := range []string{"/api/tags", "/api/ps", "/api/show"} {
		if h.Match(httptest.NewRequest(http.MethodGet, path, nil)) {
			t.Errorf("GET %s was classified as mutating or inference work", path)
		}
	}
}

func TestOllamaDrainWaitsForActiveInferenceAndRejectsDeleteWithoutForwarding(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		started <- struct{}{}
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	h := fixtureHandlers(t, "ollama")
	var wakes atomic.Int32
	h.Exec = func(context.Context, string, ...string) ([]byte, error) {
		wakes.Add(1)
		return nil, nil
	}
	h.Debounce = 0
	h.Ledger = companiontest.NewHost(t).Ledger
	server, tr, err := h.serverWithTrackerMode("127.0.0.1:0", upstream.URL, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	edge := httptest.NewServer(server.Handler)
	defer edge.Close()

	firstDone := make(chan error, 1)
	go func() {
		resp, err := http.Post(edge.URL+"/api/generate", "application/json", strings.NewReader(`{"model":"fixture"}`))
		if err == nil {
			_ = resp.Body.Close()
		}
		firstDone <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("active inference did not reach the upstream")
	}

	drainDone := make(chan error, 1)
	go func() { drainDone <- h.Drain(context.Background()) }()
	deadline := time.Now().Add(time.Second)
	for !tr.isDraining() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !tr.isDraining() {
		close(release)
		t.Fatal("drain never closed the request gate")
	}
	deleteRequest, err := http.NewRequest(http.MethodDelete, edge.URL+"/api/delete", strings.NewReader(`{"name":"fixture"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(deleteRequest)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if wakes.Load() != 0 {
		t.Errorf("invoked the lifecycle owner %d times during active inference", wakes.Load())
	}
	if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") == "" {
		t.Errorf("delete during drain returned %s, want retryable 503", resp.Status)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("upstream calls during drained delete=%d, want only the active inference", got)
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("active inference: %v", err)
	}
	if err := <-drainDone; err != nil {
		t.Fatalf("drain after active inference completed: %v", err)
	}
}

func TestOllamaPublicPullIsRejectedWithoutForwarding(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	h := fixtureHandlers(t, "ollama")
	server, _, err := h.serverWithTrackerMode("127.0.0.1:0", upstream.URL, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	edge := httptest.NewServer(server.Handler)
	defer edge.Close()

	resp, err := http.Post(edge.URL+"/api/pull", "application/json", strings.NewReader(`{"name":"fixture","stream":false}`))
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("public pull status = %s, want 403; body=%s", resp.Status, body)
	}
	if !strings.Contains(string(body), "resource-ollama ensure") || !strings.Contains(string(body), "shared disk admission") {
		t.Fatalf("public pull refusal lacks managed admission guidance: %s", body)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("upstream received %d direct pull requests, want zero", got)
	}
}

func TestEveryAcceleratorResourceTransitionsActiveThenIdle(t *testing.T) {
	cases := []struct {
		resource   string
		method     string
		path       string
		wantNative bool
	}{
		// whisper legitimately uses the /asr -> /inference native adapter; it has
		// dedicated native-contract coverage in TestNativeAdapter* and exercises a
		// multipart body below. Every other resource is a transparent JSON/binary
		// proxy and MUST NOT be native — pii-detector in particular speaks JSON
		// POST /detect with no /inference endpoint, so a stray native:true here
		// 400s every request (the bug this test now guards).
		{resource: "whisper", method: http.MethodPost, path: "/asr", wantNative: true},
		{resource: "kokoro", method: http.MethodPost, path: "/v1/audio/speech"},
		{resource: "kyutai-stt", method: http.MethodGet, path: "/v1/stream"},
		{resource: "nemotron-stt", method: http.MethodGet, path: "/v1/audio/transcriptions/realtime"},
		{resource: "ace-step", method: http.MethodPost, path: "/v1/compose"},
		{resource: "stable-audio-3", method: http.MethodPost, path: "/v1/compose"},
		{resource: "speaker-verification", method: http.MethodPost, path: "/v1/verify"},
		{resource: "ollama", method: http.MethodPost, path: "/api/chat"},
		{resource: "ollaya", method: http.MethodPost, path: "/api/decide"},
		{resource: "reranker", method: http.MethodPost, path: "/rerank"},
		{resource: "pii-detector", method: http.MethodPost, path: "/detect"},
	}

	for _, tc := range cases {
		t.Run(tc.resource, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "ok")
			}))
			defer upstream.Close()

			h := fixtureHandlers(t, tc.resource)
			// Assert the resource's real wiring rather than masking it: only
			// whisper may be native. Previously this test force-set Native=false,
			// which hid a production-breaking native:true on pii-detector.
			if h.Native != tc.wantNative {
				t.Fatalf("%s native=%t, want %t", tc.resource, h.Native, tc.wantNative)
			}
			h.Stdout = io.Discard
			h.Stderr = io.Discard
			h.Debounce = 5 * time.Millisecond
			led := newEdgeLedger(t, tc.resource)
			h.Ledger = led
			mu, states := &led.mu, &led.states

			srv, err := h.server("127.0.0.1:0", strings.TrimPrefix(upstream.URL, "http://"), h.Debounce)
			if err != nil {
				t.Fatal(err)
			}
			front := httptest.NewServer(srv.Handler)
			defer front.Close()
			var req *http.Request
			if tc.wantNative {
				// The native adapter requires a multipart audio body.
				var body bytes.Buffer
				writer := multipart.NewWriter(&body)
				part, err := writer.CreateFormFile("audio_file", "speech.wav")
				if err != nil {
					t.Fatal(err)
				}
				_, _ = io.WriteString(part, "wav")
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
				req, err = http.NewRequest(tc.method, front.URL+tc.path, &body)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", writer.FormDataContentType())
			} else {
				req, err = http.NewRequest(tc.method, front.URL+tc.path, strings.NewReader("work"))
				if err != nil {
					t.Fatal(err)
				}
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if !waitForState(mu, states, "active", time.Second) || !waitForState(mu, states, "idle", time.Second) {
				t.Fatalf("states = %v, want active then idle", snapshot(mu, states))
			}
		})
	}
}

// TestPIIDetectorDetectJSONReachesUpstreamUnaltered pins the fix for the
// production-breaking native:true: it drives a real JSON POST /detect through
// ForResource("pii-detector") WITHOUT overriding Native, and asserts the body
// and path arrive at the upstream unchanged. With native:true this request is
// mangled into whisper's multipart /inference contract and 400s.
func TestPIIDetectorDetectJSONReachesUpstreamUnaltered(t *testing.T) {
	const detectBody = `{"text":"email bob@example.com"}`
	var gotPath, gotBody, gotContentType string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"spans":[],"model_available":false}`)
	}))
	defer upstream.Close()

	h := fixtureHandlers(t, "pii-detector")
	if h.Native {
		t.Fatal("pii-detector must not be native: /detect is JSON, not whisper multipart")
	}
	h.Stdout = io.Discard
	h.Stderr = io.Discard
	h.Debounce = 5 * time.Millisecond
	h.Ledger = companiontest.NewHost(t).Ledger

	srv, err := h.server("127.0.0.1:0", strings.TrimPrefix(upstream.URL, "http://"), h.Debounce)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(srv.Handler)
	defer front.Close()

	resp, err := http.Post(front.URL+"/detect", "application/json", strings.NewReader(detectBody))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%q, want 200 (native:true would 400)", resp.StatusCode, body)
	}
	if gotPath != "/detect" {
		t.Errorf("upstream path=%q, want /detect (native would rewrite to /inference)", gotPath)
	}
	if gotBody != detectBody {
		t.Errorf("upstream body=%q, want %q unaltered", gotBody, detectBody)
	}
	if gotContentType != "application/json" {
		t.Errorf("upstream content-type=%q, want application/json", gotContentType)
	}
}

func TestNativeAdapterMapsHistoricalASRContract(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/inference" {
			t.Fatalf("native path=%q, want /inference", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("parse native form: %v", err)
		}
		if len(r.MultipartForm.File["file"]) != 1 || len(r.MultipartForm.File["audio_file"]) != 0 {
			t.Fatalf("native files=%v, want file only", r.MultipartForm.File)
		}
		if r.URL.RawQuery != "" || r.FormValue("vad") != "" || r.FormValue("vad_filter") != "" {
			t.Error("legacy filter must not activate native VAD without a configured model")
		}
		if got := r.FormValue("response_format"); got != "verbose_json" {
			t.Fatalf("response_format=%q, want verbose_json", got)
		}
		if got := r.FormValue("language"); got != "en" {
			t.Fatalf("language=%q, want en from query", got)
		}
		if got := r.FormValue("prompt"); got != "Technical glossary: Vrooli, Qdrant" {
			t.Fatalf("prompt=%q, want initial_prompt aliased to native prompt", got)
		}
		if _, sent := r.MultipartForm.Value["initial_prompt"]; sent {
			t.Fatal("initial_prompt must not be forwarded as a native field; whisper.cpp ignores it")
		}
		if got := r.FormValue("temperature"); got != "0" {
			t.Fatalf("temperature=%q, want 0 from multipart form", got)
		}
		if got := r.FormValue("temperature_inc"); got != "0" {
			t.Fatalf("temperature_inc=%q, want 0 from multipart form", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"text":"hello","segments":[]}`)
	}))
	defer upstream.Close()

	h := &Handlers{
		Stdout: io.Discard, Stderr: io.Discard, Native: true,
		GetEnv: func(string) string { return "" },
		Ledger: companiontest.NewHost(t).Ledger,
	}
	srv, err := h.server("127.0.0.1:0", strings.TrimPrefix(upstream.URL, "http://"), 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(srv.Handler)
	defer front.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("audio_file", "speech.wav")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, "wav")
	if err := writer.WriteField("temperature", "0"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("temperature_inc", "0"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, front.URL+"/asr?output=json&language=en&vad_filter=true&initial_prompt=Technical+glossary%3A+Vrooli%2C+Qdrant", &body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want 200", response.StatusCode)
	}
	if response.Header.Get(WhisperFilterHeader) != "unsupported" {
		t.Fatal("missing unsupported filter signal")
	}
	data, _ := io.ReadAll(response.Body)
	if string(data) != `{"text":"hello","segments":[]}` {
		t.Fatalf("response=%q", data)
	}
}

func TestNativeAdapterMapsDetectLanguageResponse(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/inference" {
			t.Fatalf("native path=%q, want /inference", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"language":"english","detected_language":"english","detected_language_probability":0.97}`)
	}))
	defer upstream.Close()

	h := &Handlers{
		Stdout: io.Discard, Stderr: io.Discard, Native: true,
		GetEnv: func(string) string { return "" },
		Ledger: companiontest.NewHost(t).Ledger,
	}
	srv, err := h.server("127.0.0.1:0", strings.TrimPrefix(upstream.URL, "http://"), 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(srv.Handler)
	defer front.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("audio_file", "speech.wav")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(part, "wav")
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, front.URL+"/detect-language", &body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload map[string]any
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if got := payload["language_code"]; got != "en" {
		t.Fatalf("language_code=%v, want en", got)
	}
	if got := payload["confidence"]; got != 0.97 {
		t.Fatalf("confidence=%v, want 0.97", got)
	}
}

func TestWhisperDetectLanguageIsAdaptedButNotCapacityDemand(t *testing.T) {
	h := fixtureHandlers(t, "whisper")
	request := httptest.NewRequest(http.MethodPost, "/detect-language", strings.NewReader("audio"))
	if h.Match(request) {
		t.Fatal("/detect-language counted as transcription demand")
	}
	if !isNativeWhisperRequest(request) {
		t.Fatal("/detect-language lost native API adaptation")
	}
}

func TestMissionResidencyResourcesWakeThroughTheirLifecycleOwner(t *testing.T) {
	for _, resource := range []string{"whisper", "kokoro", "speaker-verification", "reranker", "ollama", "kyutai-stt"} {
		t.Run(resource, func(t *testing.T) {
			h := fixtureHandlers(t, resource)
			var gotName string
			var gotArgs []string
			h.Exec = func(_ context.Context, name string, args ...string) ([]byte, error) {
				gotName, gotArgs = name, append([]string(nil), args...)
				return nil, nil
			}
			if h.Wake == nil {
				t.Fatal("production edge has no governed wake callback")
			}
			if err := h.Wake(context.Background()); err != nil {
				t.Fatal(err)
			}
			expected := "resource start " + resource
			if resource != "ollama" && resource != "kyutai-stt" {
				expected += " --no-reclaim"
			}
			if gotName != "vrooli" || strings.Join(gotArgs, " ") != expected {
				t.Fatalf("wake owner command = %q %v", gotName, gotArgs)
			}
		})
	}
}

func TestMissionResidencyEdgesSeparateWorkFromHealthAndProbeRequests(t *testing.T) {
	for _, tc := range []struct {
		resource, probeMethod, probePath string
	}{
		{resource: "whisper", probeMethod: http.MethodPost, probePath: "/detect-language"},
		{resource: "reranker", probeMethod: http.MethodGet, probePath: "/rerank"},
		{resource: "ollama", probeMethod: http.MethodGet, probePath: "/api/tags"},
		{resource: "kyutai-stt", probeMethod: http.MethodGet, probePath: "/health"},
		{resource: "nemotron-stt", probeMethod: http.MethodGet, probePath: "/v1/models"},
	} {
		t.Run(tc.resource, func(t *testing.T) {
			h := fixtureHandlers(t, tc.resource)
			for method, paths := range resourceSpecs[tc.resource].routes {
				for _, path := range paths {
					work := httptest.NewRequest(method, path, nil)
					if !h.isWork(work) {
						t.Fatalf("registered work request %s %s did not count as demand", work.Method, work.URL.Path)
					}
				}
			}
			probe := httptest.NewRequest(tc.probeMethod, tc.probePath, nil)
			if h.isWork(probe) {
				t.Fatalf("probe %s %s incorrectly counted as demand", probe.Method, probe.URL.Path)
			}
		})
	}
}

func TestOllamaPublicListenerProbesAndRefusedPullsNeverBecomeDemand(t *testing.T) {
	h := fixtureHandlers(t, "ollama")
	h.Stdout, h.Stderr = io.Discard, io.Discard
	led := newEdgeLedger(t, "ollama")
	h.Ledger = led

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			_, _ = io.WriteString(w, `{"models":[]}`)
			return
		}
		if r.URL.Path == "/api/generate" {
			_, _ = io.WriteString(w, `{"response":"fixture"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer upstream.Close()
	srv, tr, err := h.serverWithTracker("127.0.0.1:0", strings.TrimPrefix(upstream.URL, "http://"), 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		_ = srv.Serve(listener)
	}()
	defer func() {
		_ = srv.Close()
		<-serveDone
	}()

	// The listening socket itself and repeated liveness traffic are not demand.
	for i := 0; i < 5; i++ {
		conn, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.Close()
		response, err := http.Get("http://" + listener.Addr().String() + "/api/tags")
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("liveness request status = %d", response.StatusCode)
		}
	}
	refusedPull, err := http.Post("http://"+listener.Addr().String()+"/api/pull", "application/json", strings.NewReader(`{"name":"fixture"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = refusedPull.Body.Close()
	if refusedPull.StatusCode != http.StatusForbidden {
		t.Fatalf("unadmitted pull status = %d, want forbidden", refusedPull.StatusCode)
	}
	if requests, active := tr.snapshot(); requests != 0 || active {
		t.Fatalf("listener/liveness/pull activity became work: requests=%d active=%t", requests, active)
	}
	if states := led.activityStates(); len(states) != 0 {
		t.Fatalf("listener/liveness/pull reported capacity activity: %v", states)
	}

	response, err := http.Post("http://"+listener.Addr().String()+"/api/generate", "application/json", strings.NewReader(`{"model":"fixture","prompt":"fixture"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("inference fixture status = %d", response.StatusCode)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		got := led.activityStates()
		if reflect.DeepEqual(got, []string{"active", "idle"}) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	got := led.activityStates()
	if !reflect.DeepEqual(got, []string{"active", "idle"}) {
		t.Fatalf("accepted request capacity accounting = %v, want active then idle", got)
	}
	if requests, active := tr.snapshot(); requests != 1 || active {
		t.Fatalf("inference demand tracking = requests:%d active:%t, want one completed request", requests, active)
	}
}

func TestResourceWakeDoesNotStartAfterCancellation(t *testing.T) {
	h := fixtureHandlers(t, "reranker")
	calls := 0
	h.Exec = func(context.Context, string, ...string) ([]byte, error) {
		calls++
		return nil, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := h.Wake(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wake() error = %v, want context.Canceled", err)
	}
	if calls != 0 {
		t.Fatalf("lifecycle owner calls = %d, want 0 after cancellation", calls)
	}
}

func TestMissionResidencyEdgesWakeDuringDrainThroughResourceLifecycle(t *testing.T) {
	for _, resource := range []string{"whisper", "reranker", "ollama", "kyutai-stt"} {
		t.Run(resource, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "served after wake")
			}))
			defer upstream.Close()

			h := fixtureHandlers(t, resource)
			h.Stdout, h.Stderr = io.Discard, io.Discard
			var starts int
			h.Exec = func(_ context.Context, _ string, args ...string) ([]byte, error) {
				if len(args) >= 3 && args[0] == "resource" && args[1] == "start" && args[2] == resource {
					starts++
					h.Resume() // Simulate the lifecycle owner reopening after recovery.
				}
				return []byte(`{}`), nil
			}
			srv, err := h.server("127.0.0.1:0", strings.TrimPrefix(upstream.URL, "http://"), time.Millisecond)
			if err != nil {
				t.Fatal(err)
			}
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			serveDone := make(chan struct{})
			go func() {
				defer close(serveDone)
				_ = srv.Serve(listener)
			}()
			defer func() {
				_ = srv.Close()
				<-serveDone
			}()

			if err := h.Drain(context.Background()); err != nil {
				t.Fatal(err)
			}
			spec := resourceSpecs[resource]
			var requestBody io.Reader
			contentType := ""
			if resource == "whisper" {
				var body bytes.Buffer
				form := multipart.NewWriter(&body)
				part, err := form.CreateFormFile("audio_file", "sample.wav")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(part, "audio"); err != nil {
					t.Fatal(err)
				}
				if err := form.Close(); err != nil {
					t.Fatal(err)
				}
				requestBody = &body
				contentType = form.FormDataContentType()
			}
			method, path := primaryRoute(spec)
			request, err := http.NewRequest(method, "http://"+listener.Addr().String()+path, requestBody)
			if err != nil {
				t.Fatal(err)
			}
			if contentType != "" {
				request.Header.Set("Content-Type", contentType)
			}
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != http.StatusOK || string(body) != "served after wake" {
				t.Fatalf("response = %d %q, want 200 from recovered upstream", response.StatusCode, body)
			}
			if starts != 1 {
				t.Fatalf("resource start calls = %d, want 1", starts)
			}
		})
	}
}

func TestTrackerReportsConcurrentActiveThenIdleInSequenceOrder(t *testing.T) {
	activeStarted := make(chan struct{})
	releaseActive := make(chan struct{})
	var mu sync.Mutex
	var states []string
	appendState := func(state string) {
		mu.Lock()
		states = append(states, state)
		mu.Unlock()
	}
	tr := &tracker{
		debounce:   time.Millisecond,
		markActive: func() { close(activeStarted); <-releaseActive; appendState(activityActive) },
		markIdle:   func() { appendState(activityIdle) },
	}
	tr.begin()
	<-activeStarted
	tr.end()
	time.Sleep(5 * time.Millisecond)
	close(releaseActive)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		complete := len(states) == 2
		mu.Unlock()
		if complete {
			break
		}
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(states) != 2 || states[0] != activityActive || states[1] != activityIdle {
		t.Fatalf("activity report order = %v, want active then idle", states)
	}
}

func TestTrackerDrainRejectsNewWorkAndWaitsForInflightWork(t *testing.T) {
	tr := &tracker{drained: make(chan struct{})}
	close(tr.drained)
	if !tr.begin() {
		t.Fatal("initial work was rejected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := tr.drain(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain with active work = %v, want deadline", err)
	}
	if tr.begin() {
		t.Fatal("new work entered while draining")
	}
	tr.end()
	if err := tr.drain(context.Background()); err != nil {
		t.Fatalf("drain after active work completed = %v", err)
	}
	tr.resume()
	if !tr.begin() {
		t.Fatal("work remained blocked after resume")
	}
	tr.end()
}

func waitForGateState(t *testing.T, tr *tracker, want workGate) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if tr.gateState() == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("gate state = %d, want %d", tr.gateState(), want)
}

func TestCanceledDrainSettlesAfterInflightWorkAndReport(t *testing.T) {
	idleStarted := make(chan struct{})
	releaseIdle := make(chan struct{})
	var idleOnce sync.Once
	tr := &tracker{
		debounce:   time.Millisecond,
		markActive: func() {},
		markIdle: func() {
			idleOnce.Do(func() { close(idleStarted) })
			<-releaseIdle
		},
	}
	if !tr.begin() {
		t.Fatal("initial work was rejected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := tr.drain(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain with active work = %v, want deadline", err)
	}
	if tr.gateState() != gateDraining {
		t.Fatalf("gate after canceled drain = %d, want draining", tr.gateState())
	}
	tr.end()
	select {
	case <-idleStarted:
	case <-time.After(time.Second):
		t.Fatal("idle report did not start after active work completed")
	}
	if tr.gateState() != gateDraining {
		t.Fatalf("gate settled before queued idle report completed: %d", tr.gateState())
	}
	if tr.begin() {
		t.Fatal("new work entered while drained report was outstanding")
	}
	close(releaseIdle)
	waitForGateState(t, tr, gateDrained)
	if tr.begin() {
		t.Fatal("settled drain admitted new work before resume")
	}
	tr.resume()
	if !tr.begin() {
		t.Fatal("work remained blocked after resume")
	}
	tr.end()
}

func TestCanceledDrainWaitingForReportSettles(t *testing.T) {
	idleStarted := make(chan struct{})
	releaseIdle := make(chan struct{})
	tr := &tracker{
		debounce:   time.Millisecond,
		markActive: func() {},
		markIdle: func() {
			close(idleStarted)
			<-releaseIdle
		},
	}
	if !tr.begin() {
		t.Fatal("initial work was rejected")
	}
	tr.end()
	select {
	case <-idleStarted:
	case <-time.After(time.Second):
		t.Fatal("debounce did not start the idle report")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := tr.drain(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain while report outstanding = %v, want deadline", err)
	}
	if tr.gateState() != gateDraining {
		t.Fatalf("gate after canceled report wait = %d, want draining", tr.gateState())
	}
	close(releaseIdle)
	waitForGateState(t, tr, gateDrained)
}

func TestResumeSupersedesPendingCanceledDrainSettle(t *testing.T) {
	idleStarted := make(chan struct{})
	releaseIdle := make(chan struct{})
	var idleOnce sync.Once
	tr := &tracker{
		debounce:   time.Millisecond,
		markActive: func() {},
		markIdle: func() {
			idleOnce.Do(func() { close(idleStarted) })
			<-releaseIdle
		},
	}
	if !tr.begin() {
		t.Fatal("initial work was rejected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := tr.drain(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain with active work = %v, want deadline", err)
	}
	tr.end()
	select {
	case <-idleStarted:
	case <-time.After(time.Second):
		t.Fatal("idle report did not start")
	}
	tr.resume()
	close(releaseIdle)
	time.Sleep(20 * time.Millisecond)
	if tr.gateState() != gateOpen {
		t.Fatalf("gate after resume = %d, want open", tr.gateState())
	}
	if !tr.begin() {
		t.Fatal("work remained blocked after resume superseded settle")
	}
	tr.end()
}

func TestRecoverDrainedDemandAfterCanceledDrainSettles(t *testing.T) {
	tr := &tracker{drained: make(chan struct{})}
	close(tr.drained)
	h := &Handlers{Resource: "ollama"}
	h.tracker = tr
	var wakes atomic.Int32
	h.Wake = func(context.Context) error {
		wakes.Add(1)
		tr.resume()
		return nil
	}
	if !tr.begin() {
		t.Fatal("initial work was rejected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := h.Drain(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain with active work = %v, want deadline", err)
	}
	if err := h.recoverDrainedDemand(context.Background()); !errors.Is(err, errDrainInProgress) {
		t.Fatalf("demand recovery during active work = %v, want drain in progress", err)
	}
	tr.end()
	waitForGateState(t, tr, gateDrained)
	if err := h.recoverDrainedDemand(context.Background()); err != nil {
		t.Fatalf("demand recovery after canceled drain settled = %v", err)
	}
	if wakes.Load() != 1 {
		t.Fatalf("lifecycle wake calls = %d, want 1", wakes.Load())
	}
}

func TestProxyFailOpenOnCapacityError(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "transcribed")
	}))
	defer upstream.Close()

	h := &Handlers{
		Stdout: io.Discard, Stderr: io.Discard,
		GetEnv:   func(string) string { return "" },
		Debounce: 10 * time.Millisecond,
		Ledger:   companiontest.UnreadableLedger(t), // ledger down
	}
	srv, _ := h.server("127.0.0.1:0", strings.TrimPrefix(upstream.URL, "http://"), 10*time.Millisecond)
	front := httptest.NewServer(srv.Handler)
	defer front.Close()

	resp, err := http.Post(front.URL+"/asr", "audio/wav", strings.NewReader("audio"))
	if err != nil {
		t.Fatalf("request must succeed even when capacity is down: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "transcribed" {
		t.Fatalf("body=%q, want transcribed (fail-open)", body)
	}
	// Join the asynchronous idle report before the unreadable fixture is
	// removed. A late report would recreate it as a usable ledger.
	if err := h.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestRunLogsSignalExit(t *testing.T) {
	sigCh := make(chan os.Signal, 1)
	sigCh <- syscall.SIGTERM
	var stderr bytes.Buffer
	h := &Handlers{
		Stdout:    io.Discard,
		Stderr:    &stderr,
		GetEnv:    func(string) string { return "" },
		Ledger:    companiontest.NewHost(t).Ledger,
		SignalCh:  sigCh,
		ParentPID: os.Getpid(),
	}
	if err := h.Run([]string{"--listen", "127.0.0.1:0", "--upstream", "127.0.0.1:1"}); err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	got := stderr.String()
	if !strings.Contains(got, "activity-edge exit: reason=signal") || !strings.Contains(got, "sig=terminated") {
		t.Fatalf("signal exit log = %q", got)
	}
}

func TestRunLogsServeError(t *testing.T) {
	var stderr bytes.Buffer
	h := &Handlers{
		Stdout: io.Discard,
		Stderr: &stderr,
		GetEnv: func(string) string { return "" },
		Ledger: companiontest.NewHost(t).Ledger,
		Listen: func(string, string) (net.Listener, error) {
			return failingListener{err: errors.New("accept boom")}, nil
		},
		SignalCh:  make(chan os.Signal),
		ParentPID: os.Getpid(),
	}
	if err := h.Run([]string{"--listen", "127.0.0.1:0", "--upstream", "127.0.0.1:1"}); err == nil {
		t.Fatal("Run should return the serve error")
	}
	got := stderr.String()
	if !strings.Contains(got, "activity-edge exit: reason=serve-error") || !strings.Contains(got, "accept boom") {
		t.Fatalf("serve-error log = %q", got)
	}
}

func TestRunInvokesStartupReconcileBeforeServingAndContinuesOnError(t *testing.T) {
	var stderr bytes.Buffer
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/startup-check" {
			t.Fatalf("unexpected upstream request %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	sigCh := make(chan os.Signal, 1)
	sigCh <- os.Interrupt
	var reconciled atomic.Int32
	h := &Handlers{
		Stdout:    io.Discard,
		Stderr:    &stderr,
		GetEnv:    func(string) string { return "" },
		Ledger:    companiontest.NewHost(t).Ledger,
		SignalCh:  sigCh,
		ParentPID: os.Getpid(),
		Listen: func(network, address string) (net.Listener, error) {
			if reconciled.Load() != 1 {
				t.Errorf("listener opened before startup reconciliation")
			}
			return net.Listen(network, address)
		},
		StartupReconcile: func(ctx context.Context, upstream Upstream) error {
			reconciled.Add(1)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstream.BaseURL+"/startup-check", nil)
			if err != nil {
				return err
			}
			resp, err := upstream.Client.Do(req)
			if err != nil {
				return err
			}
			_ = resp.Body.Close()
			return errors.New("reconcile warning")
		},
	}
	if err := h.Run([]string{"--listen", "127.0.0.1:0", "--upstream", strings.TrimPrefix(upstream.URL, "http://")}); err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if reconciled.Load() != 1 {
		t.Fatalf("startup reconciliation calls = %d, want one", reconciled.Load())
	}
	if got := stderr.String(); !strings.Contains(got, "startup reconciliation failed: reconcile warning") || !strings.Contains(got, "activity-edge exit: reason=signal") {
		t.Fatalf("Run logs = %q; want reconciliation warning and normal signal exit", got)
	}
}

func TestScheduledIdleReleaseUsesTheResourceBoundUpstream(t *testing.T) {
	upstream := Upstream{BaseURL: "http://127.0.0.1:21434", Client: http.DefaultClient}
	path := t.TempDir() + "/window.json"
	now := time.Now()
	if err := schedule.WriteMaintenance(path, schedule.MaintenanceWindow{
		Start: now.Add(-time.Minute), End: now.Add(time.Minute),
		IdleModels: []schedule.IdleModel{{Resource: "ollama", Model: "embed:latest"}},
	}); err != nil {
		t.Fatal(err)
	}
	results := make(chan Upstream, 1)
	h := &Handlers{Resource: "ollama", ComputeMaintenancePath: path, startupUpstream: upstream,
		UnloadIdleModel: func(ctx context.Context, target Upstream, model string) (ModelUnloadResult, error) {
			if model != "embed:latest" {
				return ModelUnloadResult{}, fmt.Errorf("unexpected model %q", model)
			}
			select {
			case results <- target:
				return ModelUnloadResult{Model: model}, nil
			case <-ctx.Done():
				return ModelUnloadResult{}, ctx.Err()
			}
		},
	}
	stop := h.startIdleModelRelease()
	defer stop()
	select {
	case target := <-results:
		if target != upstream {
			t.Fatalf("scheduled unload target = %+v, want bound upstream", target)
		}
	case <-time.After(time.Second):
		t.Fatal("owner did not receive scheduled release")
	}
}

func TestHeartbeatFormatting(t *testing.T) {
	var stdout bytes.Buffer
	h := &Handlers{Stdout: &stdout}
	tr := &tracker{requests: 3, active: true}
	since := time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)

	h.logHeartbeat(tr, since)

	want := "activity-edge alive: resource=whisper requests=3 active=true since=2026-06-24T12:00:00Z\n"
	if got := stdout.String(); got != want {
		t.Fatalf("heartbeat = %q, want %q", got, want)
	}
}

func TestParentGoneIsDetected(t *testing.T) {
	h := &Handlers{ParentAlive: func(pid int) bool { return pid != 42 }}
	if !h.parentGone(42) {
		t.Fatal("dead parent was not detected")
	}
	if h.parentGone(1) {
		t.Fatal("init parent must disable the guard")
	}
}

func TestParentGoneDetectsCurrentProcess(t *testing.T) {
	h := &Handlers{}
	if h.parentGone(os.Getpid()) {
		t.Fatal("current process was reported gone")
	}
}

func snapshot(mu *sync.Mutex, states *[]string) []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string(nil), (*states)...)
}

func waitForState(mu *sync.Mutex, states *[]string, want string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, s := range snapshot(mu, states) {
			if s == want {
				return true
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

type failingListener struct {
	err error
}

func (l failingListener) Accept() (net.Conn, error) { return nil, l.err }
func (l failingListener) Close() error              { return nil }
func (l failingListener) Addr() net.Addr            { return testAddr("127.0.0.1:0") }

type testAddr string

func (a testAddr) Network() string { return "tcp" }
func (a testAddr) String() string  { return string(a) }

func TestIdleEdgeRenewsOwnClaimWithoutActivityOrResize(t *testing.T) {
	led := newEdgeLedger(t, "stable-audio-3")
	other := led.host.Seed(companiontest.VRAM("ollama", "resource", 0, companiontest.GiB(1), companiontest.GiB(1)))
	own := led.host.Stored(led.claim)
	h := &Handlers{Resource: "stable-audio-3", Stdout: io.Discard, Stderr: io.Discard, HeartbeatInterval: ledgerHeartbeat, Ledger: led}
	stop, _ := h.startHeartbeat(&tracker{}, time.Now())
	defer stop()

	led.waitRenewal(t, "idle resident never renewed its admitted claim")
	stop()

	for _, call := range led.recorded() {
		if call != "heartbeat:"+led.claim {
			t.Fatalf("liveness did something other than renew its own claim: %s", call)
		}
	}
	after := led.host.Stored(led.claim)
	if after.ActivityState != own.ActivityState || after.AmountBytes != own.AmountBytes || after.Status != own.Status {
		t.Fatalf("liveness changed activity/footprint: %+v -> %+v", own, after)
	}
	if !after.LastHeartbeatAt.After(*own.LastHeartbeatAt) && !after.LastHeartbeatAt.Equal(led.host.Now()) {
		t.Fatalf("own claim was not renewed: %v", after.LastHeartbeatAt)
	}
	if got := led.host.Stored(other.ClaimID); got.Generation != other.Generation || got.Status != other.Status {
		t.Fatalf("another owner's claim was touched: %+v", got)
	}
}

func TestOldEdgeStopsRenewalOnParentGoneOrShutdownWithoutRelease(t *testing.T) {
	for _, dead := range []bool{false, true} {
		t.Run(fmt.Sprint(dead), func(t *testing.T) {
			var gone atomic.Bool
			led := newEdgeLedger(t, "stable-audio-3")
			h := &Handlers{Resource: "stable-audio-3", ParentPID: 42, ParentAlive: func(int) bool { return !gone.Load() }, Stdout: io.Discard, Stderr: io.Discard, HeartbeatInterval: ledgerHeartbeat, Ledger: led}
			stop, finished := h.startHeartbeat(&tracker{}, time.Now())
			defer stop()
			led.waitRenewal(t, "missing immediate handoff renewal")
			if dead {
				gone.Store(true)
				select {
				case <-finished:
				case <-time.After(time.Second):
					t.Fatal("parent-death tick did not autonomously end renewal")
				}
			}
			stop()
			stop() // bounded joined, idempotent cleanup, no background ledger writes.
			calls := led.recorded()
			for _, call := range calls {
				if strings.HasPrefix(call, "release") {
					t.Fatalf("old edge released replacement: %s", call)
				}
			}
			time.Sleep(3 * ledgerHeartbeat)
			if len(led.recorded()) != len(calls) {
				t.Fatal("renewal leaked after joined shutdown")
			}
			if live := led.host.Live("stable-audio-3"); len(live) != 1 || live[0].ClaimID != led.claim {
				t.Fatalf("live claims = %+v, want the original claim left in place", live)
			}
		})
	}
}

// primaryRoute is a spec's first POST route, or its only method's first path.
func primaryRoute(spec resourceSpec) (string, string) {
	if paths := spec.routes[http.MethodPost]; len(paths) > 0 {
		return http.MethodPost, paths[0]
	}
	for method, paths := range spec.routes {
		return method, paths[0]
	}
	return "", ""
}

func TestOllamaEdgeTracksCompatibleAPIAndRealDeletes(t *testing.T) {
	h := fixtureHandlers(t, "ollama")
	for _, tc := range []struct {
		method, path string
		work         bool
	}{
		{http.MethodPost, "/v1/chat/completions", true},
		{http.MethodPost, "/v1/embeddings", true},
		{http.MethodPost, "/v1/messages", true},
		{http.MethodDelete, "/api/delete", true},
		// Ollama answers POST /api/delete with 405; it deletes nothing.
		{http.MethodPost, "/api/delete", false},
		{http.MethodGet, "/v1/models", false},
		{http.MethodDelete, "/api/chat", false},
	} {
		if got := h.isWork(httptest.NewRequest(tc.method, tc.path, nil)); got != tc.work {
			t.Errorf("%s %s work = %t, want %t", tc.method, tc.path, got, tc.work)
		}
	}
}

func TestWhisperEdgeKeepsModelSwitchAtTheLifecycleBoundary(t *testing.T) {
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	t.Cleanup(upstream.Close)
	h := fixtureHandlers(t, "whisper")
	h.Ledger = companiontest.NewHost(t).Ledger
	srv, err := h.server("127.0.0.1:0", upstream.URL, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/load", "/load/", "/%6coad"} {
		rec := httptest.NewRecorder()
		srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, route, strings.NewReader("fixture")))
		if rec.Code != http.StatusForbidden {
			t.Errorf("public %s status = %d, want 403", route, rec.Code)
		}
	}
	if n := upstreamCalls.Load(); n != 0 {
		t.Fatalf("rejected model mutation reached the worker %d times", n)
	}
	for _, route := range []string{"/asr", "/inference"} {
		if !h.Match(httptest.NewRequest(http.MethodPost, route, nil)) {
			t.Errorf("real inference path %s bypasses demand accounting", route)
		}
	}
	for _, route := range []string{"/health", "/detect-language"} {
		if h.Match(httptest.NewRequest(http.MethodPost, route, nil)) {
			t.Errorf("observation route %s should not wake a worker", route)
		}
	}
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "/health" {
		t.Fatalf("health routing changed: status=%d body=%q", rec.Code, rec.Body.String())
	}
}
