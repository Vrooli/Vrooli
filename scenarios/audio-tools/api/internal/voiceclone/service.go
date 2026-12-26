package voiceclone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	. "github.com/vrooli/api-core/cloneconsent"
	. "github.com/vrooli/api-core/voicepcm"
	"time"

	"audio-tools/internal/evidence"
	"audio-tools/internal/logx"
)

// Service owns the explicit clone and extraction operations. Clone admission
// is consent-first: no engine work happens before a signed record, matching
// source digest, validity window and clean revocation check all pass, and the
// same check runs again before generated audio is released.
type Service struct {
	cfg       Config
	authority *Authority
	authErr   error
	engine    CloneEngine
	extractor Extractor
	now       func() time.Time
	logger    logx.Logger
}

// SynthesizeInput is one consent-gated clone request.
type SynthesizeInput struct {
	SourceWAV   []byte
	ConsentJSON []byte
	Text        string
	Language    string
	XVectorOnly bool
}

// SynthesizeOutput is one generated clone clip with its consent trace.
type SynthesizeOutput struct {
	WAV              []byte
	ConsentID        string
	RouteID          string
	SourceSHA256     string
	SourceDurationMs float64
	SourceActiveMs   float64
	DurationMs       float64
	SampleRate       int
	LatencyMs        float64
	GenMs            float64
	LoadMs           float64
}

// ExtractInput is one extraction request with an optional target reference.
type ExtractInput struct {
	AudioWAV  []byte
	TargetWAV []byte
}

// ExtractOutput carries enhanced audio, stats and target match before/after.
type ExtractOutput struct {
	WAV               []byte
	RouteID           string
	Stats             ExtractionStats
	SampleRate        int
	DurationMs        float64
	TargetMatchBefore *float64
	TargetMatchAfter  *float64
	LatencyMs         float64
}

// Readiness is the live guard and engine status of the clone lane.
type Readiness struct {
	RouteID           string           `json:"route_id"`
	ExplicitOperation bool             `json:"explicit_operation"`
	OrdinaryTTSReach  bool             `json:"ordinary_tts_reachable"`
	ConsentGuard      ConsentReadiness `json:"consent_guard"`
	Engine            EngineStatus     `json:"engine"`
	Extractor         ExtractorStatus  `json:"extractor"`
	SmallSampleGuard  map[string]any   `json:"small_sample_guard"`
}

// ConsentReadiness reports whether the signed-record authority is loaded.
type ConsentReadiness struct {
	Enabled       bool   `json:"enabled"`
	Error         string `json:"error,omitempty"`
	RevocationLog string `json:"revocation_log"`
	RecheckEgress bool   `json:"recheck_at_egress"`
}

// NewService constructs the service. A missing or malformed authority key does
// not stop the API from booting; clone requests then fail closed.
func NewService(cfg Config, logger logx.Logger) *Service {
	cfg = cfg.withDefaults()
	authority, authErr := LoadAuthority(cfg.ConsentKeyFile, cfg.RevocationFile)
	s := &Service{
		cfg: cfg, authority: authority, authErr: authErr,
		engine: NewQwenEngine(cfg), extractor: NewLocalExtractor(cfg),
		now: time.Now, logger: logger,
	}
	if logger != nil && authErr != nil {
		logger.Printf("voiceclone: consent authority unavailable (%T); clone requests fail closed", authErr)
	}
	return s
}

// NewServiceWithDeps is the test seam for injecting engine, extractor, clock
// and authority without touching the filesystem.
func NewServiceWithDeps(cfg Config, authority *Authority, engine CloneEngine, extractor Extractor, now func() time.Time, logger logx.Logger) *Service {
	cfg = cfg.withDefaults()
	if now == nil {
		now = time.Now
	}
	return &Service{
		cfg: cfg, authority: authority, engine: engine, extractor: extractor,
		now: now, logger: logger,
	}
}

// Close releases engine and extractor resources.
func (s *Service) Close() error {
	var errs []error
	if s.engine != nil {
		errs = append(errs, s.engine.Close())
	}
	if s.extractor != nil {
		errs = append(errs, s.extractor.Close())
	}
	return errors.Join(errs...)
}

// Readiness reports guard, engine and extractor status without loading models.
func (s *Service) Readiness() Readiness {
	r := Readiness{
		RouteID: RouteID, ExplicitOperation: true, OrdinaryTTSReach: false,
		Engine:    s.engine.Status(),
		Extractor: s.extractor.Status(),
		SmallSampleGuard: map[string]any{
			"min_duration_ms": MinSourceDurationMs, "max_duration_ms": MaxSourceDurationMs,
			"min_active_ms": MinSourceActiveMs, "min_active_ratio": MinSourceActiveRatio,
			"max_source_bytes": MaxSourceBytes, "max_text_runes": MaxSynthesizeTextRunes,
		},
	}
	r.ConsentGuard.RevocationLog = s.cfg.RevocationFile
	r.ConsentGuard.RecheckEgress = true
	if s.authority != nil && s.authErr == nil {
		r.ConsentGuard.Enabled = true
	} else if s.authErr != nil {
		r.ConsentGuard.Error = "authority key not loaded"
	} else {
		r.ConsentGuard.Error = "authority not configured"
	}
	return r
}

// Synthesize admits or refuses a clone request. Refusals return no audio.
func (s *Service) Synthesize(ctx context.Context, in SynthesizeInput) (SynthesizeOutput, error) {
	start := time.Now()
	if s.authority == nil || s.authErr != nil {
		return SynthesizeOutput{}, fmt.Errorf("%w: %v", ErrAuthorityUnavailable, s.authErr)
	}
	if len(in.ConsentJSON) == 0 {
		return SynthesizeOutput{}, ErrConsentMissing
	}
	var rec ConsentRecord
	if err := json.Unmarshal(in.ConsentJSON, &rec); err != nil {
		return SynthesizeOutput{}, fmt.Errorf("%w: malformed JSON", ErrConsentInvalid)
	}
	if len(in.SourceWAV) == 0 {
		return SynthesizeOutput{}, fmt.Errorf("%w: source sample required", ErrAudioInvalid)
	}
	digest := SHA256Hex(in.SourceWAV)
	if err := s.authority.Verify(rec, digest, s.now()); err != nil {
		return SynthesizeOutput{}, err
	}
	stats, err := ValidateSourceWAV(in.SourceWAV)
	if err != nil {
		return SynthesizeOutput{}, err
	}
	if err := ValidateText(in.Text, MaxSynthesizeTextRunes); err != nil {
		return SynthesizeOutput{}, err
	}
	if len(rec.SourceText) > 0 {
		if err := ValidateText(rec.SourceText, MaxSourceTextRunes); err != nil {
			return SynthesizeOutput{}, fmt.Errorf("%w: consent source_text: %v", ErrConsentInvalid, err)
		}
	}
	xVector := in.XVectorOnly || rec.SourceText == ""
	language := in.Language
	if language == "" {
		language = defaultLanguage
	}
	if s.engine == nil {
		return SynthesizeOutput{}, ErrEngineUnavailable
	}
	res, err := s.engine.Synthesize(ctx, CloneRequest{
		ReferenceWAV: in.SourceWAV, ReferenceText: rec.SourceText,
		Text: in.Text, Language: language, XVectorOnly: xVector,
	})
	if err != nil {
		return SynthesizeOutput{}, err
	}
	// Egress check: revocation or expiry that landed during inference discards
	// the generated audio before it can leave the service.
	if err := s.authority.Verify(rec, digest, s.now()); err != nil {
		return SynthesizeOutput{}, err
	}
	conditioned, err := ConditionCloneWAV(res.WAV)
	if err != nil {
		return SynthesizeOutput{}, fmt.Errorf("%w: condition generated audio: %v", ErrEngineFailed, err)
	}
	return SynthesizeOutput{
		WAV: conditioned, ConsentID: rec.ConsentID, RouteID: RouteID,
		SourceSHA256: digest, SourceDurationMs: stats.DurationMs,
		SourceActiveMs: stats.ActiveMs, DurationMs: res.DurationMs,
		SampleRate: res.SampleRate, LatencyMs: float64(time.Since(start).Microseconds()) / 1000.0,
		GenMs: res.GenMs, LoadMs: res.LoadMs,
	}, nil
}

// Extract enhances noisy, reverberant, whispered or mumbled audio. An optional
// target clip measures spectral-envelope match before and after with the AU4
// clone sensor; extraction itself does not clone or synthesize speech.
func (s *Service) Extract(ctx context.Context, in ExtractInput) (ExtractOutput, error) {
	start := time.Now()
	if len(in.AudioWAV) == 0 {
		return ExtractOutput{}, fmt.Errorf("%w: audio required", ErrAudioInvalid)
	}
	if _, err := ValidateAudioWAV(in.AudioWAV); err != nil {
		return ExtractOutput{}, err
	}
	if len(in.TargetWAV) > 0 {
		if _, err := ValidateAudioWAV(in.TargetWAV); err != nil {
			return ExtractOutput{}, fmt.Errorf("%w: target: %v", ErrAudioInvalid, err)
		}
	}
	if s.extractor == nil {
		return ExtractOutput{}, ErrEngineUnavailable
	}
	res, err := s.extractor.Extract(ctx, ExtractRequest{AudioWAV: in.AudioWAV})
	if err != nil {
		return ExtractOutput{}, err
	}
	out := ExtractOutput{
		WAV: res.WAV, RouteID: ExtractionRoute, Stats: res.Stats,
		SampleRate: res.SampleRate, DurationMs: res.DurationMs,
		LatencyMs: float64(time.Since(start).Microseconds()) / 1000.0,
	}
	if len(in.TargetWAV) > 0 {
		cfg := evidence.DefaultSensors().Jobs[string(evidence.JobClone)]
		cloneCfg := evidence.CloneConfig{
			MatchMin: 0.9, Bands: fallbackInt(cfg.Bands, 20),
			MinHz: fallbackFloat(cfg.MinHz, 80), MaxHz: fallbackFloat(cfg.MaxHz, 7000),
			FrameMs: fallbackFloat(cfg.FrameMs, 25), HopMs: fallbackFloat(cfg.HopMs, 10),
			ActiveRMS: fallbackFloat(cfg.ActiveRMS, 0.01),
		}
		if cfg.MatchMin != nil {
			cloneCfg.MatchMin = *cfg.MatchMin
		}
		if before, err := evidence.CloneMatch(in.TargetWAV, in.AudioWAV, cloneCfg); err == nil {
			out.TargetMatchBefore = &before
		}
		if after, err := evidence.CloneMatch(in.TargetWAV, out.WAV, cloneCfg); err == nil {
			out.TargetMatchAfter = &after
		}
	}
	return out, nil
}

func fallbackInt(v, fallback int) int {
	if v == 0 {
		return fallback
	}
	return v
}

func fallbackFloat(v, fallback float64) float64 {
	if v == 0 {
		return fallback
	}
	return v
}
