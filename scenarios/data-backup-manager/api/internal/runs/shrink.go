package runs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/failures"
)

// shrunkBelow is the share of the last good backup, as a divisor, below which a
// new one looks like a loss.
const shrunkBelow = 10

// backAbove is the share that it has to reach again. A little new data after a
// loss does not make up for it.
const backAbove = 2

// smallBelow is how large a database may be to be kept for databaseDays whatever
// its plan says: damage is often noticed only days later.
const smallBelow = 1 << 30

const databaseDays = 7

// keepsAll is more snapshots than a source ever gets.
const keepsAll = 1_000_000

// Size is how large the newest backup of a unit was that had something in it.
// Zero Bytes means there is none.
type Size struct {
	Bytes int64
	At    time.Time
	// Least is the size of the unit's smallest backup that was not empty.
	Least int64
}

// Shrunk is a unit whose backup suddenly became much smaller. The new ones are
// made, and nothing older is removed, until it has most of its size back or a person
// has looked at it.
type Shrunk struct {
	Unit
	Since       time.Time
	Before, Now int64
}

// sizeCheck is what a capture's size means for its backup.
type sizeCheck struct {
	// empty means that a snapshot would replace something by nothing.
	empty bool
	last  Size
	// shrunk is set while nothing older may be removed.
	shrunk *Shrunk
	// recovered means that an earlier loss is made good.
	recovered bool
	// small means that keeping a week of it costs little.
	small bool
}

func (s *service) checkSize(ctx context.Context, unit Unit, bytes int64) (sizeCheck, error) {
	last, err := s.deps.Repo.LastSize(ctx, unit)
	if err != nil {
		return sizeCheck{}, err
	}
	shrunk, err := s.deps.Repo.ShrunkUnits(ctx)
	if err != nil {
		return sizeCheck{}, err
	}
	now := Shrunk{Unit: unit, Since: s.deps.Clock.Now().UTC(), Before: last.Bytes, Now: bytes}
	known := false
	for _, earlier := range shrunk {
		if earlier.Unit == unit {
			known, now.Since, now.Before = true, earlier.Since, earlier.Before
		}
	}
	// What was small once stays so: with the day it passes the limit, its older
	// backups would go.
	check := sizeCheck{last: last, small: bytes < smallBelow || last.Least > 0 && last.Least < smallBelow}
	switch {
	case bytes == 0:
		check.empty = last.Bytes > 0
	case bytes < now.Before/shrunkBelow, known && bytes < now.Before/backAbove:
		check.shrunk = &now
	default:
		check.recovered = known
	}
	return check, nil
}

func emptyCause(last Size) failures.Cause {
	return failures.Cause{
		Code: failures.SourceEmpty, Category: failures.CategorySource, Scope: failures.ScopeTarget,
		Message: fmt.Sprintf("There is nothing in it any more. The last backup with something in it is of %s (%d bytes). No empty backup was made, because it would push that one out",
			last.At.Format("2 Jan 2006"), last.Bytes),
		NextAction: "look whether the app still keeps its data there, and restore it if it was lost",
	}
}

// keepingAll widens a plan's retention so that nothing is removed. A plan
// without numbers removes nothing anyway.
func (r retention) keepingAll() retention {
	if r.RetentionPolicy == (engine.RetentionPolicy{}) {
		return r
	}
	return retention{RetentionPolicy: engine.RetentionPolicy{KeepLatest: keepsAll}, wider: true}
}

// atLeastDays widens a plan's retention so that the last backup of each of the
// last days that had one stays. A plan without numbers removes nothing anyway.
func (r retention) atLeastDays(days int) retention {
	if r.RetentionPolicy == (engine.RetentionPolicy{}) {
		return r
	}
	r.KeepDaily, r.wider = max(r.KeepDaily, days), true
	return r
}

func (s *service) ListShrunk(ctx context.Context) ([]Shrunk, error) {
	return s.deps.Repo.ShrunkUnits(ctx)
}

func (s *sqliteRepository) LastSize(ctx context.Context, unit Unit) (Size, error) {
	var size Size
	var at string
	err := s.db.QueryRowContext(ctx,
		`SELECT bytes, started_at, MIN(bytes) OVER () FROM run_outcomes WHERE target_id = ? AND destination_id = ? AND status = ? AND bytes > 0 ORDER BY started_at DESC LIMIT 1`,
		unit.TargetID, unit.DestinationID, string(OutcomeSucceeded)).Scan(&size.Bytes, &at, &size.Least)
	if errors.Is(err, sql.ErrNoRows) {
		return Size{}, nil
	}
	if err != nil {
		return Size{}, fmt.Errorf("read the size of the last backup: %w", err)
	}
	size.At, err = time.Parse(runTimeFormat, at)
	return size, err
}

func (s *sqliteRepository) ShrunkUnits(ctx context.Context) ([]Shrunk, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT target_id, destination_id, since, bytes_before, bytes_now FROM shrunk_units ORDER BY since, target_id, destination_id`)
	if err != nil {
		return nil, fmt.Errorf("read what became much smaller: %w", err)
	}
	defer rows.Close()
	var out []Shrunk
	for rows.Next() {
		var u Shrunk
		var since string
		if err := rows.Scan(&u.TargetID, &u.DestinationID, &since, &u.Before, &u.Now); err != nil {
			return nil, fmt.Errorf("read what became much smaller: %w", err)
		}
		if u.Since, err = time.Parse(runTimeFormat, since); err != nil {
			return nil, fmt.Errorf("read what became much smaller: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *sqliteRepository) SaveShrunk(ctx context.Context, u Shrunk) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO shrunk_units (target_id, destination_id, since, bytes_before, bytes_now) VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (target_id, destination_id) DO UPDATE SET bytes_now = excluded.bytes_now`,
		u.TargetID, u.DestinationID, u.Since.UTC().Format(runTimeFormat), u.Before, u.Now)
	if err != nil {
		return fmt.Errorf("remember that a backup became much smaller: %w", err)
	}
	return nil
}

func (s *sqliteRepository) ForgetShrunk(ctx context.Context, unit Unit) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM shrunk_units WHERE target_id = ? AND destination_id = ?`, unit.TargetID, unit.DestinationID); err != nil {
		return fmt.Errorf("forget that a backup became much smaller: %w", err)
	}
	return nil
}
