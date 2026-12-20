package forecasts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	"personal-planner/internal/calendar"
	"personal-planner/internal/goals"
	"personal-planner/internal/workdeps"
)

type service struct {
	db    database.SQLExecutor
	clock schedule.Clock
	id    func() string
}

type ServiceOptions struct {
	IDGenerator func() string
}

func NewService(db database.SQLExecutor, clock schedule.Clock) Service {
	return NewServiceWithOptions(db, clock, ServiceOptions{})
}

func NewServiceWithOptions(db database.SQLExecutor, clock schedule.Clock, options ServiceOptions) Service {
	if options.IDGenerator == nil {
		options.IDGenerator = uuid.NewString
	}
	return &service{db: db, clock: clock, id: options.IDGenerator}
}

type ErrInvalidInput struct{ Reason string }

func (e ErrInvalidInput) Error() string { return e.Reason }

func horizon(localDate, timezone string, days int) (time.Time, int, error) {
	if timezone == "" {
		timezone = "UTC"
	}
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, 0, ErrInvalidInput{"timezone must identify an IANA time zone"}
	}
	start, err := time.ParseInLocation("2006-01-02", localDate, zone)
	if err != nil {
		return time.Time{}, 0, ErrInvalidInput{"local_date must be YYYY-MM-DD"}
	}
	if days == 0 {
		days = 28
	}
	if days < 1 || days > 90 {
		return time.Time{}, 0, ErrInvalidInput{"horizon_days must be between 1 and 90"}
	}
	return start, days, nil
}

func (s *service) begin(ctx context.Context, readOnly bool) (*sql.Tx, error) {
	db, ok := s.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return nil, errors.New("forecast storage requires transactions")
	}
	return db.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnly})
}

func (s *service) Get(ctx context.Context, localDate, timezone string, horizonDays int) (Forecast, error) {
	start, length, err := horizon(localDate, timezone, horizonDays)
	if err != nil {
		return Forecast{}, err
	}
	tx, err := s.begin(ctx, false)
	if err != nil {
		return Forecast{}, err
	}
	defer tx.Rollback()
	// Acquire the writer before taking the snapshot so that material
	// revisions and their history cannot be committed out of order.
	if _, err := tx.ExecContext(ctx, `UPDATE forecast_snapshots SET subject=subject WHERE 0`); err != nil {
		return Forecast{}, err
	}
	inputs, err := s.readSnapshot(ctx, tx, start, length)
	if err != nil {
		return Forecast{}, err
	}
	result, err := Build(inputs, s.clock.Now())
	if err != nil {
		return Forecast{}, err
	}
	result, err = s.persist(ctx, tx, result)
	if err != nil {
		return Forecast{}, err
	}
	return result, tx.Commit()
}

func (s *service) readSnapshot(ctx context.Context, tx *sql.Tx, start time.Time, length int) (Snapshot, error) {
	principal, _ := identity.PrincipalFromContext(ctx)
	return s.readSnapshotForOwner(ctx, tx, principal.OwnerSubject(), start, length)
}

func (s *service) readSnapshotForOwner(ctx context.Context, tx *sql.Tx, ownerSubject string, start time.Time, length int) (Snapshot, error) {
	work, err := readDemand(ctx, tx, s.clock.Now())
	if err != nil {
		return Snapshot{}, err
	}
	commitments, err := readCommitments(ctx, tx)
	if err != nil {
		return Snapshot{}, err
	}
	dependencies, err := workdeps.ReadAll(ctx, tx)
	if err != nil {
		return Snapshot{}, err
	}
	links, err := goals.ReadForecastLinks(ctx, tx, ownerSubject)
	if err != nil {
		return Snapshot{}, fmt.Errorf("read goal work links: %w", err)
	}
	snapshot := Snapshot{InitiativeLinks: links, StartDate: start.Format("2006-01-02"), Timezone: start.Location().String(), Work: work, Commitments: commitments, Dependencies: dependencies}
	for offset := 0; offset < length; offset++ {
		date := start.AddDate(0, 0, offset).Format("2006-01-02")
		day, err := calendar.ReadForecastDayForOwner(ctx, tx, s.clock, ownerSubject, date, nil)
		if err != nil {
			return Snapshot{}, fmt.Errorf("read forecast local day %s: %w", date, err)
		}
		snapshot.Days = append(snapshot.Days, day)
	}
	snapshot.LaterReservations, err = calendar.ReadLaterReservationEffort(ctx, tx, snapshot.Days[len(snapshot.Days)-1].Date)
	if err != nil {
		return Snapshot{}, err
	}
	return snapshot, nil
}

func readDemand(ctx context.Context, tx *sql.Tx, now time.Time) ([]WorkDemand, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,title,remaining_minutes,status='source_managed',remaining_minutes>0 OR original_estimate_minutes>0 OR EXISTS(
		SELECT 1 FROM work_item_estimation_changes e WHERE e.work_item_id=work_items.id)
		FROM work_items WHERE status NOT IN ('complete','cancelled','archived','source_released') ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkDemand
	hasSourceWork := false
	for rows.Next() {
		var item WorkDemand
		if err := rows.Scan(&item.ID, &item.Title, &item.Remaining, &item.SourceManaged, &item.Known); err != nil {
			return nil, err
		}
		hasSourceWork = hasSourceWork || item.SourceManaged
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if hasSourceWork {
		reservations, err := sourceReservations(ctx, tx)
		if err != nil {
			return nil, fmt.Errorf("read source reservations for forecast: %w", err)
		}
		for i := range out {
			if out[i].SourceManaged {
				out[i].CurrentSourceAllocation = reservations[out[i].ID]
			}
		}
	}
	return out, nil
}

// sourceReservations maps work held by a retired source reservation
// (status source_managed) to its current booked block.
func sourceReservations(ctx context.Context, tx *sql.Tx) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT a.work_item_id,a.id FROM calendar_allocations a JOIN work_items w ON w.id=a.work_item_id
		WHERE w.status='source_managed' AND a.state='accepted' ORDER BY a.local_date,a.start_minutes,a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var work, allocation string
		if err := rows.Scan(&work, &allocation); err != nil {
			return nil, err
		}
		if _, seen := out[work]; !seen {
			out[work] = allocation
		}
	}
	return out, rows.Err()
}

func readCommitments(ctx context.Context, tx *sql.Tx) ([]CommitmentInput, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,result,promised_boundary FROM commitments WHERE state IN ('proposed','active') ORDER BY promised_boundary,id`)
	if err != nil {
		return nil, fmt.Errorf("read commitments: %w", err)
	}
	defer rows.Close()
	var commitments []CommitmentInput
	for rows.Next() {
		var x CommitmentInput
		if err := rows.Scan(&x.ID, &x.Result, &x.PromisedBoundary); err != nil {
			return nil, fmt.Errorf("scan commitment: %w", err)
		}
		commitments = append(commitments, x)
	}
	return commitments, rows.Err()
}

func (s *service) List(ctx context.Context, limit int) ([]SnapshotSummary, error) {
	if limit == 0 {
		limit = 8
	}
	if limit < 1 || limit > 20 {
		return nil, ErrInvalidInput{"limit must be between 1 and 20"}
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.id,s.generated_at,s.input_fingerprint,s.horizon_start,s.horizon_end,
		       s.central_finish,s.cautious_finish,s.result_state,s.risk_state,s.explanation,
		       COALESCE(c.previous_snapshot_id,''),COALESCE(c.explanation,'')
		FROM forecast_snapshots s
		LEFT JOIN forecast_change_records c ON c.snapshot_id=s.id
		WHERE s.subject=?
		ORDER BY s.created_at DESC
		LIMIT ?`, "workspace", limit)
	if err != nil {
		return nil, fmt.Errorf("list forecast snapshots: %w", err)
	}
	defer rows.Close()
	items := make([]SnapshotSummary, 0, limit)
	for rows.Next() {
		var x SnapshotSummary
		if err := rows.Scan(&x.ID, &x.GeneratedAt, &x.InputFingerprint, &x.HorizonStart, &x.HorizonEnd, &x.CentralFinish, &x.CautiousFinish, &x.ResultState, &x.RiskState, &x.Explanation, &x.PreviousSnapshotID, &x.ChangeExplanation); err != nil {
			return nil, fmt.Errorf("scan forecast snapshot: %w", err)
		}
		items = append(items, x)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read forecast snapshots: %w", err)
	}
	return items, nil
}

type storedSnapshot struct {
	ID, Central, Cautious, State, Risk string
	Known, Covered, Free               sql.NullInt64
	Freshness                          sql.NullString
}

func (s *service) persist(ctx context.Context, db database.SQLExecutor, x Forecast) (Forecast, error) {
	const subject = "workspace"
	err := db.QueryRowContext(ctx, `SELECT s.id,COALESCE(c.previous_snapshot_id,''),COALESCE(c.explanation,'')
		FROM forecast_snapshots s LEFT JOIN forecast_change_records c ON c.snapshot_id=s.id
		WHERE s.subject=? AND s.input_fingerprint=?`, subject, x.InputFingerprint).Scan(&x.SnapshotID, &x.PreviousSnapshotID, &x.ChangeExplanation)
	if err == nil {
		return x, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Forecast{}, fmt.Errorf("read forecast snapshot: %w", err)
	}
	var previous storedSnapshot
	previousErr := db.QueryRowContext(ctx, `SELECT s.id,s.central_finish,s.cautious_finish,s.result_state,s.risk_state,
		a.known_work_minutes,a.covered_work_minutes,a.available_minutes,a.provider_freshness
		FROM forecast_snapshots s LEFT JOIN forecast_snapshot_accounting a ON a.snapshot_id=s.id
		WHERE s.subject=? AND s.horizon_start=? AND s.horizon_end=? ORDER BY s.created_at DESC,s.rowid DESC LIMIT 1`,
		subject, x.HorizonStart, x.HorizonEnd).Scan(&previous.ID, &previous.Central, &previous.Cautious, &previous.State, &previous.Risk, &previous.Known, &previous.Covered, &previous.Free, &previous.Freshness)
	if previousErr != nil && !errors.Is(previousErr, sql.ErrNoRows) {
		return Forecast{}, fmt.Errorf("read previous forecast snapshot: %w", previousErr)
	}
	now := s.clock.Now().UTC().Format(time.RFC3339Nano)
	id := s.id()
	if _, err := db.ExecContext(ctx, `INSERT INTO forecast_snapshots (id,subject,input_fingerprint,generated_at,horizon_start,horizon_end,central_finish,cautious_finish,result_state,risk_state,explanation,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, id, subject, x.InputFingerprint, x.GeneratedAt, x.HorizonStart, x.HorizonEnd, x.CentralFinish, x.CautiousFinish, x.ResultState, x.RiskState, x.Explanation, now); err != nil {
		return Forecast{}, fmt.Errorf("store forecast snapshot: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO forecast_snapshot_accounting VALUES(?,?,?,?,?)`, id, x.KnownWorkMinutes, x.CoveredWorkMinutes, x.AvailableMinutes, x.Freshness); err != nil {
		return Forecast{}, fmt.Errorf("store forecast accounting: %w", err)
	}
	x.SnapshotID = id
	if previousErr == nil {
		x.PreviousSnapshotID = previous.ID
		x.ChangeExplanation = explainChange(previous, x)
		if _, err := db.ExecContext(ctx, `INSERT INTO forecast_change_records (id,subject,previous_snapshot_id,snapshot_id,explanation,created_at) VALUES (?,?,?,?,?,?)`, s.id(), subject, previous.ID, id, x.ChangeExplanation, now); err != nil {
			return Forecast{}, fmt.Errorf("store forecast change: %w", err)
		}
	}
	return x, nil
}

func explainChange(previous storedSnapshot, current Forecast) string {
	var changes []string
	compare := func(label string, previous sql.NullInt64, now int64) {
		if previous.Valid && previous.Int64 != now {
			changes = append(changes, fmt.Sprintf("%s changed from %d to %d minutes.", label, previous.Int64, now))
		}
	}
	compare("Known remaining effort", previous.Known, current.KnownWorkMinutes)
	compare("Work covered by the accepted plan", previous.Covered, current.CoveredWorkMinutes)
	compare("Free capacity", previous.Free, current.AvailableMinutes)
	if previous.Freshness.Valid && previous.Freshness.String != current.Freshness {
		changes = append(changes, fmt.Sprintf("Calendar coverage changed to %s.", strings.ReplaceAll(current.Freshness, "_", " ")))
	}
	if current.BlockedWorkCount > 0 {
		changes = append(changes, fmt.Sprintf("%d work item(s) have unresolved dependency releases.", current.BlockedWorkCount))
	}
	if previous.Central != current.CentralFinish || previous.Cautious != current.CautiousFinish || previous.State != current.ResultState || previous.Risk != current.RiskState {
		changes = append(changes, fmt.Sprintf("Central finish moved from %s to %s. Cautious finish moved from %s to %s.", value(previous.Central), value(current.CentralFinish), value(previous.Cautious), value(current.CautiousFinish)))
	}
	return strings.Join(changes, " ")
}

func value(v string) string {
	if v == "" {
		return "not available"
	}
	return v
}
