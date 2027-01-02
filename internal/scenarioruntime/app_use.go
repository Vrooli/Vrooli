package scenarioruntime

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

// AppUseRetention is how long daily use is kept. The last time an app was open
// is a fact worth more than a week, so days outlive the week that is judged.
const AppUseRetention = 90 * 24 * time.Hour

const appUseDayLayout = "2006-01-02"

// AppUse is what was seen of one app during one local day, in seconds.
type AppUse struct {
	Scenario string
	Day      string
	// Watched: it ran and the supervisor looked. Open: somebody was connected.
	// Held: another app or a job needed it. BusyAlone: it worked with neither.
	// Unseen: it ran, but its connections or its work could not be read.
	Watched, Open, Held, BusyAlone, Unseen int64
	LastOpenedAt                           *time.Time
}

// AppUseSample is one look at one running app.
type AppUseSample struct {
	Scenario string
	Seconds  int64
	Open     bool
	Held     bool
	Busy     bool
	Unseen   bool
}

// AddAppUse adds one round of samples to the day `at` falls on in its own
// location, and drops days past the retention.
func (s *SQLiteStore) AddAppUse(ctx context.Context, at time.Time, samples []AppUseSample) error {
	if len(samples) == 0 {
		return nil
	}
	day := at.Format(appUseDayLayout)
	seconds := func(yes bool, n int64) int64 {
		if yes {
			return n
		}
		return 0
	}
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		for _, sample := range samples {
			var opened any
			if sample.Open {
				opened = formatTime(at)
			}
			alone := sample.Busy && !sample.Open && !sample.Held && !sample.Unseen
			if _, err := tx.ExecContext(ctx, `
INSERT INTO runtime_app_use (scenario, day, watched_seconds, open_seconds, held_seconds, busy_alone_seconds, unseen_seconds, last_opened_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(scenario, day) DO UPDATE SET
  watched_seconds = watched_seconds + excluded.watched_seconds,
  open_seconds = open_seconds + excluded.open_seconds,
  held_seconds = held_seconds + excluded.held_seconds,
  busy_alone_seconds = busy_alone_seconds + excluded.busy_alone_seconds,
  unseen_seconds = unseen_seconds + excluded.unseen_seconds,
  last_opened_at = COALESCE(excluded.last_opened_at, last_opened_at)`,
				sample.Scenario, day, sample.Seconds, seconds(sample.Open, sample.Seconds), seconds(sample.Held, sample.Seconds),
				seconds(alone, sample.Seconds), seconds(sample.Unseen, sample.Seconds), opened); err != nil {
				return fmt.Errorf("add use of %s: %w", sample.Scenario, err)
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM runtime_app_use WHERE day < ?`, at.Add(-AppUseRetention).Format(appUseDayLayout))
		return err
	})
}

// ListAppUse returns the recorded days, oldest first.
func (s *SQLiteStore) ListAppUse(ctx context.Context) ([]AppUse, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT scenario, day, watched_seconds, open_seconds, held_seconds,
  busy_alone_seconds, unseen_seconds, last_opened_at FROM runtime_app_use ORDER BY day, scenario`)
	if err != nil {
		return nil, fmt.Errorf("list app use: %w", err)
	}
	defer rows.Close()
	var out []AppUse
	for rows.Next() {
		var use AppUse
		var opened sql.NullString
		if err := rows.Scan(&use.Scenario, &use.Day, &use.Watched, &use.Open, &use.Held, &use.BusyAlone, &use.Unseen, &opened); err != nil {
			return nil, fmt.Errorf("read app use: %w", err)
		}
		if use.LastOpenedAt, err = sqliteutil.ParseOptionalTime(opened); err != nil {
			return nil, fmt.Errorf("parse app last_opened_at: %w", err)
		}
		out = append(out, use)
	}
	return out, rows.Err()
}

// ExtendDemandIdle keeps when-needed apps awake until the given time because
// somebody is connected, or because nobody can tell. It never shortens a window.
func (s *SQLiteStore) ExtendDemandIdle(ctx context.Context, instances []Instance, until time.Time) error {
	if len(instances) == 0 {
		return nil
	}
	now := formatTime(s.now())
	return s.withRetryableTx(ctx, func(tx *sql.Tx) error {
		for _, instance := range instances {
			if _, err := tx.ExecContext(ctx, `INSERT INTO runtime_demand_idle_windows
(scenario, variant, last_used_at, idle_until) VALUES (?, ?, ?, ?)
ON CONFLICT(scenario, variant) DO UPDATE SET last_used_at = excluded.last_used_at, idle_until = excluded.idle_until
WHERE excluded.idle_until > runtime_demand_idle_windows.idle_until`,
				instance.Scenario, instance.Variant, now, formatTime(until)); err != nil {
				return fmt.Errorf("keep %s awake: %w", instance.Scenario, err)
			}
		}
		return nil
	})
}

// EverRan is every app with a copy that was started here at least once.
func (s *SQLiteStore) EverRan(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT scenario FROM runtime_instances WHERE variant = ?`, DefaultVariant)
	if err != nil {
		return nil, fmt.Errorf("list what ever ran: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("read what ever ran: %w", err)
		}
		out[name] = true
	}
	return out, rows.Err()
}
