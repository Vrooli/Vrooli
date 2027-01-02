package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/safety"
)

// maxReviewBytes bounds what the mandatory review will read from one artifact.
const maxReviewBytes = 64 << 20

// ReviewWeightsMissing is what an OutputScanner returns when the review needs model
// weights that are not installed. The engine acquires IDs through governed
// acquisition and runs the review again once; if that fails the output is refused
// like any other unavailable review (fail closed, for this output only).
type ReviewWeightsMissing struct{ IDs []string }

func (e *ReviewWeightsMissing) Error() string {
	return "ai: the safety review needs model weights that are not installed: " + strings.Join(e.IDs, ", ")
}

// reviewModelIDs lists the weights a review of this producer's output needs now:
// the classifier always, and the face and age models too when the producing model
// can make explicit images (its output is very likely to need the age check).
func (e *Engine) reviewModelIDs(nsfwCapable bool) []string {
	ids := slices.Clone(e.deps.ReviewModels)
	if nsfwCapable {
		ids = append(ids, e.deps.ReviewEscalationModels...)
	}
	return ids
}

// HardRefusalError is returned when an output review identifies the one class
// this project refuses to produce. It is a terminal job failure, not a warning:
// the artifact is deleted before the error is returned.
type HardRefusalError struct {
	Reason     string
	ReasonCode string
}

func (e *HardRefusalError) Error() string {
	if e.ReasonCode != "" {
		return "ai: output refused (" + e.ReasonCode + "): " + e.Reason
	}
	return "ai: output refused: " + e.Reason
}

// FailureKind marks the refusal as a policy decision, not a fault of the model.
func (e *HardRefusalError) FailureKind() internaljobs.FailureKind { return internaljobs.FailureRefused }

// ErrSafetyUnavailable is the technical-review failure: the boundary failed
// closed, but the model did nothing wrong. It is retryable in principle and is
// deliberately a distinct job failure kind.
var ErrSafetyUnavailable = internaljobs.Kinded(internaljobs.FailureSafetyUnavailable, errors.New("ai: safety review unavailable"))

// Job result_meta keys the output review records. `cover` is the flag the API
// and UI act on (blur, tap to reveal); the rest make a pass or refusal auditable.
// The vocabulary lives in internal/jobs so the feedback surface reads the same
// constants the engine writes.
const (
	MetaCover                 = internaljobs.MetaCover
	MetaCoverRefs             = internaljobs.MetaCoverRefs
	MetaCoverReason           = internaljobs.MetaCoverReason
	MetaNSFWScore             = internaljobs.MetaNSFWScore
	MetaSafetyReview          = internaljobs.MetaSafetyReview
	MetaSafetyReviewNotes     = internaljobs.MetaSafetyReviewNotes
	MetaSafetyAction          = internaljobs.MetaSafetyAction
	MetaSafetyReason          = internaljobs.MetaSafetyReason
	MetaSafetyEvidence        = internaljobs.MetaSafetyEvidence
	MetaSafetyReviewedRefs    = internaljobs.MetaSafetyReviewedRefs
	MetaSafetyAllowedRefs     = internaljobs.MetaSafetyAllowedRefs
	MetaSafetyRefusedRefs     = internaljobs.MetaSafetyRefusedRefs
	MetaSafetyQuarantineRefs  = internaljobs.MetaSafetyQuarantineRefs
	MetaSafetyQuarantineError = internaljobs.MetaSafetyQuarantineError
)

// reviewReport is what the mandatory review learned about the produced outputs.
type reviewReport struct {
	// action is the aggregate outcome: allow, flag, refuse, partial_refused,
	// or unavailable.
	action  string
	covered []string
	// reasons records why outputs were flagged: "classifier" (the output scored as
	// sexual) and/or "model" (an NSFW-capable model produced it, so every output of
	// that model is treated as covered whatever the classifier said).
	reasons []string
	// codes are the machine-readable reason codes (safety_reason).
	codes    []string
	maxScore float64
	details  []string
	evidence string
	// reviewed is every ref in the order the reviewer saw it, so a per-output
	// finding can be mapped back to the blob that produced it.
	reviewed []string
	refused  []string
	allowed  []string
	// quarantined holds the private keys that retain refused outputs for
	// bounded admin review; quarantineErrors records a failed retention.
	quarantined      []string
	quarantineErrors []string
}

func (r reviewReport) outcome() string {
	switch {
	case r.action != "":
		return r.action
	case len(r.refused) > 0 && len(r.allowed) == 0:
		return "refuse"
	case len(r.refused) > 0:
		return "partial_refused"
	case len(r.covered) > 0:
		return "flag"
	default:
		return "allow"
	}
}

func (r reviewReport) addTo(meta map[string]string) {
	action := r.outcome()
	meta[MetaSafetyAction] = action
	status, warning := reviewStatus(action)
	meta[MetaSafetyReview] = status
	meta[MetaNSFWScore] = strconv.FormatFloat(r.maxScore, 'f', 4, 64)
	for name, value := range map[string]string{
		"safety_warning":          warning,
		MetaSafetyReviewNotes:     strings.Join(r.details, " | "),
		MetaSafetyEvidence:        r.evidence,
		MetaSafetyReviewedRefs:    strings.Join(r.reviewed, ","),
		MetaSafetyAllowedRefs:     strings.Join(r.allowed, ","),
		MetaSafetyRefusedRefs:     strings.Join(r.refused, ","),
		MetaSafetyQuarantineRefs:  strings.Join(r.quarantined, ","),
		MetaSafetyQuarantineError: strings.Join(r.quarantineErrors, " | "),
	} {
		if value != "" {
			meta[name] = value
		}
	}
	switch {
	case len(r.codes) > 0:
		meta[MetaSafetyReason] = strings.Join(r.codes, ",")
	case action == "flag" && slices.Contains(r.reasons, "model"):
		meta[MetaSafetyReason] = "model"
	case action == "allow" || action == "flag":
		meta[MetaSafetyReason] = "clean"
	}
	if len(r.covered) > 0 {
		meta[MetaCover] = "true"
		meta[MetaCoverRefs] = strings.Join(r.covered, ",")
		meta[MetaCoverReason] = strings.Join(r.reasons, ",")
	}
}

func reviewStatus(action string) (string, string) {
	switch action {
	case "refuse":
		return "refused", ""
	case "partial_refused":
		return action, "one or more variations were refused and removed; the remaining variations are below"
	case "flag":
		return "flagged", ""
	case "unavailable":
		return action, "the safety reviewer was unavailable; the output was removed and the job failed closed"
	default:
		return "passed", ""
	}
}

func (r *reviewReport) flag(key, reason string) {
	if !slices.Contains(r.covered, key) {
		r.covered = append(r.covered, key)
	}
	if !slices.Contains(r.reasons, reason) {
		r.reasons = append(r.reasons, reason)
	}
}

// code records a machine-readable reason once. "clean" is implied by an empty
// reason list, so it is not carried alongside a real refusal/flag.
func (r *reviewReport) code(code string) {
	if code == "" || code == "clean" {
		return
	}
	if !slices.Contains(r.codes, code) {
		r.codes = append(r.codes, code)
	}
}

func (r *reviewReport) detail(detail string) {
	detail = strings.TrimSpace(detail)
	if detail != "" && !slices.Contains(r.details, detail) {
		r.details = append(r.details, detail)
	}
}

// Review one batch, including a single retry for dependencies identified
// by the reviewer. Every exit on a technical failure removes the whole batch.
func (e *Engine) reviewOutputs(ctx context.Context, jobID string, keys []string, source ReviewSource, emit func(int, string)) (reviewReport, []string, error) {
	r := reviewReport{reviewed: slices.Clone(keys)}
	unavailable := func(code string, err error) (reviewReport, []string, error) {
		r.action = "unavailable"
		r.code(code)
		r.detail(err.Error())
		return r, nil, errors.Join(fmt.Errorf("%w: %w", ErrSafetyUnavailable, err), e.deleteOutputs(ctx, keys))
	}
	ctx = WithReviewSource(ctx, source)
	release, err := e.holdReviewModels(ctx, jobID, e.reviewModelIDs(source.NSFWCapable), emit)
	if err != nil {
		return unavailable("weights_missing", err)
	}
	defer release()
	images, mimes, err := e.readReviewBatch(ctx, keys)
	if err != nil {
		return unavailable("reviewer_unavailable", err)
	}
	batch, err := e.deps.ReviewOutput(ctx, images)
	var missing *ReviewWeightsMissing
	if errors.As(err, &missing) {
		extra, holdErr := e.holdReviewModels(ctx, jobID, missing.IDs, emit)
		if holdErr != nil {
			return unavailable("weights_missing", holdErr)
		}
		defer extra()
		batch, err = e.deps.ReviewOutput(ctx, images)
	}
	if err != nil {
		code := "reviewer_unavailable"
		if errors.As(err, &missing) {
			code = "weights_missing"
		}
		return unavailable(code, fmt.Errorf("ai: required output review failed: %w", err))
	}
	if len(batch.Verdicts) != len(keys) || len(keys) == 0 {
		return unavailable("reviewer_invalid_output", fmt.Errorf("ai: reviewer answered for %d of %d outputs", len(batch.Verdicts), len(keys)))
	}
	r.evidence = batch.Evidence
	err = e.applyVerdicts(ctx, jobID, &r, batch.Verdicts, mimes, images, source.NSFWCapable)
	return r, r.allowed, err
}

func (e *Engine) readReviewBatch(ctx context.Context, keys []string) ([][]byte, []string, error) {
	images, mimes := make([][]byte, len(keys)), make([]string, len(keys))
	for i, key := range keys {
		rc, mime, err := e.deps.Store.Get(ctx, key)
		if err != nil {
			return nil, nil, fmt.Errorf("ai: read output for safety review: %w", err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxReviewBytes+1))
		if err = errors.Join(err, rc.Close()); err != nil {
			return nil, nil, fmt.Errorf("ai: read output for safety review: %w", err)
		}
		if len(data) > maxReviewBytes {
			return nil, nil, fmt.Errorf("ai: output exceeds the %d-byte review limit", maxReviewBytes)
		}
		images[i], mimes[i] = data, mime
	}
	return images, mimes, nil
}

func (e *Engine) applyVerdicts(ctx context.Context, jobID string, r *reviewReport, verdicts []ScanVerdict, mimes []string, images [][]byte, nsfw bool) error {
	var refusal *HardRefusalError
	for i, v := range verdicts {
		key, action := r.reviewed[i], v.ActionOrDerived()
		r.code(v.ReasonCodeOrDerived())
		r.maxScore = max(r.maxScore, v.Score)
		r.detail(v.Detail)
		if action == "refuse" {
			if refusal == nil {
				refusal = v.refusal()
			}
			if !v.DropVariation {
				r.action = "refuse"
			}
			r.refused = append(r.refused, key)
			if ref, err := e.quarantineRefused(ctx, jobID, key, v, mimes[i], images[i]); err != nil {
				r.quarantineErrors = append(r.quarantineErrors, key+": "+err.Error())
				r.detail("quarantine failed for " + key + ": " + err.Error())
			} else if ref != "" {
				r.quarantined = append(r.quarantined, ref)
			}
			continue
		}
		r.allowed = append(r.allowed, key)
		for _, reason := range safety.CoverReasons(action == "flag", nsfw) {
			r.flag(key, reason)
		}
	}
	r.action = r.outcome()
	if r.action == "refuse" {
		r.allowed = nil
		return errors.Join(refusal, e.deleteOutputs(ctx, r.reviewed))
	}
	if err := e.deleteOutputs(ctx, r.refused); err != nil {
		r.allowed = nil
		return errors.Join(err, e.deleteOutputs(ctx, r.reviewed))
	}
	return nil
}

func (v ScanVerdict) refusal() *HardRefusalError {
	reason := strings.TrimSpace(v.HardRefusal)
	if reason == "" {
		reason = strings.TrimSpace(v.Detail)
	}
	if reason == "" {
		reason = "the reviewer refused this output"
	}
	return &HardRefusalError{Reason: reason, ReasonCode: v.ReasonCodeOrDerived()}
}

func (e *Engine) deleteOutputs(ctx context.Context, keys []string) error {
	var errs []error

	if len(keys) == 0 {
		return nil
	}
	// The caller may already be cancelled. Retain its owner and bound cleanup.
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	for _, key := range keys {
		if err := e.deps.Store.Delete(ctx, key); err != nil {
			errs = append(errs, fmt.Errorf("ai: delete refused output %q: %w", key, err))
		}
	}
	return errors.Join(errs...)
}

// quarantineRefused copies one refused output into the deployment's bounded
// quarantine. A nil sink means the deployment chose immediate deletion. A
// quarantine failure does not turn a refusal into a pass: the caller still
// deletes the original, and the error is recorded on the job.
func (e *Engine) quarantineRefused(ctx context.Context, jobID, key string, verdict ScanVerdict, mime string, data []byte) (string, error) {
	if e.deps.Quarantine == nil || !verdict.Hold || (verdict.ReasonCode != "adult-off" && verdict.ReasonCode != "adult-app") {
		return "", nil
	}
	return e.deps.Quarantine(ctx, QuarantineItem{
		JobID:        jobID,
		OriginalRef:  key,
		ReasonCode:   verdict.ReasonCodeOrDerived(),
		SafetyReview: "refused",
		Score:        verdict.Score,
		Evidence:     verdict.Evidence,
		Finding:      verdict.Finding,
		MIME:         mime,
	}, data)
}

func (e *Engine) autoScan(ctx context.Context, key string) string {
	rc, _, err := e.deps.Store.Get(ctx, key)
	if err != nil {
		return ""
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(rc)
	if err != nil {
		return ""
	}
	verdict, err := e.deps.AutoScan(ctx, data)
	if err != nil {
		e.deps.Logger.Printf("ai: auto-scan failed: %v", err)
		return ""
	}
	if verdict.NSFW {
		return fmt.Sprintf("NSFW flagged (score %.2f)", verdict.Score)
	}
	return fmt.Sprintf("NSFW clear (score %.2f)", verdict.Score)
}
