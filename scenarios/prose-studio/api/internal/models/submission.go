package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	cli "github.com/vrooli/vrooli-cli-go"
)

type submission struct {
	JobID        string `json:"jobId"`
	DryRun       bool   `json:"dryRun"`
	Confirmation string `json:"confirmation"`
	PlanSHA256   string `json:"planSha256"`
	Estimate     string `json:"runEstimate"`
	Reclaim      bool   `json:"allowReclaim"`
	StartNow     bool   `json:"startNow,omitempty"`
	After        string `json:"after,omitempty"`
	By           string `json:"by,omitempty"`
}

func (s trainingStore) reserve(ctx context.Context, in submission) (bool, error) {
	var submitted, plan, manifest, review string
	var snap reviewSnapshot
	e := s.db.QueryRowContext(ctx, `SELECT coalesce(j.submitted,''),j.plan,j.manifest,coalesce(j.receipt,''),s.revoked,s.corpus,s.revision,coalesce(s.digest,'')
FROM training_jobs j JOIN training_snapshots s ON j.manifest=s.manifest WHERE j.id=?`, in.JobID).Scan(&submitted, &plan, &manifest, &review, &snap.Revoked, &snap.Corpus, &snap.Revision, &snap.Digest)
	if errors.Is(e, sql.ErrNoRows) {
		return false, verifyLegacyJob(in.JobID)
	}
	if e != nil {
		return false, errors.New("snapshot or permission unavailable")
	}
	snap.Manifest = manifest
	ev := collectReviewEvidence(in, plan, manifest, snap)
	if submitted != "" {
		if err := compareStoredReview(review, ev.Fields); err != nil {
			return false, err
		}
		return true, nil
	}
	if e := validateReviewEvidence(in, snap, ev); e != nil {
		return false, e
	}
	if e := s.checkCapacity(ctx, in, plan); e != nil {
		return false, e
	}
	return s.recordReviewIntent(ctx, in.JobID, ev.Fields)
}

func (s trainingStore) recordReviewIntent(ctx context.Context, id string, fields map[string]string) (bool, error) {
	receipt, e := marshalStoredReview(fields)
	if e != nil {
		return false, errors.New("could not record submission intent")
	}
	res, e := s.db.ExecContext(ctx, "UPDATE training_jobs SET submitted=?,receipt=? WHERE id=? AND submitted IS NULL AND manifest IN (SELECT manifest FROM training_snapshots WHERE revoked=0)", now(), receipt, id)
	if e != nil {
		return false, errors.New("could not record submission intent")
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return false, errors.New("job or permissions changed during review")
	}
	return false, nil
}

func runTraining(run commandRunner, stores ...*sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body submission
		if !decodeBody(w, r, &body) {
			return
		}
		if !resourceID.MatchString(body.JobID) {
			writeError(w, http.StatusBadRequest, "jobId is invalid")
			return
		}
		args := []string{"jobs", "run", "--id", body.JobID, "--json"}
		if body.DryRun {
			args = append(args, "--dry-run")
		} else {
			if !body.reviewed(w, r.Context(), run, args) {
				return
			}
			if !body.reserveIntent(w, r.Context(), stores, run) {
				return
			}
			args = body.deferredArgs(args)
		}
		out, err := run(r.Context(), args...)
		if body.DryRun && err == nil {
			if addPlanDetails(w, r.Context(), run, body.JobID, out) {
				return
			}
		}
		writeResult(w, out, err)
	}
}

func (body submission) reviewed(w http.ResponseWriter, ctx context.Context, run commandRunner, args []string) bool {
	if body.Confirmation != "I reviewed the plan and authorize training" {
		writeError(w, http.StatusBadRequest, "explicit reviewed confirmation is required to submit training")
		return false
	}
	if !planDigest.MatchString(body.PlanSHA256) {
		writeError(w, http.StatusBadRequest, "preview this job and supply its planSha256 before submission")
		return false
	}
	// Forge owns the immutable plan. Check the current dry run against the
	// digest the operator actually reviewed, including for externally created jobs.
	current, err := run(ctx, append(args, "--dry-run")...)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return false
	}
	var receipt struct {
		Job string `json:"job_id"`
		SHA string `json:"plan_sha256"`
	}
	if json.Unmarshal(current, &receipt) != nil || receipt.Job != body.JobID || receipt.SHA != body.PlanSHA256 {
		writeError(w, http.StatusConflict, "The Forge plan no longer matches the preview. Preview it again before submitting.")
		return false
	}
	if os.Getenv("PROSE_STUDIO_TRAINING") == "off" {
		writeError(w, 403, "The installation owner disabled training.")
		return false
	}
	return body.validSchedule(w)
}

func (body submission) validSchedule(w http.ResponseWriter) bool {
	if body.StartNow && body.After != "" {
		writeError(w, 422, "Choose either an immediate start or a later start time.")
		return false
	}
	if !body.validEstimate() {
		writeError(w, 422, "Review the expected run duration and allow idle servers to step down before submission.")
		return false
	}
	return true
}

func addPlanDetails(w http.ResponseWriter, ctx context.Context, run commandRunner, id string, out []byte) bool {
	var preview object
	dir := filepath.Join(forgeRoot(), "work", "prose-studio", id)
	path, ok := safeManifestPath(filepath.Join(dir, "tokenization.json"), dir)
	if ok && json.Unmarshal(out, &preview) == nil {
		if pin, e := loadEvaluationPlan(id, filepath.Join(dir, "pinned.json")); e == nil && pin.SHA == preview["plan_sha256"] {
			preview["evaluationCapacity"] = pin.Capacity
		}
		if data, e := os.ReadFile(path); e == nil && json.Valid(data) {
			preview["tokenization"] = json.RawMessage(data)
		}
		if data, e := run(ctx, "jobs", "admit-check", "--id", id, "--json"); e == nil && json.Valid(data) {
			preview["admission"] = json.RawMessage(data)
		}
		writeJSON(w, 200, preview)
		return true
	}
	return false
}

func (body submission) reserveIntent(w http.ResponseWriter, ctx context.Context, stores []*sql.DB, run commandRunner) bool {
	if len(stores) > 0 {
		replay, e := (trainingStore{stores[0], run}).reserve(ctx, body)
		if e != nil {
			var stale *staleReviewError
			if errors.As(e, &stale) {
				writeJSON(w, http.StatusConflict, object{"error": e.Error(), "stale": true, "diff": stale.Changes})
				return false
			}
			writeError(w, http.StatusConflict, e.Error())
			return false
		}
		if replay {
			writeJSON(w, 200, object{"jobId": body.JobID, "queueId": "model-forge:" + body.JobID, "status": queue(ctx, body.JobID)})
			return false
		}
	}
	return true
}

func (body submission) validEstimate() bool {
	estimate, e := time.ParseDuration(body.Estimate)
	return e == nil && estimate > 0 && estimate <= 7*24*time.Hour && body.Reclaim
}

func (body submission) deferredArgs(args []string) []string {
	args = append(args, "--defer", "--run-estimate", body.Estimate, "--verify-digests")
	args = body.applyTiming(args)
	if body.After != "" {
		args = append(args, "--after", body.After)
	}
	if body.By != "" {
		args = append(args, "--by", body.By)
	}
	return args
}

// The preflight must ask about the same start policy as the durable job.
func (body submission) applyTiming(args []string) []string {
	if body.StartNow {
		return append(args, "--start-now")
	}
	return args
}

func (s trainingStore) checkCapacity(ctx context.Context, in submission, plan string) error {
	args := []string{"jobs", "admit-check", "--id", in.JobID, "--run-estimate", in.Estimate, "--json"}
	raw, e := s.forge(ctx, in.applyTiming(args)...)
	var adm struct {
		ID   string `json:"job_id"`
		RAM  int64  `json:"ram_bytes"`
		VRAM int64  `json:"vram_bytes"`
		Disk []struct {
			Bytes int64 `json:"peak_bytes"`
		}
	}
	if e != nil || json.Unmarshal(raw, &adm) != nil || adm.ID != in.JobID {
		return errors.New("could not verify host admission requirements")
	}
	var disk int64
	for _, d := range adm.Disk {
		disk += d.Bytes
	}
	pin, err := loadEvaluationPlan(in.JobID, plan)
	if err != nil || pin.SHA != in.PlanSHA256 {
		return errors.New("the evaluation plan no longer matches the reviewed job")
	}
	// Preparation and submission can be days apart. The plan digest
	// identifies the recipe, but the managed CUDA runtime can change.
	if pin.Recipe.ID == "qlora-sft" && !quantizationReady(ctx, s.forge) {
		return errors.New(quantizationIssue)
	}
	host := observe(ctx, cli.New())
	if !host.fits(max(adm.RAM, pin.Capacity.RAM), max(adm.VRAM, pin.Capacity.VRAM), disk) {
		return errors.New("unknown or insufficient capacity for this plan. Check the storage volume and per-device GPU memory")
	}
	return nil
}

func verifyLegacyJob(id string) error {
	// Existing Studio jobs may predate curation. Do not accept arbitrary Forge job IDs.
	dir := filepath.Join(forgeRoot(), "work", "prose-studio", id)
	pinned, ok := safeManifestPath(filepath.Join(dir, "pinned.json"), dir)
	if !ok {
		return errors.New("choose a job prepared in this installation")
	}
	raw, readErr := os.ReadFile(pinned)
	var legacy struct {
		Rights struct{ Ref string } `json:"dataset_rights"`
	}
	if readErr != nil || json.Unmarshal(raw, &legacy) != nil || strings.Contains(legacy.Rights.Ref, "prose-curated-") {
		return errors.New("training job missing its reviewed snapshot")
	}
	return nil
}
