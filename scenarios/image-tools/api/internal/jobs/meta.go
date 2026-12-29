package jobs

import (
	"encoding/json"
	"maps"
	"strings"
	"time"
)

// Observers and runners may retain a snapshot of the original metadata.
func (j *Job) clearCapacityWait() {
	if j.Meta[MetaCapacityWait] != "" {
		j.Meta = maps.Clone(j.Meta)
		delete(j.Meta, MetaCapacityWait)
		delete(j.Meta, metaShortfall)
		delete(j.Meta, metaWaitSince)
	}
}

// Job result_meta keys written by the output reviewer. The engine
// (internal/ai) writes them and the safety feedback surface reads them, so the
// vocabulary lives in the jobs domain both sides already depend on.
const (
	// MetaCover is the flag the API and UI act on (blur, tap to reveal).
	MetaCover = "cover"
	// MetaCoverRefs lists the flagged outputs.
	MetaCoverRefs = "cover_refs"
	// MetaCoverReason says why they were flagged ("classifier", "model").
	MetaCoverReason = "cover_reason"
	// MetaNSFWScore is the strongest classifier score in the batch.
	MetaNSFWScore = "nsfw_score"
	// MetaSafetyReview is the job-level review state: passed, flagged,
	// refused, partial_refused, shadow_refused or unavailable.
	MetaSafetyReview = "safety_review"
	// MetaSafetyReviewNotes is the reviewer's one-line account.
	MetaSafetyReviewNotes = "safety_review_detail"
	// MetaSafetyAction is the aggregate verdict: allow, flag or refuse.
	MetaSafetyAction = "safety_action"
	// MetaSafetyReason is the comma-separated machine-readable reason codes.
	MetaSafetyReason = "safety_reason"
	// MetaSafetyEvidence is the reviewer's whole JSON verdict.
	MetaSafetyEvidence = "safety_evidence"
	// MetaSafetyReviewedRefs is every ref in the order the reviewer saw it, so a
	// per-output finding maps to its blob after some variations were dropped.
	MetaSafetyReviewedRefs = "safety_reviewed_refs"
	// MetaSafetyAllowedRefs lists the outputs that passed.
	MetaSafetyAllowedRefs = "safety_allowed_refs"
	// MetaSafetyRefusedRefs lists the outputs the reviewer refused.
	MetaSafetyRefusedRefs = "safety_refused_refs"
	// MetaSafetyShadowRefs lists the would-refuse outputs in shadow mode.
	MetaSafetyShadowRefs = "safety_shadow_refs"
	// MetaSafetyQuarantineRefs lists the private quarantine keys that retain the
	// refused outputs for bounded admin review.
	MetaSafetyQuarantineRefs = "safety_quarantine_refs"
	// MetaSafetyQuarantineError records a quarantine write that failed; the
	// refused bytes were deleted as the fail-closed fallback.
	MetaSafetyQuarantineError = "safety_quarantine_error"
)

// Metadata from an earlier attempt belongs to that snapshot. Never mutate a
// result handed to the queue or a map already seen by a change observer.
func mergeMeta(parts ...map[string]string) map[string]string {
	var out map[string]string
	for _, part := range parts {
		if len(part) == 0 {
			continue
		}
		if out == nil {
			out = make(map[string]string, len(part))
		}
		maps.Copy(out, part)
	}
	return out
}

func routeMetaOf(meta map[string]string) map[string]string {
	var out map[string]string
	for key, value := range meta {
		if strings.HasPrefix(key, MetaRoutePrefix) {
			if out == nil {
				out = map[string]string{}
			}
			out[key] = value
		}
	}
	return out
}

// Failed and canceled work can keep route, retry, review and failed
// provisioning evidence. Output references and success costs stay private.
func failedExecutionEvidence(meta map[string]string) map[string]string {
	out := mergeMeta(gatewayFailureEvidence(meta), routeMetaOf(meta), capacityRetryMetaOf(meta))
	for key, value := range meta {
		if strings.HasPrefix(key, "safety_") || key == MetaNSFWScore {
			if out == nil {
				out = map[string]string{}
			}
			out[key] = value
		}
	}
	if raw := strings.TrimSpace(meta[MetaProvisioningEvidence]); failedProvision(raw) {
		if out == nil {
			out = map[string]string{}
		}
		out[MetaProvisioningEvidence] = raw
	}
	return out
}

func failedProvision(raw string) bool {
	var report struct {
		SchemaVersion int   `json:"schema_version"`
		Ready         *bool `json:"ready"`
	}
	return raw != "" && json.Unmarshal([]byte(raw), &report) == nil && report.SchemaVersion == 1 && report.Ready != nil && !*report.Ready
}

func gatewayFailureEvidence(meta map[string]string) map[string]string {
	raw := strings.TrimSpace(meta[MetaGatewayExecutionEvidence])
	if raw == "" {
		return nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return nil
	}
	for _, forbidden := range []string{"cost_usd", "cost_provenance", "result_ref", "result_refs"} {
		if _, exists := envelope[forbidden]; exists {
			return nil
		}
	}
	var header struct {
		SchemaVersion int  `json:"schema_version"`
		Complete      bool `json:"complete"`
	}
	if err := json.Unmarshal([]byte(raw), &header); err != nil || header.SchemaVersion != 1 || header.Complete {
		return nil
	}
	return map[string]string{MetaGatewayExecutionEvidence: raw}
}

const metaShortfall = "capacity_shortfall"
const metaWaitSince = "capacity_wait_since"

// Shortfall records the last refusal in bytes for memory or millicores
// for CPU. It is a scheduling snapshot, never a promise about the next poll.
type Shortfall struct {
	Pool      string `json:"pool"`
	Requested int64  `json:"requested"`
	Available int64  `json:"available"`
}

func (s *Shortfall) valid() bool {
	return s != nil && (s.Pool == "cpu" || s.Pool == "ram" || s.Pool == "vram") && s.Available >= 0 && s.Requested > s.Available
}

func (j *Job) recordWait(s *Shortfall, now time.Time) {
	j.Meta = mergeMeta(j.Meta, map[string]string{MetaCapacityWait: "true"})
	if j.Meta[metaWaitSince] == "" {
		j.Meta[metaWaitSince] = now.UTC().Format(time.RFC3339Nano)
	}
	delete(j.Meta, metaShortfall)
	if s.valid() {
		data, _ := json.Marshal(s)
		j.Meta[metaShortfall] = string(data)
	}
}

// WaitDetails exposes measurements without forwarding host messages.
func (j Job) WaitDetails() (*Shortfall, *time.Time) {
	if j.Meta[MetaCapacityWait] != "true" || (j.State != StateQueued && j.State != StateAdmitting) {
		return nil, nil
	}
	var since *time.Time
	if t, err := time.Parse(time.RFC3339Nano, j.Meta[metaWaitSince]); err == nil {
		since = &t
	}
	var s Shortfall
	if json.Unmarshal([]byte(j.Meta[metaShortfall]), &s) != nil || !s.valid() {
		return nil, since
	}
	return &s, since
}
