package feedback

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"
)

const (
	DefaultCooldownDays  = 14
	MaxCooldownDays      = 60
	DefaultSlotFrequency = 2
	MinSlotFrequency     = 1
	MaxSlotFrequency     = 3
	boredCooldownDays    = 3
	effortWindowDays     = 28

	Bored            = "bored"
	TooMuchWork      = "too_much_work"
	MissingItems     = "missing_ingredients"
	DifferentCraving = "different_craving"
	SocialMeal       = "social_meal"
	StillHungry      = "still_hungry"
	Other            = "other"
	LessOften        = "less_often"
	KeepInRotation   = "keep_in_rotation"
	Exclude          = "exclude"
	Allow            = "allow"
)

type PreferenceSignal struct {
	WorkspaceID, EventKey, RecipeID, Source, MealDate, SlotName, Signal string
}

func (in PreferenceSignal) Valid() bool {
	if in.WorkspaceID == "" || in.EventKey == "" || len(in.EventKey) > 128 || in.RecipeID == "" || len(in.SlotName) > 80 {
		return false
	}
	switch in.Signal {
	case Bored, TooMuchWork, MissingItems, DifferentCraving, SocialMeal, StillHungry, Other:
		return in.MealDate != "" && in.SlotName != "" && (in.Source == "swap" || in.Source == "deviation")
	case LessOften, KeepInRotation, Exclude, Allow:
		return in.Source == "meal_choice"
	default:
		return false
	}
}

type RecipePreference struct {
	Excluded      bool
	LearnedSignal string
	CooldownUntil string
	EffortReports int    `json:",omitempty"`
	EffortUntil   string `json:",omitempty"`
}

func (p RecipePreference) CoolingOn(date string) bool {
	return p.LearnedSignal == Bored && p.CooldownUntil != "" && date < p.CooldownUntil
}

type PreferenceState struct {
	CooldownDays int
	QuickMinutes int
	SlotPairs    map[MealSlotPair]int
	Today        string
	Recipes      map[string]RecipePreference
}

type MealSlotPair struct{ Suggested, Target string }

var ErrPreferenceEventConflict = errors.New("feedback reference was already used for a different choice")

type PreferenceRepository interface {
	RecordPreference(context.Context, PreferenceSignal) error
	Preferences(context.Context, string) (PreferenceState, error)
	UpdatePreferences(context.Context, string, int, bool) error
	UpdateQuickMinutes(context.Context, string, int) error
	UpdateSlotPairFrequency(context.Context, string, MealSlotPair, int) error
}

func (r *sqliteRepository) RecordPreference(ctx context.Context, in PreferenceSignal) error {
	now := r.clock.Now().UTC()
	today := now.Format(time.DateOnly)
	if _, err := r.db.ExecContext(ctx, `INSERT INTO meal_preference_signals
		(workspace_id, event_key, recipe_id, source, meal_date, slot_name, signal, recorded_at, cooldown_until)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, CASE ?
			WHEN 'bored' THEN date(?, '+' || ? || ' days')
			ELSE '' END)
		ON CONFLICT(workspace_id, event_key) DO NOTHING`,
		in.WorkspaceID, in.EventKey, in.RecipeID, in.Source, in.MealDate, in.SlotName, in.Signal,
		now.Format(time.RFC3339Nano), in.Signal, today, boredCooldownDays); err != nil {
		return err
	}
	var matches bool
	if err := r.db.QueryRowContext(ctx, `SELECT recipe_id=? AND source=? AND meal_date=? AND slot_name=? AND signal=?
		FROM meal_preference_signals WHERE workspace_id=? AND event_key=?`,
		in.RecipeID, in.Source, in.MealDate, in.SlotName, in.Signal, in.WorkspaceID, in.EventKey).Scan(&matches); err != nil {
		return err
	}
	if !matches {
		return ErrPreferenceEventConflict
	}
	return nil
}

func (r *sqliteRepository) Preferences(ctx context.Context, workspaceID string) (PreferenceState, error) {
	state := PreferenceState{Today: r.clock.Now().UTC().Format(time.DateOnly), QuickMinutes: 15, SlotPairs: make(map[MealSlotPair]int), Recipes: make(map[string]RecipePreference)}
	if err := r.db.QueryRowContext(ctx, `SELECT quick_active_minutes FROM meal_discovery_settings WHERE workspace_id=?`, workspaceID).Scan(&state.QuickMinutes); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PreferenceState{}, err
	}
	for _, suggested := range supportedMealSlots {
		for _, target := range supportedMealSlots {
			if suggested != target {
				state.SlotPairs[MealSlotPair{Suggested: suggested, Target: target}] = DefaultSlotFrequency
			}
		}
	}
	pairRows, err := r.db.QueryContext(ctx, `SELECT suggested_slot, target_slot, frequency FROM meal_slot_pair_settings WHERE workspace_id=?`, workspaceID)
	if err != nil {
		return PreferenceState{}, err
	}
	for pairRows.Next() {
		var pair MealSlotPair
		var frequency int
		if err := pairRows.Scan(&pair.Suggested, &pair.Target, &frequency); err != nil {
			pairRows.Close()
			return PreferenceState{}, err
		}
		state.SlotPairs[pair] = frequency
	}
	if err := pairRows.Close(); err != nil {
		return PreferenceState{}, err
	}
	if err := pairRows.Err(); err != nil {
		return PreferenceState{}, err
	}
	// One statement reads the rules, reset boundary and events from the same snapshot.
	rows, err := r.db.QueryContext(ctx, `WITH settings AS (
		SELECT COALESCE((SELECT cooldown_days FROM meal_preference_settings WHERE workspace_id=?1), ?2) AS days,
		    COALESCE((SELECT learned_reset_sequence FROM meal_preference_settings WHERE workspace_id=?1), 0) AS reset_sequence
	), ranked AS (
		SELECT recipe_id, signal, cooldown_until, ROW_NUMBER() OVER (
			PARTITION BY recipe_id, (signal IN ('exclude', 'allow')) ORDER BY sequence DESC) AS position
		FROM meal_preference_signals, settings
		WHERE workspace_id=?1 AND (signal IN ('exclude', 'allow')
			OR (sequence > reset_sequence AND signal IN ('bored', 'less_often', 'keep_in_rotation')))
	), effort_days AS (
		SELECT DISTINCT recipe_id, meal_date FROM meal_preference_signals, settings
		WHERE workspace_id=?1 AND sequence > reset_sequence AND signal='too_much_work'
			AND meal_date > date(?3, '-' || ?4 || ' days') AND meal_date <= ?3
	), effort_history AS (
		SELECT recipe_id, meal_date, ROW_NUMBER() OVER (PARTITION BY recipe_id ORDER BY meal_date DESC) AS position
		FROM effort_days
	)
	SELECT settings.days, ranked.recipe_id, ranked.signal, ranked.cooldown_until, 0, ''
	FROM settings LEFT JOIN ranked ON ranked.position=1
	UNION ALL
	SELECT settings.days, recipe_id, '', '', COUNT(*),
		date(MAX(CASE WHEN position=2 THEN meal_date END), '+' || ?4 || ' days')
	FROM settings, effort_history GROUP BY recipe_id HAVING COUNT(*) >= 2`, workspaceID, DefaultCooldownDays, state.Today, effortWindowDays)
	if err != nil {
		return PreferenceState{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var recipeID, signal, until sql.NullString
		var effortReports int
		var effortUntil string
		if err := rows.Scan(&state.CooldownDays, &recipeID, &signal, &until, &effortReports, &effortUntil); err != nil {
			return PreferenceState{}, err
		}
		if !recipeID.Valid {
			continue
		}
		current := state.Recipes[recipeID.String]
		switch signal.String {
		case "":
			current.EffortReports, current.EffortUntil = effortReports, effortUntil
		case Exclude:
			current.Excluded = true
		case Allow:
			// The previous exclusion no longer applies.
		case LessOften:
			current.LearnedSignal = LessOften
			current.CooldownUntil = ""
		default:
			if until.String == "" || state.Today < until.String {
				current.LearnedSignal, current.CooldownUntil = signal.String, until.String
			}
		}
		state.Recipes[recipeID.String] = current
	}
	return state, rows.Err()
}

func (r *sqliteRepository) UpdateQuickMinutes(ctx context.Context, workspaceID string, minutes int) error {
	if workspaceID == "" || minutes < 5 || minutes > 90 || minutes%5 != 0 {
		return errors.New("choose a quick meal active-time limit from 5 to 90 minutes in 5-minute steps")
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO meal_discovery_settings(workspace_id, quick_active_minutes) VALUES(?, ?)
		ON CONFLICT(workspace_id) DO UPDATE SET quick_active_minutes=excluded.quick_active_minutes`, workspaceID, minutes)
	return err
}

var supportedMealSlots = []string{"breakfast", "lunch", "dinner", "snack"}

func (r *sqliteRepository) UpdateSlotPairFrequency(ctx context.Context, workspaceID string, pair MealSlotPair, frequency int) error {
	if workspaceID == "" || frequency < MinSlotFrequency || frequency > MaxSlotFrequency || !slices.Contains(supportedMealSlots, pair.Suggested) || !slices.Contains(supportedMealSlots, pair.Target) || pair.Suggested == pair.Target {
		return errors.New("choose a supported directional meal-slot pair and frequency")
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO meal_slot_pair_settings(workspace_id, suggested_slot, target_slot, frequency) VALUES(?, ?, ?, ?)
		ON CONFLICT(workspace_id, suggested_slot, target_slot) DO UPDATE SET frequency=excluded.frequency`, workspaceID, pair.Suggested, pair.Target, frequency)
	return err
}

func (r *sqliteRepository) UpdatePreferences(ctx context.Context, workspaceID string, days int, reset bool) error {
	if days < 0 || days > MaxCooldownDays || (days == 0 && !reset) {
		return errors.New("choose a cooldown between 1 and 60 days or reset learned preferences")
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO meal_preference_settings
		(workspace_id, cooldown_days, learned_reset_sequence)
		VALUES (?1, COALESCE(NULLIF(?2,0), ?3),
			CASE WHEN ?4 THEN COALESCE((SELECT MAX(sequence) FROM meal_preference_signals WHERE workspace_id=?1),0) ELSE 0 END)
		ON CONFLICT(workspace_id) DO UPDATE SET
			cooldown_days = COALESCE(NULLIF(?2,0), cooldown_days),
			learned_reset_sequence = CASE WHEN ?4 THEN excluded.learned_reset_sequence ELSE learned_reset_sequence END`,
		workspaceID, days, DefaultCooldownDays, reset)
	return err
}
