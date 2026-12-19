package sourceintake

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/workspace"
)

var (
	ErrNotFound        = errors.New("source intent is unavailable")
	ErrConflict        = errors.New("the delivery key or source sequence already has a different payload")
	ErrStale           = errors.New("source constraints expired; update the observed revision before scheduling")
	ErrWithdrawn       = errors.New("this source occurrence was withdrawn")
	ErrPreview         = errors.New("source facts or schedule coverage changed; preview this placement again")
	ErrAccepted        = errors.New("release the existing reservation before accepting another one")
	ErrUnavailableSlot = errors.New("this time conflicts with the current plan or availability")
	ErrUnsupported     = errors.New("choose a registered scheduling source")
)

type sqlStore interface {
	database.SQLExecutor
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type Store struct {
	db    sqlStore
	clock schedule.Clock
}

func NewStore(db sqlStore, clock schedule.Clock) *Store {
	return &Store{db: db, clock: clock}
}

type Reservation struct {
	Placement
	Duration          int    `json:"durationMinutes"`
	SourceRevision    string `json:"sourceRevision"`
	ConstraintVersion string `json:"constraintVersion"`
	Timezone          string `json:"timezone"`
}

type Entry struct {
	ID                 string       `json:"id"`
	Intent             Intent       `json:"intent"`
	WorkItemID         string       `json:"workItemId"`
	AllocationID       string       `json:"allocationId,omitempty"`
	AllocationRevision int64        `json:"allocationRevision,omitempty"`
	AppliedSequence    int64        `json:"appliedSequence,omitempty"`
	Reservation        *Reservation `json:"reservation,omitempty"`
	State              string       `json:"state"`
	// OpenURL is the absolute address of the intent's owner route for the
	// browser asking, or "" (see OwnerLinks).
	OpenURL string `json:"openUrl"`
}

const entrySelect = `SELECT i.id,i.intent_json,i.work_item_id,i.allocation_id,COALESCE(p.source_sequence,0),
	CASE WHEN i.allocation_id='' THEN 0 ELSE COALESCE(d.revision,1) END,
	COALESCE(a.local_date,''),COALESCE(a.start_minutes,0),COALESCE(a.duration_minutes,0),
	COALESCE(p.source_revision,''),COALESCE(p.constraint_version,''),COALESCE(p.timezone,'')
	FROM scheduling_source_intents i
	LEFT JOIN calendar_allocation_details d ON d.allocation_id=i.allocation_id
	LEFT JOIN calendar_allocations a ON a.id=i.allocation_id
	LEFT JOIN scheduling_source_reservations p ON p.allocation_id=i.allocation_id `

func (s *Store) List(ctx context.Context, source string) ([]Entry, error) {
	if _, known := capabilityFor(source); !known {
		return nil, ErrUnsupported
	}
	rows, err := s.db.QueryContext(ctx, entrySelect+`WHERE i.source_id=? ORDER BY i.updated_at DESC,i.id LIMIT 200`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	now := s.clock.Now()
	for rows.Next() {
		entry, err := readEntry(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

// ListAll returns the intents of every registered source, newest first. It
// backs cross-source read models such as the Inbox.
func (s *Store) ListAll(ctx context.Context) ([]Entry, error) {
	sources := Capabilities()
	ids := make([]any, 0, len(sources))
	for _, capability := range sources {
		ids = append(ids, capability.ID)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	rows, err := s.db.QueryContext(ctx, entrySelect+`WHERE i.source_id IN (`+placeholders+`) ORDER BY i.updated_at DESC,i.id LIMIT 1000`, ids...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	now := s.clock.Now()
	for rows.Next() {
		entry, err := readEntry(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

// DisplayName is the registered display name of a source, or its id.
func DisplayName(source string) string {
	if capability, ok := capabilityFor(source); ok {
		return capability.DisplayName
	}
	return source
}

func (s *Store) Get(ctx context.Context, source, id string) (Entry, error) {
	if _, known := capabilityFor(source); !known {
		return Entry{}, ErrUnsupported
	}
	return readEntry(s.db.QueryRowContext(ctx, entrySelect+`WHERE i.source_id=? AND i.id=?`, source, id), s.clock.Now())
}

func readEntry(row interface{ Scan(...any) error }, now time.Time) (Entry, error) {
	var e Entry
	var payload string
	var reservation Reservation
	err := row.Scan(&e.ID, &payload, &e.WorkItemID, &e.AllocationID, &e.AppliedSequence, &e.AllocationRevision,
		&reservation.Date, &reservation.Start, &reservation.Duration, &reservation.SourceRevision, &reservation.ConstraintVersion, &reservation.Timezone)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, err
	}
	if err := json.Unmarshal([]byte(payload), &e.Intent); err != nil {
		return e, err
	}
	if e.AllocationID != "" {
		e.Reservation = &reservation
		e.State = "scheduled"
		if e.Intent.Removed || e.AppliedSequence != e.Intent.Source.Sequence || !now.Before(e.Intent.Constraints.ValidUntil) {
			e.State = "needs_review"
		}
	} else {
		switch {
		case e.Intent.Removed:
			e.State = "withdrawn"
		case !now.Before(e.Intent.Constraints.ValidUntil):
			e.State = "stale"
		case e.Intent.Kind == "marker":
			e.State = "marker"
		case e.Intent.Source.AppID == ContentDeskSource && e.Intent.PlannerEstimateMinutes != nil:
			e.State = "ready"
		default:
			e.State = "pending"
		}
	}
	return e, nil
}

func (s *Store) load(ctx context.Context, tx *sql.Tx, id string) (Entry, error) {
	return readEntry(tx.QueryRowContext(ctx, entrySelect+`WHERE i.id=?`, id), s.clock.Now())
}

func (s *Store) Deliver(ctx context.Context, delivery Delivery) (Entry, error) {
	now := s.clock.Now().UTC()
	if err := ValidateDelivery(delivery, now); err != nil {
		return Entry{}, err
	}
	src := delivery.Intent.Source
	if isActivity(src) {
		return s.deliverActivity(ctx, delivery, now)
	}
	raw, err := deliveryPayload(delivery.Intent)
	if err != nil {
		return Entry{}, err
	}
	fingerprint := hash(raw)
	tx, err := calendar.SourceScheduleWrite(ctx, s.db)
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback()
	var prior string
	err = tx.QueryRowContext(ctx, `SELECT fingerprint FROM scheduling_source_deliveries WHERE source_id=? AND command_key=?`, src.AppID, delivery.CommandKey).Scan(&prior)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Entry{}, err
	}
	existing, err := readEntry(tx.QueryRowContext(ctx, entrySelect+
		`WHERE i.source_id=? AND i.object_type=? AND i.object_id=? AND i.occurrence_key=?`,
		src.AppID, src.ObjectType, src.ObjectID, src.OccurrenceKey), now)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Entry{}, err
	}
	if prior != "" && prior != fingerprint {
		matches, err := legacyDeliveryMatches(prior, delivery.Intent, existing)
		if err != nil {
			return Entry{}, err
		}
		if !matches {
			return Entry{}, ErrConflict
		}
	}
	if existing.ID == "" {
		existing.ID = uuid.NewString()
		if _, err := tx.ExecContext(ctx, `INSERT INTO scheduling_source_intents
			(id,source_id,object_type,object_id,occurrence_key,intent_json,work_item_id,updated_at)
			VALUES(?,?,?,?,?,?,?,?)`, existing.ID, src.AppID, src.ObjectType, src.ObjectID, src.OccurrenceKey,
			string(raw), uuid.NewString(), now.Format(time.RFC3339Nano)); err != nil {
			return Entry{}, err
		}
	} else {
		old := existing.Intent
		switch {
		case src.Sequence == old.Source.Sequence:
			previous, err := deliveryPayload(old)
			if err != nil {
				return Entry{}, err
			}
			if hash(previous) != fingerprint {
				return Entry{}, ErrConflict
			}
		case src.Sequence > old.Source.Sequence && !old.Removed:
			if _, err := tx.ExecContext(ctx, `UPDATE scheduling_source_intents SET intent_json=?,updated_at=? WHERE id=?`,
				string(raw), now.Format(time.RFC3339Nano), existing.ID); err != nil {
				return Entry{}, err
			}
		}
	}
	if prior == "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO scheduling_source_deliveries(source_id,command_key,fingerprint) VALUES(?,?,?)`,
			src.AppID, delivery.CommandKey, fingerprint); err != nil {
			return Entry{}, err
		}
	}
	out, err := s.load(ctx, tx, existing.ID)
	if err != nil {
		return Entry{}, err
	}
	return out, tx.Commit()
}

func (s *Store) DeliverContentDesk(ctx context.Context, item ContentDeskWorkIntent, commandKey string) (Entry, error) {
	delivery, err := MapContentDeskIntent(item, commandKey, s.clock.Now())
	if err != nil {
		return Entry{}, err
	}
	return s.Deliver(ctx, delivery)
}

func deliveryPayload(intent Intent) ([]byte, error) {
	// Planner-owned estimates are stored locally but are not part of the
	// immutable source-observation fingerprint.
	intent.PlannerEstimateMinutes = nil
	if intent.usesPlannerTimezone() {
		timing := *intent.Timing
		timing.Zone = ""
		intent.Timing = &timing
	}
	return json.Marshal(intent)
}

func legacyDeliveryMatches(prior string, intent Intent, existing Entry) (bool, error) {
	if !intent.usesPlannerTimezone() {
		return false, nil
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return false, err
	}
	if hash(raw) == prior {
		return true, nil
	}
	// An older client included its browser timezone in the receipt. A
	// changed or omitted timezone can resume that receipt only while its
	// exact revision is available for the canonical comparison in Deliver.
	if existing.ID == "" || existing.Intent.Source.Sequence != intent.Source.Sequence {
		return false, nil
	}
	previous, err := json.Marshal(existing.Intent)
	return err == nil && hash(previous) == prior, err
}

type Preview struct {
	Placement
	Duration int    `json:"durationMinutes"`
	Digest   string `json:"digest"`
	timezone string
}

type PlannerEstimate struct {
	Minutes    int    `json:"minutes"`
	CommandKey string `json:"idempotencyKey"`
}

// SetPlannerEstimate records a human-supplied Planner estimate independently
// from the approved Content Desk source facts. It never changes source revision.
func (s *Store) SetPlannerEstimate(ctx context.Context, id string, request PlannerEstimate) (Entry, error) {
	if request.Minutes < 1 || request.Minutes > 480 {
		return Entry{}, Invalid{"Planner estimate must be between 1 and 480 minutes"}
	}
	return s.writePlannerEstimate(ctx, id, "planner_estimate", request.CommandKey, request, &request.Minutes)
}

// RestorePlannerEstimate puts back the Planner estimate an undone command
// replaced; previous is nil when there was none.
func (s *Store) RestorePlannerEstimate(ctx context.Context, id string, previous *int, commandKey string) (Entry, error) {
	if previous != nil && (*previous < 1 || *previous > 480) {
		return Entry{}, Invalid{"Planner estimate must be between 1 and 480 minutes"}
	}
	return s.writePlannerEstimate(ctx, id, "planner_estimate_restore", commandKey, previous, previous)
}

// AcceptsPlannerEstimate reports whether the owner may say how long this
// request takes: open Content Desk work of unknown effort that holds no time.
func (e Entry) AcceptsPlannerEstimate() bool { return e.plannerEstimateRefusal() == nil }

func (e Entry) plannerEstimateRefusal() error {
	switch {
	case e.Intent.Source.AppID != ContentDeskSource || e.Intent.Source.ObjectType != ContentDeskObjectType:
		return ErrUnsupported
	case e.Intent.Removed || e.Intent.OwnerStatus != "open":
		return ErrWithdrawn
	case e.AllocationID != "":
		return ErrAccepted
	case e.Intent.Effort == nil || e.Intent.Effort.Remaining.Central != nil:
		return Invalid{"Content Desk effort must remain unknown; enter a separate Planner estimate only when needed"}
	}
	return nil
}

func (s *Store) writePlannerEstimate(ctx context.Context, id, operation, commandKey string, input any, minutes *int) (Entry, error) {
	return s.command(ctx, id, operation, commandKey, input, func(tx *sql.Tx, e Entry) error {
		if err := e.plannerEstimateRefusal(); err != nil {
			return err
		}
		e.Intent.PlannerEstimateMinutes = minutes
		payload, err := json.Marshal(e.Intent)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE scheduling_source_intents SET intent_json=?,updated_at=? WHERE id=?`,
			string(payload), s.clock.Now().UTC().Format(time.RFC3339Nano), e.ID)
		return err
	})
}

func (s *Store) Preview(ctx context.Context, owner, id string, at Placement) (Preview, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Preview{}, err
	}
	defer tx.Rollback()
	e, err := s.load(ctx, tx, id)
	if err != nil {
		return Preview{}, err
	}
	return s.preview(ctx, tx, owner, e, at)
}

func (s *Store) preview(ctx context.Context, tx *sql.Tx, owner string, e Entry, at Placement) (Preview, error) {
	if e.Intent.Removed {
		return Preview{}, ErrWithdrawn
	}
	if e.AllocationID != "" {
		return Preview{}, ErrAccepted
	}
	var location *time.Location
	var err error
	if e.Intent.usesPlannerTimezone() {
		location, err = workspace.ReadCurrentTimezone(ctx, tx)
	} else {
		location, err = time.LoadLocation(e.Intent.Timing.Zone)
	}
	if err != nil {
		return Preview{}, err
	}
	_, duration, err := e.Intent.validatePlacement(at, s.clock.Now(), location)
	if err != nil {
		return Preview{}, err
	}
	slot, err := calendar.PreviewSourceSlot(ctx, tx, s.clock, calendar.Allocation{
		WorkItemID: e.WorkItemID, LocalDate: at.Date, StartMinutes: at.Start, DurationMinutes: duration,
	})
	var occupied calendar.ErrAllocationConflict
	if errors.As(err, &occupied) {
		return Preview{}, ErrUnavailableSlot
	}
	if err != nil {
		return Preview{}, err
	}
	if slot.Timezone != location.String() {
		return Preview{}, Invalid{"the source timezone must match the current Planner timezone for this review"}
	}
	fingerprint := fmt.Sprintf("%s\x00%s\x00%d\x00%s\x00%s\x00%s\x00%s\x00%d\x00%d",
		owner, e.ID, e.Intent.Source.Sequence, e.Intent.Source.SourceRevision, e.Intent.Constraints.Version, slot.Digest, at.Date, at.Start, duration)
	return Preview{Placement: at, Duration: duration, Digest: hash([]byte(fingerprint)), timezone: slot.Timezone}, nil
}

type Apply struct {
	Placement
	CommandKey string `json:"idempotencyKey"`
	Digest     string `json:"digest"`
}

type Release struct {
	CommandKey         string `json:"idempotencyKey"`
	AllocationRevision int64  `json:"allocationRevision"`
}

func (s *Store) Apply(ctx context.Context, owner, id string, request Apply) (Entry, error) {
	if len(request.Digest) != 64 {
		return Entry{}, ErrPreview
	}
	return s.command(ctx, id, "apply", request.CommandKey, request, func(tx *sql.Tx, e Entry) error {
		preview, err := s.preview(ctx, tx, owner, e, request.Placement)
		if err != nil {
			if errors.Is(err, ErrUnavailableSlot) {
				return ErrPreview
			}
			return err
		}
		if preview.Digest != request.Digest {
			return ErrPreview
		}
		now := s.clock.Now().UTC().Format(time.RFC3339Nano)
		capability, ok := capabilityFor(e.Intent.Source.AppID)
		if !ok {
			return ErrUnsupported
		}
		initial := preview.Duration
		if e.Intent.Effort != nil && e.Intent.Effort.Original != nil {
			initial = *e.Intent.Effort.Original
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,status,source_label,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET title=excluded.title,remaining_minutes=excluded.remaining_minutes,
			status=excluded.status,updated_at=excluded.updated_at`, e.WorkItemID, e.Intent.Title, preview.Duration, initial,
			calendar.SourceManagedWorkStatus, capability.DisplayName, now, now); err != nil {
			return err
		}
		accepted, err := calendar.AcceptSourceSlot(ctx, tx, s.clock, calendar.Allocation{
			WorkItemID: e.WorkItemID, LocalDate: preview.Date, StartMinutes: preview.Start, DurationMinutes: preview.Duration,
		})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO scheduling_source_reservations
			(allocation_id,intent_id,source_sequence,source_revision,constraint_version,timezone) VALUES(?,?,?,?,?,?)`,
			accepted.ID, e.ID, e.Intent.Source.Sequence, e.Intent.Source.SourceRevision, e.Intent.Constraints.Version, preview.timezone); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE scheduling_source_intents SET allocation_id=?,updated_at=? WHERE id=?`,
			accepted.ID, now, e.ID)
		return err
	})
}

func (s *Store) Release(ctx context.Context, id string, request Release) (Entry, error) {
	if request.AllocationRevision < 1 {
		return Entry{}, Invalid{"use the currently visible allocation revision"}
	}
	return s.command(ctx, id, "release", request.CommandKey, request, func(tx *sql.Tx, e Entry) error {
		if e.AllocationID == "" {
			return ErrNotFound
		}
		if _, err := calendar.ReleaseSourceSlot(ctx, tx, e.AllocationID, request.AllocationRevision); err != nil {
			return err
		}
		now := s.clock.Now().UTC().Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(ctx, `UPDATE work_items SET status=?,updated_at=? WHERE id=?`, calendar.SourceReleasedWorkStatus, now, e.WorkItemID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE scheduling_source_intents SET allocation_id='',updated_at=? WHERE id=?`, now, e.ID)
		return err
	})
}

func (s *Store) command(ctx context.Context, id, operation, key string, input any, apply func(*sql.Tx, Entry) error) (Entry, error) {
	if !identifier.MatchString(key) {
		return Entry{}, Invalid{"use a bounded idempotency key"}
	}
	body, err := json.Marshal(input)
	if err != nil {
		return Entry{}, err
	}
	fingerprint := hash(append([]byte(operation+"\x00"), body...))
	tx, err := calendar.SourceScheduleWrite(ctx, s.db)
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback()
	e, err := s.load(ctx, tx, id)
	if err != nil {
		return Entry{}, err
	}
	var prior string
	err = tx.QueryRowContext(ctx, `SELECT fingerprint FROM scheduling_source_commands WHERE intent_id=? AND command_key=?`, id, key).Scan(&prior)
	if err == nil {
		if prior != fingerprint {
			return Entry{}, ErrConflict
		}
		return e, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Entry{}, err
	}
	if err := apply(tx, e); err != nil {
		return Entry{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO scheduling_source_commands(intent_id,command_key,fingerprint) VALUES(?,?,?)`,
		id, key, fingerprint); err != nil {
		return Entry{}, err
	}
	e, err = s.load(ctx, tx, id)
	if err != nil {
		return Entry{}, err
	}
	return e, tx.Commit()
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
