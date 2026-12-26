package workbench

import (
	"context"
	"crypto/hmac"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/workbench/calendar"
)

const reviewWindow = 30 * time.Minute

var errConcurrent = errors.New("schedule already handled")

type jobResult struct {
	Target      string          `json:"target,omitempty"`
	Routes      []string        `json:"routes,omitempty"`
	ExecutionID string          `json:"execution_id,omitempty"`
	Reason      string          `json:"reason,omitempty"`
	Summary     *runSummary     `json:"summary,omitempty"`
	Attempts    int             `json:"attempts,omitempty"`
	Verified    bool            `json:"verified,omitempty"`
	Planner     *plannerReceipt `json:"planner,omitempty"`
	Cases       []string        `json:"cases,omitempty"`
}

type jobRun struct {
	ID       string    `json:"id"`
	JobID    string    `json:"job_id"`
	Revision int       `json:"revision"`
	Spec     jobSpec   `json:"spec"`
	Status   string    `json:"status"`
	Due      int64     `json:"due_at"`
	Expires  int64     `json:"expires_at"`
	Started  int64     `json:"started_at,omitempty"`
	Finished int64     `json:"finished_at,omitempty"`
	Result   jobResult `json:"result"`
}

const runColumns = "id,job_id,revision,spec,status,due_at,expires_at,started_at,finished_at,result"

func scanJobRun(row rowScanner) (jobRun, error) {
	var item jobRun
	var spec, result string
	err := row.Scan(&item.ID, &item.JobID, &item.Revision, &spec, &item.Status, &item.Due, &item.Expires, &item.Started, &item.Finished, &result)
	if err == nil {
		err = json.Unmarshal([]byte(spec), &item.Spec)
	}
	if err == nil {
		err = json.Unmarshal([]byte(result), &item.Result)
	}
	return item, err
}

func (s *service) jobRunByID(ctx context.Context, owner, id string) (jobRun, error) {
	return scanJobRun(s.db.QueryRowContext(ctx, "SELECT "+runColumns+" FROM workbench_job_runs WHERE owner=? AND id=?", owner, id))
}
func (s *service) jobReport(r *http.Request, owner string) (any, error) {
	return s.jobRunByID(r.Context(), owner, mux.Vars(r)["id"])
}
func (s *service) jobHistory(r *http.Request, owner string) (any, error) {
	rows, err := s.db.QueryContext(r.Context(), "SELECT "+runColumns+" FROM workbench_job_runs WHERE owner=? ORDER BY due_at DESC,id DESC", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []jobRun{}
	for rows.Next() {
		item, err := scanJobRun(rows)
		if err != nil {
			return nil, err
		}
		item.Result.Summary = nil
		item.Result.Cases = nil
		item.Result.Routes = nil
		items = append(items, item)
	}
	return map[string]any{"runs": items}, rows.Err()
}

// A reservation consumes one occurrence and its finite allowance atomically.
// A long outage skips the missed interval once. No catch-up operation runs.
// A manual review consumes the same allowance, but leaves recurrence paused.
func (s *service) reserve(ctx context.Context, owner string, item job, now time.Time, manual bool) (jobRun, error) {
	due := time.UnixMilli(item.NextAt)
	if manual {
		due = now
	}
	run := jobRun{ID: uuid.NewString(), JobID: item.ID, Spec: item.Spec, Revision: item.Revision, Due: due.UnixMilli(), Expires: due.Add(reviewWindow).UnixMilli(), Status: "pending"}
	// A one-time request changes the reviewed allowance on a paused job.
	// An older tab cannot consume a second review after a terminal result.
	if manual {
		run.Revision++
	}
	active := item.Active
	var next int64
	window := reviewWindow
	monitor := item.Spec.Approval == monitorMode
	g := item.Spec.Grant
	if monitor {
		if manual || !item.Spec.observer() {
			return jobRun{}, staleJob
		}
		window = monitorWindow
	}
	switch {
	case monitor && (g == nil || now.UnixMilli() >= g.ExpiresAt || now.UnixMilli() < g.ApprovedAt):
		run.Status, run.Result.Reason, run.Finished, active = "skipped", "approval_ended", now.UnixMilli(), false
	case !now.Before(due.Add(window)):
		run.Status, run.Result.Reason, run.Finished = "skipped", "missed", now.UnixMilli()
		if item.Spec.Missed == "pause" || item.Remaining == 1 {
			active = false
		}
	case monitor:
		// Claim the slot and its allowance in the same transaction. A crash
		// leaves an interrupted run, never a queued second dispatch.
		run.Status, run.Started = "running", now.UnixMilli()
		run.Expires = min(g.ExpiresAt, now.Add(time.Duration(item.Spec.Seconds)*time.Second).UnixMilli()) + 15000
	}
	if active && item.Remaining > 1 {
		when, err := calendar.NextOccurrence(item.Spec.Expression, item.Spec.Timezone, now)
		if err != nil {
			return jobRun{}, err
		}
		if !monitor || when.UnixMilli() < g.ExpiresAt {
			next = when.UnixMilli()
		} else if run.Status == "skipped" {
			active = false
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return jobRun{}, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE workbench_jobs SET remaining=remaining-1,next_at=?,active=?,revision=?
	WHERE owner=? AND id=? AND revision=? AND next_at=? AND active=? AND remaining=? AND remaining>0
	AND NOT EXISTS(SELECT 1 FROM workbench_job_runs WHERE owner=? AND job_id=? AND status IN ('pending','running'))`,
		next, active, run.Revision, owner, item.ID, item.Revision, item.NextAt, !manual, item.Remaining, owner, item.ID)
	if err != nil {
		return jobRun{}, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return jobRun{}, err
	} else if n != 1 {
		return jobRun{}, errConcurrent
	}
	spec, err := json.Marshal(run.Spec)
	if err != nil {
		return jobRun{}, err
	}
	payload, err := json.Marshal(run.Result)
	if err != nil {
		return jobRun{}, err
	}
	result, err = tx.ExecContext(ctx, `INSERT INTO workbench_job_runs(owner,id,job_id,revision,spec,status,due_at,expires_at,started_at,finished_at,result)
		VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, owner, run.ID, item.ID, run.Revision, string(spec), run.Status, run.Due, run.Expires, run.Started, run.Finished, string(payload))
	if err != nil {
		return jobRun{}, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return jobRun{}, err
	} else if n != 1 {
		return jobRun{}, errConcurrent
	}
	return run, tx.Commit()
}

// A lost receipt is an unknown outcome. No second dispatch is attempted,
// including after a process restart.
func (s *service) finishJob(ctx context.Context, owner string, run jobRun, from string) (jobRun, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	run.Finished = s.now().UnixMilli()
	raw, err := json.Marshal(run.Result)
	if err != nil {
		return jobRun{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return jobRun{}, err
	}
	defer tx.Rollback()
	written, err := tx.ExecContext(ctx, `UPDATE workbench_job_runs SET status=?,finished_at=?,result=? WHERE owner=? AND id=? AND status=?`,
		run.Status, run.Finished, string(raw), owner, run.ID, from)
	if err != nil {
		return jobRun{}, err
	}
	if n, err := written.RowsAffected(); err != nil {
		return jobRun{}, err
	} else if n != 1 {
		return scanJobRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM workbench_job_runs WHERE owner=? AND id=?", owner, run.ID))
	}
	pause := run.Status == "unconfirmed" || run.Result.Reason == "source_changed" || run.Result.Reason == "approval_ended" ||
		(run.Status == "failed" && run.Spec.Failure == "pause") ||
		(run.Status == "skipped" && run.Result.Reason != "declined" && run.Spec.Missed == "pause")
	_, err = tx.ExecContext(ctx, `UPDATE workbench_jobs SET active=0,next_at=0,revision=revision+1
		WHERE owner=? AND id=? AND revision=? AND active=1 AND (remaining=0 OR next_at=0 OR ?=1)`, owner, run.JobID, run.Revision, pause)
	if err != nil {
		return jobRun{}, err
	}
	return run, tx.Commit()
}

// Cron owns all work, including shutdown. Reserve human reviews immediately
// while a bounded number of opted-in observer checks await the local owner.
func (s *service) sweep(ctx context.Context) (err error) {
	now := s.now()
	// A release cleanup failure cannot prevent unrelated scheduled work.
	defer func() { err = errors.Join(err, s.expireReleases(ctx, now)) }()
	rows, err := s.db.QueryContext(ctx, `SELECT owner,id,0 FROM workbench_job_runs WHERE status IN ('pending','running') AND expires_at<=?
		UNION ALL SELECT owner,id,revision FROM workbench_jobs WHERE active=1 AND next_at>0 AND next_at<=? LIMIT 256`, now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return err
	}
	type due struct {
		owner, id string
		revision  int
	}
	var entries []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.owner, &d.id, &d.revision); err != nil {
			rows.Close()
			return err
		}
		entries = append(entries, d)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	var failed error
	var monitors []dueMonitor
	for _, d := range entries {
		if ctx.Err() != nil {
			failed = ctx.Err()
			break
		}
		if d.revision > 0 {
			item, readErr := s.jobByID(ctx, d.owner, d.id, d.revision)
			err = readErr
			if err == nil && item.Active && item.NextAt > 0 && item.NextAt <= now.UnixMilli() {
				if item.Spec.Approval == monitorMode {
					monitors = append(monitors, dueMonitor{d.owner, item})
				} else {
					_, err = s.reserve(ctx, d.owner, item, now, false)
				}
			}
		} else {
			run, readErr := s.jobRunByID(ctx, d.owner, d.id)
			err = readErr
			if err == nil && run.Expires <= now.UnixMilli() && (run.Status == "pending" || run.Status == "running") {
				before := run.Status
				run.Status, run.Result.Reason = "skipped", "missed"
				if before == "running" {
					run.Status, run.Result.Reason = "unconfirmed", "interrupted"
				}
				_, err = s.finishJob(ctx, d.owner, run, before)
			}
		}
		if err != nil && !errors.Is(err, errConcurrent) && !errors.Is(err, staleJob) {
			failed = err
		}
	}
	return errors.Join(failed, s.runMonitors(ctx, monitors))
}

func (s *service) reviewOccurrence(r *http.Request, owner string) (any, error) {
	ctx := r.Context()
	if coredb.IsTestMode(ctx) {
		return nil, scheduleUnavailable
	}
	run, err := s.jobRunByID(ctx, owner, mux.Vars(r)["id"])
	if err != nil {
		return nil, err
	}
	now := s.now()
	if run.Spec.Kind == "browser" && !s.canEnroll(r, owner) {
		return nil, privateBrowser
	}
	if run.Spec.Approval != "each" || run.Status != "pending" || run.Expires <= now.UnixMilli() {
		return nil, staleJob
	}
	plan, reason := s.prepareScheduled(ctx, owner, run.Spec)
	if reason != "" {
		return map[string]any{"reason": reason}, nil
	}
	a := approval{ID: run.ID, ExpiresAt: min(run.Expires, now.Add(5*time.Minute).UnixMilli())}
	var priority *plannerPreview
	var digest string
	if run.Spec.Priority != "" {
		priority = &plannerPreview{Routes: plan.routes, Target: plan.target()}
		client, reason := s.reviewedPlanner(r)
		if client != nil {
			digest = client.digest
		}
		priority.Digest, priority.Reason = digest, reason
	}
	a.Signature = hex.EncodeToString(s.sign(owner, "job:"+run.JobID, run.approvedScope(digest), a))
	return map[string]any{"approval": a, "cases": plan.paths, "steps": plan.descriptions, "target": plan.target(), "routes": plan.routes, "priority": priority}, nil
}

func (s *service) decideOccurrence(r *http.Request, owner string) (any, error) {
	var input struct {
		Priority       priorityConsent `json:"priority"`
		Decision       string          `json:"decision"`
		Approval       approval        `json:"approval"`
		SkillAvailable bool            `json:"skill_available"`
	}
	if err := decode(r.Body, &input); err != nil {
		return nil, err
	}
	ctx := r.Context()
	if coredb.IsTestMode(ctx) {
		return nil, scheduleUnavailable
	}
	run, err := s.jobRunByID(ctx, owner, mux.Vars(r)["id"])
	if err != nil {
		return nil, err
	}
	if run.Spec.Kind == "browser" && !s.canEnroll(r, owner) {
		return nil, privateBrowser
	}
	if run.Spec.Approval != "each" || run.Status != "pending" {
		return run, nil
	}
	now := s.now()
	if now.UnixMilli() >= run.Expires {
		run.Status, run.Result.Reason = "skipped", "missed"
		return s.finishJob(ctx, owner, run, "pending")
	}
	if input.Decision == "decline" {
		run.Status, run.Result.Reason = "skipped", "declined"
		return s.finishJob(ctx, owner, run, "pending")
	}
	a := input.Approval
	sig, err := hex.DecodeString(a.Signature)
	if input.Decision != "approve" || a.ID != run.ID || err != nil || a.ExpiresAt <= now.UnixMilli() || (run.Spec.Kind == "goal" && !input.SkillAvailable) ||
		!hmac.Equal(sig, s.sign(owner, "job:"+run.JobID, run.approvedScope(input.Priority.Digest), a)) {
		return nil, problem{428, "review_required", "Review this occurrence and confirm before running."}
	}
	opts := dispatchOptions{skillAvailable: input.SkillAvailable}
	if run.Spec.Priority != "" {
		switch {
		case input.Priority.Method == "all" && input.Priority.CancelAtMicros == 0:
			opts.allCases = true
		case input.Priority.Method == "recommend" && input.Priority.CancelAtMicros == meterThreshold && plannerDigest.MatchString(input.Priority.Digest):
			client, reason := s.reviewedPlanner(r)
			if reason != "" || client == nil || client.digest != input.Priority.Digest {
				return nil, problem{409, "planner_changed", "Check the Agent Manager workflow and current human session again."}
			}
			opts.planner = client
			run.Result.Planner = &plannerReceipt{Digest: client.digest}
		default:
			return nil, problem{428, "priority_required", "Choose all local checks or explicitly authorize one metered recommendation."}
		}
	} else if input.Priority != (priorityConsent{}) {
		return nil, invalid("This occurrence has no priority decision.")
	}
	now = s.now()
	if now.UnixMilli() >= a.ExpiresAt {
		return nil, staleJob
	}
	run.Started = now.UnixMilli()
	// A crash after the claim must never allow the same effect to execute twice.
	run.Expires = now.Add(time.Duration(run.Spec.Seconds)*time.Second + 15*time.Second).UnixMilli()
	receipt, err := json.Marshal(run.Result)
	if err != nil {
		return nil, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE workbench_job_runs SET status='running',started_at=?,expires_at=?,result=?
		WHERE owner=? AND id=? AND status='pending' AND revision=? AND expires_at>?
		AND EXISTS(SELECT 1 FROM workbench_jobs WHERE owner=? AND id=? AND revision=?)`,
		run.Started, run.Expires, string(receipt), owner, run.ID, run.Revision, run.Started, owner, run.JobID, run.Revision)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n != 1 {
		return s.jobRunByID(ctx, owner, run.ID)
	}
	return s.executeOccurrence(ctx, owner, run, opts)
}

func (s *service) executeOccurrence(ctx context.Context, owner string, run jobRun, opts dispatchOptions) (jobRun, error) {
	timeout := time.Duration(run.Spec.Seconds) * time.Second
	if g := run.Spec.Grant; g != nil {
		timeout = min(timeout, time.UnixMilli(g.ExpiresAt).Sub(s.now()))
	}
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	run.Status, run.Result = s.dispatchScheduled(bounded, owner, run, opts)
	if opts.planner != nil && run.Result.Planner == nil {
		run.Result.Planner = &plannerReceipt{Digest: opts.planner.digest}
	}
	return s.finishJob(ctx, owner, run, "running")
}
