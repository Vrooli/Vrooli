package workspace

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"
)

func TestLongestDayMinutesFollowsTheWeeklyHours(t *testing.T) {
	require.Equal(t, 0, LongestDayMinutes(nil), "every day off")
	require.Equal(t, 540, LongestDayMinutes(DefaultWeeklyHours("UTC")), "default week: 09:00-18:00")
	require.Equal(t, 480, LongestDayMinutes([]AvailabilityWindow{
		{Weekday: 1, StartMinute: 540, EndMinute: 720}, {Weekday: 1, StartMinute: 780, EndMinute: 1080}, // Mon 3h + 5h
		{Weekday: 7, StartMinute: 600, EndMinute: 660}, // Sunday is ISO 7
	}))
	require.Equal(t, 240, LongestDayMinutes([]AvailabilityWindow{
		// Overlapping rules for one weekday are counted once.
		{Weekday: 3, StartMinute: 540, EndMinute: 720}, {Weekday: 3, StartMinute: 600, EndMinute: 780},
	}))
}

func TestPreferencesStartAtDefaultsAndReplaceOnlyChosenSections(t *testing.T) {
	db := workspaceTestDB(t)
	repo := NewSQLiteRepository(db, schedule.System())
	owner, other := workspaceTestContext("owner-a"), workspaceTestContext("owner-b")

	initial, err := repo.GetPreferences(owner)
	require.NoError(t, err)
	require.Equal(t, DefaultPreferences(), initial)
	require.EqualValues(t, 1, initial.Revision)
	require.Equal(t, "everything", initial.Calendar.ActiveViewID)
	require.Len(t, initial.Calendar.SavedViews, 3)

	next := initial
	next.Appearance.SkyMode, next.Appearance.Calm = "night", true
	next.Calendar.View = "month" // not in the chosen sections, so ignored
	updated, err := repo.UpdatePreferences(owner, UpdatePreferencesInput{Preferences: next, ExpectedRevision: 1, Sections: []string{"appearance"}})
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Revision)
	require.Equal(t, "night", updated.Appearance.SkyMode)
	require.True(t, updated.Appearance.Calm)
	require.Equal(t, "week", updated.Calendar.View)

	_, err = repo.UpdatePreferences(owner, UpdatePreferencesInput{Preferences: next, ExpectedRevision: 1})
	require.ErrorAs(t, err, new(ErrPreferencesRevisionConflict))

	untouched, err := repo.GetPreferences(other)
	require.NoError(t, err)
	require.EqualValues(t, 1, untouched.Revision, "preferences are per owner")

	saved := updated
	saved.Calendar.HiddenSourceIDs = []string{"calendar:google:family"}
	saved.Calendar.SavedViews = append(saved.Calendar.SavedViews, SavedCalendarView{ID: "focus", Name: "Focus", Lens: "needs_me", HiddenSourceIDs: []string{"app:portfolio"}, FyiDisplay: "hidden", BuiltIn: true})
	saved.Calendar.ActiveViewID = "focus"
	stored, err := repo.UpdatePreferences(owner, UpdatePreferencesInput{Preferences: saved, ExpectedRevision: 2, Sections: []string{"calendar"}})
	require.NoError(t, err)
	require.False(t, stored.Calendar.SavedViews[3].BuiltIn, "the client cannot mark its own view built in")
	require.Equal(t, []string{"calendar:google:family"}, stored.Calendar.HiddenSourceIDs)
}

func TestPreferencesRejectInvalidDocuments(t *testing.T) {
	db := workspaceTestDB(t)
	repo := NewSQLiteRepository(db, schedule.System())
	owner := workspaceTestContext("owner-a")
	cases := map[string]func(*Preferences){
		"unspecified enum":    func(p *Preferences) { p.Navigation.InboxTab = "" },
		"hide own tasks":      func(p *Preferences) { p.Calendar.HiddenSourceIDs = []string{"planner.tasks"} },
		"duplicate hidden":    func(p *Preferences) { p.Calendar.HiddenSourceIDs = []string{"a", "a"} },
		"missing active view": func(p *Preferences) { p.Calendar.ActiveViewID = "gone" },
		"drop built-in view":  func(p *Preferences) { p.Calendar.SavedViews = p.Calendar.SavedViews[:2] },
		"unnamed custom view": func(p *Preferences) {
			p.Calendar.SavedViews = append(p.Calendar.SavedViews, SavedCalendarView{ID: "x", Lens: "everything", FyiDisplay: "lane"})
		},
		"impossible latitude":  func(p *Preferences) { p.Appearance.SkyPlace = &SkyPlace{Name: "Nowhere", Latitude: 91} },
		"bad saved view lens":  func(p *Preferences) { p.Calendar.SavedViews[0].Lens = "mine" },
		"bad sky mode":         func(p *Preferences) { p.Appearance.SkyMode = "dusk" },
		"bad fyi display mode": func(p *Preferences) { p.Calendar.FyiDisplay = "inline" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := DefaultPreferences()
			mutate(&p)
			_, err := repo.UpdatePreferences(owner, UpdatePreferencesInput{Preferences: p, ExpectedRevision: 1})
			require.ErrorAs(t, err, new(ErrInvalidPreferences))
		})
	}
	_, err := repo.UpdatePreferences(owner, UpdatePreferencesInput{Preferences: DefaultPreferences(), ExpectedRevision: 1, Sections: []string{"colours"}})
	require.ErrorAs(t, err, new(ErrInvalidPreferences))
}

func TestPreferencesDocumentReadsOlderDocumentsOverDefaults(t *testing.T) {
	// A document written before the planning section existed keeps its defaults.
	p, err := decodePreferences(`{"version":1,"appearance":{"skyMode":"day","scenery":"off","ambientLife":false,"calm":true}}`)
	require.NoError(t, err)
	require.Equal(t, "day", p.Appearance.SkyMode)
	require.Equal(t, DefaultPreferences().Planning, p.Planning)
	require.True(t, ValidPreferencesDocument(`{"version":1}`))
	require.False(t, ValidPreferencesDocument(`{"version":2}`))
	require.False(t, ValidPreferencesDocument(`{"version":1,"calendar":{"hiddenSourceIds":["planner.tasks"]}}`))

	// The retired padEstimates key (padding now lives in review) is ignored.
	retired := `{"version":1,"planning":{"focusCountsDown":false,"askActualOnFinish":true,"padEstimates":true}}`
	require.True(t, ValidPreferencesDocument(retired))
	p, err = decodePreferences(retired)
	require.NoError(t, err)
	require.Equal(t, PlanningPreferences{FocusCountsDown: false, AskActualOnFinish: true}, p.Planning)
}
