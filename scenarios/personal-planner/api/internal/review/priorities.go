package review

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/estimates"
	"personal-planner/internal/goals"
)

// MaxWeeklyPriorities is the "top 3" a week may name.
const MaxWeeklyPriorities = 3

const (
	PriorityWork = "work"
	PriorityGoal = "goal"
)

type (
	WeeklyPriority struct {
		Kind  string `json:"kind"`
		ID    string `json:"id"`
		Title string `json:"-"`
	}
	WeeklyPriorities struct {
		WeekStart string
		Items     []WeeklyPriority
		Revision  int64
	}
	ErrInvalidPriorities  struct{ Reason string }
	ErrPrioritiesConflict struct{}
)

func (e ErrInvalidPriorities) Error() string { return e.Reason }
func (ErrPrioritiesConflict) Error() string {
	return "weekly priorities changed; reload before updating"
}

// Priorities reads and saves a week's chosen priorities (D6).
type Priorities struct {
	db       SQLExecutor
	clock    schedule.Clock
	calendar goals.Calendar
}

func NewPriorities(db SQLExecutor, clock schedule.Clock, calendar goals.Calendar) Priorities {
	return Priorities{db: db, clock: clock, calendar: calendar}
}

// week resolves any date (or today when empty) to its week's first date.
func (p Priorities) week(ctx context.Context, localDate string) (string, error) {
	zone, weekStart, err := p.calendar(ctx)
	if err != nil {
		return "", err
	}
	day := p.clock.Now().In(zone)
	if localDate != "" {
		parsed, err := time.ParseInLocation(time.DateOnly, localDate, zone)
		if err != nil {
			return "", ErrInvalidPriorities{"local_date must be YYYY-MM-DD"}
		}
		day = parsed
	}
	return estimates.WeekStartOf(day, weekStart).Format(time.DateOnly), nil
}

func (p Priorities) Get(ctx context.Context, localDate string) (WeeklyPriorities, error) {
	week, err := p.week(ctx, localDate)
	if err != nil {
		return WeeklyPriorities{}, err
	}
	out, err := readPriorities(ctx, p.db, week)
	if err != nil {
		return WeeklyPriorities{}, err
	}
	return out, titlePriorities(ctx, p.db, out.Items, false)
}

// Set replaces the week's priorities at the expected revision (0 for a week
// with none yet). Items must exist and be distinct.
func (p Priorities) Set(ctx context.Context, localDate string, items []WeeklyPriority, expectedRevision int64) (WeeklyPriorities, error) {
	week, err := p.week(ctx, localDate)
	if err != nil {
		return WeeklyPriorities{}, err
	}
	if len(items) > MaxWeeklyPriorities {
		return WeeklyPriorities{}, ErrInvalidPriorities{fmt.Sprintf("choose at most %d priorities", MaxWeeklyPriorities)}
	}
	clean := make([]WeeklyPriority, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		item = WeeklyPriority{Kind: strings.TrimSpace(item.Kind), ID: strings.TrimSpace(item.ID)}
		if item.Kind != PriorityWork && item.Kind != PriorityGoal {
			return WeeklyPriorities{}, ErrInvalidPriorities{"each priority is a work item or a goal"}
		}
		if item.ID == "" || seen[item.Kind+":"+item.ID] {
			return WeeklyPriorities{}, ErrInvalidPriorities{"priorities must name distinct items"}
		}
		seen[item.Kind+":"+item.ID] = true
		clean = append(clean, item)
	}
	tx, err := beginTx(ctx, p.db)
	if err != nil {
		return WeeklyPriorities{}, err
	}
	defer tx.Rollback()
	current, err := readPriorities(ctx, tx, week)
	if err != nil {
		return WeeklyPriorities{}, err
	}
	if current.Revision != expectedRevision {
		return WeeklyPriorities{}, ErrPrioritiesConflict{}
	}
	if err := titlePriorities(ctx, tx, clean, true); err != nil {
		return WeeklyPriorities{}, err
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return WeeklyPriorities{}, err
	}
	now := p.clock.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `INSERT INTO weekly_priorities(week_start,items_json,revision,updated_at) VALUES (?,?,1,?)
		ON CONFLICT(week_start) DO UPDATE SET items_json=excluded.items_json,revision=weekly_priorities.revision+1,updated_at=excluded.updated_at`, week, string(raw), now); err != nil {
		return WeeklyPriorities{}, fmt.Errorf("save weekly priorities: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return WeeklyPriorities{}, err
	}
	return WeeklyPriorities{WeekStart: week, Items: clean, Revision: current.Revision + 1}, nil
}

func readPriorities(ctx context.Context, db SQLExecutor, week string) (WeeklyPriorities, error) {
	out := WeeklyPriorities{WeekStart: week, Items: []WeeklyPriority{}}
	var raw string
	err := db.QueryRowContext(ctx, `SELECT items_json,revision FROM weekly_priorities WHERE week_start=?`, week).Scan(&raw, &out.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("read weekly priorities: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), &out.Items); err != nil {
		return out, fmt.Errorf("decode weekly priorities: %w", err)
	}
	return out, nil
}

// titlePriorities fills current titles. A missing item is rejected when
// strict (on write) and left untitled otherwise (deleted since it was chosen).
func titlePriorities(ctx context.Context, db SQLExecutor, items []WeeklyPriority, strict bool) error {
	for i := range items {
		query := `SELECT title FROM work_items WHERE id=?`
		if items[i].Kind == PriorityGoal {
			query = `SELECT title FROM goals WHERE id=?`
		}
		err := db.QueryRowContext(ctx, query, items[i].ID).Scan(&items[i].Title)
		if errors.Is(err, sql.ErrNoRows) {
			if strict {
				return ErrInvalidPriorities{fmt.Sprintf("%s %q not found", items[i].Kind, items[i].ID)}
			}
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}
