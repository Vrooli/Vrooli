package supplement

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
)

type Intake struct {
	ID                 string           `json:"id"`
	WorkspaceID        string           `json:"workspaceId"`
	Date               string           `json:"date"`
	ProductRevisionID  string           `json:"productRevisionId"`
	Quantity           decimalx.Decimal `json:"quantity"`
	Unit               string           `json:"unit"`
	ScheduleID         string           `json:"scheduleId,omitempty"`
	ScheduleRevision   int64            `json:"scheduleRevision,omitempty"`
	ScheduledLocalTime string           `json:"scheduledLocalTime,omitempty"`
	CorrectionOf       string           `json:"correctionOf,omitempty"`
	RecordedAt         time.Time        `json:"recordedAt"`
}

type intakeExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type IntakeRepository struct {
	db intakeExecutor
}

func NewIntakeRepository(db intakeExecutor) IntakeRepository {
	return IntakeRepository{db: db}
}

var ErrIntakeConflict = errors.New("supplement intake already recorded or corrected")

func CatalogPin(ref string) (string, int64, bool) {
	parts := strings.Split(ref, ":")
	if len(parts) != 3 || parts[0] != "catalog" || parts[1] == "" {
		return "", 0, false
	}
	revision, err := strconv.ParseInt(parts[2], 10, 64)
	return parts[1], revision, err == nil && revision > 0 && strconv.FormatInt(revision, 10) == parts[2]
}

func (item Intake) Validate() error {
	_, dateErr := time.Parse("2006-01-02", item.Date)
	if item.ID == "" || item.WorkspaceID == "" || dateErr != nil || item.ID == item.CorrectionOf {
		return ErrInvalid{"intake", "requires an identity and valid local date"}
	}
	if _, _, ok := CatalogPin(item.ProductRevisionID); !ok {
		return ErrInvalid{"product_revision_id", "requires a pinned catalog product"}
	}
	if sign, err := decimalx.Compare(item.Quantity, decimalx.KnownInt(0)); err != nil || sign <= 0 || strings.TrimSpace(item.Unit) == "" {
		return ErrInvalid{"quantity", "requires a positive actual product quantity and unit"}
	}
	if item.ScheduleID == "" {
		if item.ScheduleRevision != 0 || item.ScheduledLocalTime != "" {
			return ErrInvalid{"schedule_id", "an occurrence requires a pinned schedule"}
		}
	} else if item.ScheduleRevision <= 0 || item.ScheduledLocalTime != "" && !ValidLocalTime(item.ScheduledLocalTime) {
		return ErrInvalid{"schedule_revision", "an occurrence requires a valid schedule revision and local time"}
	}
	return nil
}

func (item Intake) MatchesSchedule(schedule Schedule) bool {
	date, err := time.Parse("2006-01-02", item.Date)
	return err == nil && item.ScheduleID == schedule.ID && item.ScheduleRevision == schedule.Revision &&
		item.ProductRevisionID == schedule.ProductRevisionID &&
		AppliesOn(schedule, date) && schedule.IncludesTime(item.ScheduledLocalTime)
}

func (item Intake) SameOrigin(other Intake) bool {
	return item.Date == other.Date && item.ProductRevisionID == other.ProductRevisionID &&
		item.ScheduleID == other.ScheduleID && item.ScheduleRevision == other.ScheduleRevision &&
		item.ScheduledLocalTime == other.ScheduledLocalTime
}

func RecordIntake(ctx context.Context, db database.SQLTxExecutor, clock schedule.Clock, item Intake) (Intake, error) {
	if err := item.Validate(); err != nil {
		return Intake{}, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Intake{}, err
	}
	defer tx.Rollback()
	saved, err := recordIntake(ctx, tx, clock, item)
	if err != nil {
		return Intake{}, err
	}
	if err := tx.Commit(); err != nil {
		return Intake{}, err
	}
	return saved, nil
}

func recordIntake(ctx context.Context, tx *sql.Tx, clock schedule.Clock, item Intake) (Intake, error) {
	r := NewIntakeRepository(tx)
	productID, revision, _ := CatalogPin(item.ProductRevisionID)
	product, err := catalog.NewSQLiteRepository(tx, clock).Get(ctx, productID, item.WorkspaceID, revision)
	var missingProduct catalog.ErrNotFound
	if errors.As(err, &missingProduct) || err == nil && strings.TrimSpace(product.ProductName) == "" {
		return Intake{}, ErrInvalid{"product_revision_id", "saved product label is unavailable"}
	}
	if err != nil {
		return Intake{}, err
	}
	if item.ScheduleID != "" {
		schedule, err := readRevision(ctx, tx, item.ScheduleID, item.WorkspaceID, item.ScheduleRevision)
		var missingSchedule ErrNotFound
		if errors.As(err, &missingSchedule) || err == nil && !item.MatchesSchedule(schedule) {
			return Intake{}, ErrInvalid{"schedule_id", "pinned schedule does not match this occurrence"}
		}
		if err != nil {
			return Intake{}, err
		}
	}
	if item.CorrectionOf != "" {
		prior, err := r.get(ctx, item.WorkspaceID, item.CorrectionOf)
		if errors.Is(err, sql.ErrNoRows) || err == nil && !item.SameOrigin(prior) {
			return Intake{}, ErrInvalid{"correction_of", "correction must preserve the original date, product label, and occurrence"}
		}
		if err != nil {
			return Intake{}, err
		}
	}
	item.RecordedAt = clock.Now().UTC()
	changed, err := insertIntake(ctx, r.db, item, " ON CONFLICT DO NOTHING")
	if err != nil {
		return Intake{}, err
	}
	if changed == 1 {
		return item, nil
	}
	prior, err := r.get(ctx, item.WorkspaceID, item.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return Intake{}, ErrIntakeConflict
	}
	if err != nil {
		return Intake{}, err
	}
	if !item.SameOrigin(prior) || item.Quantity.String() != prior.Quantity.String() || item.Unit != prior.Unit || item.CorrectionOf != prior.CorrectionOf {
		return Intake{}, ErrIntakeConflict
	}
	return prior, nil
}

const intakeColumns = `workspace_id,intake_id,local_date,product_revision_id,quantity,unit,schedule_id,schedule_revision,scheduled_local_time,correction_of,recorded_at`

func insertIntake(ctx context.Context, db intakeExecutor, item Intake, onConflict string) (int64, error) {
	result, err := db.ExecContext(ctx, `INSERT INTO supplement_intakes(`+intakeColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)`+onConflict,
		item.WorkspaceID, item.ID, item.Date, item.ProductRevisionID, item.Quantity.String(), item.Unit, item.ScheduleID, item.ScheduleRevision, item.ScheduledLocalTime, item.CorrectionOf, item.RecordedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, fmt.Errorf("insert supplement intake: %w", err)
	}
	return result.RowsAffected()
}

func (r IntakeRepository) get(ctx context.Context, workspaceID, id string) (Intake, error) {
	return scanIntake(r.db.QueryRowContext(ctx, `SELECT `+intakeColumns+` FROM supplement_intakes WHERE workspace_id=? AND intake_id=?`, workspaceID, id))
}

func (r IntakeRepository) List(ctx context.Context, workspaceID, from, to string) ([]Intake, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+intakeColumns+` FROM supplement_intakes WHERE workspace_id=? AND (?='' OR local_date>=?) AND (?='' OR local_date<=?) ORDER BY local_date,recorded_at,intake_id`, workspaceID, from, from, to, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Intake
	for rows.Next() {
		item, err := scanIntake(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func scanIntake(row interface{ Scan(...any) error }) (Intake, error) {
	var item Intake
	var quantity, recorded string
	if err := row.Scan(&item.WorkspaceID, &item.ID, &item.Date, &item.ProductRevisionID, &quantity, &item.Unit, &item.ScheduleID, &item.ScheduleRevision, &item.ScheduledLocalTime, &item.CorrectionOf, &recorded); err != nil {
		return Intake{}, err
	}
	var err error
	item.Quantity, err = decimalx.Parse(quantity)
	if err != nil {
		return Intake{}, err
	}
	item.RecordedAt, err = time.Parse(time.RFC3339Nano, recorded)
	return item, err
}

// RestoreIntakes installs a validated backup's complete supplemental intake history.
func RestoreIntakes(ctx context.Context, tx *sql.Tx, workspaceID string, items []Intake) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM supplement_intakes WHERE workspace_id=?`, workspaceID); err != nil {
		return err
	}
	for _, item := range items {
		item.WorkspaceID = workspaceID
		if _, err := insertIntake(ctx, tx, item, ""); err != nil {
			return err
		}
	}
	return nil
}
