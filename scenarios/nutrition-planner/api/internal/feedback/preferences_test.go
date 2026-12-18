package feedback

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
)

// [REQ:FDB-003]
func TestPreferenceResetAndRetriesSurviveRepositoryReopen(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	path := filepath.Join(t.TempDir(), "feedback.db")
	open := func() (*sql.DB, *sqliteRepository) {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		_, err = db.ExecContext(ctx, Schema())
		require.NoError(t, err)
		return db, NewSQLiteRepository(db, clock)
	}
	db, repository := open()
	read := func(workspace string) PreferenceState {
		t.Helper()
		got, err := repository.Preferences(ctx, workspace)
		require.NoError(t, err)
		return got
	}
	require.Equal(t, DefaultCooldownDays, read("home").CooldownDays)
	require.Equal(t, 15, read("home").QuickMinutes)
	pair := MealSlotPair{Suggested: "breakfast", Target: "dinner"}
	require.Equal(t, DefaultSlotFrequency, read("home").SlotPairs[pair])
	require.NoError(t, repository.UpdateSlotPairFrequency(ctx, "home", pair, 1))
	require.NoError(t, repository.UpdateSlotPairFrequency(ctx, "home", MealSlotPair{Suggested: "dinner", Target: "breakfast"}, 3))
	require.Equal(t, 1, read("home").SlotPairs[pair])
	require.Equal(t, 3, read("home").SlotPairs[MealSlotPair{Suggested: "dinner", Target: "breakfast"}])
	require.Equal(t, DefaultSlotFrequency, read("home").SlotPairs[MealSlotPair{Suggested: "lunch", Target: "dinner"}])
	require.Error(t, repository.UpdateSlotPairFrequency(ctx, "home", MealSlotPair{Suggested: "breakfast", Target: "breakfast"}, 1))
	record := func(in PreferenceSignal) {
		t.Helper()
		require.NoError(t, repository.RecordPreference(ctx, in))
	}
	firstBreak := PreferenceSignal{WorkspaceID: "home", EventKey: "older-break", RecipeID: "pasta", Source: "meal_choice", Signal: LessOften}
	record(firstBreak)
	require.NoError(t, repository.UpdatePreferences(ctx, "home", 5, false))
	require.NoError(t, repository.UpdateQuickMinutes(ctx, "home", 25))
	require.Empty(t, read("home").Recipes["pasta"].CooldownUntil, "less-often is a ranking preference, not a temporary exclusion")

	newBreak := PreferenceSignal{WorkspaceID: "home", EventKey: "new-break", RecipeID: "soup", Source: "meal_choice", Signal: LessOften}
	record(newBreak)
	demoBreak := newBreak
	demoBreak.WorkspaceID = "demo"
	record(demoBreak)
	exclusion := PreferenceSignal{WorkspaceID: "home", EventKey: "exclude-soup", RecipeID: "soup", Source: "meal_choice", Signal: Exclude}
	record(exclusion)

	clock.Advance(24 * time.Hour)
	record(newBreak)
	require.Equal(t, RecipePreference{Excluded: true, LearnedSignal: LessOften}, read("home").Recipes["soup"])
	require.Equal(t, RecipePreference{LearnedSignal: LessOften}, read("demo").Recipes["soup"])
	collision := newBreak
	collision.RecipeID = "pasta"
	require.ErrorIs(t, repository.RecordPreference(ctx, collision), ErrPreferenceEventConflict)

	require.NoError(t, repository.UpdatePreferences(ctx, "home", 0, true))
	require.NoError(t, db.Close())
	_, repository = open()
	record(newBreak) // An older receipt retried after reset keeps its original sequence.
	afterReset := read("home")
	require.Equal(t, 5, afterReset.CooldownDays)
	require.Equal(t, map[string]RecipePreference{"soup": {Excluded: true}}, afterReset.Recipes)
	require.Equal(t, LessOften, read("demo").Recipes["soup"].LearnedSignal)
	require.Equal(t, 25, read("home").QuickMinutes)
	require.Equal(t, 15, read("demo").QuickMinutes)
	require.Error(t, repository.UpdateQuickMinutes(ctx, "home", 22))

	// A new event after reset takes effect even at the same instant as reset.
	record(PreferenceSignal{
		WorkspaceID: "home", EventKey: "after-reset", RecipeID: "soup", Source: "deviation",
		MealDate: "2026-11-28", SlotName: "dinner", Signal: Bored,
	})
	record(PreferenceSignal{WorkspaceID: "home", EventKey: "allow-soup", RecipeID: "soup", Source: "meal_choice", Signal: Allow})
	allowed := read("home").Recipes["soup"]
	require.Equal(t, RecipePreference{LearnedSignal: Bored, CooldownUntil: "2026-12-04"}, allowed)
	require.True(t, allowed.CoolingOn("2026-12-03"))
	require.False(t, allowed.CoolingOn("2026-12-04"))
	clock.Advance(3 * 24 * time.Hour)
	require.Equal(t, RecipePreference{}, read("home").Recipes["soup"])
}

// [REQ:FDB-002]
func TestPreferenceSignalsRequireMatchingContext(t *testing.T) {
	reason := PreferenceSignal{
		WorkspaceID: "home", EventKey: "recorded-swap", RecipeID: "soup", Source: "swap",
		MealDate: "2026-11-30", SlotName: "dinner", Signal: Bored,
	}
	choice := PreferenceSignal{WorkspaceID: "home", EventKey: "allow-soup", RecipeID: "soup", Source: "meal_choice", Signal: Allow}
	require.True(t, reason.Valid())
	require.True(t, choice.Valid())
	for _, test := range []struct {
		name   string
		change func(*PreferenceSignal)
	}{
		{"optional reason without a date", func(in *PreferenceSignal) { in.MealDate = "" }},
		{"optional reason without a slot", func(in *PreferenceSignal) { in.SlotName = "" }},
		{"optional reason as an explicit choice", func(in *PreferenceSignal) { in.Source = "meal_choice" }},
		{"explicit exclusion presented as a swap reason", func(in *PreferenceSignal) { in.Signal = Exclude }},
		{"unrecognized signal", func(in *PreferenceSignal) { in.Signal = "maybe" }},
		{"missing event receipt", func(in *PreferenceSignal) { in.EventKey = "" }},
		{"oversized event receipt", func(in *PreferenceSignal) { in.EventKey = strings.Repeat("a", 129) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			in := reason
			test.change(&in)
			require.False(t, in.Valid())
		})
	}
}

func TestEffortInferenceUsesRecentDistinctMealDaysAndExpires(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(ctx, Schema())
	require.NoError(t, err)
	clock := schedule.NewFake(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	repository := NewSQLiteRepository(db, clock)
	report := func(key, date, signal string) {
		t.Helper()
		require.NoError(t, repository.RecordPreference(ctx, PreferenceSignal{WorkspaceID: "home", EventKey: key, RecipeID: "soup",
			Source: "deviation", MealDate: date, SlotName: "dinner", Signal: signal}))
	}
	preference := func() RecipePreference {
		t.Helper()
		state, err := repository.Preferences(ctx, "home")
		require.NoError(t, err)
		return state.Recipes["soup"]
	}
	report("today", "2026-11-30", TooMuchWork)
	report("same-day-new-key", "2026-11-30", TooMuchWork)
	report("missing", "2026-11-29", MissingItems)
	report("too-old", "2026-11-02", TooMuchWork)
	require.Equal(t, RecipePreference{}, preference())
	report("another-day", "2026-11-29", TooMuchWork)
	require.Equal(t, RecipePreference{EffortReports: 2, EffortUntil: "2026-12-27"}, preference())
	clock.Advance(27 * 24 * time.Hour)
	require.Equal(t, RecipePreference{}, preference())
	require.NoError(t, repository.UpdatePreferences(ctx, "home", 0, true))
	report("today", "2026-11-30", TooMuchWork)
	report("another-day", "2026-11-29", TooMuchWork)
	report("since-reset", "2026-12-27", TooMuchWork)
	require.Equal(t, RecipePreference{}, preference())
}
