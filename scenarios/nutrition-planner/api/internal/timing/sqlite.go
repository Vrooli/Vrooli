package timing

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"nutrition-planner/internal/planning"
)

// SQLExecutor is the subset of the scenario database the store needs.
type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Store reads timing evidence from meal logs and cooking sessions and keeps
// the workspace's local time zone.
type Store struct{ db SQLExecutor }

func NewStore(db SQLExecutor) Store { return Store{db: db} }

// Location returns the workspace's saved time zone, or the server's local
// zone before the app has reported one.
func (s Store) Location(ctx context.Context, workspaceID string) (*time.Location, string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT timezone FROM meal_timing_settings WHERE workspace_id=?`, workspaceID).Scan(&name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, "", err
	}
	if name != "" {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc, name, nil
		}
	}
	return time.Local, time.Local.String(), nil
}

// SetTimezone saves an IANA zone after checking it exists.
func (s Store) SetTimezone(ctx context.Context, workspaceID, name string, now time.Time) error {
	if _, err := time.LoadLocation(name); err != nil || strings.TrimSpace(name) == "" || name == "Local" {
		return ErrInvalidTimezone
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO meal_timing_settings(workspace_id,timezone,updated_at) VALUES (?,?,?)
		ON CONFLICT(workspace_id) DO UPDATE SET timezone=excluded.timezone, updated_at=excluded.updated_at`,
		workspaceID, name, now.UTC().Format(time.RFC3339Nano))
	return err
}

// ErrInvalidTimezone rejects a zone name the server cannot load.
var ErrInvalidTimezone = errors.New("timezone must be an IANA zone name such as Europe/Berlin")

// Observations gathers eaten times from meal logs and session starts from
// cooking sessions since the lookback. Occurrences are the saved plan; they
// attribute a session to a meal slot and tell prep (a batch that later meals
// reuse) from cooking for one meal.
func (s Store) Observations(ctx context.Context, workspaceID string, occurrences []planning.Occurrence, loc *time.Location, asOf string) ([]Observation, error) {
	end, err := time.ParseInLocation(time.DateOnly, asOf, loc)
	if err != nil {
		return nil, err
	}
	since := end.AddDate(0, 0, -lookbackDays)
	var result []Observation
	rows, err := s.db.QueryContext(ctx, `SELECT event_date,slot_name,eaten_minute FROM nutrition_meal_intakes
		WHERE workspace_id=? AND eaten_minute >= 0 AND event_date >= ?`, workspaceID, since.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item Observation
		if err := rows.Scan(&item.Date, &item.Slot, &item.Minute); err != nil {
			rows.Close()
			return nil, err
		}
		item.Activity = Eat
		result = append(result, item)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}

	meals := mealIndex(occurrences)
	rows, err = s.db.QueryContext(ctx, `SELECT session_id,recipe_id,started_at FROM cooking_sessions WHERE workspace_id=?`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, recipeID, startedRaw string
		if err := rows.Scan(&id, &recipeID, &startedRaw); err != nil {
			return nil, err
		}
		started, err := time.Parse(time.RFC3339Nano, startedRaw)
		if err != nil || started.Before(since) {
			continue
		}
		local := started.In(loc)
		date, minute := local.Format(time.DateOnly), local.Hour()*60+local.Minute()
		meal, ok := plannedSessionMeal(id)
		if !ok {
			meal, ok = meals.forSession(recipeID, date, minute)
		}
		if !ok {
			continue
		}
		activity := Cook
		if meals.sources[meal] {
			activity = Prep
		}
		result = append(result, Observation{Activity: activity, Slot: meal.Slot, Date: date, Minute: minute})
	}
	return result, rows.Err()
}

func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	return err
}

type plannedMeals struct {
	byRecipeDate map[[2]string][]string
	sources      map[planning.MealSlotKey]bool
}

func mealIndex(occurrences []planning.Occurrence) plannedMeals {
	index := plannedMeals{byRecipeDate: make(map[[2]string][]string), sources: make(map[planning.MealSlotKey]bool)}
	for _, meal := range occurrences {
		if meal.RecipeID != "" {
			key := [2]string{meal.RecipeID, meal.Date}
			index.byRecipeDate[key] = append(index.byRecipeDate[key], meal.Key().Slot)
		}
		if source := meal.LeftoverSource(); source != (planning.MealSlotKey{}) {
			index.sources[source] = true
		}
	}
	return index
}

// forSession attributes an unplanned session to the first planned meal of
// that recipe the same day whose usual eating time has not ended yet.
func (m plannedMeals) forSession(recipeID, date string, minute int) (planning.MealSlotKey, bool) {
	group, err := GroupOf(date)
	if err != nil {
		return planning.MealSlotKey{}, false
	}
	best, bestEnd := "", minutesPerDay+1
	for _, slot := range m.byRecipeDate[[2]string{recipeID, date}] {
		normalized := NormalizeSlot(slot)
		if normalized == "" {
			continue
		}
		end := slotDefaults[normalized].eat[group][1]
		if end >= minute && end < bestEnd {
			best, bestEnd = slot, end
		}
	}
	return planning.MealSlotKey{Date: date, Slot: best}, best != ""
}

// plannedSessionMeal reads the meal a session was started from:
// planned.<date>.<hex slot>.<id>.
func plannedSessionMeal(id string) (planning.MealSlotKey, bool) {
	value, ok := strings.CutPrefix(id, "planned.")
	if !ok {
		return planning.MealSlotKey{}, false
	}
	parts := strings.SplitN(value, ".", 3)
	if len(parts) != 3 || parts[2] == "" {
		return planning.MealSlotKey{}, false
	}
	if _, err := time.Parse(time.DateOnly, parts[0]); err != nil {
		return planning.MealSlotKey{}, false
	}
	slot, err := hex.DecodeString(parts[1])
	if err != nil || len(slot) == 0 {
		return planning.MealSlotKey{}, false
	}
	return planning.MealSlotKey{Date: parts[0], Slot: string(slot)}, true
}
