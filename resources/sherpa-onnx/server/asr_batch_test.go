package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

type offlineSTTFixture struct {
	calls int
}

func (f *offlineSTTFixture) Transcribe(_ context.Context, samples []float32) (string, error) {
	f.calls++
	return "fixture", nil
}

func (*offlineSTTFixture) CompositionSHA256() string { return "fixture-sha" }

func (*offlineSTTFixture) Close() {}

func TestOfflineSTTValidatesPCMBeforeDecoding(t *testing.T) {
	engine := &offlineSTTFixture{}
	handler := offlineSTTHandler(engine)
	for _, tc := range []struct {
		name string
		pcm  []byte
		want int
	}{
		{"empty", nil, http.StatusBadRequest},
		{"partial sample", []byte{0}, http.StatusBadRequest},
		{"oversize", make([]byte, 15*streamingSampleRate*2+2), http.StatusRequestEntityTooLarge},
		{"valid maximum", make([]byte, 15*streamingSampleRate*2), http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", bytes.NewReader(tc.pcm))
			req.Header.Set("Content-Type", "application/octet-stream")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("HTTP response = %d, want %d", rec.Code, tc.want)
			}
			if tc.want == http.StatusOK && rec.Body.String() != "{\"text\":\"fixture\",\"composition_sha256\":\"fixture-sha\"}\n" {
				t.Fatalf("unexpected response %q", rec.Body.String())
			}
		})
	}
	if engine.calls != 1 {
		t.Fatalf("decoder called %d times, want one", engine.calls)
	}
}

func TestOfflineSTTRejectsUnexpectedCompositionBeforeDecoding(t *testing.T) {
	engine := &offlineSTTFixture{}
	handler := offlineSTTHandler(engine)
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", bytes.NewReader([]byte{0, 0}))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Sherpa-Composition-SHA256", "different")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusPreconditionFailed || engine.calls != 0 {
		t.Fatalf("composition mismatch returned %d and made %d decoder calls", rec.Code, engine.calls)
	}

	req.Header.Set("X-Sherpa-Composition-SHA256", engine.CompositionSHA256())
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || engine.calls != 1 {
		t.Fatalf("matching composition returned %d and made %d decoder calls", rec.Code, engine.calls)
	}
}

func TestOfflineSTTHealthReportsCompositionWithoutDecoding(t *testing.T) {
	engine := &offlineSTTFixture{}
	rec := httptest.NewRecorder()
	offlineSTTHealthHandler(engine).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz/offline-stt", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"composition_sha256\":\"fixture-sha\"}\n" || engine.calls != 0 {
		t.Fatalf("health response %d %q, decoder calls %d", rec.Code, rec.Body.String(), engine.calls)
	}
}

func TestOfflineOnlyServiceReadiness(t *testing.T) {
	handler := newSpeechServiceHandler(nil, nil, nil, nil, &offlineSTTFixture{})
	for path, want := range map[string]int{
		"/healthz":             http.StatusOK,
		"/healthz/offline-stt": http.StatusOK,
		"/healthz/stt":         http.StatusServiceUnavailable,
		"/healthz/tts":         http.StatusServiceUnavailable,
		"/healthz/speaker":     http.StatusServiceUnavailable,
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("%s returned %d, want %d", path, rec.Code, want)
		}
	}
}

type blockingOfflineFixture struct {
	offlineSTTFixture
	started chan struct{}
}

func (f *blockingOfflineFixture) Transcribe(ctx context.Context, _ []float32) (string, error) {
	if f.calls == 0 {
		f.calls++
		close(f.started)
		<-ctx.Done()
		return "", ctx.Err()
	}
	f.calls++
	return "fixture", nil
}

func TestOfflineSTTAdmissionAndCancellation(t *testing.T) {
	engine := &blockingOfflineFixture{started: make(chan struct{})}
	handler := offlineSTTHandler(engine)
	request := func(ctx context.Context) *http.Request {
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/audio/transcriptions", bytes.NewReader([]byte{0, 0}))
		r.Header.Set("Content-Type", "application/octet-stream")
		return r
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(httptest.NewRecorder(), request(ctx))
	}()
	select {
	case <-engine.started:
	case <-time.After(time.Second):
		t.Fatal("decoder did not start")
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request(t.Context()))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("concurrent call returned %d, want busy", rec.Code)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("canceled request did not release its slot")
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, request(t.Context()))
	if rec.Code != http.StatusOK || engine.calls != 2 {
		t.Fatalf("retry returned %d with %d decoder calls", rec.Code, engine.calls)
	}
}

type timedOutPCM struct{}

func (timedOutPCM) Read([]byte) (int, error) { return 0, os.ErrDeadlineExceeded }

func TestOfflineSTTUploadTimeoutReleasesSlot(t *testing.T) {
	engine := &offlineSTTFixture{}
	handler := offlineSTTHandler(engine)
	for _, tc := range []struct {
		body io.Reader
		want int
	}{
		{timedOutPCM{}, http.StatusRequestTimeout},
		{bytes.NewReader([]byte{0, 0}), http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", tc.body)
		req.Header.Set("Content-Type", "application/octet-stream")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("response = %d, want %d", rec.Code, tc.want)
		}
	}
	if engine.calls != 1 {
		t.Fatalf("got %d decoder calls, want one", engine.calls)
	}
}
