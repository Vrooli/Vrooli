package voiceclone_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"github.com/vrooli/api-core/cloneconsent"
	"github.com/vrooli/api-core/voicepcm"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	hc "audio-tools/handlers/voiceclone"
	"audio-tools/internal/logx"
	"audio-tools/internal/server"
	intclone "audio-tools/internal/voiceclone"
	"audio-tools/testsupport/testutil/mocks"

	"github.com/vrooli/api-core/schedule"
)

type stubEngine struct {
	calls int
	res   intclone.CloneResult
	err   error
}

func (s *stubEngine) Synthesize(_ context.Context, _ intclone.CloneRequest) (intclone.CloneResult, error) {
	s.calls++
	return s.res, s.err
}
func (s *stubEngine) Status() intclone.EngineStatus {
	return intclone.EngineStatus{RouteID: intclone.RouteID, Available: true, ModelPresent: true, PythonPresent: true}
}
func (s *stubEngine) Close() error { return nil }

type stubExtractor struct {
	calls int
	res   intclone.ExtractResult
	err   error
}

func (s *stubExtractor) Extract(_ context.Context, _ intclone.ExtractRequest) (intclone.ExtractResult, error) {
	s.calls++
	return s.res, s.err
}
func (s *stubExtractor) Status() intclone.ExtractorStatus {
	return intclone.ExtractorStatus{RouteID: intclone.ExtractionRoute, Available: true, PythonPresent: true}
}
func (s *stubExtractor) Close() error { return nil }

func wavBytes(sr int, seconds float64, amp float64) []byte {
	frames := int(float64(sr) * seconds)
	dataLen := frames * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sr))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sr*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))
	off := 44
	for i := 0; i < frames; i++ {
		v := amp * math.Sin(2*math.Pi*220*float64(i)/float64(sr))
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(int16(math.Round(v*32767))))
		off += 2
	}
	return buf
}

func multipartBody(t *testing.T, fields map[string][]byte) (*bytes.Buffer, string) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for name, data := range fields {
		fw, err := mw.CreateFormFile(name, name+".bin")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &b, mw.FormDataContentType()
}

func newHandlerServer(t *testing.T, engine *stubEngine, extractor *stubExtractor) (*httptest.Server, *cloneconsent.Authority, time.Time, []byte, []byte) {
	t.Helper()
	dir := t.TempDir()
	key := bytes.Repeat([]byte{9}, 32)
	auth, err := cloneconsent.NewAuthority(key, dir+"/revocations.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)
	svc := intclone.NewServiceWithDeps(intclone.Config{}, auth, engine, extractor, func() time.Time { return now }, nil)
	srv := server.New(server.Deps{Clock: schedule.System(), Logger: &mocks.FakeLogger{}},
		hc.Module(hc.Deps{Service: svc, Logger: logx.Std{}, Clock: schedule.System()}))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	source := wavBytes(24000, 4.0, 0.2)
	rec, err := auth.Issue(cloneconsent.ConsentRecord{
		ConsentID: "vc-http-1", RightsHolder: "Project synthetic voice",
		SpeakerLabel: "au8-target", SourceOrigin: "synthetic-local-tts",
		SourceText: "hello", Attestation: "Project owns and consents to this synthetic voice.",
		SourceSHA256: cloneconsent.SHA256Hex(source),
		ExpiresAt:    now.Add(2 * time.Hour).Format(time.RFC3339),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(rec)
	return ts, auth, now, source, raw
}

func doMultipart(t *testing.T, url string, fields map[string][]byte) *http.Response {
	t.Helper()
	body, ct := multipartBody(t, fields)
	req, err := http.NewRequest(http.MethodPost, url, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", ct)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestReadinessRoute(t *testing.T) {
	ts, _, _, _, _ := newHandlerServer(t, &stubEngine{}, &stubExtractor{})
	resp, err := http.Get(ts.URL + "/v1/voiceclone/readiness")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["explicit_operation"] != true || body["ordinary_tts_reachable"] != false {
		t.Fatalf("unexpected readiness: %+v", body)
	}
	guard, _ := body["consent_guard"].(map[string]any)
	if guard["enabled"] != true || guard["recheck_at_egress"] != true {
		t.Fatalf("consent guard missing: %+v", guard)
	}
}

func TestSynthesizeRefusesWithoutConsentAndReturnsNoAudio(t *testing.T) {
	engine := &stubEngine{}
	ts, _, _, source, _ := newHandlerServer(t, engine, &stubExtractor{})
	resp := doMultipart(t, ts.URL+"/v1/voiceclone/synthesize", map[string][]byte{
		"source": source, "text": []byte("hello"),
	})
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if engine.calls != 0 {
		t.Fatalf("engine called without consent")
	}
	if bytes.HasPrefix(body, []byte("RIFF")) {
		t.Fatal("refusal returned audio")
	}
	var e map[string]string
	if err := json.Unmarshal(body, &e); err != nil || e["error"] != "consent_required" {
		t.Fatalf("error body = %s", body)
	}
}

func TestSynthesizeSuccessHeadersAndSmallSampleGuard(t *testing.T) {
	outWAV := wavBytes(24000, 1.5, 0.2)
	engine := &stubEngine{res: intclone.CloneResult{WAV: outWAV, GenMs: 100, LoadMs: 20}}
	ts, auth, now, source, raw := newHandlerServer(t, engine, &stubExtractor{})
	resp := doMultipart(t, ts.URL+"/v1/voiceclone/synthesize", map[string][]byte{
		"source": source, "consent": raw, "text": []byte("Please leave the blue lantern."),
	})
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if len(body) != len(outWAV) || !bytes.HasPrefix(body, []byte("RIFF")) {
		t.Fatalf("response body is not a conditioned clone WAV: len=%d", len(body))
	}
	if info, err := voicepcm.WAVInfo(body); err != nil || info.DurationMs < 1490 {
		t.Fatalf("conditioned output invalid: %+v err=%v", info, err)
	}
	if resp.Header.Get("X-Voiceclone-Consent-Id") != "vc-http-1" ||
		resp.Header.Get("X-Voiceclone-Route") != intclone.RouteID ||
		resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("missing headers: %v", resp.Header)
	}
	if engine.calls != 1 {
		t.Fatalf("engine calls = %d", engine.calls)
	}

	// Short sample, validly signed: rejected by the small-sample guard.
	short := wavBytes(24000, 1.0, 0.2)
	rec, err := auth.Issue(cloneconsent.ConsentRecord{
		ConsentID: "vc-short-http", RightsHolder: "r", Attestation: "a",
		SourceSHA256: cloneconsent.SHA256Hex(short),
		ExpiresAt:    now.Add(time.Hour).Format(time.RFC3339),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	rawShort, _ := json.Marshal(rec)
	resp2 := doMultipart(t, ts.URL+"/v1/voiceclone/synthesize", map[string][]byte{
		"source": short, "consent": rawShort, "text": []byte("hello"),
	})
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnprocessableEntity {
		b, _ := io.ReadAll(resp2.Body)
		t.Fatalf("short status = %d body=%s", resp2.StatusCode, b)
	}
	if engine.calls != 1 {
		t.Fatalf("engine called after small-sample refusal")
	}
}

func TestSynthesizeRevokedConsentAfterInferenceReturns403(t *testing.T) {
	engine := &stubEngine{res: intclone.CloneResult{WAV: wavBytes(24000, 1.0, 0.2)}}
	ts, auth, now, source, raw := newHandlerServer(t, engine, &stubExtractor{})
	if err := auth.Revoke("vc-http-1", "revoked-before-request", now); err != nil {
		t.Fatal(err)
	}
	resp := doMultipart(t, ts.URL+"/v1/voiceclone/synthesize", map[string][]byte{
		"source": source, "consent": raw, "text": []byte("hello"),
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || engine.calls != 0 {
		t.Fatalf("status=%d calls=%d", resp.StatusCode, engine.calls)
	}
}

func TestExtractRouteReturnsAudioAndTelemetry(t *testing.T) {
	in := wavBytes(16000, 2.0, 0.1)
	out := wavBytes(16000, 2.0, 0.2)
	ext := &stubExtractor{res: intclone.ExtractResult{
		WAV: out, SampleRate: 16000, DurationMs: 2000,
		Stats: intclone.ExtractionStats{SNREstDB: 8.5, HFRatio: 0.12, DenoiseApplied: true},
	}}
	ts, _, _, _, _ := newHandlerServer(t, &stubEngine{}, ext)
	resp := doMultipart(t, ts.URL+"/v1/voiceclone/extract", map[string][]byte{
		"audio": in, "target": in,
	})
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if !bytes.Equal(body, out) {
		t.Fatal("extract body mismatch")
	}
	if resp.Header.Get("X-Extract-Snr-Est-Db") != "8.50" || resp.Header.Get("X-Extract-Denoise-Applied") != "true" {
		t.Fatalf("stats headers missing: %v", resp.Header)
	}
	before, err1 := strconv.ParseFloat(resp.Header.Get("X-Extract-Target-Match-Before"), 64)
	after, err2 := strconv.ParseFloat(resp.Header.Get("X-Extract-Target-Match-After"), 64)
	if err1 != nil || err2 != nil || before < 0.99 || after < 0.99 {
		t.Fatalf("target match headers before=%v after=%v", resp.Header.Get("X-Extract-Target-Match-Before"), resp.Header.Get("X-Extract-Target-Match-After"))
	}
	if ext.calls != 1 {
		t.Fatalf("extractor calls = %d", ext.calls)
	}
}

func TestExtractRejectsBadAudio(t *testing.T) {
	ext := &stubExtractor{}
	ts, _, _, _, _ := newHandlerServer(t, &stubEngine{}, ext)
	resp := doMultipart(t, ts.URL+"/v1/voiceclone/extract", map[string][]byte{"audio": []byte("nope")})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || ext.calls != 0 {
		t.Fatalf("status=%d calls=%d", resp.StatusCode, ext.calls)
	}
}

func TestQualifyScoresOnlyConsentedAudioAndDoesNotReturnIdentifiers(t *testing.T) {
	// The approved tone is 24 kHz and the generated tone is 16 kHz.
	engine := &stubEngine{res: intclone.CloneResult{WAV: wavBytes(16000, 1.5, .2)}}
	ts, _, _, source, raw := newHandlerServer(t, engine, &stubExtractor{})
	for _, tc := range []struct {
		qualify string
		consent []byte
		status  int
	}{
		{"true", nil, http.StatusForbidden},
		{"unclear", raw, http.StatusBadRequest},
		{"true", raw, http.StatusOK},
	} {
		resp := doMultipart(t, ts.URL+"/v1/voiceclone/synthesize", map[string][]byte{
			"source": source, "consent": tc.consent, "text": []byte("private script"), "qualify": []byte(tc.qualify),
		})
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != tc.status || resp.Header.Get("Content-Type") != "application/json" ||
			resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Voiceclone-Consent-Id") != "" {
			t.Fatalf("expected uncached JSON, got %v, %v, %v", resp.StatusCode, resp.Header, err)
		}
		for _, secret := range []string{"RIFF", "vc-http-1", "private script", "hello", cloneconsent.SHA256Hex(source)} {
			if bytes.Contains(body, []byte(secret)) {
				t.Fatal("measurement leaked request data")
			}
		}
		if tc.status == http.StatusOK {
			var got intclone.Qualification
			if err := json.Unmarshal(body, &got); err != nil || got.RouteID != intclone.RouteID || got.Job != "clone" || !got.Result.Passed || got.SourceDurationMs != 4000 {
				t.Fatalf("measurement=%s, err=%v", body, err)
			}
		}
	}
	if engine.calls != 1 {
		t.Fatalf("calls = %d, want only the admitted request", engine.calls)
	}
}

func TestQualificationDoesNotEchoWorkerDiagnostics(t *testing.T) {
	engine := &stubEngine{err: fmt.Errorf("%w: private script", intclone.ErrEngineFailed)}
	ts, _, _, source, raw := newHandlerServer(t, engine, &stubExtractor{})
	resp := doMultipart(t, ts.URL+"/v1/voiceclone/synthesize", map[string][]byte{
		"source": source, "consent": raw, "text": []byte("private script"), "qualify": []byte("true"),
	})
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusBadGateway || !bytes.Contains(body, []byte("engine_failed")) || bytes.Contains(body, []byte("private script")) {
		t.Fatal("expected only the public worker failure class")
	}
}

func TestVoiceClonePayloadDeclarationsMatchHTTP(t *testing.T) {
	want := map[string][2]string{
		"voiceclone.readiness":  {"none", "json"},
		"voiceclone.extract":    {"multipart/form-data", "binary"},
		"voiceclone.synthesize": {"multipart/form-data", "binary"},
	}
	for _, endpoint := range hc.Endpoints {
		expected, ok := want[endpoint.ID]
		if !ok || endpoint.RESTException == nil || endpoint.RESTException.ProtoPayloads == nil {
			t.Errorf("%s must declare its request, response and error payloads", endpoint.ID)
			continue
		}
		payloads := endpoint.RESTException.ProtoPayloads
		if payloads.Request.Transport != expected[0] || payloads.Response.Transport != expected[1] || payloads.Error.Transport != "json" ||
			payloads.Error.Conformance != "external_shape" || payloads.Response.Conformance != "external_shape" {
			t.Errorf("%s has incompatible payload declarations: %+v", endpoint.ID, payloads)
		}
		delete(want, endpoint.ID)
	}
	if len(want) > 0 {
		t.Errorf("missing endpoint declarations: %v", want)
	}
}
