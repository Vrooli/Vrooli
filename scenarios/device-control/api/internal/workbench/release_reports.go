package workbench

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
)

type releaseRun struct {
	ID            string        `json:"id"`
	Check         releaseCheck  `json:"check"`
	PreviousID    string        `json:"previous_id,omitempty"`
	DeviceID      string        `json:"device_id"`
	Temporary     bool          `json:"temporary"`
	ExecutionID   string        `json:"execution_id,omitempty"`
	RunID         string        `json:"run_id,omitempty"`
	BrowserStatus string        `json:"browser_status"`
	DeviceStatus  string        `json:"device_status"`
	Quality       string        `json:"quality,omitempty"`
	Status        string        `json:"status"`
	Reason        string        `json:"reason,omitempty"`
	StartedAt     int64         `json:"started_at"`
	ExpiresAt     int64         `json:"expires_at"`
	FinishedAt    *int64        `json:"finished_at,omitempty"`
	Effort        *deviceEffort `json:"device_effort,omitempty"`
}

type deviceEffort struct {
	Taps         int `json:"taps"`
	Swipes       int `json:"swipes"`
	Controls     int `json:"controls"`
	Assertions   int `json:"assertions"`
	Displacement int `json:"displacement_px"`
}

// Only counted, acknowledged actions have a distance estimate. A swipe is
// an authored straight-line displacement in device pixels, never a sample
// of a human trajectory. Do not combine it with browser CSS pixels.
func estimateDevice(flow execution.Flow, receipt run) (*deviceEffort, bool) {
	if receipt.Summary == nil || receipt.ExecutionID == "" || receipt.Status == "passed" && receipt.Summary.Failure != "" {
		return nil, false
	}
	steps := receipt.Summary.Steps
	if len(steps) == 0 || len(steps) > len(flow.Steps) || receipt.Status == "passed" && len(steps) != len(flow.Steps) {
		return nil, false
	}
	effort := &deviceEffort{}
	var displacement float64
	for i, out := range steps {
		step := flow.Steps[i]
		if step.ID != out.ID || step.Kind != out.Kind {
			return nil, false
		}
		if out.Status != "passed" {
			return effort, receipt.Status != "passed" && i == len(steps)-1
		}
		if out.Attempts != 1 {
			return nil, false
		}
		switch step.Kind {
		case "tap":
			effort.Taps++
		case "swipe":
			dx, xOK := swipeSpan(step.Arguments, "width", "start_x", "end_x")
			dy, yOK := swipeSpan(step.Arguments, "height", "start_y", "end_y")
			if !xOK || !yOK {
				return nil, false
			}
			effort.Swipes++
			displacement += math.Hypot(dx, dy)
			effort.Displacement = int(math.Round(displacement))
		case "key", "controller", "text":
			effort.Controls++
		case "assert-foreground", "semantic-assert":
			effort.Assertions++
		}
	}
	return effort, true
}

// Use the same pixels as the Android adapter and the reviewed diagram. A
// normalized coordinate of one lands on the final pixel of the display.
func swipeSpan(args map[string]any, dimension, start, end string) (float64, bool) {
	size, _ := args[dimension].(float64)
	from, fromOK := args[start].(float64)
	to, toOK := args[end].(float64)
	if size < 1 || math.Trunc(size) != size || !fromOK || !toOK || from < 0 || from > 1 || to < 0 || to > 1 {
		return 0, false
	}
	pixel := func(v float64) float64 { return min(size-1, math.Floor(v*size)) }
	return pixel(to) - pixel(from), true
}

const releaseResults = `SELECT r.id,COALESCE(r.previous_id,''),r.device_id,r.temporary,
 COALESCE(o.execution_id,''),COALESCE(n.id,''),r.browser_status,r.device_status,COALESCE(b.status,''),
 r.status,r.reason,r.started_at,r.expires_at,r.finished_at,COALESCE(n.status,''),COALESCE(n.execution_id,''),n.finished_at,n.summary,p.definition,` + releaseColumns + `
 FROM workbench_release_runs r
 JOIN workbench_release_checks c ON c.owner=r.owner AND c.id=r.check_id AND c.version=r.version
 LEFT JOIN workbench_browser_origins o ON o.owner=r.owner AND o.execution_id=r.execution_id
  AND o.program_id=c.browser_id AND o.version=c.browser_version
 LEFT JOIN workbench_browser_checks b ON b.owner=o.owner AND b.execution_id=o.execution_id
 LEFT JOIN workbench_runs n ON n.owner=r.owner AND n.id=r.run_id AND n.device_id=r.device_id
  AND n.program_id=c.device_program_id AND n.version=c.device_version
 LEFT JOIN workbench_revisions p ON p.owner=n.owner AND p.id=n.program_id AND p.version=n.version
 WHERE r.owner=? `

// List, detail and dispatch read the same pinned receipt. A partial write or
// missing evidence cannot leave a passing row in history or unlock a handoff.
func scanReleaseRun(row rowScanner, now int64) (releaseRun, error) {
	var v releaseRun
	var config string
	var native run
	var summary, definition []byte
	fields := []any{&v.ID, &v.PreviousID, &v.DeviceID, &v.Temporary, &v.ExecutionID, &v.RunID, &v.BrowserStatus, &v.DeviceStatus, &v.Quality,
		&v.Status, &v.Reason, &v.StartedAt, &v.ExpiresAt, &v.FinishedAt, &native.Status, &native.ExecutionID, &native.FinishedAt, &summary, &definition}
	if err := row.Scan(append(fields, v.Check.fields(&config)...)...); err != nil {
		return v, err
	}
	if err := decodeRaw([]byte(config), &v.Check.Settings); err != nil {
		return v, err
	}
	if v.FinishedAt == nil && v.ExpiresAt <= now {
		// A restart may lose a live caller. Read paths never resume either side.
		v.Status, v.Reason, v.FinishedAt = "not_evaluated", "expired", &v.ExpiresAt
		v.BrowserStatus = stoppedPhase(v.BrowserStatus)
		v.DeviceStatus = stoppedPhase(v.DeviceStatus)
	}
	if v.BrowserStatus == "passed" && (v.ExecutionID == "" || v.Check.Settings.Validation != nil && !checksPermitContinuation(v.Quality)) {
		v.Status, v.Reason, v.BrowserStatus = "not_evaluated", "browser_incomplete", "not_evaluated"
	}
	var flow execution.Flow
	valid := false
	if native.FinishedAt != nil && decodeRaw(summary, &native.Summary) == nil && decodeRaw(definition, &flow) == nil {
		v.Effort, valid = estimateDevice(flow, native)
	}
	if !valid {
		v.Effort = nil
	}
	if v.DeviceStatus == "passed" && (!valid || native.Status != "passed") {
		v.Status, v.Reason, v.DeviceStatus = "not_evaluated", "device_incomplete", "not_evaluated"
	}
	if v.Status == "passed" && (v.Quality == "findings" || v.Quality == "not_evaluated") {
		v.Status = "findings"
	}
	return v, nil
}

func stoppedPhase(status string) string {
	switch status {
	case "pending":
		return "skipped"
	case "running":
		return "not_evaluated"
	default:
		return status
	}
}

func (s *service) readReleaseRun(ctx context.Context, owner, id string) (releaseRun, error) {
	return scanReleaseRun(s.db.QueryRowContext(ctx, releaseResults+` AND r.id=?`, owner, id), s.now().UnixMilli())
}

func (s *service) releaseHistory(r *http.Request, owner string) (any, error) {
	query, args := releaseResults, []any{owner}
	// A submitter can look for its approval ID before the owner has finished
	// checking Android availability. An empty result is normal at this point.
	if id := r.URL.Query().Get("id"); id != "" {
		query += " AND r.id=?"
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(r.Context(), query+` ORDER BY r.started_at DESC,r.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []releaseRun{}
	now := s.now().UnixMilli()
	for rows.Next() {
		v, err := scanReleaseRun(rows, now)
		if err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return map[string]any{"runs": items}, rows.Err()
}

func (s *service) releaseReport(r *http.Request, owner string) (any, error) {
	return s.readReleaseRun(r.Context(), owner, mux.Vars(r)["id"])
}

func (s *service) forgetRelease(r *http.Request, owner string) (any, error) {
	id := mux.Vars(r)["id"]
	result, err := s.db.ExecContext(r.Context(), `DELETE FROM workbench_release_runs WHERE owner=? AND id=? AND (finished_at IS NOT NULL OR expires_at<=?)`, owner, id, s.now().UnixMilli())
	if err != nil {
		return nil, err
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		return nil, releaseInUse
	}
	return map[string]bool{"removed": true}, nil
}

// Sweep only spent correlation records. The normal browser and device
// owners retain separate evidence and deletion policies.
func (s *service) expireReleases(ctx context.Context, now time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE workbench_release_runs SET status='not_evaluated',reason='expired',finished_at=expires_at,
 browser_status=CASE browser_status WHEN 'running' THEN 'not_evaluated' WHEN 'pending' THEN 'skipped' ELSE browser_status END,
 device_status=CASE device_status WHEN 'running' THEN 'not_evaluated' WHEN 'pending' THEN 'skipped' ELSE device_status END
 WHERE finished_at IS NULL AND expires_at<=?`, now.UnixMilli()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM workbench_release_runs WHERE finished_at<?`, now.Add(-30*24*time.Hour).UnixMilli())
	return err
}
