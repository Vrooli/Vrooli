package calendar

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
)

const eventColumns = `id,title,subject,notes,availability,timezone,all_day,start_date,end_date_exclusive,start_at,end_at,provider,provider_calendar_id,provider_event_id,occurrence_id,revision,created_at,updated_at,location`

const eventCancellation = `EXISTS(SELECT 1 FROM calendar_event_cancellations x WHERE x.event_id=e.id)`
const eventSelectColumns = eventColumns + "," + eventCancellation + `,COALESCE(
  (SELECT origin_json FROM calendar_event_meal_origins source WHERE source.event_id=e.id), ''),
  COALESCE((SELECT event_kind FROM calendar_event_nutrition_origins nutrition WHERE nutrition.event_id=e.id), ''),
  COALESCE((SELECT origin_json FROM calendar_event_nutrition_origins nutrition WHERE nutrition.event_id=e.id), '')`

type eventScanner interface{ Scan(...any) error }

func (r *sqliteRepository) ListEvents(ctx context.Context, start, end string) ([]Event, error) {
	owner := eventOwnerSubject(ctx)
	if owner == "" {
		return []Event{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+eventSelectColumns+` FROM calendar_events e JOIN calendar_event_owners o ON o.event_id=e.id WHERE o.owner_subject=? AND e.range_start<=? AND e.range_end>? AND NOT `+eventCancellation+` ORDER BY e.range_start,e.id`, owner, end, start)
	if err != nil {
		return nil, fmt.Errorf("list calendar events: %w", err)
	}
	defer rows.Close()
	var result []Event
	for rows.Next() {
		e, scanErr := scanEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result = append(result, e)
	}
	return result, rows.Err()
}

func (r *sqliteRepository) GetEvent(ctx context.Context, id string) (Event, error) {
	owner := eventOwnerSubject(ctx)
	if owner == "" {
		return Event{}, ErrEventNotFound{ID: id}
	}
	e, err := scanEvent(r.db.QueryRowContext(ctx, `SELECT `+eventSelectColumns+` FROM calendar_events e JOIN calendar_event_owners o ON o.event_id=e.id WHERE e.id=? AND o.owner_subject=?`, id, owner))
	if errors.Is(err, sql.ErrNoRows) {
		return Event{}, ErrEventNotFound{ID: id}
	}
	if err != nil {
		return Event{}, fmt.Errorf("read calendar event: %w", err)
	}
	return e, nil
}

func (r *sqliteRepository) GetEventByIdempotencyKey(ctx context.Context, key string) (Event, error) {
	owner := eventOwnerSubject(ctx)
	if owner == "" {
		return Event{}, ErrEventOwnerRequired{}
	}
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT c.event_id FROM calendar_event_commands c JOIN calendar_event_owners o ON o.event_id=c.event_id WHERE c.idempotency_key=? AND o.owner_subject=?`, StoredEventCommandKey(owner, key), owner).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Event{}, ErrEventNotFound{ID: "idempotency key " + key}
	}
	if err != nil {
		return Event{}, fmt.Errorf("lookup event idempotency key: %w", err)
	}
	return r.GetEvent(ctx, id)
}

func (r *sqliteRepository) CreateEvent(ctx context.Context, in CreateEventInput) (Event, error) {
	owner := eventOwnerSubject(ctx)
	if owner == "" {
		return Event{}, ErrEventOwnerRequired{}
	}
	normalizeEventKind(&in.Event)
	if in.MealOrigin != nil {
		if err := validateMealOrigin(*in.MealOrigin, in.IdempotencyKey, in.AllDay); err != nil {
			return Event{}, err
		}
	}
	in.IdempotencyKey = StoredEventCommandKey(owner, in.IdempotencyKey)
	if err := validateEvent(in.Event); err != nil {
		return Event{}, err
	}
	beginner, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return Event{}, fmt.Errorf("calendar storage does not support transactional event creation")
	}
	tx, err := beginner.BeginTx(ctx, nil)
	if err != nil {
		return Event{}, fmt.Errorf("begin create event: %w", err)
	}
	fail := func(cause error) (Event, error) { return Event{}, rollbackCalendarWrite(tx, cause) }
	fingerprint, err := eventFingerprint(in.Event)
	if err != nil {
		return fail(err)
	}
	var priorFingerprint, priorID string
	err = tx.QueryRowContext(ctx, `SELECT fingerprint,event_id FROM calendar_event_commands WHERE idempotency_key=?`, in.IdempotencyKey).Scan(&priorFingerprint, &priorID)
	if err == nil {
		var priorOwner string
		ownerErr := tx.QueryRowContext(ctx, `SELECT owner_subject FROM calendar_event_owners WHERE event_id=?`, priorID).Scan(&priorOwner)
		if ownerErr != nil || priorOwner != owner {
			return fail(ErrEventIdempotencyConflict{Key: in.IdempotencyKey})
		}
		if priorFingerprint != fingerprint {
			return fail(ErrEventIdempotencyConflict{Key: in.IdempotencyKey})
		}
		prior, loadErr := scanEvent(tx.QueryRowContext(ctx, `SELECT `+eventSelectColumns+` FROM calendar_events e WHERE e.id=?`, priorID))
		if loadErr != nil {
			return fail(fmt.Errorf("read idempotent calendar event: %w", loadErr))
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return Event{}, fmt.Errorf("commit idempotent create event: %w", commitErr)
		}
		return prior, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fail(fmt.Errorf("read event idempotency key: %w", err))
	}
	e := in.Event
	e.Canceled = false
	if e.ProviderEventID != "" {
		var existingID string
		var existingOwner string
		identityErr := tx.QueryRowContext(ctx, `SELECT e.id,COALESCE(o.owner_subject,'') FROM calendar_events e LEFT JOIN calendar_event_owners o ON o.event_id=e.id WHERE e.provider=? AND e.provider_calendar_id=? AND e.provider_event_id=? AND e.occurrence_id=?`, e.Provider, e.ProviderCalendarID, e.ProviderEventID, e.OccurrenceID).Scan(&existingID, &existingOwner)
		if identityErr == nil {
			if existingOwner != owner {
				return fail(ErrEventIdentityConflict{Provider: e.Provider, CalendarID: e.ProviderCalendarID, EventID: e.ProviderEventID, OccurrenceID: e.OccurrenceID})
			}
			existing, readErr := scanEvent(tx.QueryRowContext(ctx, `SELECT `+eventSelectColumns+` FROM calendar_events e WHERE e.id=?`, existingID))
			if readErr != nil {
				return fail(fmt.Errorf("read existing provider event identity: %w", readErr))
			}
			existingFingerprint, _ := eventFingerprint(existing)
			if existingFingerprint != fingerprint {
				return fail(ErrEventIdentityConflict{Provider: e.Provider, CalendarID: e.ProviderCalendarID, EventID: e.ProviderEventID, OccurrenceID: e.OccurrenceID})
			}
			now := r.clock.Now().UTC().Format(time.RFC3339Nano)
			if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_event_commands (idempotency_key,fingerprint,event_id,created_at) VALUES (?,?,?,?)`, in.IdempotencyKey, fingerprint, existingID, now); err != nil {
				return fail(fmt.Errorf("record provider identity retry: %w", err))
			}
			if err := tx.Commit(); err != nil {
				return Event{}, fmt.Errorf("commit provider identity retry: %w", err)
			}
			return existing, nil
		}
		if !errors.Is(identityErr, sql.ErrNoRows) {
			return fail(fmt.Errorf("lookup provider event identity: %w", identityErr))
		}
	}
	if e.ID == "" {
		e.ID = r.id()
	}
	now := r.clock.Now().UTC()
	e.Revision, e.CreatedAt, e.UpdatedAt = 1, now, now
	rangeStart, rangeEnd, err := eventRange(e)
	if err != nil {
		return fail(err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO calendar_events (`+eventColumns+`,range_start,range_end) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.ID, e.Title, e.Subject, e.Notes, e.Availability, e.Timezone, e.AllDay, e.StartDate, e.EndDateExclusive, e.StartAt, e.EndAt,
		e.Provider, e.ProviderCalendarID, e.ProviderEventID, e.OccurrenceID, e.Revision, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), e.Location, rangeStart, rangeEnd); err != nil {
		return fail(fmt.Errorf("insert calendar event: %w", err))
	}
	if e.MealOrigin != nil {
		raw, err := json.Marshal(e.MealOrigin)
		if err != nil {
			return fail(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_event_meal_origins(event_id,origin_json) VALUES(?,?)`, e.ID, string(raw)); err != nil {
			return fail(fmt.Errorf("record meal origin: %w", err))
		}
	}
	if e.NutritionOrigin != nil {
		origin, _ := json.Marshal(e.NutritionOrigin)
		if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_event_nutrition_origins(event_id,event_kind,origin_json) VALUES(?,?,?)`, e.ID, e.NutritionOrigin.EventKind, string(origin)); err != nil {
			return fail(fmt.Errorf("record nutrition origin: %w", err))
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO calendar_event_owners (event_id,owner_subject) VALUES (?,?)`, e.ID, owner); err != nil {
		return fail(fmt.Errorf("record calendar event owner: %w", err))
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO calendar_event_commands (idempotency_key,fingerprint,event_id,created_at) VALUES (?,?,?,?)`, in.IdempotencyKey, fingerprint, e.ID, now.Format(time.RFC3339Nano)); err != nil {
		return fail(fmt.Errorf("record event idempotency key: %w", err))
	}
	if err := tx.Commit(); err != nil {
		return Event{}, fmt.Errorf("commit create event: %w", err)
	}
	return e, nil
}

func (r *sqliteRepository) UpdateEvent(ctx context.Context, in UpdateEventInput) (Event, error) {
	owner := eventOwnerSubject(ctx)
	if owner == "" {
		return Event{}, ErrEventNotFound{ID: in.ID}
	}
	if err := validateEvent(in.Event); err != nil {
		return Event{}, err
	}
	beginner, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return Event{}, fmt.Errorf("calendar storage does not support transactional event updates")
	}
	tx, err := beginner.BeginTx(ctx, nil)
	if err != nil {
		return Event{}, fmt.Errorf("begin update event: %w", err)
	}
	fail := func(cause error) (Event, error) { return Event{}, rollbackCalendarWrite(tx, cause) }
	current, err := scanEvent(tx.QueryRowContext(ctx, `SELECT `+eventSelectColumns+` FROM calendar_events e JOIN calendar_event_owners o ON o.event_id=e.id WHERE e.id=? AND o.owner_subject=?`, in.ID, owner))
	if errors.Is(err, sql.ErrNoRows) {
		return fail(ErrEventNotFound{ID: in.ID})
	}
	if err != nil {
		return fail(fmt.Errorf("read event before update: %w", err))
	}
	if current.Revision != in.ExpectedRevision {
		return fail(ErrEventRevisionConflict{Expected: in.ExpectedRevision, Current: current.Revision})
	}
	if in.Event.EventKind != "" && in.Event.EventKind != current.EventKind {
		return fail(ErrInvalidAllocation{"event_kind", "is immutable after event creation"})
	}
	e := in.Event
	e.ID, e.Revision, e.CreatedAt = current.ID, current.Revision+1, current.CreatedAt
	e.Canceled, e.MealOrigin, e.NutritionOrigin = current.Canceled, current.MealOrigin, current.NutritionOrigin
	e.EventKind = current.EventKind
	// Provider identity is immutable: edits change event content, not which
	// upstream occurrence this durable local row represents.
	e.Provider, e.ProviderCalendarID, e.ProviderEventID, e.OccurrenceID = current.Provider, current.ProviderCalendarID, current.ProviderEventID, current.OccurrenceID
	e.UpdatedAt = r.clock.Now().UTC()
	rangeStart, rangeEnd, err := eventRange(e)
	if err != nil {
		return fail(err)
	}
	result, err := tx.ExecContext(ctx, `UPDATE calendar_events SET title=?,subject=?,notes=?,location=?,availability=?,timezone=?,all_day=?,start_date=?,end_date_exclusive=?,start_at=?,end_at=?,range_start=?,range_end=?,revision=?,updated_at=? WHERE id=? AND revision=?`,
		e.Title, e.Subject, e.Notes, e.Location, e.Availability, e.Timezone, e.AllDay, e.StartDate, e.EndDateExclusive, e.StartAt, e.EndAt, rangeStart, rangeEnd, e.Revision, e.UpdatedAt.Format(time.RFC3339Nano), e.ID, in.ExpectedRevision)
	if err != nil {
		return fail(fmt.Errorf("update calendar event: %w", err))
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fail(fmt.Errorf("inspect calendar event update: %w", err))
	}
	if changed != 1 {
		latest, readErr := scanEvent(tx.QueryRowContext(ctx, `SELECT `+eventSelectColumns+` FROM calendar_events e JOIN calendar_event_owners o ON o.event_id=e.id WHERE e.id=? AND o.owner_subject=?`, in.ID, owner))
		if errors.Is(readErr, sql.ErrNoRows) {
			return fail(ErrEventNotFound{ID: in.ID})
		}
		if readErr != nil {
			return fail(readErr)
		}
		return fail(ErrEventRevisionConflict{Expected: in.ExpectedRevision, Current: latest.Revision})
	}
	if err := tx.Commit(); err != nil {
		return Event{}, fmt.Errorf("commit update event: %w", err)
	}
	return e, nil
}

func (r *sqliteRepository) SetEventCanceled(ctx context.Context, id string, expectedRevision int64, canceled bool) (event Event, err error) {
	owner := eventOwnerSubject(ctx)
	if owner == "" {
		return Event{}, ErrEventOwnerRequired{}
	}
	beginner, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return Event{}, fmt.Errorf("calendar storage does not support transactional cancellation")
	}
	tx, err := beginner.BeginTx(ctx, nil)
	if err != nil {
		return Event{}, err
	}
	defer func() { err = rollbackCalendarWrite(tx, err) }()

	current, err := scanEvent(tx.QueryRowContext(ctx, `SELECT `+eventSelectColumns+` FROM calendar_events e JOIN calendar_event_owners o ON o.event_id=e.id WHERE e.id=? AND o.owner_subject=?`, id, owner))
	if errors.Is(err, sql.ErrNoRows) {
		return Event{}, ErrEventNotFound{ID: id}
	}
	if err != nil {
		return Event{}, err
	}
	if current.Canceled == canceled {
		return current, nil
	}
	if current.Revision != expectedRevision {
		return Event{}, ErrEventRevisionConflict{Expected: expectedRevision, Current: current.Revision}
	}
	command := `DELETE FROM calendar_event_cancellations WHERE event_id=?`
	if canceled {
		command = `INSERT INTO calendar_event_cancellations(event_id) VALUES(?)`
	}
	if _, err := tx.ExecContext(ctx, command, id); err != nil {
		return Event{}, err
	}
	now := r.clock.Now().UTC()
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_events SET revision=revision+1,updated_at=? WHERE id=?`, now.Format(time.RFC3339Nano), id); err != nil {
		return Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return Event{}, err
	}
	current.Canceled, current.Revision, current.UpdatedAt = canceled, current.Revision+1, now
	return current, nil
}

func eventFingerprint(e Event) (string, error) {
	e.ID, e.Revision, e.Canceled = "", 0, false
	e.CreatedAt, e.UpdatedAt = time.Time{}, time.Time{}
	encoded, err := json.Marshal(e)
	if err != nil {
		return "", fmt.Errorf("encode event fingerprint: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func eventRange(e Event) (string, string, error) {
	if e.AllDay {
		return e.StartDate, e.EndDateExclusive, nil
	}
	location, err := time.LoadLocation(e.Timezone)
	if err != nil {
		return "", "", fmt.Errorf("load event timezone: %w", err)
	}
	start, _ := time.Parse(time.RFC3339Nano, e.StartAt)
	end, _ := time.Parse(time.RFC3339Nano, e.EndAt)
	localStart := start.In(location).Format("2006-01-02")
	lastIncludedDay := end.Add(-time.Nanosecond).In(location).Format("2006-01-02")
	exclusiveEnd, err := time.Parse("2006-01-02", lastIncludedDay)
	if err != nil {
		return "", "", err
	}
	return localStart, exclusiveEnd.AddDate(0, 0, 1).Format("2006-01-02"), nil
}

func scanEvent(row eventScanner) (Event, error) {
	var e Event
	var allDay, canceled int
	var created, updated, mealOrigin, nutritionOrigin string
	err := row.Scan(&e.ID, &e.Title, &e.Subject, &e.Notes, &e.Availability, &e.Timezone, &allDay,
		&e.StartDate, &e.EndDateExclusive, &e.StartAt, &e.EndAt, &e.Provider, &e.ProviderCalendarID,
		&e.ProviderEventID, &e.OccurrenceID, &e.Revision, &created, &updated, &e.Location, &canceled, &mealOrigin, &e.EventKind, &nutritionOrigin)
	if err != nil {
		return Event{}, err
	}
	e.AllDay, e.Canceled = allDay != 0, canceled != 0
	if mealOrigin != "" {
		if err := json.Unmarshal([]byte(mealOrigin), &e.MealOrigin); err != nil {
			return Event{}, fmt.Errorf("decode event meal origin: %w", err)
		}
	}
	if nutritionOrigin != "" {
		if err := json.Unmarshal([]byte(nutritionOrigin), &e.NutritionOrigin); err != nil {
			return Event{}, fmt.Errorf("decode nutrition origin: %w", err)
		}
	}
	normalizeEventKind(&e)
	e.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return Event{}, fmt.Errorf("parse event creation time: %w", err)
	}
	e.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	if err != nil {
		return Event{}, fmt.Errorf("parse event update time: %w", err)
	}
	return e, nil
}

// StoredEventCommandKey namespaces a linked source task's command for the
// verified calendar owner. Native calendar commands retain their on-disk key.
func StoredEventCommandKey(owner, key string) string {
	if !strings.HasPrefix(key, "nooch.") && !strings.HasPrefix(key, "nooch-owner.") && !strings.HasPrefix(key, "nutrition.v1.") {
		return key
	}
	encoded, _ := json.Marshal([2]string{owner, key})
	sum := sha256.Sum256(encoded)
	return "nooch-owner." + hex.EncodeToString(sum[:])
}
