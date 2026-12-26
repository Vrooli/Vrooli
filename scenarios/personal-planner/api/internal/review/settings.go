package review

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Reminder settings are one portable record per workspace
// (reminder_preferences): the pause switch, quiet hours, a choice per
// category and the apps the owner muted. Phone delivery also needs a
// recipient, which only the verified linked owner can name; it is kept apart
// in reminder_delivery_settings so a backup never carries it.

// Choice is the owner's choice for one category. Timing fields the category
// does not use are zero.
type Choice struct {
	On          bool `json:"on"`
	Phone       bool `json:"phone"`
	LeadMinutes int  `json:"leadMinutes,omitempty"`
	Minute      int  `json:"minute,omitempty"`
	// Weekday is ISO (1 = Monday .. 7 = Sunday).
	Weekday int `json:"weekday,omitempty"`
}

// Settings are the effective reminder settings: every category has a choice.
type Settings struct {
	Enabled           bool
	QuietStartMinutes int
	QuietEndMinutes   int
	Choices           map[string]Choice
	MutedApps         []string
	// Revision starts at 1 and grows with each save.
	Revision int64
}

// SettingsUpdate replaces the fields it carries. Choices omitted keep their
// current value.
type SettingsUpdate struct {
	Enabled           bool
	QuietStartMinutes int
	QuietEndMinutes   int
	Choices           map[string]Choice
	MutedApps         []string
}

// storedChoices is the JSON document in reminder_preferences.choices_json.
type storedChoices struct {
	Categories map[string]Choice `json:"categories"`
	MutedApps  []string          `json:"mutedApps"`
}

const (
	maxLeadMinutes = 240
	maxMutedApps   = 64
	maxAppIDBytes  = 100
)

// ErrSettingsConflict reports that the settings changed since they were read.
var ErrSettingsConflict = errors.New("reminder settings changed; reload before saving")

// ErrPhoneNeedsLinkedOwner refuses phone delivery in a workspace with no
// verified, linked owner: there is nobody to send it to.
var ErrPhoneNeedsLinkedOwner = errors.New("phone reminders need a workspace linked to your Vrooli account")

// InvalidSettings explains a refused setting in one plain sentence.
type InvalidSettings struct{ Reason string }

func (e InvalidSettings) Error() string { return e.Reason }

// Active reports whether the category reminds at all.
func (s Settings) Active(category string) bool { return s.Enabled && s.Choices[category].On }

// ToPhone reports whether the category also goes to the phone.
func (s Settings) ToPhone(category string) bool {
	return s.Active(category) && s.Choices[category].Phone
}

// AppMuted reports whether the owner turned reminders for app off.
func (s Settings) AppMuted(app string) bool { return slices.Contains(s.MutedApps, app) }

// AnyPhone reports whether any category goes to the phone.
func (s Settings) AnyPhone() bool {
	for key := range s.Choices {
		if s.ToPhone(key) {
			return true
		}
	}
	return false
}

func defaultChoices() map[string]Choice {
	out := make(map[string]Choice, len(Categories))
	for _, c := range Categories {
		out[c.Key] = c.defaultChoice()
	}
	return out
}

// ReadSettings returns the workspace's effective reminder settings.
func ReadSettings(ctx context.Context, db SQLExecutor) (Settings, error) {
	var enabled int
	var raw string
	settings := Settings{Choices: defaultChoices(), MutedApps: []string{}}
	err := db.QueryRowContext(ctx, `SELECT enabled,quiet_start_minutes,quiet_end_minutes,choices_json,revision FROM reminder_preferences WHERE id='workspace'`).
		Scan(&enabled, &settings.QuietStartMinutes, &settings.QuietEndMinutes, &raw, &settings.Revision)
	if err != nil {
		return Settings{}, fmt.Errorf("read reminder settings: %w", err)
	}
	settings.Enabled = enabled != 0
	if raw == "" {
		return settings, overlayLegacyDelivery(ctx, db, &settings)
	}
	stored, err := decodeChoices(raw)
	if err != nil {
		return Settings{}, err
	}
	for key, choice := range stored.Categories {
		// A category retired from the table is ignored, never an error.
		if _, ok := categoryByKey[key]; ok {
			settings.Choices[key] = choice
		}
	}
	settings.MutedApps = append(settings.MutedApps, stored.MutedApps...)
	return settings, nil
}

func decodeChoices(raw string) (storedChoices, error) {
	var stored storedChoices
	if strings.TrimSpace(raw) == "" {
		return stored, nil
	}
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return storedChoices{}, fmt.Errorf("read reminder choices: %w", err)
	}
	return stored, nil
}

// ValidChoicesDocument reports whether a backup's choices_json reads and
// validates; an empty document is the never-saved state.
func ValidChoicesDocument(raw string) bool {
	stored, err := decodeChoices(raw)
	if err != nil {
		return false
	}
	return validateChoices(stored.Categories) == nil && validateMutedApps(stored.MutedApps) == nil
}

// legacyKinds maps the notice kinds of the former per-kind delivery list
// onto today's categories, for workspaces that saved one before categories.
var legacyKinds = map[string][]string{
	"fixed": {CategoryCalendarEvents}, "connection": {CategoryCalendarConnection},
	"upcoming": {CategoryWorkBlocks, CategoryAppTime}, "portfolio": {CategoryPortfolioActions, CategoryLineReviews},
	"overdue": {CategoryWorkOverdue}, "goal": {CategoryGoalDates}, "risk": {CategoryPlanRisk},
	"review": {CategoryDailyReview}, "weekly_review": {CategoryWeeklyReview},
	"focus": {CategoryFocusBoundary}, "stop": {CategoryWrapUp}, "activity_finished": {CategoryActivityFinished},
}

// overlayLegacyDelivery carries a pre-category phone opt-in into the
// category choices until the owner first saves under categories. The legacy
// columns of reminder_delivery_settings are read only here.
func overlayLegacyDelivery(ctx context.Context, db SQLExecutor, settings *Settings) error {
	var raw string
	var reviewMinute, transition, weekday, weeklyMinute int
	err := db.QueryRowContext(ctx, `SELECT kinds_json,review_minute,transition_minutes,weekly_review_weekday,weekly_review_minute FROM reminder_delivery_settings WHERE id='workspace'`).
		Scan(&raw, &reviewMinute, &transition, &weekday, &weeklyMinute)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read former reminder delivery: %w", err)
	}
	var kinds []string
	if err := json.Unmarshal([]byte(raw), &kinds); err != nil {
		return fmt.Errorf("read former reminder delivery: %w", err)
	}
	for _, kind := range kinds {
		for _, key := range legacyKinds[kind] {
			choice := settings.Choices[key]
			choice.On, choice.Phone = true, true
			settings.Choices[key] = choice
		}
	}
	daily := settings.Choices[CategoryDailyReview]
	daily.Minute = reviewMinute
	settings.Choices[CategoryDailyReview] = daily
	weekly := settings.Choices[CategoryWeeklyReview]
	weekly.Weekday, weekly.Minute = weekday, weeklyMinute
	settings.Choices[CategoryWeeklyReview] = weekly
	if transition > 0 {
		wrap := settings.Choices[CategoryWrapUp]
		wrap.LeadMinutes = transition
		settings.Choices[CategoryWrapUp] = wrap
	}
	return nil
}

// SaveSettings replaces the settings at expectedRevision (the revision last
// read). linkedOwner is the verified canonical owner of a bound workspace, or
// "" when there is none; only a linked owner may choose phone delivery, and
// their save names them as the recipient.
func SaveSettings(ctx context.Context, db SQLExecutor, update SettingsUpdate, expectedRevision int64, linkedOwner string) (Settings, error) {
	current, err := ReadSettings(ctx, db)
	if err != nil {
		return Settings{}, err
	}
	next := current
	next.Enabled, next.QuietStartMinutes, next.QuietEndMinutes = update.Enabled, update.QuietStartMinutes, update.QuietEndMinutes
	next.Choices = make(map[string]Choice, len(current.Choices))
	for key, choice := range current.Choices {
		next.Choices[key] = choice
	}
	for key, choice := range update.Choices {
		next.Choices[key] = choice
	}
	next.MutedApps = dedupe(update.MutedApps)
	if err := validateSettings(next); err != nil {
		return Settings{}, err
	}
	if linkedOwner == "" && next.AnyPhone() {
		return Settings{}, ErrPhoneNeedsLinkedOwner
	}
	raw, err := json.Marshal(storedChoices{Categories: next.Choices, MutedApps: next.MutedApps})
	if err != nil {
		return Settings{}, err
	}
	tx, err := beginTx(ctx, db)
	if err != nil {
		return Settings{}, err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE reminder_preferences
		SET enabled=?,quiet_start_minutes=?,quiet_end_minutes=?,choices_json=?,revision=revision+1,updated_at=datetime('now')
		WHERE id='workspace' AND revision=?`,
		boolInt(next.Enabled), next.QuietStartMinutes, next.QuietEndMinutes, string(raw), expectedRevision)
	if err != nil {
		return Settings{}, fmt.Errorf("save reminder settings: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil {
		return Settings{}, err
	} else if n != 1 {
		return Settings{}, ErrSettingsConflict
	}
	if linkedOwner != "" {
		// The legacy per-kind columns are inert once categories are saved.
		if _, err := tx.ExecContext(ctx, `INSERT INTO reminder_delivery_settings(id,recipient,kinds_json,review_minute) VALUES ('workspace',?,'[]',0)
			ON CONFLICT(id) DO UPDATE SET recipient=excluded.recipient`, linkedOwner); err != nil {
			return Settings{}, fmt.Errorf("save reminder recipient: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Settings{}, err
	}
	next.Revision = expectedRevision + 1
	return next, nil
}

// readRecipient is the canonical owner named by the linked owner's last save.
func readRecipient(ctx context.Context, db SQLExecutor) (string, error) {
	var recipient string
	err := db.QueryRowContext(ctx, `SELECT recipient FROM reminder_delivery_settings WHERE id='workspace'`).Scan(&recipient)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return recipient, err
}

func validateSettings(s Settings) error {
	if s.QuietStartMinutes < 0 || s.QuietStartMinutes >= 1440 || s.QuietEndMinutes < 0 || s.QuietEndMinutes >= 1440 {
		return InvalidSettings{"Quiet hours must be times within the day."}
	}
	if err := validateChoices(s.Choices); err != nil {
		return err
	}
	return validateMutedApps(s.MutedApps)
}

func validateChoices(choices map[string]Choice) error {
	for key, choice := range choices {
		category, ok := categoryByKey[key]
		if !ok {
			return InvalidSettings{"That reminder type is not known."}
		}
		lead, minute, weekday := 0, 0, 0
		switch category.Timing {
		case TimingLead:
			lead = choice.LeadMinutes
			if lead < 0 || lead > maxLeadMinutes {
				return InvalidSettings{"Lead time must be between 0 and 240 minutes."}
			}
			// Wrapping up needs some room before the event.
			if key == CategoryWrapUp && choice.On && lead == 0 {
				return InvalidSettings{"Wrap-up reminders need at least one minute before the event."}
			}
		case TimingDaily, TimingWeekly:
			minute = choice.Minute
			if minute < 0 || minute >= 1440 {
				return InvalidSettings{"Reminder time must be within the day."}
			}
			if category.Timing == TimingWeekly {
				weekday = choice.Weekday
				if weekday < 1 || weekday > 7 {
					return InvalidSettings{"Choose a day of the week for the weekly review."}
				}
			}
		}
		if choice.LeadMinutes != lead || choice.Minute != minute || choice.Weekday != weekday {
			return InvalidSettings{"That reminder type has no such timing."}
		}
	}
	return nil
}

func validateMutedApps(apps []string) error {
	if len(apps) > maxMutedApps {
		return InvalidSettings{"Too many apps are listed."}
	}
	for _, app := range apps {
		if strings.TrimSpace(app) == "" || len(app) > maxAppIDBytes {
			return InvalidSettings{"An app id is not valid."}
		}
	}
	return nil
}

func dedupe(values []string) []string {
	out := []string{}
	for _, v := range values {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
