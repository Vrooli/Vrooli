//go:build cgo && sherpa_onnx

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestNativeSpeakerInfoExposesVerificationFloor(t *testing.T) {
	recorder := httptest.NewRecorder()
	native := &nativeSpeakerRuntime{}
	native.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/info", nil))
	var info struct {
		MinVerifyVoicedSeconds float64 `json:"min_verify_voiced_seconds"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusOK || info.MinVerifyVoicedSeconds != nativeSpeakerMinVerify {
		t.Fatalf("info = %+v (status %d); want threshold %.2fs", info, recorder.Code, nativeSpeakerMinVerify)
	}
}

func TestNativeSpeakerStatusDuringModelWorkAndAfterClose(t *testing.T) {
	native := &nativeSpeakerRuntime{provider: "cpu"}
	native.speakerReady.Store(true)
	native.separationRate.Store(44100)
	native.lifetime.RLock()
	native.embeddingMu.Lock()
	native.separationMu.Lock()

	type status struct {
		ready *httptest.ResponseRecorder
		info  *httptest.ResponseRecorder
	}
	statuses := make(chan status, 1)
	go func() {
		ready := httptest.NewRecorder()
		info := httptest.NewRecorder()
		native.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/ready", nil))
		native.ServeHTTP(info, httptest.NewRequest(http.MethodGet, "/v1/info", nil))
		statuses <- status{ready: ready, info: info}
	}()
	var during status
	select {
	case during = <-statuses:
	case <-time.After(time.Second):
	}
	native.separationMu.Unlock()
	native.embeddingMu.Unlock()
	native.lifetime.RUnlock()
	if during.ready == nil {
		t.Fatal("status waited on model work")
	}
	if during.ready.Code != http.StatusOK || !strings.Contains(during.ready.Body.String(), `"separation_model_loaded":true`) ||
		during.info.Code != http.StatusOK || !strings.Contains(during.info.Body.String(), `"extraction_sample_rate":44100`) {
		t.Fatalf("unexpected status during model work: %d %s, %d %s",
			during.ready.Code, during.ready.Body.String(), during.info.Code, during.info.Body.String())
	}

	native.Close()
	native.Close()
	ready := httptest.NewRecorder()
	native.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if ready.Code != http.StatusServiceUnavailable || !strings.Contains(ready.Body.String(), `"separation_model_loaded":false`) {
		t.Fatalf("unexpected status after close: %d %s", ready.Code, ready.Body.String())
	}
}

func TestNativeSpeakerBatchPreservesOrderAndPerProfileErrors(t *testing.T) {
	native := &nativeSpeakerRuntime{profileDir: t.TempDir(), modelName: nativeSpeakerModelName, modelDim: 2}
	for _, profile := range []*nativeSpeakerProfile{
		{ID: "current", ModelName: native.modelName, EmbeddingDim: 2, Clips: []nativeSpeakerClip{{ClipID: "one"}}},
		{ID: "old", ModelName: "previous/model", EmbeddingDim: 2},
		{ID: "old-dimension", ModelName: native.modelName, EmbeddingDim: 3},
	} {
		if err := native.saveProfile(profile); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(native.profilePath("broken"), []byte("{bad JSON"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(newHandlerWithEncoderStreamingAndSpeaker(nil, fakeEncoder{}, nil, native))
	defer server.Close()
	silence := make([]byte, nativeSpeakerSampleRate*2)
	status, _, body := speakerHTTPMultipart(t, http.MethodPost, server.URL+"/v1/verify-batch", map[string]string{
		"profile_ids": `["old","current","missing"," ","broken"," current ","../unsafe","old-dimension"]`, "threshold": "0.63",
	}, silence)
	var response nativeSpeakerBatchResponse
	if err := json.Unmarshal(body, &response); err != nil || status != http.StatusOK {
		t.Fatalf("batch status=%d body=%s decode=%v", status, body, err)
	}
	if len(response.Results) != 8 || len(response.Errors) != 3 {
		t.Fatalf("unexpected response shape: %s", body)
	}
	for _, position := range []int{0, 2, 3, 4, 6, 7} {
		if response.Results[position] != nil {
			t.Fatalf("unexpected result at %d: %s", position, body)
		}
	}
	for _, position := range []int{0, 7} {
		problem := response.Errors[position]
		if problem == nil || problem.Status != 409 || problem.Code != "speaker_model_mismatch" {
			t.Fatalf("model mismatch at %d lost its type: %s", position, body)
		}
	}
	if problem := response.Errors[4]; problem == nil || problem.Status != 500 || problem.Error == "" {
		t.Fatalf("unreadable profile lost its error: %s", body)
	}
	got := response.Results[1]
	if got == nil || !reflect.DeepEqual(got, response.Results[5]) || got.Sufficient || got.Matched ||
		got.ProfileID != "current" || got.Threshold != 0.63 || got.AudioSeconds != 1 || got.NClips != 1 {
		t.Fatalf("insufficient speech or duplicate result differs: %s", body)
	}
	status, _, body = speakerHTTPMultipart(t, http.MethodPost, server.URL+"/v1/verify", map[string]string{
		"profile_id": "current", "threshold": "0.63",
	}, silence)
	var unary nativeSpeakerVerification
	if err := json.Unmarshal(body, &unary); err != nil || status != http.StatusOK {
		t.Fatalf("unary status=%d body=%s decode=%v", status, body, err)
	}
	unary.DurationMS = got.DurationMS
	if unary != *got {
		t.Fatalf("batch=%+v, unary=%+v", *got, unary)
	}
}

func TestNativeSpeakerBatchBoundsRequest(t *testing.T) {
	native := &nativeSpeakerRuntime{profileDir: t.TempDir(), modelName: nativeSpeakerModelName, modelDim: 2}
	if err := native.saveProfile(&nativeSpeakerProfile{ID: "current", ModelName: native.modelName, EmbeddingDim: 2}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(newHandlerWithEncoderStreamingAndSpeaker(nil, fakeEncoder{}, nil, native))
	defer server.Close()
	verifyBatch := func(ids string, audio []byte) (int, []byte) {
		t.Helper()
		status, _, body := speakerHTTPMultipart(t, http.MethodPost, server.URL+"/v1/verify-batch", map[string]string{"profile_ids": ids}, audio)
		return status, body
	}
	for _, ids := range []string{
		"", `null`, `{"id":"x"}`, `["only-one"]`, `["valid",null]`, `["valid",1]`,
		"[" + strings.Repeat(`"id",`, nativeSpeakerBatchLimit) + `"extra"]`,
		strings.Repeat(" ", nativeSpeakerBatchIDsLimit) + `["a","b"]`,
	} {
		if status, _ := verifyBatch(ids, []byte{0, 0}); status != http.StatusBadRequest {
			t.Fatalf("invalid profile_ids length=%d returned HTTP %d", len(ids), status)
		}
	}
	boundary := "[" + strings.Repeat(`"missing",`, nativeSpeakerBatchLimit-1) + `""]`
	if status, body := verifyBatch(boundary, []byte{0, 0}); status != http.StatusOK || bytes.Contains(body, []byte(`"errors"`)) ||
		strings.Count(string(body), "null") != nativeSpeakerBatchLimit {
		t.Fatalf("valid maximum shape refused: status=%d body=%s", status, body)
	}
	if status, _ := verifyBatch(`["current","missing"]`, nil); status != http.StatusBadRequest {
		t.Fatalf("missing audio returned HTTP %d", status)
	}
	// A nominal WAV with a tiny sample rate would expand to ~17 million
	// samples. Refuse it before allocating the resampled buffer.
	audio, err := encodeWAV(Audio{Samples: make([]float32, 1100), SampleRate: 16000})
	if err != nil {
		t.Fatal(err)
	}
	binary.LittleEndian.PutUint32(audio[24:28], 1)
	if status, body := verifyBatch(`["current","missing"]`, audio); status != http.StatusBadRequest || !bytes.Contains(body, []byte("decoded sample limit")) {
		t.Fatalf("oversized decoded waveform returned HTTP %d, body=%s", status, body)
	}
}

// TestNativeSpeakerRuntimeSmoke exercises the actual embedding and separation
// C APIs with managed model artifacts. It is opt-in because these models are
// deliberately external resource data, not repository fixtures.
func TestNativeSpeakerRuntimeSmoke(t *testing.T) {
	model := os.Getenv("SHERPA_ONNX_SPEAKER_MODEL")
	separation := os.Getenv("SHERPA_ONNX_SEPARATION_MODEL_DIR")
	wavPath := os.Getenv("SHERPA_ONNX_SPEAKER_TEST_WAV")
	if model == "" || separation == "" || wavPath == "" {
		t.Skip("set SHERPA_ONNX_SPEAKER_MODEL, SHERPA_ONNX_SEPARATION_MODEL_DIR, and SHERPA_ONNX_SPEAKER_TEST_WAV")
	}
	t.Setenv("SHERPA_ONNX_SPEAKER_MODEL", model)
	t.Setenv("SHERPA_ONNX_SEPARATION_MODEL_DIR", separation)
	t.Setenv("SPEAKER_VERIFICATION_PROFILE_DIR", t.TempDir())
	runtime, err := newSpeakerRuntimeFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	native := runtime.(*nativeSpeakerRuntime)
	defer native.Close()
	if native.separator != nil {
		t.Fatal("source separation model loaded before first separation request")
	}
	raw, err := os.ReadFile(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	samples, rate, err := decodeSpeakerAudio(raw)
	if err != nil {
		t.Fatal(err)
	}
	voiced, seconds := trimSpeakerAudio(samples, rate)
	if seconds < nativeSpeakerMinVerify {
		t.Fatalf("test audio voiced duration = %.2fs", seconds)
	}
	embedding, err := native.embed(voiced)
	if err != nil {
		t.Fatal(err)
	}
	if len(embedding) != native.modelDim {
		t.Fatalf("embedding dimension = %d, want %d", len(embedding), native.modelDim)
	}
	cleaned, score, err := native.separate(samples, rate, []nativeSpeakerClip{{Embedding: embedding}})
	if err != nil {
		t.Fatal(err)
	}
	if len(cleaned) == 0 {
		t.Fatal("source separation returned no samples")
	}
	if native.separator == nil {
		t.Fatal("source separation model was not loaded on first use")
	}
	t.Logf("embedding_dim=%d separation_samples=%d selected_score=%.4f", len(embedding), len(cleaned), score)
}

// TestNativeSpeakerHTTPContract exercises the production HTTP boundary with
// real model handles. It is opt-in because the model bundle is external
// resource data, but it deliberately covers the lifecycle that unit tests
// cannot prove: enroll, verify, extract, model mismatch, and deletion.
func TestNativeSpeakerHTTPContract(t *testing.T) {
	if os.Getenv("SHERPA_ONNX_SPEAKER_HTTP_TEST") != "1" {
		t.Skip("set SHERPA_ONNX_SPEAKER_HTTP_TEST=1 to run the native HTTP contract")
	}
	model := os.Getenv("SHERPA_ONNX_SPEAKER_MODEL")
	separation := os.Getenv("SHERPA_ONNX_SEPARATION_MODEL_DIR")
	wavPath := os.Getenv("SHERPA_ONNX_SPEAKER_TEST_WAV")
	if model == "" || separation == "" || wavPath == "" {
		t.Skip("set the native speaker model, separation directory, and test WAV")
	}
	t.Setenv("SPEAKER_VERIFICATION_PROFILE_DIR", t.TempDir())
	runtime, err := newSpeakerRuntimeFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	native := runtime.(*nativeSpeakerRuntime)
	defer native.Close()
	server := httptest.NewServer(native)
	defer server.Close()
	audio, err := os.ReadFile(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	readyStatus, readyBody := speakerHTTPGet(t, server.URL+"/ready")
	if readyStatus != http.StatusOK || !bytes.Contains(readyBody, []byte(`"speaker_model_loaded":true`)) || !bytes.Contains(readyBody, []byte(`"separation_model_loaded":false`)) {
		t.Fatalf("initial readiness status=%d body=%s", readyStatus, readyBody)
	}

	status, _, body := speakerHTTPMultipart(t, http.MethodPost, server.URL+"/v1/profiles", map[string]string{
		"profile_id": "http-contract", "display_name": "HTTP Contract", "label": "native",
	}, audio)
	if status != http.StatusOK {
		t.Fatalf("enroll status=%d body=%s", status, body)
	}
	configuredSeparatorDir := native.separatorDir
	native.separatorDir = filepath.Join(t.TempDir(), "missing-separation-models")
	status, _, body = speakerHTTPMultipart(t, http.MethodPost, server.URL+"/v1/extract", map[string]string{
		"profile_id": "http-contract", "verify": "true",
	}, audio)
	if status != http.StatusServiceUnavailable || !bytes.Contains(body, []byte("source separation vocals model")) {
		t.Fatalf("missing separation model status=%d body=%s", status, body)
	}
	readyStatus, readyBody = speakerHTTPGet(t, server.URL+"/ready")
	if readyStatus != http.StatusOK || !bytes.Contains(readyBody, []byte(`"speaker_model_loaded":true`)) || !bytes.Contains(readyBody, []byte(`"separation_model_loaded":false`)) {
		t.Fatalf("readiness after unavailable extraction status=%d body=%s", readyStatus, readyBody)
	}
	native.separatorDir = configuredSeparatorDir

	status, _, body = speakerHTTPMultipart(t, http.MethodPost, server.URL+"/v1/verify", map[string]string{
		"profile_id": "http-contract", "threshold": "0.5",
	}, audio)
	if status != http.StatusOK || !bytes.Contains(body, []byte(`"sufficient":true`)) || bytes.Contains(body, []byte(`"duration_ms":0`)) {
		t.Fatalf("verify status=%d body=%s", status, body)
	}

	status, headers, separated := speakerHTTPMultipart(t, http.MethodPost, server.URL+"/v1/extract", map[string]string{
		"profile_id": "http-contract", "verify": "true",
	}, audio)
	if status != http.StatusOK || len(separated) == 0 || headers.Get("X-Duration-Ms") == "0" {
		t.Fatalf("extract status=%d bytes=%d duration=%q", status, len(separated), headers.Get("X-Duration-Ms"))
	}
	readyStatus, readyBody = speakerHTTPGet(t, server.URL+"/ready")
	if readyStatus != http.StatusOK || !bytes.Contains(readyBody, []byte(`"speaker_model_loaded":true`)) || !bytes.Contains(readyBody, []byte(`"separation_model_loaded":true`)) {
		t.Fatalf("readiness after extraction status=%d body=%s", readyStatus, readyBody)
	}
	empty := &nativeSpeakerProfile{ID: "empty", ModelName: native.modelName, EmbeddingDim: native.modelDim, SampleRate: nativeSpeakerSampleRate}
	if err := native.saveProfile(empty); err != nil {
		t.Fatal(err)
	}
	status, _, body = speakerHTTPMultipart(t, http.MethodPost, server.URL+"/v1/extract", map[string]string{
		"profile_id": "empty", "verify": "true",
	}, audio)
	if status != http.StatusConflict || !bytes.Contains(body, []byte("no enrollment clips")) {
		t.Fatalf("empty profile extraction status=%d body=%s", status, body)
	}

	legacy := &nativeSpeakerProfile{ID: "legacy", ModelName: "previous/model", EmbeddingDim: native.modelDim, SampleRate: nativeSpeakerSampleRate, Clips: []nativeSpeakerClip{{Embedding: make([]float32, native.modelDim)}}}
	if err := native.saveProfile(legacy); err != nil {
		t.Fatal(err)
	}
	status, _, body = speakerHTTPMultipart(t, http.MethodPost, server.URL+"/v1/verify", map[string]string{
		"profile_id": "legacy", "threshold": "0.5",
	}, audio)
	if status != http.StatusConflict || !bytes.Contains(body, []byte(`"code":"speaker_model_mismatch"`)) || bytes.Contains(body, []byte(`"score"`)) {
		t.Fatalf("mismatch status=%d body=%s", status, body)
	}

	status, _, body = speakerHTTPMultipart(t, http.MethodDelete, server.URL+"/v1/profiles/http-contract", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", status, body)
	}
}

func speakerHTTPGet(t *testing.T, endpoint string) (int, []byte) {
	t.Helper()
	resp, err := http.Get(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func speakerHTTPMultipart(t *testing.T, method, endpoint string, fields map[string]string, audio []byte) (int, http.Header, []byte) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if audio != nil {
		part, err := writer.CreateFormFile("audio", "test.wav")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(audio); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, endpoint, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	result, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, result
}
