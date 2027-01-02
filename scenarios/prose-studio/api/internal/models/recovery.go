package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	cli "github.com/vrooli/vrooli-cli-go"
)

const (
	resumeConfirmation = "I reviewed the checkpoint and timing and authorize resuming this job"
	resumeReviewMaxAge = 24 * time.Hour
	recoverySchema     = `CREATE TABLE IF NOT EXISTS training_resume_reviews(
 job TEXT NOT NULL,
 live_attempt INTEGER NOT NULL,
 created TEXT NOT NULL,
 key TEXT NOT NULL,
 outcome TEXT NOT NULL,
 payload TEXT NOT NULL,
 PRIMARY KEY(job,live_attempt)
)`
)

// The host report probe is injectable so tests never inspect a real host.
var resumeHostReport = func(ctx context.Context) hostReport { return observe(ctx, cli.New()) }

type recoveryAssessment struct {
	JobID       string          `json:"job_id"`
	State       string          `json:"state"`
	Attempt     int             `json:"attempt"`
	MaxAttempts int             `json:"max_attempts"`
	Cause       string          `json:"cause"`
	Remedy      string          `json:"remedy"`
	Eligible    bool            `json:"eligible"`
	Reason      string          `json:"reason,omitempty"`
	PlanSHA256  string          `json:"plan_sha256,omitempty"`
	Checkpoint  string          `json:"checkpoint,omitempty"`
	Checks      map[string]bool `json:"checks"`
	Timing      map[string]any  `json:"timing,omitempty"`
}

type resumeRecord struct {
	Key     string `json:"key"`
	Outcome string `json:"outcome"`
	Payload string `json:"payload"`
}

type reviewResumeCheck struct {
	Changes map[string]reviewFieldChange
	Expired bool
	Err     error
}

func (s trainingStore) recoveryJob(op string, job jobRecord, plan, manifest, submitted, review string, revoked bool, w http.ResponseWriter, r *http.Request) {
	if op == "resume_status" {
		writeJSON(w, 200, s.assessRecovery(r.Context(), job, plan, manifest, submitted, review, revoked))
		return
	}
	s.requestResume(job, plan, manifest, submitted, review, revoked, w, r)
}

func (s trainingStore) assessRecovery(ctx context.Context, job jobRecord, plan, manifest, submitted, review string, revoked bool) recoveryAssessment {
	attempt := max(job.Attempt, 1)
	a := recoveryAssessment{
		JobID: job.ID, State: job.State, Attempt: attempt, MaxAttempts: 1 + reviewRetryLimit,
		PlanSHA256: job.SHA, Checks: map[string]bool{},
	}
	cause, remedy, resumable := recoveryCause(job)
	if _, err := resumeCheckpointPath(job.ID, plan); err != nil {
		cause = "no_checkpoint"
		remedy = "This run left no verifiable checkpoint. Start a fresh run with a new plan and review."
		resumable = false
	}
	a.Cause, a.Remedy = cause, remedy
	checkpoint, checkpointErr := verifyResumeCheckpoint(job.ID, plan)
	a.Checks["state"] = job.State == "interrupted"
	a.Checks["checkpoint"] = checkpointErr == nil
	if checkpointErr != nil {
		a.Reason = checkpointErr.Error()
	} else {
		a.Checkpoint = checkpoint
	}
	a.Checks["retryBound"] = attempt < a.MaxAttempts
	check := s.checkResumeReview(plan, job.ID, manifest, submitted, review, revoked)
	applyReviewChecks(&a, check)
	hardwareOK, hardwareReason := resumeHardwareFits(ctx, job.ID, plan, job.SHA)
	a.Checks["hardware"] = hardwareOK
	if !hardwareOK && a.Reason == "" {
		a.Reason = hardwareReason
	}
	a.Eligible, a.Reason = recoveryEligible(a, resumable, check)
	if !a.Eligible && a.Reason == "" {
		a.Reason = "Recovery checks did not pass. Resolve the reported cause before resuming."
	}
	a.Timing = reviewedTiming(review)
	return a
}

func applyReviewChecks(a *recoveryAssessment, check reviewResumeCheck) {
	ok := check.Err == nil
	a.Checks["review"] = ok && len(check.Changes) == 0
	a.Checks["reviewUnexpired"] = !check.Expired && ok
	a.Checks["planDigest"] = ok && !hasReviewPrefix(check.Changes, "plan", "jobId")
	a.Checks["snapshot"] = ok && !hasReviewPrefix(check.Changes, "snapshot", "manifest")
	a.Checks["rights"] = ok && !hasReviewPrefix(check.Changes, "permission", "planDatasetRights", "planCandidateRights", "manifestRights")
}

func recoveryEligible(a recoveryAssessment, resumable bool, check reviewResumeCheck) (bool, string) {
	if !a.Checks["state"] {
		return false, "Only an interrupted job can resume. Check the current state before acting."
	}
	if !resumable {
		return false, a.Remedy
	}
	if !a.Checks["retryBound"] {
		return false, "This job already used its reviewed resume. Review a fresh plan rather than resuming again."
	}
	if a.Cause == "no_checkpoint" || !a.Checks["checkpoint"] {
		return false, a.Remedy
	}
	if check.Err == nil && len(check.Changes) > 0 {
		return false, "The reviewed plan, snapshot or rights changed. Review the changed fields and prepare a fresh plan."
	}
	if check.Expired {
		return false, "The prior review expired. Review a fresh plan and timing before resuming."
	}
	if reason, failed := recoveryCheckFailure(a); failed {
		return false, reason
	}
	return true, ""
}

func recoveryCheckFailure(a recoveryAssessment) (string, bool) {
	for _, key := range []string{"review", "planDigest", "snapshot", "rights", "hardware"} {
		if !a.Checks[key] {
			if a.Reason != "" && key == "hardware" {
				return a.Reason, true
			}
			return "Recovery check failed: " + key + ". Resolve it before resuming.", true
		}
	}
	return "", false
}

func recoveryCause(job jobRecord) (string, string, bool) {
	text := recoveryText(job)
	switch {
	case containsAny(text, "out of memory", "cuda oom", "oom", "memory limit", "killed"):
		return "out_of_memory", "Reduce the batch size or change the recipe and prepare a fresh plan with a new review.", false
	case containsAny(text, "disk", "no space", "enospc", "storage full", "quota exceeded"):
		return "disk", "Free space on the training volume, then review timing and resume from the verified checkpoint.", true
	case containsAny(text, "checkpoint") && containsAny(text, "corrupt", "unreadable", "invalid", "missing"):
		return "corrupt_checkpoint", "Start a fresh run or prepare a new plan; the existing checkpoint cannot be verified.", false
	case containsAny(text, "toolchain", "tool drift", "pinned tool", "tool hash", "tool digest"):
		return "tool_drift", "Re-pin and verify the Forge toolchain, then prepare a fresh review.", false
	case containsAny(text, "rights", "permission", "withdrawn", "revoked"):
		return "invalid_rights", "Review corpus rights or restore permission, then prepare a fresh plan.", false
	default:
		if job.State == "failed" {
			return "deterministic", "Inspect the Forge failure receipt, correct the cause and prepare a new plan.", false
		}
		return "interrupted", "Review the verified checkpoint, unchanged plan, snapshot, rights, hardware and timing before resuming this run.", true
	}
}

func recoveryText(job jobRecord) string {
	parts := []string{strings.ToLower(job.Result.Message)}
	for _, e := range job.Events {
		parts = append(parts, strings.ToLower(e.Reason))
	}
	for _, p := range job.Progress {
		parts = append(parts, strings.ToLower(p.Message))
	}
	return strings.Join(parts, " | ")
}

func containsAny(text string, values ...string) bool {
	for _, value := range values {
		if strings.Contains(text, value) {
			return true
		}
	}
	return false
}

func hasReviewPrefix(changes map[string]reviewFieldChange, prefixes ...string) bool {
	for key := range changes {
		for _, prefix := range prefixes {
			if strings.HasPrefix(key, prefix) {
				return true
			}
		}
	}
	return false
}

func (s trainingStore) requestResume(job jobRecord, plan, manifest, submitted, review string, revoked bool, w http.ResponseWriter, r *http.Request) {
	var body submission
	if !decodeBody(w, r, &body) {
		return
	}
	if revoked {
		writeError(w, 409, "Training permission withdrawn. This run cannot resume.")
		return
	}
	if err := validateResumeRequest(body, job.SHA); err != nil {
		writeError(w, 422, err.Error())
		return
	}
	if os.Getenv("PROSE_STUDIO_TRAINING") == "off" {
		writeError(w, 403, "The installation owner disabled training.")
		return
	}
	a := s.assessRecovery(r.Context(), job, plan, manifest, submitted, review, revoked)
	if !a.Eligible {
		writeJSON(w, 409, object{"error": a.Reason, "recovery": a})
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		writeError(w, 400, "send an Idempotency-Key")
		return
	}
	if s.beginResume(job, a, key, body, w) {
		return
	}
	args := resumeArgs(job.ID, body)
	out, err := s.forge(r.Context(), args...)
	if err != nil {
		_ = s.finishResume(job, a, "failed", key, "")
		writeError(w, 502, "Forge did not accept the reviewed resume. Check the job ledger before retrying.")
		return
	}
	_ = s.finishResume(job, a, "queued", key, encode(a))
	writeJSON(w, 200, object{"job_id": job.ID, "queue_id": "model-forge:" + job.ID, "status": "queued", "recovery": a, "forge": json.RawMessage(out)})
}

func validateResumeRequest(body submission, digest string) error {
	if body.Confirmation != resumeConfirmation {
		return errors.New("explicit checkpoint and timing confirmation is required to resume")
	}
	if !planDigest.MatchString(body.PlanSHA256) || body.PlanSHA256 != digest {
		return errors.New("review the current plan and supply its planSha256 before resuming")
	}
	if body.StartNow && body.After != "" {
		return errors.New("Choose either an immediate start or a later start time.")
	}
	if !body.validEstimate() {
		return errors.New("Review the expected run duration and allow idle servers to step down before resuming.")
	}
	return nil
}

func resumeArgs(id string, body submission) []string {
	args := []string{"jobs", "run", "--id", id, "--defer", "--run-estimate", body.Estimate, "--verify-digests"}
	args = body.applyTiming(args)
	if body.After != "" {
		args = append(args, "--after", body.After)
	}
	if body.By != "" {
		args = append(args, "--by", body.By)
	}
	return args
}

func ensureRecoverySchema(db *sql.DB) error {
	_, err := db.Exec(recoverySchema)
	return err
}

func (s trainingStore) beginResume(job jobRecord, a recoveryAssessment, key string, body submission, w http.ResponseWriter) bool {
	if err := ensureRecoverySchema(s.db); err != nil {
		writeError(w, 503, "recovery storage unavailable")
		return true
	}
	var existing resumeRecord
	err := s.db.QueryRow("SELECT key,outcome,payload FROM training_resume_reviews WHERE job=? AND live_attempt=?", job.ID, a.Attempt).Scan(&existing.Key, &existing.Outcome, &existing.Payload)
	if err == nil && existing.Outcome != "failed" {
		if existing.Key == key && existing.Outcome == "queued" {
			var recovery recoveryAssessment
			_ = json.Unmarshal([]byte(existing.Payload), &recovery)
			writeJSON(w, 200, object{"job_id": job.ID, "queue_id": "model-forge:" + job.ID, "status": "queued", "recovery": recovery})
			return true
		}
		writeError(w, 409, "This interrupted attempt already has a reviewed resume. Wait for Forge to report the next state.")
		return true
	}
	payload := encode(object{"assessment": a, "timing": body.deferredArgs(nil)})
	if err == nil {
		_, err = s.db.Exec("UPDATE training_resume_reviews SET created=?,key=?,outcome='requested',payload=? WHERE job=? AND live_attempt=?", now(), key, payload, job.ID, a.Attempt)
	} else {
		_, err = s.db.Exec("INSERT INTO training_resume_reviews(job,live_attempt,created,key,outcome,payload) VALUES(?,?,?,?,?,?)", job.ID, a.Attempt, now(), key, "requested", payload)
	}
	if err != nil {
		writeError(w, 409, "This interrupted attempt already has a reviewed resume.")
		return true
	}
	return false
}

func (s trainingStore) finishResume(job jobRecord, a recoveryAssessment, outcome, key, response string) error {
	if response == "" {
		response = encode(a)
	}
	_, err := s.db.Exec("UPDATE training_resume_reviews SET outcome=?,payload=? WHERE job=? AND live_attempt=? AND key=?", outcome, response, job.ID, a.Attempt, key)
	return err
}
