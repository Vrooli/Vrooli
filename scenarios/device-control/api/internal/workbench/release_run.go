package workbench

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/retention"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
)

const releaseBudget = workflowservice.MaxExecutionReservation

var errReleaseStop = errors.New("release approval withdrawn")
var errLeaseLost = errors.New("reviewed lease lost")

type releaseKey struct{ owner, id string }
type releaseExecution struct {
	*service
	plan      *releasePlan
	key       releaseKey
	request   releaseRequest
	expires   int64
	lease     control.Session
	browserID uuid.UUID
}

func (s *service) runRelease(r *http.Request, owner string) (any, error) {
	var req releaseConfirmation
	if err := decode(r.Body, &req); err != nil {
		return nil, err
	}
	id := mux.Vars(r)["id"]
	ctx := r.Context()
	if s.browser == nil || coredb.IsTestMode(ctx) || !s.browser.PrivateStudio(r) {
		return nil, privateBrowser
	}
	if !s.approvedRelease(owner, id, req) {
		return nil, releaseInvalid
	}
	// A duplicate request can retrieve an existing receipt, even after the
	// guest has retired. It cannot dispatch either side a second time.
	if prior, err := s.readReleaseRun(ctx, owner, req.Approval.ID); err == nil {
		if prior.Check.ID != id || prior.Check.Version != req.Version {
			return nil, releaseInvalid
		}
		return prior, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	plan, err := s.prepareRelease(r, owner, id, req.releaseRequest)
	if err != nil {
		return nil, err
	}
	if req.Scope != s.releaseScope(owner, plan, req.Approval) || plan.reconcile && !req.Reconciled {
		return nil, releaseInvalid
	}
	x := releaseExecution{service: s, plan: plan, key: releaseKey{owner, req.Approval.ID}, request: req.releaseRequest,
		expires: min(req.Approval.ExpiresAt, s.now().Add(releaseBudget).UnixMilli())}
	claimed, err := x.claim(ctx, req.Approval.ExpiresAt)
	if err != nil {
		return nil, err
	}
	if !claimed {
		if prior, e := s.readReleaseRun(ctx, owner, x.key.id); e == nil {
			return prior, nil
		}
		return nil, releaseInvalid
	}
	limited, done := context.WithTimeout(ctx, x.remaining())
	defer done()
	live, cancel := context.WithCancelCause(limited)
	s.releaseCancels.Store(x.key, cancel)
	defer s.releaseCancels.Delete(x.key)
	defer cancel(nil)
	x.browserID = uuid.New()
	// Keep the browser receipt eligible for inspection until its paired
	// device operation and the final link commit are both complete.
	defer retention.BeginEvidenceActivity("execution:" + x.browserID.String())()
	reason := x.process(live, cancel)
	return x.finish(live, reason)
}

func (x *releaseExecution) remaining() time.Duration {
	return time.Duration(x.expires-x.now().UnixMilli()) * time.Millisecond
}

// The transaction is the one-shot dispatch boundary. The fingerprint
// survives early erasure. No launch data or executable queue is persisted.
func (x *releaseExecution) claim(ctx context.Context, reviewExpiry int64) (bool, error) {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	ok, err := x.claimReview(ctx, tx, x.key.id, reviewExpiry)
	if err != nil || !ok {
		return false, err
	}
	now := x.now().UnixMilli()
	if x.expires <= now {
		return false, releaseInvalid
	}
	c, owner, req := x.plan.check, x.key.owner, x.request
	result, err := tx.ExecContext(ctx, `INSERT INTO workbench_release_runs
 (owner,id,check_id,version,previous_id,device_id,temporary,started_at,expires_at,status)
 SELECT ?,?,?,?,NULLIF(?,''),?,?,?,?,'running'
 WHERE (SELECT MAX(version) FROM workbench_release_checks WHERE owner=? AND id=?)=?
 AND (?='' OR EXISTS(SELECT 1 FROM workbench_release_runs WHERE owner=? AND id=? AND check_id=?))
 AND NOT EXISTS (SELECT 1 FROM workbench_release_runs WHERE owner=? AND (check_id=? OR device_id=?) AND finished_at IS NULL AND expires_at>?)`,
		owner, x.key.id, c.ID, c.Version, req.PreviousID, req.DeviceID, req.Temporary, now, x.expires,
		owner, c.ID, c.Version, req.PreviousID, owner, req.PreviousID, c.ID, owner, c.ID, req.DeviceID, now)
	if err != nil {
		return false, err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return false, releaseInUse
	}
	return true, tx.Commit()
}

func (x *releaseExecution) validLease(ctx context.Context) bool {
	if ctx.Err() != nil || x.remaining() <= 0 || x.lease.LeaseToken == "" || !x.now().Before(x.lease.ExpiresAt) {
		return false
	}
	if x.plan.runner.ValidateLease(ctx, x.request.DeviceID, x.lease.LeaseToken) != nil {
		return false
	}
	runner, target, err := x.selectedAndroid(ctx, x.key.owner, x.request, true)
	return err == nil && runner == x.plan.runner && x.androidIdentity(x.key.owner, target) == x.plan.identity
}

func (x *releaseExecution) process(ctx context.Context, cancel context.CancelCauseFunc) (reason string) {
	current, err := x.readReleaseRun(ctx, x.key.owner, x.key.id)
	if err != nil || current.Status != "running" || x.remaining() <= 0 {
		return "interrupted"
	}
	p := x.plan
	// Both surfaces must be reserved before the first effect, including
	// when Android goes first. No page opens until browserPhase.
	ctx, release, err := x.browser.ReserveAdhocExecution(ctx, x.browserID)
	if err != nil {
		if errors.Is(err, workflowservice.ErrWorkflowExecutionCapacity) {
			return "browser_busy"
		}
		return "browser_unavailable"
	}
	defer release()
	lease, err := p.runner.AcquireReviewLease(ctx, x.request.DeviceID, x.key.owner, p.idleID, x.remaining())
	if err != nil {
		return "device_busy"
	}
	x.lease = lease
	defer func() {
		cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer done()
		if _, releaseErr := p.runner.ReleaseContext(cleanup, lease.ID); releaseErr != nil && reason == "" {
			reason = "release_unconfirmed"
		}
	}()
	if lease.ID == "" || lease.DeviceID != x.request.DeviceID || lease.Actor != "workbench:"+x.key.owner || lease.State != "held" || lease.ObservationOnly || !x.validLease(ctx) {
		return "lease_lost"
	}
	first, second := x.browserPhase, x.devicePhase
	if p.check.DeviceFirst {
		first, second = second, first
	}
	if reason := first(ctx, cancel); reason != "" {
		return reason
	}
	if !x.validLease(ctx) {
		return "lease_lost"
	}
	if reason := second(ctx, cancel); reason != "" {
		return reason
	}
	if !x.validLease(ctx) {
		return "lease_lost"
	}
	return ""
}

// Reserve the child ID and parent link atomically before touching the
// surface. A lost response, restart or partial result never advances a phase.
func (x *releaseExecution) beginPhase(ctx context.Context, browser bool, id string) error {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	owner, c := x.key.owner, x.plan.check
	now := x.now().UnixMilli()
	second := browser == c.DeviceFirst
	if second {
		// Recheck the persisted first receipt in the same transaction that
		// reserves the other surface. A stale in-memory result is insufficient.
		v, err := scanReleaseRun(tx.QueryRowContext(ctx, releaseResults+` AND r.id=?`, owner, x.key.id), now)
		if err != nil {
			return err
		}
		predecessor := v.BrowserStatus
		if browser {
			predecessor = v.DeviceStatus
		}
		if v.Status != "running" || predecessor != "passed" {
			return releaseInvalid
		}
	}
	var changed sql.Result
	if browser {
		var ok bool
		ok, err = x.insertOrigin(ctx, tx, owner, origin{id, c.Browser.ID, c.Browser.Version}, x.plan.options, x.expires)
		if err != nil {
			return err
		}
		if !ok {
			return releaseInvalid
		}
		changed, err = tx.ExecContext(ctx, `UPDATE workbench_release_runs SET browser_status='running',execution_id=?
   WHERE owner=? AND id=? AND status='running' AND expires_at>? AND browser_status='pending'`, id, owner, x.key.id, now)
	} else {
		result, e := beginNative(ctx, tx, owner, id, c.Device.ID, c.Device.Version, x.request.DeviceID, now)
		if e != nil {
			return e
		}
		if n, e := result.RowsAffected(); e != nil || n != 1 {
			return releaseInvalid
		}
		changed, err = tx.ExecContext(ctx, `UPDATE workbench_release_runs SET device_status='running',run_id=?
   WHERE owner=? AND id=? AND status='running' AND expires_at>? AND device_status='pending'`, id, owner, x.key.id, now)
	}
	if err != nil {
		return err
	}
	if n, e := changed.RowsAffected(); e != nil || n != 1 {
		return releaseInvalid
	}
	return tx.Commit()
}

func (x *releaseExecution) recordPhase(ctx context.Context, browser bool, status, reason string) string {
	save, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	query := `UPDATE workbench_release_runs SET device_status=? WHERE owner=? AND id=? AND finished_at IS NULL AND device_status='running'`
	if browser {
		query = `UPDATE workbench_release_runs SET browser_status=? WHERE owner=? AND id=? AND finished_at IS NULL AND browser_status='running'`
	}
	result, err := x.db.ExecContext(save, query, status, x.key.owner, x.key.id)
	if err != nil {
		return "receipt_lost"
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return "receipt_lost"
	}
	return reason
}

// No execution was admitted. Detach its reservation before deleting the
// unissued origin so the parent remains inspectable and no dead link appears.
func (x *releaseExecution) noBrowser(ctx context.Context, status, reason string) string {
	cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	tx, err := x.db.BeginTx(cleanup, nil)
	if err != nil {
		return "receipt_lost"
	}
	defer tx.Rollback()
	owner := x.key.owner
	id := x.browserID.String()
	if _, err = tx.ExecContext(cleanup, `UPDATE workbench_release_runs SET execution_id=NULL,browser_status=? WHERE owner=? AND id=? AND execution_id=?`, status, owner, x.key.id, id); err != nil {
		return "receipt_lost"
	}
	for _, query := range []string{`DELETE FROM workbench_browser_checks WHERE owner=? AND execution_id=?`, `DELETE FROM workbench_browser_origins WHERE owner=? AND execution_id=?`} {
		if _, err := tx.ExecContext(cleanup, query, owner, id); err != nil {
			return "receipt_lost"
		}
	}
	if tx.Commit() != nil {
		return "receipt_lost"
	}
	return reason
}

func (x *releaseExecution) browserPhase(ctx context.Context, cancel context.CancelCauseFunc) string {
	id := x.browserID
	if err := x.beginPhase(ctx, true, id.String()); err != nil {
		return "receipt_lost"
	}
	if !x.validLease(ctx) {
		return x.noBrowser(ctx, "skipped", "lease_lost")
	}
	// The browser has an independent fresh session. Withdrawal of Android
	// authority also interrupts an in-flight browser wait, in either order.
	stop := x.watchLease(ctx, cancel)
	defer stop()
	a := approval{ID: id.String(), ExpiresAt: x.expires}
	plan := x.plan
	if err := x.admitBrowser(ctx, x.key.owner, a, id, plan.web, plan.options); err != nil {
		var p problem
		if errors.As(err, &p) && p.Code == "browser_busy" {
			return x.noBrowser(ctx, "blocked", "browser_busy")
		}
		cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer done()
		_ = x.browser.StopExecution(cleanup, id)
		return x.recordPhase(ctx, true, "not_evaluated", "browser_unconfirmed")
	}
	result := x.browserEvidence(ctx, x.key.owner, id, plan.web.request.FlowDefinition, plan.options.Validation != nil)
	switch result {
	case "passed":
		return x.recordPhase(ctx, true, "passed", "")
	case "browser_failed":
		return x.recordPhase(ctx, true, "failed", result)
	case "checks_blocked":
		return x.recordPhase(ctx, true, "blocked", result)
	default:
		return x.recordPhase(ctx, true, "not_evaluated", result)
	}
}

func (x *releaseExecution) watchLease(ctx context.Context, cancel context.CancelCauseFunc) func() {
	watch, stop := context.WithCancel(ctx)
	joined := make(chan struct{})
	go func() {
		defer close(joined)
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-watch.Done():
				return
			case <-tick.C:
				if !x.validLease(watch) {
					if watch.Err() == nil {
						cancel(errLeaseLost)
					}
					return
				}
			}
		}
	}()
	return func() { stop(); <-joined }
}

func (x *releaseExecution) devicePhase(ctx context.Context, _ context.CancelCauseFunc) string {
	id := uuid.NewString()
	plan := x.plan
	if err := x.beginPhase(ctx, false, id); err != nil {
		return "receipt_lost"
	}
	if !x.validLease(ctx) {
		_, _ = x.finishNative(ctx, x.key.owner, id, plan.flow, execution.RunResult{}, errLeaseLost)
		return x.recordPhase(ctx, false, "skipped", "lease_lost")
	}
	// The control service checks capability, attachment, lease and epoch at
	// dispatch. Test inputs remain local to this call, never the replay cache.
	outcome, err := plan.runner.RunReviewedWithLease(ctx, plan.flow, x.request.DeviceID, x.key.owner, x.lease.LeaseToken)
	if !x.boundReceipt(outcome) {
		outcome = execution.RunResult{Incomplete: true}
	}
	result, saveErr := x.finishNative(ctx, x.key.owner, id, plan.flow, outcome, err)
	if saveErr != nil {
		return x.recordPhase(ctx, false, "not_evaluated", "receipt_lost")
	}
	if _, valid := estimateDevice(plan.flow, result); !valid {
		return x.recordPhase(ctx, false, "not_evaluated", "device_incomplete")
	}
	switch result.Status {
	case "passed":
		return x.recordPhase(ctx, false, "passed", "")
	case "failed":
		return x.recordPhase(ctx, false, "failed", "device_failed")
	default:
		return x.recordPhase(ctx, false, "not_evaluated", "device_incomplete")
	}
}

func (x *releaseExecution) boundReceipt(out execution.RunResult) bool {
	b := out.Binding
	if out.RunID == "" || b.DeviceID != x.request.DeviceID || b.LeaseID != x.lease.ID || len(out.Evidence) > 0 ||
		x.plan.flow.Transport != "" && b.Transport != x.plan.flow.Transport || len(out.Chapters) > len(x.plan.flow.Steps) {
		return false
	}
	for i, chapter := range out.Chapters {
		if chapter.ID != x.plan.flow.Steps[i].ID || chapter.Attempts > 1 || len(chapter.EvidenceIDs) > 0 ||
			chapter.Disposition == "passed" && chapter.Attempts != 1 || chapter.Disposition != "passed" && i != len(out.Chapters)-1 {
			return false
		}
	}
	return true
}

func (x *releaseExecution) finish(ctx context.Context, reason string) (any, error) {
	save, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	row, err := x.readReleaseRun(save, x.key.owner, x.key.id)
	if err != nil {
		return nil, err
	}
	status := "not_evaluated"
	switch {
	case row.Status == "stopping" || errors.Is(context.Cause(ctx), errReleaseStop):
		status, reason = "cancelled", "stopped"
	case errors.Is(context.Cause(ctx), errLeaseLost):
		reason = "lease_lost"
	case x.remaining() <= 0 || errors.Is(ctx.Err(), context.DeadlineExceeded):
		reason = "expired"
	case ctx.Err() != nil:
		reason = "interrupted"
	case reason == "" && row.BrowserStatus == "passed" && row.DeviceStatus == "passed":
		status = "passed"
	case reason == "device_failed" || reason == "browser_failed":
		status = "failed"
	case reason == "checks_blocked" || reason == "browser_busy" || reason == "browser_unavailable" || reason == "device_busy":
		status = "blocked"
	case reason == "":
		reason = "receipt_lost"
	}
	result, err := x.db.ExecContext(save, `UPDATE workbench_release_runs SET
 status=CASE WHEN status='stopping' THEN 'cancelled' ELSE ? END,
 reason=CASE WHEN status='stopping' THEN 'stopped' ELSE ? END,
 browser_status=?,device_status=?,finished_at=? WHERE owner=? AND id=? AND finished_at IS NULL`,
		status, reason, stoppedPhase(row.BrowserStatus), stoppedPhase(row.DeviceStatus), x.now().UnixMilli(), x.key.owner, x.key.id)
	if err != nil {
		return nil, err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return nil, releaseInUse
	}
	return x.readReleaseRun(save, x.key.owner, x.key.id)
}

func (s *service) stopRelease(r *http.Request, owner string) (any, error) {
	id := mux.Vars(r)["id"]
	ctx := r.Context()
	result, err := s.db.ExecContext(ctx, `UPDATE workbench_release_runs SET status='stopping'
 WHERE owner=? AND id=? AND finished_at IS NULL AND expires_at>?`, owner, id, s.now().UnixMilli())
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err == nil && n == 1 {
		if stop, ok := s.releaseCancels.Load(releaseKey{owner, id}); ok {
			stop.(context.CancelCauseFunc)(errReleaseStop)
		}
	}
	return s.readReleaseRun(ctx, owner, id)
}
