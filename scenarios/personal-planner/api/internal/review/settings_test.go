package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"personal-planner/internal/workspaceaccess"
)

func TestReminderSettingsStartAtTheTableDefaults(t *testing.T) {
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	settings, err := ReadSettings(t.Context(), db)
	require.NoError(t, err)
	require.True(t, settings.Enabled)
	require.EqualValues(t, 1, settings.Revision)
	require.Len(t, settings.Choices, len(Categories), "every category has a choice")
	for _, c := range Categories {
		require.Equal(t, c.defaultChoice(), settings.Choices[c.Key], c.Key)
		require.False(t, settings.Choices[c.Key].Phone, "phone delivery is opt-in: %s", c.Key)
	}
	require.False(t, settings.AnyPhone())
	require.Equal(t, Choice{On: true, Minute: 17 * 60}, settings.Choices[CategoryDailyReview])
	require.Equal(t, Choice{On: true, Weekday: 1, Minute: 9 * 60}, settings.Choices[CategoryWeeklyReview])
	require.False(t, settings.Choices[CategoryActivityFinished].On, "machine jobs are off by default")
}

func TestReminderSettingsSaveAtTheirRevisionAndKeepOmittedChoices(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	update := SettingsUpdate{Enabled: true, QuietStartMinutes: 21 * 60, QuietEndMinutes: 6 * 60,
		Choices:   map[string]Choice{CategoryWorkBlocks: {On: true, LeadMinutes: 15}, CategoryActivityFinished: {On: true}},
		MutedApps: []string{"nutrition-planner", "nutrition-planner"}}
	saved, err := SaveSettings(ctx, db, update, 1, "")
	require.NoError(t, err)
	require.EqualValues(t, 2, saved.Revision)
	_, err = SaveSettings(ctx, db, update, 1, "")
	require.ErrorIs(t, err, ErrSettingsConflict)

	read, err := ReadSettings(ctx, db)
	require.NoError(t, err)
	require.Equal(t, saved, read)
	require.Equal(t, 15, read.Choices[CategoryWorkBlocks].LeadMinutes)
	require.True(t, read.Choices[CategoryActivityFinished].On)
	require.Equal(t, Categories[0].defaultChoice(), read.Choices[Categories[0].Key], "omitted choices keep their value")
	require.Equal(t, []string{"nutrition-planner"}, read.MutedApps)
	require.True(t, read.AppMuted("nutrition-planner"))

	var recipients int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM reminder_delivery_settings`).Scan(&recipients))
	require.Zero(t, recipients, "an unlinked save names no recipient")
}

func TestPhoneRemindersNeedTheLinkedOwnerWhoseSaveNamesTheRecipient(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	phone := withPhone(map[string]Choice{CategoryCalendarEvents: {LeadMinutes: 10}})
	_, err := SaveSettings(ctx, db, phone, 1, "")
	require.ErrorIs(t, err, ErrPhoneNeedsLinkedOwner)
	saved, err := SaveSettings(ctx, db, phone, 1, fixtureOwner)
	require.NoError(t, err)
	require.True(t, saved.ToPhone(CategoryCalendarEvents))
	recipient, err := readRecipient(ctx, db)
	require.NoError(t, err)
	require.Equal(t, fixtureOwner, recipient)
	saved.Enabled = false
	require.False(t, saved.ToPhone(CategoryCalendarEvents), "pausing stops phone delivery too")
}

func TestReminderSettingsRefuseTimingsTheCategoryDoesNotHave(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	for name, choices := range map[string]map[string]Choice{
		"unknown category":        {"nonexistent": {On: true}},
		"lead too long":           {CategoryWorkBlocks: {On: true, LeadMinutes: 241}},
		"negative lead":           {CategoryCalendarEvents: {On: true, LeadMinutes: -1}},
		"wrap-up with no room":    {CategoryWrapUp: {On: true}},
		"weekly without a day":    {CategoryWeeklyReview: {On: true, Minute: 540}},
		"weekly day out of range": {CategoryWeeklyReview: {On: true, Weekday: 8, Minute: 540}},
		"daily time past the day": {CategoryDailyReview: {On: true, Minute: 1440}},
		"lead on a day category":  {CategoryGoalDates: {On: true, LeadMinutes: 10}},
		"time on a lead category": {CategoryWorkBlocks: {On: true, Minute: 600}},
	} {
		_, err := SaveSettings(ctx, db, SettingsUpdate{Enabled: true, Choices: choices}, 1, fixtureOwner)
		require.ErrorAs(t, err, new(InvalidSettings), name)
	}
	_, err := SaveSettings(ctx, db, SettingsUpdate{Enabled: true, QuietStartMinutes: 1440}, 1, "")
	require.ErrorAs(t, err, new(InvalidSettings))
	_, err = SaveSettings(ctx, db, SettingsUpdate{Enabled: true, MutedApps: []string{" "}}, 1, "")
	require.ErrorAs(t, err, new(InvalidSettings))
}

func TestAPerKindOptInFromBeforeCategoriesCarriesOver(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	_, err := db.ExecContext(ctx, `INSERT INTO reminder_delivery_settings(id,recipient,kinds_json,review_minute,transition_minutes,weekly_review_weekday,weekly_review_minute,revision)
		VALUES ('workspace',?,'["fixed","stop","weekly_review"]',1110,20,5,990,3)`, fixtureOwner)
	require.NoError(t, err)
	settings, err := ReadSettings(ctx, db)
	require.NoError(t, err)
	require.True(t, settings.ToPhone(CategoryCalendarEvents))
	require.Equal(t, Choice{On: true, Phone: true, LeadMinutes: 20}, settings.Choices[CategoryWrapUp])
	require.Equal(t, Choice{On: true, Phone: true, Weekday: 5, Minute: 990}, settings.Choices[CategoryWeeklyReview])
	require.Equal(t, Choice{On: true, Minute: 1110}, settings.Choices[CategoryDailyReview], "the old review time stays, in the app only")
	require.False(t, settings.ToPhone(CategoryWorkBlocks))

	saved, err := SaveSettings(ctx, db, SettingsUpdate{Enabled: true, QuietStartMinutes: 1320, QuietEndMinutes: 420,
		Choices: map[string]Choice{CategoryCalendarEvents: {On: true}}}, 1, fixtureOwner)
	require.NoError(t, err)
	require.True(t, saved.ToPhone(CategoryWeeklyReview), "the first save keeps what was carried over")
	read, err := ReadSettings(ctx, db)
	require.NoError(t, err)
	require.False(t, read.ToPhone(CategoryCalendarEvents), "after a save the category choices are the whole truth")
	require.True(t, read.ToPhone(CategoryWeeklyReview))
}

func TestValidChoicesDocumentGuardsBackups(t *testing.T) {
	require.True(t, ValidChoicesDocument(""))
	require.True(t, ValidChoicesDocument(`{"categories":{"work-blocks":{"on":true,"phone":false,"leadMinutes":5}},"mutedApps":["a"]}`))
	require.False(t, ValidChoicesDocument(`{"categories":{"work-blocks":{"on":true,"leadMinutes":999}}}`))
	require.False(t, ValidChoicesDocument(`{"categories":{"nope":{"on":true}}}`))
	require.False(t, ValidChoicesDocument(`not json`))
}

func TestReadDeliveryReportsTheHonestState(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	state := func(setup func() DeliverySetup, linked bool) DeliveryState {
		t.Helper()
		delivery, err := ReadDelivery(ctx, db, setup, linked)
		require.NoError(t, err)
		require.Equal(t, linked, delivery.PhoneAllowed)
		return delivery.State
	}
	ready := func() DeliverySetup { return DeliveryReady }
	require.Equal(t, DeliveryStateNotLinked, state(ready, false))
	require.Equal(t, DeliveryStateNotConfigured, state(nil, true))
	require.Equal(t, DeliveryStateSenderNotAuthorized, state(func() DeliverySetup { return DeliverySetupRequired }, true))
	require.Equal(t, DeliveryStateAuthorityUnavailable, state(func() DeliverySetup { return DeliveryAuthorityUnavailable }, true))
	require.Equal(t, DeliveryStateReady, state(ready, true), "ready before anything was due")
	_, err := db.ExecContext(ctx, `INSERT INTO reminder_delivery_jobs(id,kind,expires_at,next_attempt_at,state,last_error) VALUES ('a','daily-review',1,1,'unresolved','retry_budget')`)
	require.NoError(t, err)
	require.Equal(t, DeliveryStateFailing, state(ready, true))
	_, err = db.ExecContext(ctx, `INSERT INTO reminder_delivery_jobs(id,kind,expires_at,next_attempt_at,state,accepted_at) VALUES ('b','daily-review',1,1,'accepted',1700000000)`)
	require.NoError(t, err)
	require.Equal(t, DeliveryStateReady, state(ready, true), "the latest acceptance clears the failure")
	_, err = db.ExecContext(ctx, `INSERT INTO reminder_delivery_jobs(id,kind,expires_at,next_attempt_at,state) VALUES ('c','daily-review',1,1,'expired')`)
	require.NoError(t, err)
	require.Equal(t, DeliveryStateReady, state(ready, true), "a reminder that lapsed unsent is not a failure")
}

func TestAppRemindersCoveredOnlyWhenThePlannerWillRemind(t *testing.T) {
	ctx := t.Context()
	db := openDeliveryDB(t, filepath.Join(t.TempDir(), "planner.db"))
	key := workspaceaccess.PartitionKey("bound", "", fixtureOwner)
	setup := DeliveryReady
	ready := func() DeliverySetup { return setup }
	covered := func(app string) bool {
		t.Helper()
		ok, err := AppRemindersCovered(ctx, db, key, app, ready)
		require.NoError(t, err)
		return ok
	}
	require.False(t, covered("nutrition-planner"), "not before the owner sends app time to the phone")
	optIn(t, db, map[string]Choice{CategoryAppTime: {LeadMinutes: 10}})
	require.True(t, covered("nutrition-planner"))
	ok, err := AppRemindersCovered(ctx, db, workspaceaccess.PartitionKey("bound", "", "someone-else"), "nutrition-planner", ready)
	require.NoError(t, err)
	require.False(t, ok, "another workspace's recipient never covers this one")
	ok, err = AppRemindersCovered(ctx, db, key, "nutrition-planner", nil)
	require.NoError(t, err)
	require.False(t, ok, "no sender, no coverage")
	setup = DeliverySetupRequired
	require.False(t, covered("nutrition-planner"), "a revoked sender grant hands reminders back to the app")
	setup = DeliveryReady

	_, err = SaveSettings(ctx, db, SettingsUpdate{Enabled: true, QuietStartMinutes: 1320, QuietEndMinutes: 420, MutedApps: []string{"nutrition-planner"}}, 2, fixtureOwner)
	require.NoError(t, err)
	require.False(t, covered("nutrition-planner"), "a muted app reminds itself")
	require.True(t, covered("another-app"))
	_, err = db.ExecContext(ctx, `INSERT INTO reminder_delivery_jobs(id,kind,expires_at,next_attempt_at,state,last_error) VALUES ('f','app-time',1,1,'unresolved','retry_budget')`)
	require.NoError(t, err)
	require.False(t, covered("another-app"), "failing delivery hands reminders back to the app")
}

// The scenario's Notification Hub manifest declares exactly the table.
func TestNotificationManifestMirrorsTheCategoryTable(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", ".vrooli", "notifications.json"))
	require.NoError(t, err)
	var manifest struct {
		DisplayName string `json:"displayName"`
		Categories  []struct {
			Key, DisplayName, Description, DefaultMinUrgency string
			DefaultEnabled                                   bool
		} `json:"categories"`
	}
	require.NoError(t, json.Unmarshal(raw, &manifest))
	require.Equal(t, "Personal Planner", manifest.DisplayName)
	require.Len(t, manifest.Categories, len(Categories))
	for i, c := range Categories {
		declared := manifest.Categories[i]
		require.Equal(t, c.Key, declared.Key)
		require.Equal(t, c.DisplayName, declared.DisplayName, c.Key)
		require.Equal(t, c.Summary, declared.Description, c.Key)
		require.True(t, declared.DefaultEnabled, "the Planner's own choices gate %s; the Hub must not mute it first", c.Key)
		require.Equal(t, "normal", declared.DefaultMinUrgency)
	}
}
