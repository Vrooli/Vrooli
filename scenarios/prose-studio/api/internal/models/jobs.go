package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type artifactFile struct{ Path, SHA256 string }

type jobRecord struct {
	ID      string `json:"job_id"`
	State   string `json:"state"`
	SHA     string `json:"plan_sha256"`
	Updated string `json:"updated_at"`
	Attempt int    `json:"attempt"`
	Events  []struct {
		Reason string `json:"reason"`
	}
	Progress []struct {
		Percent int
		Message string
	}
	Result struct {
		Evaluation json.RawMessage
		Message    string `json:"message"`
		Artifact   struct{ Files []artifactFile }
	}
}

func (s trainingStore) status(ctx context.Context, id string) (jobRecord, error) {
	args := []string{"jobs", "get", "--json"}
	if root := os.Getenv("MODEL_FORGE_ROOT"); root != "" {
		args = append(args, "--root", root)
	}
	raw, e := s.forge(ctx, append(args, id)...)
	var job jobRecord
	if e != nil || json.Unmarshal(raw, &job) != nil || job.ID != id || !planDigest.MatchString(job.SHA) {
		return job, errors.New("Forge job unavailable. Check the local ledger.")
	}
	return job, nil
}

type queueEntry struct{ ID, State, Hold, Reason, Start string }

func queue(ctx context.Context, id string) string { return inspectQueue(ctx, id).State }

// runCapacityCLI is the narrow boundary to capacity queue cancellation and
// readback. Tests replace it so withdrawal never touches a real GPU or queue.
var runCapacityCLI = func(ctx context.Context, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, "vrooli", append([]string{"capacity"}, args...)...).Output()
}

func inspectQueue(ctx context.Context, id string) queueEntry {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	raw, err := runCapacityCLI(ctx, "queue", "--json")
	if err != nil {
		return queueEntry{State: "unknown"}
	}
	return readQueue(raw, id)
}

// Match the exact Forge job. Do not expose other jobs, command lines or
// terminal process output to a Studio reader.
func readQueue(raw []byte, id string) queueEntry {
	var report struct{ Waiting, Running, Finished []queueEntry }
	if json.Unmarshal(raw, &report) == nil {
		for _, j := range report.Waiting {
			if j.ID == "model-forge:"+id {
				j.State = "queued"
				return j
			}
		}
		for _, j := range report.Running {
			if j.ID == "model-forge:"+id {
				return queueEntry{State: "starting", Start: j.Start}
			}
		}
		for _, j := range report.Finished {
			if j.ID == "model-forge:"+id {
				return queueEntry{State: "finished"}
			}
		}
	}
	return queueEntry{State: "unknown"}
}

func (q queueEntry) apply(result object) {
	switch q.State {
	case "queued", "starting":
		result["state"] = q.State
		if q.Start != "" {
			result["queueStart"] = q.Start
		}
		if q.Hold != "" {
			result["queueHold"] = q.Hold
		}
		if q.Reason != "" {
			result["reason"] = q.Reason
		}
	default:
		result["state"] = "unverified"
		result["reason"] = "Check the capacity queue and job ledger before resubmitting."
	}
}

func cancelQueue(ctx context.Context, id string) bool {
	if withdrawalAlreadyHandled(ctx) {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if _, err := runCapacityCLI(ctx, "job-cancel", "model-forge:"+id, "--json"); err != nil {
		return false
	}
	return queue(ctx, id) == "finished"
}

func (s trainingStore) job(op string, w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("job")
	if !resourceID.MatchString(id) {
		writeError(w, 400, "invalid job ID")
		return
	}
	var plan, manifest, submitted, review string
	var revoked bool
	if s.db.QueryRow("SELECT j.plan,j.manifest,coalesce(j.submitted,''),coalesce(j.receipt,''),s.revoked FROM training_jobs j JOIN training_snapshots s ON j.manifest=s.manifest WHERE j.id=?", id).Scan(&plan, &manifest, &submitted, &review, &revoked) != nil {
		writeError(w, 404, "No private training job found for this set.")
		return
	}
	job, e := s.status(r.Context(), id)
	if e != nil {
		writeError(w, 502, e.Error())
		return
	}
	if op == "cancel" {
		s.cancelJob(job, submitted, w, r)
		return
	}
	if op == "resume" || op == "resume_status" {
		s.recoveryJob(op, job, plan, manifest, submitted, review, revoked, w, r)
		return
	}
	if op == "comparison" || op == "votes" || op == "promote" {
		if revoked {
			writeError(w, 409, "Training permission withdrawn.")
			return
		}
		s.comparison(op, job, plan, w, r)
		return
	}
	s.jobReceipt(job, revoked, submitted, op, w, r)
}

// Forge rechecks the rights pin before launching even when Studio is offline.
// Retain the original receipt under a different name for the audit trail.
func revokeSnapshots(tx *sql.Tx, corpus string) error {
	rows, e := tx.Query("SELECT manifest FROM training_snapshots WHERE corpus=? AND revoked=0", corpus)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var manifest string
		if e = rows.Scan(&manifest); e != nil {
			return e
		}
		dir := filepath.Dir(filepath.Dir(manifest))
		path := filepath.Join(dir, "permission.json")
		if _, e = os.Lstat(path); os.IsNotExist(e) {
			continue
		}
		resolved, ok := safeManifestPath(path, forgeDataRoot())
		if !ok || resolved != path || !strings.HasPrefix(filepath.Base(dir), "prose-curated-") {
			return errors.New("cannot verify snapshot permission path")
		}
		if e = os.Rename(path, path+".withdrawn"); e != nil {
			return errors.New("could not quarantine permission receipt. Verify storage access.")
		}
	}
	return rows.Err()
}

func (s trainingStore) cancelJob(job jobRecord, submitted string, w http.ResponseWriter, r *http.Request) {
	id := job.ID
	var e error
	reason, ok := cancellationReason(w, r)
	if !ok {
		return
	}
	if submitted != "" && !cancelQueue(r.Context(), id) {
		writeError(w, 409, "Stop unverified. Check the capacity queue before retrying.")
		return
	}
	if job.State == "running" || job.State == "admitted" {
		writeError(w, 409, "Stopping. Wait for Forge to release its leases.")
		return
	}
	if e = s.cancelLedger(r.Context(), job, reason); e != nil {
		writeError(w, 409, e.Error())
		return
	}
	job, e = s.status(r.Context(), id)
	if e != nil || job.State != "cancelled" {
		writeError(w, 409, "Stop unverified. Check job status.")
		return
	}
	writeJSON(w, 200, object{"status": job.State})
}

func (s trainingStore) jobReceipt(job jobRecord, revoked bool, submitted, op string, w http.ResponseWriter, r *http.Request) {
	id := job.ID
	result := object{"job_id": id, "state": job.State, "updated_at": job.Updated, "plan_sha256": job.SHA, "attempt": job.Attempt, "revoked": revoked}
	job.addProgress(result)
	if submitted != "" {
		result["submittedAt"] = submitted
		result["queueId"] = "model-forge:" + id
		if job.State == "planned" {
			inspectQueue(r.Context(), id).apply(result)
		}
	}
	var observed, reason string
	if s.db.QueryRow("SELECT observed,reason FROM training_followups WHERE job=? AND state=?", id, job.State).Scan(&observed, &reason) == nil {
		result["observedAt"] = observed
		if reason != "" && result["reason"] == nil {
			result["reason"] = reason
		}
	}
	if v, e := voice(r.Context(), s.db, id); e == nil {
		result["voice"] = v
	}
	if cleanup, ok := withdrawalCleanupFor(s.db, id); ok {
		result["withdrawal"] = cleanup
	}
	if op == "receipt" {
		w.Header().Set("Content-Disposition", "attachment; filename="+id+".json")
	}
	writeJSON(w, 200, result)
}

func cancellationReason(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct{ Reason string }
	if !decodeBody(w, r, &in) {
		return "", false
	}
	if strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 {
		writeError(w, 422, "provide a short cancellation reason")
		return "", false
	}
	return in.Reason, true
}

func (job jobRecord) addProgress(result object) {
	for _, p := range job.Progress {
		if p.Percent > 0 && p.Percent <= 100 {
			result["progress"] = p.Percent
		}
	}
}

func (s trainingStore) cancelLedger(ctx context.Context, job jobRecord, reason string) error {
	if job.State == "planned" || job.State == "interrupted" {
		if _, e := s.forge(ctx, "jobs", "cancel", "--id", job.ID, "--reason", reason, "--json"); e != nil {
			return errors.New("Check Forge state before retrying cancellation.")
		}
	}
	return nil
}
