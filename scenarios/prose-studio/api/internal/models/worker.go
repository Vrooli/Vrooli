package models

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed evaluate.py
var evaluator string

// StartSupervisor watches only jobs submitted by this Studio. Training and
// admission are still owned by Forge and the host queue. Shutdown waits for
// the capacity wrapper to reap the evaluator and release its claims.
func StartSupervisor(parent context.Context, db *sql.DB) func() {
	ctx, stop := context.WithCancel(parent)
	done := make(chan struct{})
	s := trainingStore{db, newForgeRunner()}
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for ctx.Err() == nil {
			s.sweep(ctx)
			select {
			case <-ticker.C:
			case <-ctx.Done():
				return
			}
		}
	}()
	return func() { stop(); <-done }
}

func (s trainingStore) sweep(ctx context.Context) {
	rows, e := s.db.QueryContext(ctx, `SELECT j.id,j.plan FROM training_jobs j JOIN training_snapshots s ON j.manifest=s.manifest LEFT JOIN training_followups f ON j.id=f.job
 WHERE s.revoked=0 AND j.submitted IS NOT NULL AND (f.job IS NULL OR f.next_check BETWEEN 1 AND unixepoch()) ORDER BY coalesce(f.next_check,0) LIMIT 25`)
	if e != nil {
		return
	}
	type work struct{ id, plan string }
	var batch []work
	for rows.Next() {
		var job work
		if rows.Scan(&job.id, &job.plan) == nil {
			batch = append(batch, job)
		}
	}
	rows.Close()
	for _, w := range batch {
		if ctx.Err() != nil {
			return
		}
		state, reason, delay := s.reconcile(ctx, w.id, w.plan)
		if ctx.Err() != nil {
			return
		}
		next := int64(0)
		if delay > 0 {
			next = time.Now().Add(delay).Unix()
		}
		_, _ = s.db.ExecContext(ctx, `INSERT INTO training_followups(job,state,reason,observed,next_check) VALUES(?,?,?,?,?)
 ON CONFLICT(job) DO UPDATE SET state=excluded.state,reason=excluded.reason,observed=excluded.observed,next_check=excluded.next_check`, w.id, state, reason, now(), next)
	}
}

func (s trainingStore) reconcile(ctx context.Context, id, plan string) (string, string, time.Duration) {
	job, e := s.status(ctx, id)
	if e != nil {
		return "unverified", "Check the Forge ledger. No new work has been submitted.", time.Minute
	}
	switch job.State {
	case "planned":
		return queuedStatus(ctx, id)
	case "running", "admitted":
		if last, e := time.Parse(time.RFC3339Nano, job.Updated); e == nil && time.Since(last) > 20*time.Minute {
			return job.State, "Forge has reported no update for 20 minutes. Check the trainer before resuming.", time.Minute
		}
		return job.State, "", time.Minute
	case "exported":
		return s.evaluateExport(ctx, id, plan)
	case "interrupted":
		return job.State, "Inspect the checkpoint and verify the unchanged plan before resuming.", 5 * time.Minute
	case "failed":
		return job.State, "Inspect the private Forge failure receipt and prepare a new plan after correcting the cause.", 0
	case "rejected":
		return job.State, "The held-out evaluation failed. Your current writer is unchanged.", 0
	default:
		return job.State, "", 0
	}
}

// QLoRA trains a quantized base, but evaluate.py loads original safetensors
// in half precision. Reserve the full base again on top of the training
// envelope so the evaluator can never inherit an undersized four-bit claim.
type evaluationPlan struct {
	ID       string `json:"job_id"`
	SHA      string `json:"plan_sha256"`
	Role     string
	Recipe   struct{ ID string }
	Base     acquisition
	Capacity peaks
}

func loadEvaluationPlan(id, plan string) (evaluationPlan, error) {
	var pin evaluationPlan
	safe, ok := safeManifestPath(plan, filepath.Join(forgeRoot(), "work", "prose-studio", id))
	if !ok || !resourceID.MatchString(id) {
		return pin, errors.New("invalid plan path")
	}
	data, e := os.ReadFile(safe)
	if e != nil || json.Unmarshal(data, &pin) != nil {
		return pin, errors.New("unreadable plan")
	}
	if pin.ID != id || pin.Role != "prose.private."+id || pin.Capacity.RAM <= 0 || pin.Capacity.VRAM <= 0 || !planDigest.MatchString(pin.SHA) {
		return pin, errors.New("invalid plan")
	}
	return pin, pin.reserveEvaluation()
}

func (pin *evaluationPlan) reserveEvaluation() error {
	switch pin.Recipe.ID {
	case "lora-sft":
		return nil
	case "qlora-sft":
		var weights bool
		for _, file := range pin.Base.Files {
			if !strings.HasSuffix(file.Path, ".safetensors") {
				continue
			}
			if file.Bytes <= 0 || file.Bytes > math.MaxInt64-max(pin.Capacity.RAM, pin.Capacity.VRAM) {
				return errors.New("invalid full precision base size")
			}
			pin.Capacity.RAM += file.Bytes
			pin.Capacity.VRAM += file.Bytes
			weights = true
		}
		if weights {
			return nil
		}
	}
	return errors.New("missing supported evaluation recipe or base weights")
}

func (s trainingStore) evaluate(ctx context.Context, id, plan string) error {
	root := forgeRoot()
	pin, err := loadEvaluationPlan(id, plan)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "vrooli", "capacity", "run", "--owner", "prose-studio-evaluation", "--no-reclaim", "--ram", strconv.FormatInt(pin.Capacity.RAM, 10), "--vram", strconv.FormatInt(pin.Capacity.VRAM, 10), "--cpu", "2000", "--", filepath.Join(root, "toolchain", "venv", "bin", "python"), "-E", "-P", "-c", evaluator, root, id)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	return cmd.Run()
}

func (s trainingStore) evaluateExport(ctx context.Context, id, plan string) (string, string, time.Duration) {
	var e error
	if os.Getenv("PROSE_STUDIO_TRAINING") == "off" || os.Getenv("PROSE_STUDIO_EVALUATION") == "off" {
		return "exported", "Local evaluation disabled by the installation owner.", 5 * time.Minute
	}
	if e = s.evaluate(ctx, id, plan); e != nil {
		var exit *exec.ExitError
		if errors.As(e, &exit) && exit.ExitCode() == 75 {
			return "exported", "Waiting for spare local evaluation capacity.", 5 * time.Minute
		}
		return "exported", "Untested adapter. Check the Forge runtime, artifacts and rights before retrying evaluation.", time.Hour
	}
	// Successful processes record both passing and rejected decisions.
	return s.recordedEvaluation(ctx, id)
}

func (s trainingStore) recordedEvaluation(ctx context.Context, id string) (string, string, time.Duration) {
	job, err := s.status(ctx, id)
	if err == nil {
		switch job.State {
		case "rejected":
			return "rejected", "The held-out evaluation failed. Your current writer is unchanged.", 0
		case "evaluated":
			return "evaluated", "Review the held-out comparison.", time.Minute
		}
	}
	return "unverified", "Check the Forge ledger for the evaluation decision.", time.Minute
}

func queuedStatus(ctx context.Context, id string) (string, string, time.Duration) {
	q := queue(ctx, id)
	if q == "unknown" || q == "finished" {
		return "unverified", "Check the queue and Forge ledger before requesting another attempt.", 5 * time.Minute
	}
	return q, "Waiting for host admission.", time.Minute
}
