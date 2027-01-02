package models

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type resumeFixture struct {
	reviewFixture
	state   string
	sha     string
	attempt int
	calls   []string
	failed  bool
}

func makeResumeFixture(t *testing.T) *resumeFixture {
	t.Helper()
	f := makeReviewFixture(t)
	r := &resumeFixture{reviewFixture: f, state: "interrupted", sha: f.body.PlanSHA256, attempt: 1}
	t.Setenv("PROSE_STUDIO_TRAINING", "on")
	original := resumeHostReport
	t.Cleanup(func() { resumeHostReport = original })
	resumeHostReport = func(context.Context) hostReport {
		return hostReport{RAM: 32, VRAM: 16, Disk: 100, Ready: true}
	}
	cp := filepath.Join(filepath.Dir(f.planPath), "adapter", ".checkpoints", "checkpoint-3")
	require.NoError(t, os.MkdirAll(cp, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(cp, "trainer_state.json"), []byte(`{"step":3}`), 0600))
	f.seedSubmitted(t, f.body)
	return r
}

func (r *resumeFixture) seedAttempt(t *testing.T, attempt int) {
	t.Helper()
	_, err := r.db.Exec("UPDATE training_jobs SET submitted=? WHERE id=?", now(), "job-1")
	require.NoError(t, err)
	_ = attempt
}

func (r *resumeFixture) forge(_ context.Context, args ...string) ([]byte, error) {
	r.calls = append(r.calls, strings.Join(args, " "))
	if len(args) >= 2 && args[0] == "jobs" && args[1] == "get" {
		job := jobRecord{ID: "job-1", State: r.state, SHA: r.sha, Updated: now(), Attempt: r.attempt}
		return []byte(encode(job)), nil
	}
	if len(args) >= 2 && args[0] == "jobs" && args[1] == "run" {
		if r.failed {
			return nil, errors.New("declined")
		}
		return []byte(`{"job_id":"job-1","queued":true}`), nil
	}
	return nil, errors.New("unexpected forge call")
}

func (r *resumeFixture) call(t *testing.T, method, op string, body any, key string) (*httptest.ResponseRecorder, object) {
	t.Helper()
	var reader *strings.Reader
	if body != nil {
		reader = strings.NewReader(encode(body))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, "/", reader)
	req.SetPathValue("job", "job-1")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	s := trainingStore{r.db, r.forge}
	s.serve(op, w, req, nil)
	var out object
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func resumeBody(sha string) object {
	return object{
		"confirmation": resumeConfirmation, "planSha256": sha,
		"runEstimate": "15m", "allowReclaim": true, "startNow": true,
	}
}

func TestInterruptedRecoveryAssessmentAndOneResume(t *testing.T) {
	r := makeResumeFixture(t)
	w, out := r.call(t, "GET", "resume_status", nil, "")
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, true, out["eligible"])
	require.Equal(t, "checkpoint-3", out["checkpoint"])
	require.Equal(t, "interrupted", out["cause"])

	body := resumeBody(r.sha)
	body["confirmation"] = "yes"
	w, _ = r.call(t, "POST", "resume", body, "k1")
	require.Equal(t, 422, w.Code)
	body["confirmation"] = resumeConfirmation
	w, out = r.call(t, "POST", "resume", body, "k1")
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, "queued", out["status"])
	require.Contains(t, strings.Join(r.calls, "\n"), "jobs run --id job-1 --defer --run-estimate 15m --verify-digests --start-now")
	w, out = r.call(t, "POST", "resume", body, "k1")
	require.Equal(t, 200, w.Code)
	require.Equal(t, "queued", out["status"])
	w, _ = r.call(t, "POST", "resume", body, "k2")
	require.Equal(t, 409, w.Code)
}

func TestInterruptedRecoveryRejectsNoCheckpointAndExpiredReview(t *testing.T) {
	r := makeResumeFixture(t)
	require.NoError(t, os.RemoveAll(filepath.Join(filepath.Dir(r.planPath), "adapter")))
	w, out := r.call(t, "GET", "resume_status", nil, "")
	require.Equal(t, 200, w.Code)
	require.Equal(t, false, out["eligible"])
	require.Equal(t, "no_checkpoint", out["cause"])
	require.Contains(t, out["remedy"], "no verifiable checkpoint")
	w, _ = r.call(t, "POST", "resume", resumeBody(r.sha), "k1")
	require.Equal(t, 409, w.Code)
	require.NotContains(t, strings.Join(r.calls, "\n"), "jobs run")

	r2 := makeResumeFixture(t)
	old := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339Nano)
	_, err := r2.db.Exec("UPDATE training_jobs SET submitted=? WHERE id='job-1'", old)
	require.NoError(t, err)
	w, out = r2.call(t, "GET", "resume_status", nil, "")
	require.Equal(t, false, out["eligible"])
	require.Equal(t, false, out["checks"].(map[string]any)["reviewUnexpired"])
}

func TestInterruptedRecoveryChecksChangedContextAndCauses(t *testing.T) {
	r := makeResumeFixture(t)
	permission := `{"id":"garden","revision":"rev-2","confirmed":true,"license":"Private training only","normalization":"passages-v1","reviewer":"operator"}`
	require.NoError(t, os.WriteFile(filepath.Join(r.root, "datasets", "prose-curated-garden", "permission.json"), []byte(permission), 0600))
	_, out := r.call(t, "GET", "resume_status", nil, "")
	require.Equal(t, false, out["eligible"])
	require.Equal(t, false, out["checks"].(map[string]any)["rights"])

	for _, tc := range []struct{ reason, cause string }{
		{"disk full on training volume", "disk"},
		{"CUDA out of memory", "out_of_memory"},
		{"checkpoint corrupt", "corrupt_checkpoint"},
		{"pinned tool hash changed", "tool_drift"},
		{"permission revoked", "invalid_rights"},
	} {
		job := jobRecord{ID: "job-1", State: "interrupted"}
		job.Events = append(job.Events, struct {
			Reason string `json:"reason"`
		}{Reason: tc.reason})
		cause, remedy, _ := recoveryCause(job)
		require.Equal(t, tc.cause, cause)
		require.NotEmpty(t, remedy)
	}
	cause, _, resumable := recoveryCause(jobRecord{ID: "job-1", State: "failed"})
	require.Equal(t, "deterministic", cause)
	require.False(t, resumable)
}

func TestInterruptedRecoveryEnforcesBoundedRetry(t *testing.T) {
	r := makeResumeFixture(t)
	r.attempt = 2
	w, out := r.call(t, "GET", "resume_status", nil, "")
	require.Equal(t, 200, w.Code)
	require.Equal(t, false, out["eligible"])
	require.Equal(t, false, out["checks"].(map[string]any)["retryBound"])
	w, _ = r.call(t, "POST", "resume", resumeBody(r.sha), "k1")
	require.Equal(t, 409, w.Code)
	require.NotContains(t, strings.Join(r.calls, "\n"), "jobs run")
}

func TestInterruptedRecoveryForgeFailureAllowsRetry(t *testing.T) {
	r := makeResumeFixture(t)
	r.failed = true
	body := resumeBody(r.sha)
	w, _ := r.call(t, "POST", "resume", body, "k1")
	require.Equal(t, 502, w.Code)
	r.failed = false
	w, out := r.call(t, "POST", "resume", body, "k1")
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, "queued", out["status"])
}

func TestInterruptedRecoveryRevokedSnapshotCannotResume(t *testing.T) {
	r := makeResumeFixture(t)
	_, err := r.db.Exec("UPDATE training_snapshots SET revoked=1 WHERE manifest=?", r.manifest)
	require.NoError(t, err)
	w, out := r.call(t, "GET", "resume_status", nil, "")
	require.Equal(t, 200, w.Code)
	require.Equal(t, false, out["eligible"])
	w, _ = r.call(t, "POST", "resume", resumeBody(r.sha), "k1")
	require.Equal(t, 409, w.Code)
}
