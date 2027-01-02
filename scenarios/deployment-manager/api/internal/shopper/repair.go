package shopper

import (
	"context"
	"crypto/rand"
	"database/sql"
	"deployment-manager/shared"
	"errors"
	"strings"
	"time"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// Preparing a task never changes the verdict. The shopper must verify the fix.
type PrepareTask func(context.Context, *ramp.JourneyResult, ramp.JourneyStep) (string, error)

type Repair struct {
	Step      string `json:"step"`
	Attempt   int    `json:"attempt"`
	TaskID    string `json:"task_id,omitempty"`
	Exhausted bool   `json:"exhausted,omitempty"`
}

var ErrRepairConflict = errors.New("this walk cannot start another repair")
var ErrRepairUnavailable = errors.New("could not confirm the repair task")

func repairableWalk(r *ramp.JourneyResult) bool {
	if r == nil || r.Walk == nil || r.Disposition != ramp.DispositionFailed || !completed(r) {
		return false
	}
	return verifiedDevice(r.Walk)
}

func confirmedFailure(step *ramp.JourneyStep, reason string) bool {
	d := step.Decision
	if step.Disposition != ramp.StepFailed || d == nil || d.Judge != "rule" || d.Verdict != "turned_back" || reason == "" || d.Reason != reason {
		return false
	}
	return capturesOK(step.Evidence) && step.BeforeCaptureID == step.Evidence[0].ID && step.AfterCaptureID == step.Evidence[len(step.Evidence)-1].ID
}

func failedStep(r *ramp.JourneyResult) *ramp.JourneyStep {
	if !repairableWalk(r) {
		return nil
	}
	for i := range r.Steps {
		step := &r.Steps[i]
		if step.Disposition == ramp.StepPassed {
			continue
		}
		if !verifiedPrefix(r, i) || !orderedStep(r, i) || !confirmedFailure(step, r.Walk.Reason) || step.Decision.Measurements == nil || failure(*step, r.Walk) != r.Walk.Reason {
			return nil
		}
		return step
	}
	return nil
}

// A verified pass starts a fresh allowance. Changing a version or encountering
// a different failure does not reset the count for an unresolved step.
func (s *Service) RepairStatus(ctx context.Context, r *ramp.JourneyResult) (*Repair, error) {
	step := failedStep(r)
	if step == nil {
		return nil, nil
	}
	w := r.Walk
	var latest string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM shopper_walks WHERE app=? AND shop=? AND platform=? ORDER BY seq DESC LIMIT 1`, r.ScenarioName, w.Shop, r.Platform).Scan(&latest)
	if err != nil || latest != w.ID {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT w.id,w.version,w.digest,w.result,p.task_id,p.attempt FROM shopper_walks w
 LEFT JOIN shopper_repairs p ON p.walk_id=w.id AND p.step=?
 WHERE w.app=? AND w.shop=? AND w.platform=? AND
 (p.walk_id IS NOT NULL OR json_extract(CAST(w.result AS TEXT),'$.disposition')='pass')
 ORDER BY w.seq DESC`, step.ID, r.ScenarioName, w.Shop, r.Platform)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return nextRepair(rows, r, step.ID)
}

func nextRepair(rows *sql.Rows, r *ramp.JourneyResult, stepID string) (*Repair, error) {
	w := r.Walk
	latest := w.ID
	status := &Repair{Step: stepID, Attempt: 1}
	for rows.Next() {
		var id, version, digest string
		var data []byte
		var task sql.NullString
		var attempt sql.NullInt64
		if err := rows.Scan(&id, &version, &digest, &data, &task, &attempt); err != nil {
			return nil, err
		}
		if attempt.Valid {
			status.Attempt = int(attempt.Int64)
			if id == latest {
				status.TaskID = task.String
			} else if status.Attempt >= 3 {
				status.Exhausted = true
			} else {
				status.Attempt++
			}
			break
		}
		prior, err := decodeWalk(data, id, r.ScenarioName, w.Shop, r.Platform, version, digest)
		if err != nil {
			return nil, err
		}
		if prior.Disposition == ramp.DispositionPass {
			break
		}
	}
	return status, rows.Err()
}

func (s *Service) walkByID(ctx context.Context, id string) (*ramp.JourneyResult, error) {
	var app, shop, platform, version, digest string
	var raw []byte
	err := s.db.QueryRowContext(ctx, "SELECT app,shop,platform,version,digest,result FROM shopper_walks WHERE id=?", id).Scan(&app, &shop, &platform, &version, &digest, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRepairConflict
	}
	if err != nil {
		return nil, err
	}
	return decodeWalk(raw, id, app, shop, platform, version, digest)
}

func (s *Service) PrepareRepair(ctx context.Context, id, actor string, prepare PrepareTask) (*Repair, error) {
	if prepare == nil {
		return nil, ErrRepairUnavailable
	}
	if id == "" || strings.TrimSpace(actor) == "" {
		return nil, ErrRepairConflict
	}
	r, err := s.walkByID(ctx, id)

	if err != nil {
		return nil, err
	}
	status, err := s.RepairStatus(ctx, r)
	if err != nil {
		return nil, err
	}
	if status == nil || status.Exhausted {
		return nil, ErrRepairConflict
	}
	if status.TaskID != "" {
		return status, nil
	}

	lease := rand.Text()
	if err := s.reserveRepair(ctx, r, status, actor, lease); err != nil {
		return nil, err
	}
	return s.submitRepair(ctx, r, status, lease, prepare)
}

func (s *Service) reserveRepair(ctx context.Context, r *ramp.JourneyResult, status *Repair, actor, lease string) error {
	id := r.Walk.ID
	// Serialize concurrent clicks. The owner task identity covers crashes
	// between acceptance by Agent Manager and saving the local receipt.

	result, err := s.db.ExecContext(ctx, `INSERT INTO shopper_repairs(walk_id,step,attempt,requested_by,lease,lease_until)
 SELECT ?,?,?,?,?,unixepoch()+60 WHERE ?=(SELECT id FROM shopper_walks WHERE app=? AND shop=? AND platform=? ORDER BY seq DESC LIMIT 1)
 ON CONFLICT(walk_id) DO UPDATE SET lease=excluded.lease,lease_until=excluded.lease_until
 WHERE task_id='' AND lease_until<=unixepoch()`, id, status.Step, status.Attempt, actor, lease, id, r.ScenarioName, r.Walk.Shop, r.Platform)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return ErrRepairConflict
	}
	return nil
}

func (s *Service) submitRepair(ctx context.Context, r *ramp.JourneyResult, status *Repair, lease string, prepare PrepareTask) (*Repair, error) {
	id := r.Walk.ID
	call, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	task, callErr := prepare(call, r, *failedStep(r))
	if callErr != nil || strings.TrimSpace(task) == "" {
		task = ""
	}
	save, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	result, err := s.db.ExecContext(save, `UPDATE shopper_repairs SET task_id=?,lease_until=0 WHERE walk_id=? AND lease=?`, task, id, lease)
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return nil, ErrRepairUnavailable
	}
	if task == "" {
		return nil, taskDecision(callErr)
	}
	status.TaskID = task
	return status, nil
}

func taskDecision(err error) error {
	for _, decision := range []error{shared.ErrRepairApproval, shared.ErrRepairRefused} {
		if errors.Is(err, decision) {
			return decision
		}
	}
	return ErrRepairUnavailable
}
