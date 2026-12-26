// Package timing serves what Nutrition Planner learned about meal, cook and
// prep times, keeps Personal Planner's prep and cook blocks in step with the
// saved plan, and sends the reminders the planner is not sending.
package timing

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/plannerlink"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/reminders"
	internal "nutrition-planner/internal/timing"
)

const (
	// Planner changes (the owner moved a block) are pulled at least this often.
	syncInterval = 5 * time.Minute
	// Reminders and plan-change detection run on this beat.
	tickInterval = time.Minute
	// Meal reminders look this many days ahead.
	mealReminderDays = 1
)

// PlanReader returns the saved plan's revision and raw draft JSON.
type PlanReader interface {
	Get(context.Context, string) (int64, string, error)
}

// PrepProjector projects the saved plan's cooking work for a date range.
type PrepProjector func(ctx context.Context, workspaceID string, occurrences []planning.Occurrence, from, to string) (planning.PrepWorkload, error)

// Service composes learning, planner sync and reminders.
type Service struct {
	Timing    internal.Store
	Links     plannerlink.Store
	Syncer    plannerlink.Syncer
	Reminders reminders.Store
	Sender    reminders.Sender
	Plans     PlanReader
	Prep      PrepProjector
	Intakes   nutrition.MealIntakeRepository
	Clock     schedule.Clock
	// BaseURL resolves the person-facing Nooch URL, or "" when unknown.
	BaseURL func(context.Context) string

	syncMu   sync.Mutex
	mu       sync.Mutex
	synced   map[string]int64
	syncedAt map[string]time.Time
}

// snapshot is everything one pass needs about a workspace.
type snapshot struct {
	location    *time.Location
	zone        string
	today       string
	revision    int64
	occurrences []planning.Occurrence
	profile     internal.Profile
}

func (s *Service) read(ctx context.Context, workspaceID string) (snapshot, error) {
	loc, zone, err := s.Timing.Location(ctx, workspaceID)
	if err != nil {
		return snapshot{}, err
	}
	result := snapshot{location: loc, zone: zone, today: s.Clock.Now().In(loc).Format(time.DateOnly)}
	revision, raw, err := s.Plans.Get(ctx, workspaceID)
	if err != nil {
		return snapshot{}, err
	}
	result.revision = revision
	if raw != "" {
		var draft planning.Draft
		if err := json.Unmarshal([]byte(raw), &draft); err != nil {
			return snapshot{}, fmt.Errorf("decode saved plan: %w", err)
		}
		result.occurrences = draft.Occurrences
	}
	observations, err := s.Timing.Observations(ctx, workspaceID, result.occurrences, loc, result.today)
	if err != nil {
		return snapshot{}, err
	}
	result.profile = internal.Learn(observations, result.today)
	return result, nil
}

func (s *Service) baseURL(ctx context.Context) string {
	if s.BaseURL == nil {
		return ""
	}
	return strings.TrimRight(s.BaseURL(ctx), "/")
}

func horizon(today string, days int) string {
	day, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return today
	}
	return day.AddDate(0, 0, days).Format(time.DateOnly)
}

// Sync reconciles the saved plan's prep and cook blocks with the planner.
func (s *Service) Sync(ctx context.Context, workspaceID string) error {
	// Serialize before reading the plan so a queued pass cannot replay an older snapshot.
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	state, err := s.read(ctx, workspaceID)
	if err != nil {
		return err
	}
	return s.sync(ctx, workspaceID, state)
}

func (s *Service) sync(ctx context.Context, workspaceID string, state snapshot) error {
	to := horizon(state.today, plannerlink.HorizonDays)
	workload, err := s.Prep(ctx, workspaceID, state.occurrences, state.today, to)
	if err != nil {
		return err
	}
	desired := plannerlink.Build(workspaceID, workload, state.profile, state.today, to, s.baseURL(ctx))
	now := s.Clock.Now()
	if err := s.Syncer.Sync(ctx, workspaceID, desired, state.today, now); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.synced == nil {
		s.synced, s.syncedAt = make(map[string]int64), make(map[string]time.Time)
	}
	s.synced[workspaceID], s.syncedAt[workspaceID] = state.revision, now
	return nil
}

func (s *Service) syncDue(workspaceID string, revision int64, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.synced[workspaceID]
	return !ok || last != revision || now.Sub(s.syncedAt[workspaceID]) >= syncInterval
}

// Remind sends the reminders this app owns that are due now.
func (s *Service) Remind(ctx context.Context, workspaceID string) (int, error) {
	state, err := s.read(ctx, workspaceID)
	if err != nil {
		return 0, err
	}
	return s.remind(ctx, workspaceID, state)
}

func (s *Service) remind(ctx context.Context, workspaceID string, state snapshot) (int, error) {
	prefs, err := s.Reminders.Preferences(ctx, workspaceID)
	if err != nil {
		return 0, err
	}
	blocks, err := s.Links.Blocks(ctx, workspaceID, state.today, horizon(state.today, 1))
	if err != nil {
		return 0, err
	}
	meals, err := s.meals(ctx, workspaceID, state)
	if err != nil {
		return 0, err
	}
	base := s.baseURL(ctx)
	due := reminders.Plan(blocks, meals, prefs, state.location, func(date, slot string) string { return plannerlink.MealURL(base, date, slot) })
	return s.Sender.Send(ctx, workspaceID, due, s.Clock.Now())
}

func (s *Service) meals(ctx context.Context, workspaceID string, state snapshot) ([]reminders.Meal, error) {
	to := horizon(state.today, mealReminderDays)
	logged, err := s.Intakes.List(ctx, workspaceID, state.today, to)
	if err != nil {
		return nil, err
	}
	recorded := make(map[planning.MealSlotKey]bool, len(logged))
	for _, item := range logged {
		recorded[planning.MealSlotKey{Date: item.Date, Slot: item.SlotName}] = true
	}
	base := s.baseURL(ctx)
	var result []reminders.Meal
	for _, meal := range state.occurrences {
		if meal.Date < state.today || meal.Date > to || meal.RecipeID == "" {
			continue
		}
		key := meal.Key()
		result = append(result, reminders.Meal{
			Date: meal.Date, SlotName: key.Slot, RecipeName: meal.RecipeName, Logged: recorded[key],
			Window:  state.profile.Preferred(internal.Eat, key.Slot, meal.Date, 0),
			OpenURL: plannerlink.MealURL(base, meal.Date, key.Slot),
		})
	}
	return result, nil
}

// Run keeps every workspace in step until ctx ends: it syncs right after
// the saved plan changes and at least every syncInterval, and sends due
// reminders every tick.
func (s *Service) Run(ctx context.Context, workspaces func(context.Context) ([]string, error)) {
	ticker := s.Clock.NewTicker(tickInterval)
	defer ticker.Stop()
	for {
		s.pass(ctx, workspaces)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C():
		}
	}
}

func (s *Service) pass(ctx context.Context, workspaces func(context.Context) ([]string, error)) {
	ids, err := workspaces(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("meal timing pass could not list workspaces", "error", err)
		}
		return
	}
	for _, id := range ids {
		state, err := s.read(ctx, id)
		if err != nil {
			slog.Warn("meal timing pass could not read the workspace", "workspace", id, "error", err)
			continue
		}
		if s.syncDue(id, state.revision, s.Clock.Now()) {
			if err := s.Sync(ctx, id); err != nil {
				slog.Warn("planner sync failed", "workspace", id, "error", err)
			}
		}
		if _, err := s.remind(ctx, id, state); err != nil {
			slog.Warn("meal reminders failed", "workspace", id, "error", err)
		}
	}
}
