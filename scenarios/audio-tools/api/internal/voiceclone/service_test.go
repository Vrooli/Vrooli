package voiceclone

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	. "github.com/vrooli/api-core/cloneconsent"
	. "github.com/vrooli/api-core/voicepcm"
	"math"
	"path/filepath"
	"testing"
	"time"
)

type fakeEngine struct {
	calls int
	req   CloneRequest
	res   CloneResult
	err   error
	onRun func()
}

func (f *fakeEngine) Synthesize(_ context.Context, req CloneRequest) (CloneResult, error) {
	f.calls++
	f.req = req
	if f.onRun != nil {
		f.onRun()
	}
	return f.res, f.err
}
func (f *fakeEngine) Status() EngineStatus { return EngineStatus{RouteID: RouteID, Available: true} }
func (f *fakeEngine) Close() error         { return nil }

type fakeExtractor struct {
	calls int
	res   ExtractResult
	err   error
}

func (f *fakeExtractor) Extract(_ context.Context, _ ExtractRequest) (ExtractResult, error) {
	f.calls++
	return f.res, f.err
}
func (f *fakeExtractor) Status() ExtractorStatus {
	return ExtractorStatus{RouteID: ExtractionRoute, Available: true}
}
func (f *fakeExtractor) Close() error { return nil }

func testService(t *testing.T, engine CloneEngine, extractor Extractor) (*Service, *Authority, time.Time, []byte, []byte) {
	t.Helper()
	auth, now, _ := newTestAuthority(t)
	svc := NewServiceWithDeps(Config{}, auth, engine, extractor, func() time.Time { return now }, nil)
	source := synthWAV(24000, 1, 4.0, 0.2, 0)
	rec := validConsent(t, auth, now, SHA256Hex(source))
	raw, _ := json.Marshal(rec)
	return svc, auth, now, source, raw
}

func TestSynthesizeRequiresConsentBeforeEngine(t *testing.T) {
	engine := &fakeEngine{}
	svc, _, _, source, _ := testService(t, engine, nil)
	// Empty consent fails closed.
	_, err := svc.Synthesize(context.Background(), SynthesizeInput{SourceWAV: source, Text: "hello"})
	if !errors.Is(err, ErrConsentMissing) {
		t.Fatalf("empty consent err = %v", err)
	}
	// Malformed consent fails closed.
	_, err = svc.Synthesize(context.Background(), SynthesizeInput{SourceWAV: source, ConsentJSON: []byte("{"), Text: "hello"})
	if !errors.Is(err, ErrConsentInvalid) {
		t.Fatalf("malformed consent err = %v", err)
	}
	if engine.calls != 0 {
		t.Fatalf("engine called %d times without consent", engine.calls)
	}
}

func TestSynthesizeRejectsMissingSignatureInvalidDigestAndSmallSample(t *testing.T) {
	engine := &fakeEngine{}
	svc, auth, now, _, _ := testService(t, engine, nil)
	source := synthWAV(24000, 1, 4.0, 0.2, 0)
	rec := validConsent(t, auth, now, SHA256Hex(source))
	raw, _ := json.Marshal(rec)

	// Correct record but tampered source: digest mismatch.
	other := synthWAV(24000, 1, 4.0, 0.15, 0)
	_, err := svc.Synthesize(context.Background(), SynthesizeInput{SourceWAV: other, ConsentJSON: raw, Text: "hello"})
	if !errors.Is(err, ErrConsentDigestMismatch) {
		t.Fatalf("digest mismatch err = %v", err)
	}

	// Untrusted (unsigned) record for a short sample: consent is checked first.
	short := synthWAV(24000, 1, 2.0, 0.2, 0)
	recShort := rec
	recShort.SourceSHA256 = SHA256Hex(short)
	recShort.Signature = ""
	rawShort, _ := json.Marshal(recShort)
	_, err = svc.Synthesize(context.Background(), SynthesizeInput{SourceWAV: short, ConsentJSON: rawShort, Text: "hello"})
	if !errors.Is(err, ErrConsentInvalid) {
		t.Fatalf("unsigned short err = %v", err)
	}

	// Properly signed but too-short sample: small-sample guard rejects.
	recValidShort, err := auth.Issue(ConsentRecord{
		ConsentID: "vc-short", RightsHolder: "r", Attestation: "a",
		SourceSHA256: SHA256Hex(short), ExpiresAt: now.Add(time.Hour).Format(time.RFC3339),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	rawValidShort, _ := json.Marshal(recValidShort)
	_, err = svc.Synthesize(context.Background(), SynthesizeInput{SourceWAV: short, ConsentJSON: rawValidShort, Text: "hello"})
	if !errors.Is(err, ErrSampleTooShort) {
		t.Fatalf("short sample err = %v", err)
	}
	if engine.calls != 0 {
		t.Fatalf("engine called %d times on refusals", engine.calls)
	}
}

func TestSynthesizeRejectsExpiredAndRevokedBeforeEngine(t *testing.T) {
	engine := &fakeEngine{}
	svc, auth, now, _, _ := testService(t, engine, nil)
	source := synthWAV(24000, 1, 4.0, 0.2, 0)
	digest := SHA256Hex(source)

	expired, err := auth.Issue(ConsentRecord{
		ConsentID: "vc-expired", RightsHolder: "r", Attestation: "a",
		SourceSHA256: digest, ExpiresAt: now.Add(time.Hour).Format(time.RFC3339),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	rawExpired, _ := json.Marshal(expired)
	svc.now = func() time.Time { return now.Add(2 * time.Hour) }
	_, err = svc.Synthesize(context.Background(), SynthesizeInput{SourceWAV: source, ConsentJSON: rawExpired, Text: "hello"})
	if !errors.Is(err, ErrConsentExpired) {
		t.Fatalf("expired err = %v", err)
	}

	svc.now = func() time.Time { return now }
	rec := validConsent(t, auth, now, digest)
	raw, _ := json.Marshal(rec)
	if err := auth.Revoke(rec.ConsentID, "test", now); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Synthesize(context.Background(), SynthesizeInput{SourceWAV: source, ConsentJSON: raw, Text: "hello"})
	if !errors.Is(err, ErrConsentRevoked) {
		t.Fatalf("revoked err = %v", err)
	}
	if engine.calls != 0 {
		t.Fatalf("engine called %d times", engine.calls)
	}
}

func TestSynthesizePassesConsentAndRechecksRevocationAtEgress(t *testing.T) {
	source := synthWAV(24000, 1, 4.0, 0.2, 0)
	auth, now, _ := newTestAuthority(t)
	rec := validConsent(t, auth, now, SHA256Hex(source))
	raw, _ := json.Marshal(rec)
	engine := &fakeEngine{res: CloneResult{WAV: synthWAV(24000, 1, 1.0, 0.2, 0), GenMs: 12, LoadMs: 3}}
	svc := NewServiceWithDeps(Config{}, auth, engine, nil, func() time.Time { return now }, nil)
	out, err := svc.Synthesize(context.Background(), SynthesizeInput{
		SourceWAV: source, ConsentJSON: raw, Text: "hello script", Language: "English",
	})
	if err != nil {
		t.Fatalf("valid synthesis refused: %v", err)
	}
	if engine.calls != 1 || engine.req.ReferenceText != rec.SourceText || engine.req.Text != "hello script" || engine.req.XVectorOnly {
		t.Fatalf("unexpected engine request: calls=%d req=%+v", engine.calls, engine.req)
	}
	if out.ConsentID != rec.ConsentID || out.SourceSHA256 != SHA256Hex(source) || len(out.WAV) == 0 || out.RouteID != RouteID {
		t.Fatalf("unexpected output: %+v", out)
	}

	// Revocation that lands while inference runs discards the generated audio.
	engine2 := &fakeEngine{res: CloneResult{WAV: synthWAV(24000, 1, 1.0, 0.2, 0)}}
	engine2.onRun = func() { _ = auth.Revoke(rec.ConsentID, "mid-flight", now) }
	svc2 := NewServiceWithDeps(Config{}, auth, engine2, nil, func() time.Time { return now }, nil)
	out2, err := svc2.Synthesize(context.Background(), SynthesizeInput{SourceWAV: source, ConsentJSON: raw, Text: "hello"})
	if !errors.Is(err, ErrConsentRevoked) {
		t.Fatalf("egress revocation err = %v", err)
	}
	if len(out2.WAV) != 0 {
		t.Fatal("revoked output leaked audio")
	}
}

func TestSynthesizeEngineErrorReturnsNoAudio(t *testing.T) {
	engine := &fakeEngine{err: ErrEngineUnavailable}
	svc, _, _, source, raw := testService(t, engine, nil)
	out, err := svc.Synthesize(context.Background(), SynthesizeInput{SourceWAV: source, ConsentJSON: raw, Text: "hello"})
	if !errors.Is(err, ErrEngineUnavailable) || len(out.WAV) != 0 {
		t.Fatalf("engine error out=%+v err=%v", out, err)
	}
}

func TestExtractEnhancesAndReportsTargetMatch(t *testing.T) {
	wav := synthWAV(16000, 1, 2.0, 0.2, 0)
	extractor := &fakeExtractor{res: ExtractResult{
		WAV: wav, Stats: ExtractionStats{SNREstDB: 9.5, HFRatio: 0.12, DenoiseApplied: true},
		SampleRate: 16000, DurationMs: 2000,
	}}
	svc, _, _, _, _ := testService(t, &fakeEngine{}, extractor)
	out, err := svc.Extract(context.Background(), ExtractInput{AudioWAV: wav, TargetWAV: wav})
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	if extractor.calls != 1 || len(out.WAV) == 0 || out.RouteID != ExtractionRoute {
		t.Fatalf("unexpected output: %+v", out)
	}
	if out.TargetMatchBefore == nil || out.TargetMatchAfter == nil || *out.TargetMatchAfter < 0.99 {
		t.Fatalf("target match missing: %v -> %v", out.TargetMatchBefore, out.TargetMatchAfter)
	}
	// Bad input is rejected before the extractor.
	_, err = svc.Extract(context.Background(), ExtractInput{AudioWAV: []byte("bad")})
	if !errors.Is(err, ErrAudioInvalid) || extractor.calls != 1 {
		t.Fatalf("invalid extract err=%v calls=%d", err, extractor.calls)
	}
}

func newTestAuthority(t *testing.T) (*Authority, time.Time, string) {
	t.Helper()
	dir := t.TempDir()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 7)
	}
	revPath := filepath.Join(dir, "revocations.jsonl")
	auth, err := NewAuthority(key, revPath)
	if err != nil {
		t.Fatal(err)
	}
	return auth, time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC), revPath
}

func validConsent(t *testing.T, auth *Authority, now time.Time, digest string) ConsentRecord {
	t.Helper()
	rec, err := auth.Issue(ConsentRecord{
		ConsentID: "vc-test-1", RightsHolder: "Test rights holder",
		SpeakerLabel: "synthetic-a", SourceOrigin: "synthetic-local-tts",
		SourceSHA256: digest, SourceText: "hello world",
		Attestation: "I consent to cloning this synthetic voice locally.",
		ExpiresAt:   now.Add(2 * time.Hour).Format(time.RFC3339),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func synthWAV(sampleRate, channels int, durationSec float64, amplitude float64, silentFromSec float64) []byte {
	frames := int(float64(sampleRate) * durationSec)
	dataLen := frames * channels * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*channels*2))
	binary.LittleEndian.PutUint16(buf[32:34], uint16(channels*2))
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))
	off := 44
	silentAt := int(silentFromSec * float64(sampleRate))
	for i := 0; i < frames; i++ {
		v := 0.0
		if i < silentAt || silentFromSec == 0 {
			v = amplitude * math.Sin(2*math.Pi*220*float64(i)/float64(sampleRate))
		}
		sample := int16(math.Round(v * 32767))
		for c := 0; c < channels; c++ {
			binary.LittleEndian.PutUint16(buf[off:off+2], uint16(sample))
			off += 2
		}
	}
	return buf
}

func TestCloneRefusesSilentAndCanceledOutputs(t *testing.T) {
	engine := &fakeEngine{res: CloneResult{WAV: synthWAV(24000, 1, 1, 0, 0)}}
	svc, _, _, source, raw := testService(t, engine, nil)
	in := SynthesizeInput{SourceWAV: source, ConsentJSON: raw, Text: "fixture"}
	out, err := svc.Synthesize(t.Context(), in)
	if !errors.Is(err, ErrEngineFailed) || out.WAV != nil {
		t.Fatalf("silent result released: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	engine.onRun = cancel
	engine.res.WAV = synthWAV(24000, 1, 1, .2, 0)
	out, err = svc.Synthesize(ctx, in)
	if !errors.Is(err, context.Canceled) || out.WAV != nil {
		t.Fatalf("canceled result released: %v", err)
	}
}

func TestCloneQualificationRechecksConsentBeforeReleasingScores(t *testing.T) {
	engine := &fakeEngine{res: CloneResult{WAV: synthWAV(24000, 1, 1, .2, 0)}}
	svc, _, now, source, raw := testService(t, engine, nil)
	checks := 0
	svc.now = func() time.Time {
		checks++
		if checks == 3 {
			return now.Add(3 * time.Hour)
		}
		return now
	}
	out, err := svc.Synthesize(t.Context(), SynthesizeInput{SourceWAV: source, ConsentJSON: raw, Text: "fixture", Qualify: true})
	if !errors.Is(err, ErrConsentExpired) || out.WAV != nil || out.Qualification != nil {
		t.Fatalf("expired result released: %v", err)
	}
}
