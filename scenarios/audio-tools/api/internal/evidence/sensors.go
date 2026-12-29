package evidence

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/cmplx"
	"sort"
	"strings"

	"audio-tools/internal/transcriptmetrics"
)

//go:embed sensors.json
var sensorsJSON []byte

// AudioDefectFloorConfig holds the data thresholds of the shared speech
// defect floor. Naturalness is a floor only and never enters ranking.
type AudioDefectFloorConfig struct {
	MinDurationMs         float64       `json:"min_duration_ms"`
	MaxClippingRatio      float64       `json:"max_clipping_ratio"`
	MaxSilenceRatio       float64       `json:"max_silence_ratio"`
	MinActiveRatio        float64       `json:"min_active_ratio"`
	MaxDCOffset           float64       `json:"max_dc_offset"`
	MinRMSDBFS            float64       `json:"min_rms_dbfs"`
	MaxRMSDBFS            float64       `json:"max_rms_dbfs"`
	MaxNoiseIndex         float64       `json:"max_noise_index"`
	MaxDiscontinuityRatio float64       `json:"max_discontinuity_ratio"`
	MaxDropoutRatio       float64       `json:"max_dropout_ratio"`
	Dropout               DropoutConfig `json:"dropout_detector"`
	NaturalnessFloor      float64       `json:"naturalness_floor"`
}

// DropoutConfig separates internal signal loss from low-level speech.
type DropoutConfig struct {
	ID         string  `json:"id"`
	MinRunMs   int     `json:"min_run_ms"`
	GuardMs    int     `json:"guard_ms"`
	EdgeMs     int     `json:"edge_ms"`
	QuietPeak  float64 `json:"quiet_peak"`
	ActivePeak float64 `json:"active_peak"`
}

func (d DropoutConfig) valid() bool {
	return d.ID == "signal_loss/v2" && d.MinRunMs > 0 && d.GuardMs >= d.EdgeMs && d.EdgeMs > 0 && d.QuietPeak > 0 && d.ActivePeak > d.QuietPeak && d.ActivePeak <= 1
}

// AccuracyConfig is the dictation quality threshold.
type AccuracyConfig struct {
	WERMax      float64 `json:"wer_max"`
	ZeroEditMin float64 `json:"zero_edit_min"`
}

// CloneConfig holds clone-match thresholds and fingerprint framing.
type CloneConfig struct {
	MatchMin  float64 `json:"match_min"`
	Bands     int     `json:"bands"`
	MinHz     float64 `json:"min_hz"`
	MaxHz     float64 `json:"max_hz"`
	FrameMs   float64 `json:"frame_ms"`
	HopMs     float64 `json:"hop_ms"`
	ActiveRMS float64 `json:"active_rms"`
}

// ConverseConfig holds turn-taking thresholds.
type ConverseConfig struct {
	MaxResponseMs           float64 `json:"max_response_ms"`
	MaxBargeInMs            float64 `json:"max_barge_in_ms"`
	MaxMissedTurns          int     `json:"max_missed_turns"`
	MaxIgnoredInterruptions int     `json:"max_ignored_interruptions"`
}

// JobSensorConfig is the per-job slice of sensors.json.
type JobSensorConfig struct {
	Accuracy                *AccuracyConfig `json:"accuracy,omitempty"`
	DefectFloorOnly         bool            `json:"defect_floor_only,omitempty"`
	MatchMin                *float64        `json:"match_min,omitempty"`
	Bands                   int             `json:"bands,omitempty"`
	MinHz                   float64         `json:"min_hz,omitempty"`
	MaxHz                   float64         `json:"max_hz,omitempty"`
	FrameMs                 float64         `json:"frame_ms,omitempty"`
	HopMs                   float64         `json:"hop_ms,omitempty"`
	ActiveRMS               float64         `json:"active_rms,omitempty"`
	MaxResponseMs           float64         `json:"max_response_ms,omitempty"`
	MaxBargeInMs            float64         `json:"max_barge_in_ms,omitempty"`
	MaxMissedTurns          int             `json:"max_missed_turns,omitempty"`
	MaxIgnoredInterruptions int             `json:"max_ignored_interruptions,omitempty"`
}

// SensorConfig is the decoded sensors.json data file.
type SensorConfig struct {
	Schema           string                     `json:"schema"`
	Notes            string                     `json:"notes"`
	AudioDefectFloor AudioDefectFloorConfig     `json:"audio_defect_floor"`
	Jobs             map[string]JobSensorConfig `json:"jobs"`
}

// LoadSensors parses the embedded data thresholds.
func LoadSensors() (SensorConfig, error) {
	var cfg SensorConfig
	if err := json.Unmarshal(sensorsJSON, &cfg); err != nil {
		return SensorConfig{}, fmt.Errorf("parse embedded sensors.json: %w", err)
	}
	if cfg.Schema != "audio-evidence-sensors/v1" {
		return SensorConfig{}, fmt.Errorf("unexpected sensors schema %q", cfg.Schema)
	}
	if !cfg.AudioDefectFloor.Dropout.valid() {
		return SensorConfig{}, errors.New("invalid dropout detector")
	}
	for _, job := range RequiredJobs {
		if _, ok := cfg.Jobs[string(job)]; !ok {
			return SensorConfig{}, fmt.Errorf("sensors.json has no entry for job %q", job)
		}
	}
	return cfg, nil
}

// DefaultSensors returns the embedded configuration and panics when the
// checked-in data is malformed (a build-time defect).
func DefaultSensors() SensorConfig {
	cfg, err := LoadSensors()
	if err != nil {
		panic(err)
	}
	return cfg
}

// SensorsSchema returns the raw data bytes for inspection and CI checks.
func SensorsSchema() []byte { return append([]byte(nil), sensorsJSON...) }

// ConversationRecord is the producer's turn-taking record for one take.
type ConversationRecord struct {
	ResponseLatenciesMs  []float64 `json:"response_latencies_ms"`
	BargeInLatenciesMs   []float64 `json:"barge_in_latencies_ms"`
	MissedTurns          int       `json:"missed_turns"`
	Interruptions        int       `json:"interruptions"`
	IgnoredInterruptions int       `json:"ignored_interruptions"`
}

// EvaluateInput is the pure input to sensors for one take.
type EvaluateInput struct {
	NoTarget       bool
	Job            Job
	AudioWAV       []byte
	TargetWAV      []byte
	ReferenceText  string
	HypothesisText string
	LatencyMs      float64
	Conversation   *ConversationRecord
}

// EvaluateResult is the collection of readings produced for one take.
type EvaluateResult struct {
	// Retain exact counts for paired diagnostics without re-aligning transcripts.
	Dictation *transcriptmetrics.WERResult `json:"-"`
	Readings  []Reading                    `json:"readings"`
	Passed    bool                         `json:"passed"`
	Details   map[string]any               `json:"details,omitempty"`
}

// AudioMetrics are the measured defect-floor features of a WAV take.
type AudioMetrics struct {
	DurationMs         float64 `json:"duration_ms"`
	SampleRate         int     `json:"sample_rate"`
	Channels           int     `json:"channels"`
	RMSDBFS            float64 `json:"rms_dbfs"`
	Peak               float64 `json:"peak"`
	ClippingRatio      float64 `json:"clipping_ratio"`
	DCOffset           float64 `json:"dc_offset"`
	SilenceRatio       float64 `json:"silence_ratio"`
	ActiveRatio        float64 `json:"active_ratio"`
	NoiseIndex         float64 `json:"noise_index"`
	DiscontinuityRatio float64 `json:"discontinuity_ratio"`
	DropoutRatio       float64 `json:"dropout_ratio"`
	NaturalnessScore   float64 `json:"naturalness_score"`
}

// EvaluateTake runs the job's sensors against one take input. Readings are
// deterministic for the same input and thresholds.
func EvaluateTake(cfg SensorConfig, input EvaluateInput) (EvaluateResult, error) {
	if input.Job == "" {
		return EvaluateResult{}, errors.New("sensor evaluation requires a job")
	}
	var readings []Reading
	add := func(sensor, metric string, value float64, passed bool, kind string, detail map[string]any) {
		readings = append(readings, Reading{
			SensorID: sensor, Metric: metric, Value: round6(value), Passed: passed, Kind: kind, Detail: detail,
		})
	}
	add("telemetry", "latency_ms", input.LatencyMs, true, "telemetry", map[string]any{"source": "producer take"})

	if input.NoTarget && (input.Job != JobDictate || input.ReferenceText != "") {
		return EvaluateResult{}, errors.New("no_target requires dictate with no reference text")
	}
	var dictation *transcriptmetrics.WERResult
	var audioMetrics *AudioMetrics
	if len(input.AudioWAV) > 0 {
		m, err := analyzeWAV(input.AudioWAV, cfg.AudioDefectFloor.Dropout)
		if err != nil {
			return EvaluateResult{}, fmt.Errorf("analyze take audio: %w", err)
		}
		audioMetrics = &m
		d := cfg.AudioDefectFloor
		add("defect_floor", "duration_ms", m.DurationMs, m.DurationMs >= d.MinDurationMs, "defect_floor", map[string]any{"floor": d.MinDurationMs, "op": ">="})
		add("defect_floor", "clipping_ratio", m.ClippingRatio, m.ClippingRatio <= d.MaxClippingRatio, "defect_floor", map[string]any{"floor": d.MaxClippingRatio, "op": "<="})
		add("defect_floor", "dc_offset", m.DCOffset, m.DCOffset <= d.MaxDCOffset, "defect_floor", map[string]any{"floor": d.MaxDCOffset, "op": "<="})
		add("defect_floor", "discontinuity_ratio", m.DiscontinuityRatio, m.DiscontinuityRatio <= d.MaxDiscontinuityRatio, "defect_floor", map[string]any{"floor": d.MaxDiscontinuityRatio, "op": "<="})
		if !input.NoTarget {
			add("defect_floor", "silence_ratio", m.SilenceRatio, m.SilenceRatio <= d.MaxSilenceRatio, "defect_floor", map[string]any{"floor": d.MaxSilenceRatio, "op": "<="})
			add("defect_floor", "active_ratio", m.ActiveRatio, m.ActiveRatio >= d.MinActiveRatio, "defect_floor", map[string]any{"floor": d.MinActiveRatio, "op": ">="})
			add("defect_floor", "rms_dbfs", m.RMSDBFS, m.RMSDBFS >= d.MinRMSDBFS && m.RMSDBFS <= d.MaxRMSDBFS, "defect_floor", map[string]any{"min": d.MinRMSDBFS, "max": d.MaxRMSDBFS})
			add("defect_floor", "noise_index", m.NoiseIndex, m.NoiseIndex <= d.MaxNoiseIndex, "defect_floor", map[string]any{"floor": d.MaxNoiseIndex, "op": "<="})
			add("defect_floor", "dropout_ratio", m.DropoutRatio, m.DropoutRatio <= d.MaxDropoutRatio, "defect_floor", map[string]any{"floor": d.MaxDropoutRatio, "op": "<=", "detector": d.Dropout.ID})
			add("defect_floor", "naturalness_floor", m.NaturalnessScore, m.NaturalnessScore >= d.NaturalnessFloor, "defect_floor", map[string]any{"floor": d.NaturalnessFloor, "op": ">=", "ranking": false, "note": "automatic naturalness is a defect floor only and never ranks a route"})
		}
	}

	switch input.Job {
	case JobDictate:
		jobCfg := cfg.Jobs[string(JobDictate)]
		if jobCfg.Accuracy == nil {
			return EvaluateResult{}, errors.New("dictate accuracy threshold missing")
		}
		if input.NoTarget {
			value := 0.0
			if strings.TrimSpace(input.HypothesisText) != "" {
				value = 1
			}
			add("dictate_accuracy", "false_insertion", value, value == 0, "defect_floor", nil)
			break
		}
		if input.ReferenceText == "" {
			return EvaluateResult{}, errors.New("dictate sensor requires reference_text")
		}
		ref := transcriptmetrics.Tokenize(input.ReferenceText, transcriptmetrics.DefaultNormalizeOptions())
		if len(ref) == 0 {
			return EvaluateResult{}, errors.New("dictate requires reference words or explicit no_target")
		}
		hyp := transcriptmetrics.Tokenize(input.HypothesisText, transcriptmetrics.DefaultNormalizeOptions())
		wer := transcriptmetrics.WER(ref, hyp)
		dictation = &wer
		rate := wer.Rate()
		zeroEdit := 0.0
		if wer.Total() == 0 && wer.HypWords == wer.RefWords {
			zeroEdit = 1.0
		}
		add("dictate_accuracy", "wer", rate, rate <= jobCfg.Accuracy.WERMax, "quality", map[string]any{
			"ref_words": wer.RefWords, "hyp_words": wer.HypWords,
			"substitutions": wer.Substitutions, "insertions": wer.Insertions, "deletions": wer.Deletions,
			"floor": jobCfg.Accuracy.WERMax, "op": "<=",
		})
		add("dictate_accuracy", "zero_edit_rate", zeroEdit, zeroEdit >= jobCfg.Accuracy.ZeroEditMin, "quality", map[string]any{
			"edits": wer.Total(), "floor": jobCfg.Accuracy.ZeroEditMin, "op": ">=",
		})
	case JobSpeak:
		if len(input.AudioWAV) == 0 {
			return EvaluateResult{}, errors.New("speak sensor requires take audio")
		}
	case JobClone:
		if len(input.AudioWAV) == 0 || len(input.TargetWAV) == 0 {
			return EvaluateResult{}, errors.New("clone sensor requires take audio and target audio")
		}
		cloneCfg := cfg.CloneConfig()
		minMatch := cloneCfg.MatchMin
		match, err := CloneMatch(input.TargetWAV, input.AudioWAV, cloneCfg)
		if err != nil {
			return EvaluateResult{}, fmt.Errorf("clone match: %w", err)
		}
		add("clone_match", "match", match, match >= minMatch, "quality", map[string]any{
			"floor": minMatch, "op": ">=", "method": "log-band spectral envelope cosine",
		})
	case JobConverse:
		if input.Conversation == nil {
			return EvaluateResult{}, errors.New("converse sensor requires conversation turn record")
		}
		jobCfg := cfg.Jobs[string(JobConverse)]
		conv := input.Conversation
		maxResp := maxFloat(conv.ResponseLatenciesMs)
		maxBarge := maxFloat(conv.BargeInLatenciesMs)
		pass := len(conv.ResponseLatenciesMs) > 0 &&
			maxResp <= jobCfg.MaxResponseMs &&
			maxBarge <= jobCfg.MaxBargeInMs &&
			conv.MissedTurns <= jobCfg.MaxMissedTurns &&
			conv.IgnoredInterruptions <= jobCfg.MaxIgnoredInterruptions
		turnPass := 0.0
		if pass {
			turnPass = 1.0
		}
		add("conversation_turn_taking", "turn_taking_pass", turnPass, pass, "defect_floor", map[string]any{
			"turns": len(conv.ResponseLatenciesMs), "interruptions": conv.Interruptions,
			"max_response_ms": jobCfg.MaxResponseMs, "max_barge_in_ms": jobCfg.MaxBargeInMs,
			"max_missed_turns": jobCfg.MaxMissedTurns, "max_ignored_interruptions": jobCfg.MaxIgnoredInterruptions,
		})
		add("conversation_turn_taking", "max_response_ms", maxResp, maxResp <= jobCfg.MaxResponseMs, "quality", map[string]any{"floor": jobCfg.MaxResponseMs, "op": "<="})
		add("conversation_turn_taking", "max_barge_in_ms", maxBarge, maxBarge <= jobCfg.MaxBargeInMs, "quality", map[string]any{"floor": jobCfg.MaxBargeInMs, "op": "<="})
		add("conversation_turn_taking", "missed_turns", float64(conv.MissedTurns), conv.MissedTurns <= jobCfg.MaxMissedTurns, "quality", map[string]any{"floor": jobCfg.MaxMissedTurns, "op": "<="})
		add("conversation_turn_taking", "ignored_interruptions", float64(conv.IgnoredInterruptions), conv.IgnoredInterruptions <= jobCfg.MaxIgnoredInterruptions, "quality", map[string]any{"floor": jobCfg.MaxIgnoredInterruptions, "op": "<="})
	default:
		return EvaluateResult{}, fmt.Errorf("no sensor declared for job %q", input.Job)
	}

	passed := true
	for _, r := range readings {
		if !r.Passed {
			passed = false
		}
	}
	details := map[string]any{"job": string(input.Job), "passed": passed}
	if audioMetrics != nil {
		details["audio"] = audioMetrics
	}
	return EvaluateResult{Dictation: dictation, Readings: readings, Passed: passed, Details: details}, nil
}

// AnalyzeWAV measures the audio defect features on a 16-bit PCM WAV.
func AnalyzeWAV(wav []byte) (AudioMetrics, error) {
	return analyzeWAV(wav, DefaultSensors().AudioDefectFloor.Dropout)
}

func analyzeWAV(wav []byte, dropout DropoutConfig) (AudioMetrics, error) {
	if !dropout.valid() {
		return AudioMetrics{}, errors.New("invalid dropout detector")
	}
	samples, sampleRate, channels, err := decodeWAVMono(wav)
	if err != nil {
		return AudioMetrics{}, err
	}
	if len(samples) == 0 || sampleRate <= 0 {
		return AudioMetrics{}, errors.New("wav contains no samples")
	}
	n := len(samples)
	var sum, sumSq, peak float64
	clipping := 0
	diffSumSq := 0.0
	discontinuities := 0
	for i, v := range samples {
		sum += v
		sumSq += v * v
		av := math.Abs(v)
		if av > peak {
			peak = av
		}
		if av >= 0.999 {
			clipping++
		}
		if i > 0 {
			d := math.Abs(v - samples[i-1])
			diffSumSq += d * d
			if d > 0.75 {
				discontinuities++
			}
		}
	}
	rms := math.Sqrt(sumSq / float64(n))
	rmsDBFS := 20 * math.Log10(math.Max(rms, 1e-9))
	noiseIndex := 0.0
	if rms > 0 {
		noiseIndex = math.Sqrt(diffSumSq/float64(maxInt(n-1, 1))) / rms
	}
	frame := int(float64(sampleRate) * 0.020)
	if frame < 1 {
		frame = 1
	}
	frameCount := n / frame
	silenceFrames, activeFrames := 0, 0
	if frameCount > 0 {
		for f := 0; f < frameCount; f++ {
			start := f * frame
			seg := samples[start : start+frame]
			segSq := 0.0
			for _, v := range seg {
				segSq += v * v
			}
			frms := math.Sqrt(segSq / float64(frame))
			if frms < 0.003 {
				silenceFrames++
			}
			if frms >= 0.01 {
				activeFrames++
			}
		}
	}
	silenceRatio, activeRatio := 0.0, 0.0
	if frameCount > 0 {
		silenceRatio = float64(silenceFrames) / float64(frameCount)
		activeRatio = float64(activeFrames) / float64(frameCount)
	}
	dropoutRatio := dropout.ratio(samples, sampleRate)
	dcOffset := math.Abs(sum / float64(n))
	m := AudioMetrics{
		DurationMs:         float64(n) / float64(sampleRate) * 1000,
		SampleRate:         sampleRate,
		Channels:           channels,
		RMSDBFS:            rmsDBFS,
		Peak:               peak,
		ClippingRatio:      float64(clipping) / float64(n),
		DCOffset:           dcOffset,
		SilenceRatio:       silenceRatio,
		ActiveRatio:        activeRatio,
		NoiseIndex:         noiseIndex,
		DiscontinuityRatio: float64(discontinuities) / float64(n),
		DropoutRatio:       dropoutRatio,
	}
	m.NaturalnessScore = naturalnessFloorScore(m)
	return m, nil
}

// naturalnessFloorScore is a deterministic defect score. It is never used to
// rank routes; only the floor threshold in sensors.json consumes it.
func naturalnessFloorScore(m AudioMetrics) float64 {
	penalty := 0.0
	penalty += math.Min(1, m.ClippingRatio/0.05) * 0.35
	penalty += math.Min(1, math.Max(0, m.DCOffset-0.03)/0.20) * 0.20
	penalty += math.Min(1, m.NoiseIndex/1.0) * 0.25
	penalty += math.Min(1, m.DropoutRatio/0.02) * 0.40
	penalty += math.Min(1, m.DiscontinuityRatio/0.02) * 0.35
	penalty += math.Min(1, math.Max(0, m.SilenceRatio-0.85)/0.15) * 0.20
	if m.ActiveRatio < 0.20 {
		penalty += 0.50 * (1 - m.ActiveRatio/0.20)
	}
	return round6(math.Max(0, 1-math.Min(1, penalty)))
}

// CloneConfig is shared by consented synthesis, extraction and stored takes.
func (cfg SensorConfig) CloneConfig() CloneConfig {
	job := cfg.Jobs[string(JobClone)]
	minMatch := 0.9
	if job.MatchMin != nil {
		minMatch = *job.MatchMin
	}
	return CloneConfig{
		MatchMin: minMatch, Bands: job.Bands, MinHz: job.MinHz, MaxHz: job.MaxHz,
		FrameMs: job.FrameMs, HopMs: job.HopMs, ActiveRMS: job.ActiveRMS,
	}
}

// CloneMatch computes the cosine similarity of two log-band spectral
// envelopes. Identical or same-speaker captures approach 1; a different
// voice profile diverges.
func CloneMatch(targetWAV, candidateWAV []byte, cfg CloneConfig) (float64, error) {
	targetSamples, sampleRate, _, err := decodeWAVMono(targetWAV)
	if err != nil {
		return 0, fmt.Errorf("target audio: %w", err)
	}
	candidateSamples, candidateRate, _, err := decodeWAVMono(candidateWAV)
	if err != nil {
		return 0, fmt.Errorf("candidate audio: %w", err)
	}
	if cfg.Bands < 2 {
		cfg.Bands = 20
	}
	if cfg.FrameMs <= 0 {
		cfg.FrameMs = 25
	}
	if cfg.HopMs <= 0 {
		cfg.HopMs = 10
	}
	if cfg.MinHz <= 0 {
		cfg.MinHz = 80
	}
	if cfg.MaxHz <= cfg.MinHz {
		cfg.MaxHz = 7000
	}
	if cfg.ActiveRMS <= 0 {
		cfg.ActiveRMS = 0.01
	}
	// Compare matching physical bands. Captures and generated speech often
	// have different rates. Limit both to the common Nyquist frequency and
	// compute each FFT on its native samples, without resampling either clip.
	cfg.MaxHz = min(cfg.MaxHz, float64(min(sampleRate, candidateRate))/2)
	if cfg.MaxHz <= cfg.MinHz {
		return 0, errors.New("no common frequency band for voice match")
	}
	a, err := voiceEnvelope(targetSamples, sampleRate, cfg)
	if err != nil {
		// A target with no active frames cannot match anything; keep it as a
		// zero match so the shared defect floor still records its rejection.
		return 0, nil
	}
	b, err := voiceEnvelope(candidateSamples, candidateRate, cfg)
	if err != nil {
		return 0, nil
	}
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0, errors.New("voice envelope is empty")
	}
	sim := dot / (math.Sqrt(na) * math.Sqrt(nb))
	if sim < 0 {
		sim = 0
	}
	if sim > 1 {
		sim = 1
	}
	return round6(sim), nil
}

func voiceEnvelope(samples []float64, sampleRate int, cfg CloneConfig) ([]float64, error) {
	frame := int(float64(sampleRate) * cfg.FrameMs / 1000)
	hop := int(float64(sampleRate) * cfg.HopMs / 1000)
	if frame < 8 {
		frame = 8
	}
	if hop < 1 {
		hop = 1
	}
	if frame > len(samples) {
		return nil, errors.New("no complete frame for voice envelope")
	}
	fftSize := 1
	for fftSize < frame {
		fftSize <<= 1
	}
	window := make([]float64, frame)
	for i := range window {
		window[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(maxInt(frame-1, 1)))
	}
	// Convert band edges to FFT bins once per clip. Each active frame then
	// visits every in-band bin once and reuses its scratch space.
	edges := make([]int, cfg.Bands+1)
	logMin := math.Log(cfg.MinHz)
	logMax := math.Log(cfg.MaxHz)
	for i := range edges {
		hz := math.Exp(logMin + (logMax-logMin)*float64(i)/float64(cfg.Bands))
		edges[i] = min(fftSize/2+1, max(1, int(math.Ceil(hz*float64(fftSize)/float64(sampleRate)))))
	}
	buf := make([]complex128, fftSize)
	row := make([]float64, cfg.Bands)
	sum := make([]float64, cfg.Bands)
	count := 0
	for start := 0; start+frame <= len(samples); start += hop {
		seg := samples[start : start+frame]
		energy := 0.0
		for _, v := range seg {
			energy += v * v
		}
		if math.Sqrt(energy/float64(frame)) < cfg.ActiveRMS {
			continue
		}
		clear(buf[frame:])
		for i, v := range seg {
			buf[i] = complex(v*window[i], 0)
		}
		fft(buf)
		for band := range row {
			value := 0.0
			for _, bin := range buf[edges[band]:edges[band+1]] {
				value += real(bin)*real(bin) + imag(bin)*imag(bin)
			}
			row[band] = math.Log(value + 1e-9)
		}
		zScore(row)
		for i := range sum {
			sum[i] += row[i]
		}
		count++
	}
	if count == 0 {
		return nil, errors.New("no active frames for voice envelope")
	}
	for i := range sum {
		sum[i] /= float64(count)
	}
	zScore(sum)
	return sum, nil
}

func zScore(values []float64) {
	mean := 0.0
	for _, v := range values {
		mean += v
	}
	mean /= float64(len(values))
	variance := 0.0
	for _, v := range values {
		d := v - mean
		variance += d * d
	}
	std := math.Sqrt(variance / float64(len(values)))
	if std < 1e-12 {
		clear(values)
		return
	}
	for i, v := range values {
		values[i] = (v - mean) / std
	}
}

func fft(values []complex128) {
	n := len(values)
	if n <= 1 {
		return
	}
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			values[i], values[j] = values[j], values[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		angle := -2 * math.Pi / float64(size)
		wlen := cmplx.Exp(complex(0, angle))
		for i := 0; i < n; i += size {
			w := complex(1, 0)
			for j := 0; j < size/2; j++ {
				u := values[i+j]
				v := values[i+j+size/2] * w
				values[i+j] = u + v
				values[i+j+size/2] = u - v
				w *= wlen
			}
		}
	}
}

func decodeWAVMono(wav []byte) ([]float64, int, int, error) {
	if len(wav) < 44 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return nil, 0, 0, errors.New("audio is not a RIFF/WAVE container")
	}
	var format, channels, bits uint16
	var sampleRate uint32
	var data []byte
	for pos := 12; pos+8 <= len(wav); {
		id := string(wav[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(wav[pos+4 : pos+8]))
		start := pos + 8
		end := start + size
		if end > len(wav) {
			end = len(wav)
		}
		switch id {
		case "fmt ":
			if end-start < 16 {
				return nil, 0, 0, errors.New("wav fmt chunk too short")
			}
			format = binary.LittleEndian.Uint16(wav[start : start+2])
			channels = binary.LittleEndian.Uint16(wav[start+2 : start+4])
			sampleRate = binary.LittleEndian.Uint32(wav[start+4 : start+8])
			bits = binary.LittleEndian.Uint16(wav[start+14 : start+16])
		case "data":
			data = wav[start:end]
		}
		pos = end
		if size%2 == 1 {
			pos++
		}
	}
	if format != 1 || bits != 16 || channels < 1 || channels > 2 {
		return nil, 0, 0, fmt.Errorf("unsupported wav format (format=%d bits=%d channels=%d); expected 16-bit PCM mono/stereo", format, bits, channels)
	}
	if sampleRate == 0 || len(data) < int(channels)*2 {
		return nil, 0, 0, errors.New("wav has no sample data")
	}
	frames := len(data) / (int(channels) * 2)
	out := make([]float64, frames)
	for i := 0; i < frames; i++ {
		total := 0.0
		for c := 0; c < int(channels); c++ {
			offset := (i*int(channels) + c) * 2
			sample := int16(binary.LittleEndian.Uint16(data[offset : offset+2]))
			total += float64(sample) / 32768.0
		}
		out[i] = total / float64(channels)
	}
	return out, int(sampleRate), int(channels), nil
}

// A quiet interval alone can be an ordinary pause. Count it as lost
// signal if it contains a sustained digital flatline or immediately
// borders active audio. Inspect both sides so a cut at a zero crossing
// is still detected. Explicit missing packets remain producer failures.
func (d DropoutConfig) ratio(samples []float64, rate int) float64 {
	minRun := max(1, rate*d.MinRunMs/1000)
	guard := max(1, rate*d.GuardMs/1000)
	edge := max(1, rate*d.EdgeMs/1000)
	start, total := 0, 0
	for i := 0; i <= len(samples); i++ {
		if i < len(samples) && math.Abs(samples[i]) < d.QuietPeak {
			continue
		}
		if i-start >= minRun {
			interior := start > guard && i < len(samples)-guard
			// At the recording boundary ignore ordinary padding, but do
			// count a hard cut from an active sample into a silent tail.
			abrupt := start > 0 && math.Abs(samples[start-1]) >= d.ActivePeak || i < len(samples) && math.Abs(samples[i]) >= d.ActivePeak
			if interior {
				for j := 1; j < edge && !abrupt; j++ {
					abrupt = math.Abs(samples[start-1-j]) >= d.ActivePeak || math.Abs(samples[i+j]) >= d.ActivePeak
				}
			}
			if abrupt || interior && digitalGap(samples[start:i], minRun) {
				total += i - start
			}
		}
		start = i + 1
	}
	return float64(total) / float64(len(samples))
}

// Include zero-fill, a held sample and silence with one PCM16 bit of dither.
func digitalGap(samples []float64, minRun int) bool {
	held, muted := 0, 0
	for i, v := range samples {
		if i == 0 || v != samples[i-1] {
			held = i
		}
		if math.Abs(v) > 1.0/32768 {
			muted = i + 1
		}
		if i+1-min(held, muted) >= minRun {
			return true
		}
	}
	return false
}

// WAVFromSamples encodes normalized samples as 16-bit mono WAV for tests and
// producer export fixtures.
func WAVFromSamples(samples []float64, sampleRate int) []byte {
	dataLen := len(samples) * 2
	buf := bytes.NewBuffer(make([]byte, 0, 44+dataLen))
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataLen))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataLen))
	for _, sample := range samples {
		clamped := math.Max(-1, math.Min(1, sample))
		value := int16(math.Round(clamped * 32767))
		_ = binary.Write(buf, binary.LittleEndian, value)
	}
	return buf.Bytes()
}

func round6(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*1e6) / 1e6
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func maxFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	out := values[0]
	for _, v := range values[1:] {
		if v > out {
			out = v
		}
	}
	return out
}

// SortedReadingMetrics returns the sorted metric names in a reading slice.
func SortedReadingMetrics(readings []Reading) []string {
	seen := map[string]struct{}{}
	for _, r := range readings {
		seen[r.Metric] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
