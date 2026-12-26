package workbench

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/workbench/calendar"
)

// The shared calendar runs one review sweep, drained at browser shutdown.
type ScheduleRegistrar interface {
	RegisterReviewSweep(func(context.Context) error) error
	IsRunning() bool
}

type jobSpec struct {
	Kind         string        `json:"kind"`
	Name         string        `json:"name"`
	DeviceID     string        `json:"device_id,omitempty"`
	AssetID      string        `json:"asset_id,omitempty"`
	Source       string        `json:"source,omitempty"`
	Version      int           `json:"version,omitempty"`
	Action       string        `json:"action,omitempty"`
	Goal         string        `json:"goal,omitempty"`
	Priority     string        `json:"priority,omitempty"`
	Expected     string        `json:"expected,omitempty"`
	Expression   string        `json:"expression"`
	Timezone     string        `json:"timezone"`
	Limit        int           `json:"limit"`
	Seconds      int           `json:"seconds"`
	Steps        int           `json:"steps"`
	Failure      string        `json:"failure"`
	Missed       string        `json:"missed"`
	Approval     string        `json:"approval"`
	ApprovalDays int           `json:"approval_days,omitempty"`
	Grant        *monitorGrant `json:"monitor_grant,omitempty"`
	SpendMicros  int64         `json:"spend_micros"`
	Digest       string        `json:"digest,omitempty"`
}

type lastReview struct {
	ID     string `json:"id"`
	Due    int64  `json:"due_at"`
	Status string `json:"status"`
}

type job struct {
	Latest    *lastReview `json:"latest,omitempty"`
	ID        string      `json:"id"`
	Revision  int         `json:"revision"`
	Spec      jobSpec     `json:"spec"`
	Active    bool        `json:"active"`
	Remaining int         `json:"remaining"`
	NextAt    int64       `json:"next_at"`
	Upcoming  []int64     `json:"upcoming,omitempty"`
}

// Restrict invitations to the daily and weekly forms shown by the editor.
// Seconds, expression aliases, inline zone overrides and sub-hour loops are
// intentionally outside the consent represented by these controls.
var calendarExpression = regexp.MustCompile(`^([0-9]|[1-5][0-9]) (\* \* \* \*|([0-9]|1[0-9]|2[0-3]) \* \* (\*|1-5|0,6|[0-6]))$`)
var androidPackage = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

func (spec jobSpec) observer() bool { return spec.Kind == "suite" || spec.Kind == "browser" }

func (spec *jobSpec) check(now time.Time) error {
	spec.Name = strings.TrimSpace(spec.Name)
	if len(spec.Name) == 0 || len(spec.Name) > 240 || len(spec.DeviceID) > 512 || spec.DeviceID != strings.TrimSpace(spec.DeviceID) {
		return invalid("Choose a name and an exact target.")
	}
	if !calendarExpression.MatchString(spec.Expression) || spec.Timezone == "" || spec.Timezone == "Local" || len(spec.Timezone) > 96 {
		return invalid("Choose an hourly, daily or weekly time and an IANA time zone.")
	}
	if _, err := calendar.NextOccurrence(spec.Expression, spec.Timezone, now); err != nil {
		return invalid("Choose a valid time zone and recurrence.")
	}
	switch spec.Approval {
	case "each":
		if spec.ApprovalDays != 0 || spec.Grant != nil {
			return invalid("Approval periods apply only to local monitors.")
		}
	case monitorMode:
		if !spec.observer() || (spec.ApprovalDays != 7 && spec.ApprovalDays != 30 && spec.ApprovalDays != 90) {
			return unsupportedMonitor
		}
	default:
		return invalid("Choose human review or a local observer.")
	}
	if spec.Priority != "" {
		if spec.Kind != "suite" || spec.Approval != "each" || spec.Seconds < 60 || spec.SpendMicros != meterThreshold || priorityReason(spec.Priority) == "" {
			return invalid("A release priority needs a local suite, review every time, 60–90 seconds and the five-cent cancellation threshold.")
		}
	} else if spec.SpendMicros != 0 {
		return invalid("Only a reviewed prioritization may request metered work.")
	}
	limit := 8
	if spec.Kind == "browser" {
		limit = 32
		if spec.Source != "project" && spec.Source != "program" {
			return invalid("Choose a browser program or a project workflow.")
		}
	} else if spec.Source != "" {
		return invalid("This schedule has no browser source.")
	}
	if spec.Limit < 1 || spec.Limit > 90 || spec.Seconds < 1 || spec.Seconds > 90 || spec.Steps < 1 || spec.Steps > limit ||
		(spec.Failure != "pause" && spec.Failure != "continue") ||
		(spec.Missed != "skip" && spec.Missed != "pause") {
		return invalid("Use 1–90 runs of 1–90 seconds and up to 8 steps, or 32 steps for a browser program.")
	}
	hasAsset := spec.observer() || spec.Kind == "device"
	if hasAsset {
		id, err := uuid.Parse(spec.AssetID)
		if err != nil || id.String() != spec.AssetID || spec.Version < 1 {
			return invalid("Choose a saved revision.")
		}
	} else if spec.AssetID != "" || spec.Version != 0 {
		return invalid("Remove the unused revision.")
	}
	if spec.observer() != (spec.DeviceID == "") || (spec.Kind != "action" && spec.Action != "") ||
		(spec.Kind != "goal" && (spec.Goal != "" || spec.Expected != "")) {
		return invalid("Select only the target for this schedule type.")
	}
	switch spec.Kind {
	case "device", "suite", "browser":
	case "action":
		if spec.Steps != 1 || (spec.Action != "home" && spec.Action != "back" && spec.Action != "screenshot") {
			return invalid("Choose Home, Back or a redacted screenshot.")
		}
	case "goal":
		switch spec.Goal {
		case "return_home":
			if len(spec.Expected) > 180 || !androidPackage.MatchString(spec.Expected) {
				return invalid("Enter the expected Android launcher package.")
			}
		case "open_display_settings", "open_wifi_settings", "open_accessibility_settings",
			"open_sound_settings", "open_battery_settings", "open_storage_settings",
			"open_app_settings", "open_security_settings", "open_location_settings", "open_about_settings":
			if spec.Expected != "com.android.settings" {
				return invalid("This goal requires the Android settings package.")
			}
		default:
			return invalid("Choose a direct local goal with an independent foreground assertion.")
		}
	default:
		return invalid("Unknown schedule type.")
	}
	return nil
}

// An indexed lookup per schedule avoids fetching the entire run log or any
// evidence merely to show a pending review and the last result.
const agendaQuery = `SELECT j.id,j.revision,j.spec,j.active,j.remaining,j.next_at,
    COALESCE(r.id,''),COALESCE(r.due_at,0),COALESCE(r.status,'')
    FROM workbench_jobs j LEFT JOIN workbench_job_runs r ON r.owner=j.owner AND r.id=(
        SELECT h.id FROM workbench_job_runs h WHERE h.owner=j.owner AND h.job_id=j.id
        ORDER BY h.due_at DESC,h.revision DESC,h.id DESC LIMIT 1
    ) WHERE j.owner=?`

type rowScanner interface{ Scan(...any) error }

func scanJob(row rowScanner) (job, error) {
	var item job
	var raw string
	var latest lastReview
	err := row.Scan(&item.ID, &item.Revision, &raw, &item.Active, &item.Remaining, &item.NextAt, &latest.ID, &latest.Due, &latest.Status)
	if latest.ID != "" {
		item.Latest = &latest
	}
	if err == nil {
		err = json.Unmarshal([]byte(raw), &item.Spec)
		if !item.Active {
			item.Spec.Grant = nil
		}
	}
	return item, err
}

func (s *service) scheduleReady(ctx context.Context) bool {
	return s.timers != nil && s.timers.IsRunning() && !coredb.IsTestMode(ctx)
}

func (s *service) listJobs(r *http.Request, owner string) (any, error) {
	ctx := r.Context()
	rows, err := s.db.QueryContext(ctx, agendaQuery+" ORDER BY j.active DESC,j.next_at,j.id", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []job{}
	for rows.Next() {
		item, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		if item.Active && item.NextAt > 0 {
			parser, err := calendar.Parse(item.Spec.Expression)
			if err != nil {
				return nil, err
			}
			zone, err := time.LoadLocation(item.Spec.Timezone)
			if err != nil {
				return nil, err
			}
			cursor := time.UnixMilli(item.NextAt).In(zone)
			for i := 0; i < item.Remaining && i < 90; i++ {
				if item.Spec.Grant != nil && cursor.UnixMilli() >= item.Spec.Grant.ExpiresAt {
					break
				}
				item.Upcoming = append(item.Upcoming, cursor.UnixMilli())
				cursor = parser.Next(cursor)
			}
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	local := s.canEnroll(r, owner) && !coredb.IsTestMode(ctx)
	result := map[string]any{"jobs": items, "available": s.scheduleReady(ctx), "can_monitor": local}
	if local {
		history, err := s.archivedSchedules(ctx)
		if err != nil {
			return nil, err
		}
		if len(history) > 0 {
			result["archived"] = history
		}
	}
	return result, nil
}

var staleJob = conflict("This schedule was changed or paused. Reopen it before continuing.")
var invalidAsset = conflict("The selected revision is unavailable or unsafe. Review its steps and save again.")
var scheduleUnavailable = problem{503, "schedule_unavailable", "This workspace cannot start a schedule. You can still save it paused."}

func (s *service) saveJob(r *http.Request, owner string) (any, error) {
	var input struct {
		ID       string  `json:"id"`
		Revision int     `json:"revision"`
		Spec     jobSpec `json:"spec"`
	}
	if err := decode(r.Body, &input); err != nil {
		return nil, err
	}
	if input.Spec.Digest != "" || input.Spec.Grant != nil {
		return nil, invalid("The source fingerprint and standing approval are assigned by the owner.")
	}
	ctx := r.Context()
	if err := input.Spec.check(s.now()); err != nil {
		return nil, err
	}
	if input.Spec.Kind == "browser" && !s.canEnroll(r, owner) {
		return nil, privateBrowser
	}
	if err := s.pinAsset(ctx, owner, &input.Spec); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input.Spec)
	if err != nil {
		return nil, err
	}
	item := job{ID: input.ID, Revision: input.Revision + 1, Spec: input.Spec, Remaining: input.Spec.Limit}
	var result sql.Result
	if input.Revision == 0 && input.ID == "" {
		item.ID = uuid.NewString()
		result, err = s.db.ExecContext(ctx, "INSERT INTO workbench_jobs(owner,id,revision,spec,remaining) VALUES(?,?,1,?,?)", owner, item.ID, string(raw), item.Remaining)
	} else {
		result, err = s.db.ExecContext(ctx, `UPDATE workbench_jobs SET spec=?,revision=revision+1,remaining=?
		WHERE owner=? AND id=? AND revision=? AND active=0
		AND NOT EXISTS(SELECT 1 FROM workbench_job_runs WHERE owner=? AND job_id=? AND status IN ('pending','running'))`, string(raw), item.Remaining, owner, item.ID, input.Revision, owner, item.ID)
	}
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return nil, err
	} else if n != 1 {
		return nil, staleJob
	}
	return item, nil
}

func (s *service) jobByID(ctx context.Context, owner, id string, rev int) (job, error) {
	item, err := scanJob(s.db.QueryRowContext(ctx, agendaQuery+" AND j.id=?", owner, id))
	if err == nil && item.Revision != rev {
		return job{}, staleJob
	}
	return item, err
}

type changeJob struct {
	Revision  int      `json:"revision"`
	Active    bool     `json:"active"`
	Confirmed bool     `json:"confirmed"`
	Approval  approval `json:"approval"`
}

// Activation normally schedules reviews. Only anonymous local checks can
// use a standing decision. Pausing invalidates the active revision atomically.
func (s *service) setJobActive(r *http.Request, owner string) (any, error) {
	var change changeJob
	if err := decode(r.Body, &change); err != nil {
		return nil, err
	}
	ctx := r.Context()
	item, err := s.jobByID(ctx, owner, mux.Vars(r)["id"], change.Revision)
	if err != nil {
		return nil, err
	}
	if item.Active == change.Active {
		return nil, staleJob
	}
	now := s.now()
	item.NextAt = 0
	item.Spec.Grant = nil
	if change.Active {
		if item.Spec.Kind == "browser" && !s.canEnroll(r, owner) {
			return nil, privateBrowser
		}
		if !change.Confirmed || item.Remaining <= 0 {
			return nil, invalid("Review the limits and confirm this schedule.")
		}
		if !s.scheduleReady(ctx) {
			return nil, scheduleUnavailable
		}
		if item.Spec.Approval == monitorMode {
			if err := s.activateMonitor(r, owner, &item, change.Approval); err != nil {
				return nil, err
			}
		} else {
			if err := s.verifyAsset(ctx, owner, item.Spec); err != nil {
				return nil, err
			}
			next, err := calendar.NextOccurrence(item.Spec.Expression, item.Spec.Timezone, now)
			if err != nil {
				return nil, staleJob
			}
			item.NextAt = next.UnixMilli()
		}
	}
	raw, err := json.Marshal(item.Spec)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE workbench_jobs SET active=?,next_at=?,spec=?,revision=revision+1
	WHERE owner=? AND id=? AND revision=? AND active=?
	AND (?=0 OR NOT EXISTS(SELECT 1 FROM workbench_job_runs WHERE owner=? AND job_id=? AND status IN ('pending','running')))`,
		change.Active, item.NextAt, string(raw), owner, item.ID, item.Revision, item.Active, change.Active, owner, item.ID)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n != 1 {
		return nil, staleJob
	}
	if !change.Active {
		if _, err = tx.ExecContext(ctx, `UPDATE workbench_job_runs SET status='skipped',finished_at=?,result='{"reason":"paused"}'
			WHERE owner=? AND job_id=? AND status='pending'`, now.UnixMilli(), owner, item.ID); err != nil {
			return nil, err
		}
	}
	item.Active = change.Active
	item.Revision++
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if !item.Active && item.Spec.Approval == monitorMode {
		s.monitors.stop(monitorKey{owner, item.ID, change.Revision})
	}
	return item, nil
}

func (s *service) requestReview(r *http.Request, owner string) (any, error) {
	var req struct {
		Revision int `json:"revision"`
	}
	if err := decode(r.Body, &req); err != nil {
		return nil, err
	}
	ctx := r.Context()
	if coredb.IsTestMode(ctx) {
		return nil, scheduleUnavailable
	}
	item, err := s.jobByID(ctx, owner, mux.Vars(r)["id"], req.Revision)
	if err != nil {
		return nil, err
	}
	if item.Spec.Kind == "browser" && !s.canEnroll(r, owner) {
		return nil, privateBrowser
	}
	if item.Active || item.Remaining == 0 || item.Spec.Approval != "each" {
		return nil, staleJob
	}
	if err = s.verifyAsset(ctx, owner, item.Spec); err != nil {
		return nil, err
	}
	run, err := s.reserve(ctx, owner, item, s.now(), true)
	if errors.Is(err, errConcurrent) {
		return nil, staleJob
	}
	return run, err
}
