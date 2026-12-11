package profile

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTemporaryPrioritiesScope(t *testing.T) {
	var cleared *TemporaryPriorities
	require.NoError(t, cleared.Validate())
	require.False(t, cleared.Matches("2026-11-30", "dinner"))

	meal := TemporaryPriorities{FromDate: "2026-11-30", SlotName: "dinner", CostWeight: .7, EffortWeight: .8}
	require.NoError(t, meal.Validate())
	require.True(t, meal.Matches("2026-11-30", "dinner"))
	require.False(t, meal.Matches("2026-11-30", "lunch"))
	require.False(t, meal.Matches("2026-12-01", "dinner"))

	dates := TemporaryPriorities{FromDate: "2026-11-30", ThroughDate: "2026-12-30", VarietyWeight: 1}
	require.NoError(t, dates.Validate())
	require.True(t, dates.Matches("2026-11-30", "dinner"))
	require.True(t, dates.Matches("2026-12-30", "brunch"))
	require.False(t, dates.Matches("2026-11-29", "dinner"))
	require.False(t, dates.Matches("2026-12-31", "dinner"))

	neutral := TemporaryPriorities{FromDate: "2026-11-30", SlotName: "dinner"}
	require.NoError(t, neutral.Validate())
	require.True(t, neutral.Matches("2026-11-30", "dinner"))
}

func TestTemporaryPrioritiesLocalDateUsesTheSavedTimeZone(t *testing.T) {
	now := time.Date(2026, time.December, 1, 2, 0, 0, 0, time.UTC)
	priorities := &TemporaryPriorities{FromDate: "2026-11-30", CostWeight: 1, TimeZone: "America/Los_Angeles"}
	require.NoError(t, priorities.Validate())
	require.Equal(t, "2026-11-30", priorities.LocalDate(now))
	require.Equal(t, "2026-12-01", (&TemporaryPriorities{}).LocalDate(now))
	require.Equal(t, "2026-12-01", (*TemporaryPriorities)(nil).LocalDate(now))
}

func TestTemporaryPrioritiesRejectsInvalidScopeAndWeights(t *testing.T) {
	for _, tt := range []struct {
		name string
		edit func(*TemporaryPriorities)
	}{
		{"malformed date", func(p *TemporaryPriorities) { p.FromDate = "2026-2-01" }},
		{"reversed range", func(p *TemporaryPriorities) { p.ThroughDate = "2026-11-29" }},
		{"range too long", func(p *TemporaryPriorities) { p.ThroughDate = "2026-12-31" }},
		{"slot on range", func(p *TemporaryPriorities) { p.SlotName = "dinner" }},
		{"unknown time zone", func(p *TemporaryPriorities) { p.TimeZone = "Pacific/Mars" }},
		{"host-local time zone", func(p *TemporaryPriorities) { p.TimeZone = "Local" }},
		{"negative weight", func(p *TemporaryPriorities) { p.EffortWeight = -.1 }},
		{"weight too high", func(p *TemporaryPriorities) { p.EffortWeight = 1.1 }},
		{"nonfinite weight", func(p *TemporaryPriorities) { p.EffortWeight = math.NaN() }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := TemporaryPriorities{FromDate: "2026-11-30", ThroughDate: "2026-12-03", CostWeight: 1}
			tt.edit(&p)
			require.ErrorIs(t, p.Validate(), ErrInvalidTemporaryPriorities)
		})
	}
}
