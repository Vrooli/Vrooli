package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"time"
)

type Reference struct {
	ID                 string         `json:"id"`
	Producer           string         `json:"producer"`
	Kind               string         `json:"kind"`
	SHA256             string         `json:"sha256"`
	Checksum           string         `json:"checksum"`
	SizeBytes          int64          `json:"size_bytes"`
	CreatedAt          time.Time      `json:"created_at"`
	RedactionVerified  bool           `json:"redaction_verified"`
	RecordingMethod    string         `json:"recording_method,omitempty"`
	EffectiveFPS       float64        `json:"effective_fps,omitempty"`
	AppliedRules       []string       `json:"applied_rules,omitempty"`
	OptedOut           bool           `json:"opted_out,omitempty"`
	ClaimClass         ClaimClass     `json:"claim_class,omitempty"`
	MinimumUsefulFPS   float64        `json:"minimum_useful_fps,omitempty"`
	Disposition        Disposition    `json:"disposition,omitempty"`
	DispositionReason  string         `json:"disposition_reason,omitempty"`
	ContentVerified    bool           `json:"content_verified"`
	AudioTrackPresent  *bool          `json:"audio_track_present,omitempty"`
	AudioTrackCoverage string         `json:"audio_track_coverage,omitempty"`
	Capture            *CaptureReport `json:"capture,omitempty"`
}

// CaptureReport preserves what the producer actually measured. Unknown source
// frame/drop values are represented by nil counters and an explicit status;
// they must never be filled with zero as if a producer had measured them.
type CaptureReport struct {
	TargetClass         string     `json:"target_class"` // physical_device, simulator, host, fixture, unknown
	Source              string     `json:"source"`
	Transport           string     `json:"transport,omitempty"`
	Width               int        `json:"width,omitempty"`
	Height              int        `json:"height,omitempty"`
	CaptureAt           *time.Time `json:"capture_at,omitempty"`
	FreshnessMS         *int64     `json:"freshness_ms,omitempty"`
	FreshnessStatus     string     `json:"freshness_status,omitempty"`
	FreshnessReason     string     `json:"freshness_reason,omitempty"`
	RequestToVerifiedMS *int64     `json:"request_to_verified_ms,omitempty"`
	VerificationStage   string     `json:"verification_stage,omitempty"`
	FrameCount          *int       `json:"frame_count,omitempty"`
	DurationMS          *int64     `json:"duration_ms,omitempty"`
	EffectiveFPS        *float64   `json:"effective_fps,omitempty"`
	// AudioPreRollMS is the measured interval by which audio's first sample
	// preceded video start, before the recorder applied its alignment trim.
	// Nil means the selected producer did not expose a source-clock offset.
	AudioPreRollMS     *int64   `json:"audio_pre_roll_ms,omitempty"`
	AudioMetricsStatus string   `json:"audio_metrics_status,omitempty"` // measured, unknown
	AudioMetricsReason string   `json:"audio_metrics_reason,omitempty"`
	AudioRMSDBFS       *float64 `json:"audio_rms_dbfs,omitempty"`
	AudioPeakSample    *int     `json:"audio_peak_sample,omitempty"`
	DropAccounting     string   `json:"drop_accounting"` // measured, unknown, not_applicable
	// DropCounterSource and Scope identify a producer's primary video-pipeline
	// counter. SourceFrames counts frames submitted at that primary path's input
	// boundary; DroppedFrames counts those source frames omitted before final
	// encoded output. Encoded PTS analysis and auxiliary samplers are not valid
	// sources for these fields.
	DropCounterSource string           `json:"drop_counter_source,omitempty"`
	DropCounterScope  string           `json:"drop_counter_scope,omitempty"`
	SourceFrames      *int             `json:"source_frames,omitempty"`
	DroppedFrames     *int             `json:"dropped_frames,omitempty"`
	DropReason        string           `json:"drop_reason,omitempty"`
	AuxiliarySampler  *SamplerCounters `json:"auxiliary_sampler,omitempty"`
	// EncodedTimeline measures presentation timestamp continuity only; it is
	// not a count of source frames dropped by the device encoder.
	EncodedTimeline *VideoTimeline `json:"encoded_timeline,omitempty"`
}

// SamplerCounters are a secondary producer's bounded accounting window. They
// do not replace primary encoder/source counters in the report.
type SamplerCounters struct {
	Source          string    `json:"source"`
	Scope           string    `json:"scope"`
	WindowStartedAt time.Time `json:"window_started_at"`
	WindowEndedAt   time.Time `json:"window_ended_at"`
	Attempts        int       `json:"attempts"`
	CommandFailures int       `json:"command_failures"`
	RejectedFrames  int       `json:"rejected_frames"`
	AcceptedFrames  int       `json:"accepted_frames"`
	ThinnedFrames   int       `json:"thinned_frames"`
	RetainedFrames  int       `json:"retained_frames"`
}

// ValidateCaptureReport rejects internally inconsistent measurements before
// they become evidence. It deliberately accepts unknown counters as unknown.
func ValidateCaptureReport(report CaptureReport) error {
	if report.TargetClass == "" || report.Source == "" {
		return fmt.Errorf("capture report requires target class and source")
	}
	if report.RequestToVerifiedMS != nil && report.VerificationStage == "" {
		return fmt.Errorf("request-to-verified timing requires a verification stage")
	}
	if (report.Width == 0) != (report.Height == 0) || report.Width < 0 || report.Height < 0 {
		return fmt.Errorf("capture dimensions must both be positive or both be unknown")
	}
	if report.FreshnessMS != nil && *report.FreshnessMS < 0 || report.RequestToVerifiedMS != nil && *report.RequestToVerifiedMS < 0 || report.AudioPreRollMS != nil && *report.AudioPreRollMS < 0 {
		return fmt.Errorf("capture timing cannot be negative")
	}
	if (report.AudioRMSDBFS == nil) != (report.AudioPeakSample == nil) {
		return fmt.Errorf("audio level metrics require both RMS and peak values")
	}
	if report.EncodedTimeline != nil {
		timeline := report.EncodedTimeline
		switch timeline.AudioVideoOffsetAccounting {
		case "": // legacy timeline reports
			if timeline.AudioVideoOffsetMS != nil || timeline.AudioVideoOffsetReason != "" {
				return fmt.Errorf("encoded A/V offset fields require an accounting status")
			}
		case "measured":
			if timeline.AudioVideoOffsetMS == nil || timeline.AudioVideoOffsetReason != "" || math.IsNaN(*timeline.AudioVideoOffsetMS) || math.IsInf(*timeline.AudioVideoOffsetMS, 0) {
				return fmt.Errorf("measured encoded A/V offset requires a finite value without an unknown reason")
			}
		case "unknown":
			if timeline.AudioVideoOffsetMS != nil || timeline.AudioVideoOffsetReason == "" {
				return fmt.Errorf("unknown encoded A/V offset requires a reason and no value")
			}
		case "not_applicable":
			if timeline.AudioVideoOffsetMS != nil || timeline.AudioVideoOffsetReason != "" {
				return fmt.Errorf("not-applicable encoded A/V offset cannot carry a value or reason")
			}
		default:
			return fmt.Errorf("invalid encoded A/V offset accounting %q", timeline.AudioVideoOffsetAccounting)
		}
	}
	if report.AudioRMSDBFS != nil && (math.IsNaN(*report.AudioRMSDBFS) || math.IsInf(*report.AudioRMSDBFS, 0) || *report.AudioRMSDBFS < -120 || *report.AudioRMSDBFS > 0 || *report.AudioPeakSample < 0 || *report.AudioPeakSample > 32768) {
		return fmt.Errorf("audio level metrics are outside PCM bounds")
	}
	switch report.AudioMetricsStatus {
	case "": // legacy reports and non-audio captures
		if report.AudioRMSDBFS != nil {
			return fmt.Errorf("audio level values require an explicit measured status")
		}
	case "measured":
		if report.AudioRMSDBFS == nil || report.AudioMetricsReason != "" {
			return fmt.Errorf("measured audio level requires RMS and peak values without an unknown reason")
		}
	case "unknown":
		if report.AudioRMSDBFS != nil || report.AudioMetricsReason == "" {
			return fmt.Errorf("unknown audio level requires a reason and no numeric values")
		}
	default:
		return fmt.Errorf("invalid audio metrics status %q", report.AudioMetricsStatus)
	}
	if report.FreshnessStatus != "" {
		switch report.FreshnessStatus {
		case "measured":
			if report.CaptureAt == nil || report.FreshnessMS == nil {
				return fmt.Errorf("measured freshness requires capture timestamp and freshness")
			}
		case "unknown":
			if report.FreshnessReason == "" {
				return fmt.Errorf("unknown freshness requires a reason")
			}
		default:
			return fmt.Errorf("invalid freshness status %q", report.FreshnessStatus)
		}
	}
	switch report.DropAccounting {
	case "measured":
		if report.DropCounterSource == "" || report.DropCounterScope != "primary_video_encoder" || report.SourceFrames == nil || report.DroppedFrames == nil || *report.SourceFrames < 0 || *report.DroppedFrames < 0 || *report.DroppedFrames > *report.SourceFrames || report.DropReason != "" {
			return fmt.Errorf("measured drop accounting requires a primary video encoder counter source, scope, and valid source/drop counts without an unknown reason")
		}
	case "unknown":
		if report.DropReason == "" || report.DropCounterSource != "" || report.DropCounterScope != "" || report.SourceFrames != nil || report.DroppedFrames != nil {
			return fmt.Errorf("unknown drop accounting requires a reason")
		}
	case "not_applicable":
		if report.DropCounterSource != "" || report.DropCounterScope != "" || report.SourceFrames != nil || report.DroppedFrames != nil || report.DropReason != "" {
			return fmt.Errorf("not-applicable drop accounting cannot carry counter provenance")
		}
	default:
		return fmt.Errorf("invalid drop accounting status %q", report.DropAccounting)
	}
	if report.AuxiliarySampler != nil {
		c := report.AuxiliarySampler
		if c.Source == "" || c.Scope == "" || c.WindowStartedAt.IsZero() || c.WindowEndedAt.IsZero() || c.WindowEndedAt.Before(c.WindowStartedAt) || c.Attempts < 0 || c.CommandFailures < 0 || c.RejectedFrames < 0 || c.AcceptedFrames < 0 || c.ThinnedFrames < 0 || c.RetainedFrames < 0 {
			return fmt.Errorf("auxiliary sampler counters require source, scope, an ordered non-zero window, and non-negative values")
		}
		if c.Attempts != c.CommandFailures+c.RejectedFrames+c.AcceptedFrames {
			return fmt.Errorf("auxiliary sampler attempts must equal failures, rejected frames, and accepted frames")
		}
		if c.AcceptedFrames != c.ThinnedFrames+c.RetainedFrames {
			return fmt.Errorf("auxiliary sampler accepted frames must equal thinned plus retained frames")
		}
	}
	return nil
}

// InspectImageDimensions reads container headers only and returns decoded
// image bounds without claiming anything about visibility or source freshness.
func InspectImageDimensions(raw []byte) (width, height int, err error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, fmt.Errorf("inspect captured image dimensions: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return 0, 0, fmt.Errorf("captured image has invalid dimensions %dx%d", config.Width, config.Height)
	}
	return config.Width, config.Height, nil
}

// VerifyImageDimensions compares producer metadata with dimensions decoded
// from the encoded frame. Missing claims remain allowed; false claims fail.
func VerifyImageDimensions(raw []byte, claimedWidth, claimedHeight int) (width, height int, err error) {
	width, height, err = InspectImageDimensions(raw)
	if err != nil {
		return 0, 0, err
	}
	if claimedWidth < 0 || claimedHeight < 0 || (claimedWidth > 0 && claimedWidth != width) || (claimedHeight > 0 && claimedHeight != height) {
		return 0, 0, fmt.Errorf("observer dimension claim %dx%d does not match encoded frame %dx%d", claimedWidth, claimedHeight, width, height)
	}
	return width, height, nil
}

// EvidenceSink is the producer boundary for evidence references. Callers must
// supply the result of the redaction policy; a claimed verification bit alone
// is not enough when the result was produced under a different policy.
type EvidenceSink struct {
	Policy Policy
}

func NewEvidenceSink(policy Policy) EvidenceSink { return EvidenceSink{Policy: policy} }

func (s EvidenceSink) Put(id string, raw []byte, redaction Result) (Reference, error) {
	if err := ValidatePolicy(s.Policy); err != nil {
		return Reference{}, err
	}
	if redaction.Requested && !redaction.Verified {
		return Reference{}, fmt.Errorf("capture redaction has not been verified")
	}
	if redaction.Policy != s.Policy {
		return Reference{}, fmt.Errorf("capture redaction policy does not match the producer policy")
	}
	return newReference(id, raw, redaction, "image", "", 0)
}

// EvidenceSink is a stateless value struct holding only its Policy: there is no
// cache, pool, or connection to amortize, so constructing one per call is free.
// ast-grep-ignore: no-discarded-stateful-helper
func NewReference(id string, raw []byte, redaction Result) (Reference, error) {
	return NewEvidenceSink(DefaultPolicy).Put(id, raw, redaction)
}

func NewClaimedVideoReference(id string, raw []byte, redaction Result, method string, fps float64, class ClaimClass) (Reference, error) {
	if redaction.Requested && !redaction.Verified {
		return Reference{}, fmt.Errorf("capture redaction has not been verified")
	}
	if redaction.Policy != DefaultPolicy {
		return Reference{}, fmt.Errorf("capture redaction policy does not match the producer policy")
	}
	content, err := ValidateVideoContent(raw)
	if err != nil {
		return Reference{}, err
	}
	if content.SampledFrames == 0 {
		return Reference{}, fmt.Errorf("video content verification failed: %s", content.Reason)
	}
	ref, err := newReference(id, raw, redaction, "video", method, fps)
	if err != nil {
		return Reference{}, err
	}
	a := Assess(class, fps)
	ref.ClaimClass = a.ClaimClass
	ref.MinimumUsefulFPS = a.MinimumUsefulFPS
	ref.Disposition = a.Disposition
	ref.DispositionReason = a.Reason
	ref.ContentVerified = content.Verified
	if !content.Verified {
		ref.Disposition = DispositionDegraded
		reason := content.Reason + "; visible content cannot be verified"
		if ref.DispositionReason != "" {
			reason += "; " + ref.DispositionReason
		}
		ref.DispositionReason = reason
	}
	// Track presence is a container fact, not proof of audible, synchronized,
	// or complete sound. Leave it unknown when inspection is unavailable.
	if present, err := InspectAudioTrack(raw); err == nil {
		ref.AudioTrackPresent = &present
	}
	return ref, nil
}

func NewLogReference(id string, raw []byte, redaction Result) (Reference, error) {
	return newReference(id, raw, redaction, "log", "", 0)
}

func newReference(id string, raw []byte, redaction Result, kind, method string, fps float64) (Reference, error) {
	if redaction.Requested && !redaction.Verified {
		return Reference{}, fmt.Errorf("capture redaction has not been verified")
	}
	sum := sha256.Sum256(raw)
	checksum := hex.EncodeToString(sum[:])
	return Reference{ID: id, Producer: "device-control", Kind: kind, SHA256: checksum, Checksum: checksum, SizeBytes: int64(len(raw)), CreatedAt: time.Now().UTC(), RedactionVerified: redaction.Verified, RecordingMethod: method, EffectiveFPS: fps, AppliedRules: redaction.Rules, OptedOut: redaction.OptedOut}, nil
}

type Recorder struct {
	Native bool
	FPS    float64
}

type RecorderMetadata struct {
	Method       string     `json:"recording_method"`
	EffectiveFPS float64    `json:"effective_fps"`
	CreatedAt    time.Time  `json:"created_at"`
	ClaimClass   ClaimClass `json:"claim_class"`
	Assessment   Assessment `json:"assessment"`
}

const MinimumUsefulFPS = 5.0

func (r Recorder) Metadata() (method string, fps float64) {
	if r.Native {
		return "native", r.FPS
	}
	if r.FPS <= 0 {
		return "synthesized", 5
	}
	return "synthesized", r.FPS
}
