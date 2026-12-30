package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

// Workspace preferences are one versioned document per workspace: how the
// app looks and where it opens. They never change what the planner computes.
// The document is stored as JSON with string vocabularies so a backup reads
// on its own and new fields arrive with defaults.

const preferencesVersion = 1

// Vocabularies. The first value of each list is the default.
var (
	SkyModes         = []string{"auto", "day", "night"}
	Sceneries        = []string{"full", "reduced", "off"}
	InboxTabs        = []string{"all", "mine", "apps"}
	ReviewModes      = []string{"close_day", "week", "estimates"}
	SettingsPanes    = []string{"appearance", "hours", "planning", "reminders", "calendars", "sharing", "data", "about"}
	CalendarViews    = []string{"week", "day", "month"}
	CalendarLenses   = []string{"everything", "needs_me", "just_so_i_know"}
	CalendarDensity  = []string{"comfortable", "compact"}
	CalendarHourSpan = []string{"yours", "full_day"}
	FyiDisplays      = []string{"lane", "blocks", "hidden"}
	// PreferenceSections are the independently replaceable parts.
	PreferenceSections = []string{"appearance", "navigation", "calendar", "planning"}
)

// Built-in saved views: everything, my time (needs me) and just so I know.
const (
	ViewEverything = "everything"
	ViewMyTime     = "my_time"
	ViewFYI        = "just_so_i_know"
)

// lockedSourceIDs cannot be hidden: the owner's own plan is always shown.
var lockedSourceIDs = []string{"planner.tasks"}

const (
	maxSavedViews     = 20
	maxHiddenSources  = 200
	maxViewNameBytes  = 60
	maxPlaceNameBytes = 120
	maxIDBytes        = 200
)

type SkyPlace struct {
	Name       string  `json:"name"`
	Latitude   float64 `json:"latitude"`
	Longitude  float64 `json:"longitude"`
	FromDevice bool    `json:"fromDevice,omitempty"`
}

type AppearancePreferences struct {
	SkyMode     string    `json:"skyMode"`
	SkyPlace    *SkyPlace `json:"skyPlace,omitempty"`
	Scenery     string    `json:"scenery"`
	AmbientLife bool      `json:"ambientLife"`
	Calm        bool      `json:"calm"`
}

type NavigationPreferences struct {
	// RailCollapsed absent collapses automatically on narrow windows.
	RailCollapsed   *bool  `json:"railCollapsed,omitempty"`
	InboxTab        string `json:"inboxTab"`
	InboxOneAtATime bool   `json:"inboxOneAtATime"`
	ReviewMode      string `json:"reviewMode"`
	SettingsPane    string `json:"settingsPane"`
}

type SavedCalendarView struct {
	ID              string   `json:"id"`
	Name            string   `json:"name,omitempty"`
	Lens            string   `json:"lens"`
	HiddenSourceIDs []string `json:"hiddenSourceIds"`
	FyiDisplay      string   `json:"fyiDisplay"`
	BuiltIn         bool     `json:"builtIn,omitempty"`
}

type CalendarPreferences struct {
	View            string              `json:"view"`
	Lens            string              `json:"lens"`
	Density         string              `json:"density"`
	Hours           string              `json:"hours"`
	ShowWeekends    bool                `json:"showWeekends"`
	ShowFullness    bool                `json:"showFullness"`
	FyiDisplay      string              `json:"fyiDisplay"`
	HiddenSourceIDs []string            `json:"hiddenSourceIds"`
	SavedViews      []SavedCalendarView `json:"savedViews"`
	ActiveViewID    string              `json:"activeViewId"`
}

// PlanningPreferences holds focus behaviour. Estimate padding is owned by
// the review service; an older stored "padEstimates" key is ignored on read
// and dropped on the next write.
type PlanningPreferences struct {
	FocusCountsDown   bool `json:"focusCountsDown"`
	AskActualOnFinish bool `json:"askActualOnFinish"`
}

type Preferences struct {
	Appearance AppearancePreferences `json:"appearance"`
	Navigation NavigationPreferences `json:"navigation"`
	Calendar   CalendarPreferences   `json:"calendar"`
	Planning   PlanningPreferences   `json:"planning"`
	Revision   int64                 `json:"-"`
	UpdatedAt  time.Time             `json:"-"`
}

type UpdatePreferencesInput struct {
	Preferences      Preferences
	ExpectedRevision int64
	// Sections to replace; empty replaces all.
	Sections []string
}

type ErrInvalidPreferences struct{ Field, Reason string }

func (e ErrInvalidPreferences) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

type ErrPreferencesRevisionConflict struct{}

func (ErrPreferencesRevisionConflict) Error() string {
	return "preferences changed; reload before updating"
}

func builtInViews() []SavedCalendarView {
	return []SavedCalendarView{
		{ID: ViewEverything, Lens: "everything", HiddenSourceIDs: []string{}, FyiDisplay: "lane", BuiltIn: true},
		{ID: ViewMyTime, Lens: "needs_me", HiddenSourceIDs: []string{}, FyiDisplay: "hidden", BuiltIn: true},
		{ID: ViewFYI, Lens: "just_so_i_know", HiddenSourceIDs: []string{}, FyiDisplay: "blocks", BuiltIn: true},
	}
}

// DefaultPreferences is the document a new workspace starts with.
func DefaultPreferences() Preferences {
	return Preferences{
		Appearance: AppearancePreferences{SkyMode: SkyModes[0], Scenery: Sceneries[0], AmbientLife: true},
		Navigation: NavigationPreferences{InboxTab: InboxTabs[0], ReviewMode: ReviewModes[0], SettingsPane: SettingsPanes[0]},
		Calendar: CalendarPreferences{
			View: CalendarViews[0], Lens: CalendarLenses[0], Density: CalendarDensity[0], Hours: CalendarHourSpan[0],
			ShowWeekends: true, ShowFullness: true, FyiDisplay: FyiDisplays[0], HiddenSourceIDs: []string{},
			SavedViews: builtInViews(), ActiveViewID: ViewEverything,
		},
		Planning: PlanningPreferences{FocusCountsDown: true, AskActualOnFinish: true},
		Revision: 1,
	}
}

type preferencesDocument struct {
	Version int `json:"version"`
	Preferences
}

// decodePreferences reads a stored document over the defaults, so fields
// added after it was written keep their default values.
func decodePreferences(document string) (Preferences, error) {
	stored := preferencesDocument{Preferences: DefaultPreferences()}
	if err := json.Unmarshal([]byte(document), &stored); err != nil {
		return Preferences{}, err
	}
	if stored.Version < 1 || stored.Version > preferencesVersion {
		return Preferences{}, fmt.Errorf("unsupported preferences version %d", stored.Version)
	}
	return stored.Preferences, nil
}

func encodePreferences(p Preferences) (string, error) {
	raw, err := json.Marshal(preferencesDocument{Version: preferencesVersion, Preferences: p})
	return string(raw), err
}

// ValidPreferencesDocument reports whether a stored or restored document
// decodes and validates.
func ValidPreferencesDocument(document string) bool {
	p, err := decodePreferences(document)
	return err == nil && validatePreferences(p) == nil
}

// FreshPreferencesDocument reports whether a stored document is
// semantically the default preferences. Only the incidental settings pane
// selection made by navigating to Settings may differ from the defaults.
func FreshPreferencesDocument(document string) bool {
	p, err := decodePreferences(document)
	if err != nil || validatePreferences(p) != nil {
		return false
	}
	strict := preferencesDocument{Preferences: DefaultPreferences()}
	decoder := json.NewDecoder(strings.NewReader(document))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&strict); err != nil {
		return false
	}
	d := DefaultPreferences()
	p.Revision, p.UpdatedAt = 0, time.Time{}
	d.Revision, d.UpdatedAt = 0, time.Time{}
	p.Navigation.SettingsPane = d.Navigation.SettingsPane
	return reflect.DeepEqual(canonicalPreferences(p), canonicalPreferences(d))
}

func canonicalPreferences(p Preferences) Preferences {
	if len(p.Calendar.HiddenSourceIDs) == 0 {
		p.Calendar.HiddenSourceIDs = []string{}
	}
	for i := range p.Calendar.SavedViews {
		if len(p.Calendar.SavedViews[i].HiddenSourceIDs) == 0 {
			p.Calendar.SavedViews[i].HiddenSourceIDs = []string{}
		}
	}
	return p
}

func oneOf(field, value string, options []string) error {
	if !slices.Contains(options, value) {
		return ErrInvalidPreferences{field, "must be one of " + strings.Join(options, ", ")}
	}
	return nil
}

func validSourceIDs(field string, ids []string) error {
	if len(ids) > maxHiddenSources {
		return ErrInvalidPreferences{field, fmt.Sprintf("must list at most %d sources", maxHiddenSources)}
	}
	seen := map[string]bool{}
	for _, id := range ids {
		switch {
		case strings.TrimSpace(id) == "" || len(id) > maxIDBytes:
			return ErrInvalidPreferences{field, "source ids must be non-empty and short"}
		case slices.Contains(lockedSourceIDs, id):
			return ErrInvalidPreferences{field, "your own tasks and blocks cannot be hidden"}
		case seen[id]:
			return ErrInvalidPreferences{field, "lists a source twice"}
		}
		seen[id] = true
	}
	return nil
}

func validatePreferences(p Preferences) error {
	a, n, c := p.Appearance, p.Navigation, p.Calendar
	checks := []error{
		oneOf("appearance.sky_mode", a.SkyMode, SkyModes), oneOf("appearance.scenery", a.Scenery, Sceneries),
		oneOf("navigation.inbox_tab", n.InboxTab, InboxTabs), oneOf("navigation.review_mode", n.ReviewMode, ReviewModes),
		oneOf("navigation.settings_pane", n.SettingsPane, SettingsPanes),
		oneOf("calendar.view", c.View, CalendarViews), oneOf("calendar.lens", c.Lens, CalendarLenses),
		oneOf("calendar.density", c.Density, CalendarDensity), oneOf("calendar.hours", c.Hours, CalendarHourSpan),
		oneOf("calendar.fyi_display", c.FyiDisplay, FyiDisplays), validSourceIDs("calendar.hidden_source_ids", c.HiddenSourceIDs),
	}
	if err := firstError(checks...); err != nil {
		return err
	}
	if place := a.SkyPlace; place != nil {
		if strings.TrimSpace(place.Name) == "" || len(place.Name) > maxPlaceNameBytes {
			return ErrInvalidPreferences{"appearance.sky_place.name", "must be a short place name"}
		}
		if math.IsNaN(place.Latitude) || math.IsNaN(place.Longitude) || math.Abs(place.Latitude) > 90 || math.Abs(place.Longitude) > 180 {
			return ErrInvalidPreferences{"appearance.sky_place", "must be a real latitude and longitude"}
		}
	}
	if len(c.SavedViews) > maxSavedViews {
		return ErrInvalidPreferences{"calendar.saved_views", fmt.Sprintf("must hold at most %d views", maxSavedViews)}
	}
	ids := map[string]bool{}
	for i, view := range c.SavedViews {
		field := fmt.Sprintf("calendar.saved_views[%d]", i)
		if strings.TrimSpace(view.ID) == "" || len(view.ID) > maxIDBytes || ids[view.ID] {
			return ErrInvalidPreferences{field + ".id", "must be unique and non-empty"}
		}
		ids[view.ID] = true
		if !view.BuiltIn && (strings.TrimSpace(view.Name) == "" || len(view.Name) > maxViewNameBytes) {
			return ErrInvalidPreferences{field + ".name", fmt.Sprintf("must be 1 to %d bytes", maxViewNameBytes)}
		}
		if err := firstError(oneOf(field+".lens", view.Lens, CalendarLenses), oneOf(field+".fyi_display", view.FyiDisplay, FyiDisplays),
			validSourceIDs(field+".hidden_source_ids", view.HiddenSourceIDs)); err != nil {
			return err
		}
	}
	for _, builtIn := range builtInViews() {
		if !ids[builtIn.ID] {
			return ErrInvalidPreferences{"calendar.saved_views", "must keep the built-in " + builtIn.ID + " view"}
		}
	}
	if c.ActiveViewID != "" && !ids[c.ActiveViewID] {
		return ErrInvalidPreferences{"calendar.active_view_id", "must name a saved view"}
	}
	return nil
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// mergeSections copies the chosen sections of next over current.
func mergeSections(current, next Preferences, sections []string) (Preferences, error) {
	if len(sections) == 0 {
		sections = PreferenceSections
	}
	for _, section := range sections {
		switch section {
		case "appearance":
			current.Appearance = next.Appearance
		case "navigation":
			current.Navigation = next.Navigation
		case "calendar":
			current.Calendar = next.Calendar
		case "planning":
			current.Planning = next.Planning
		default:
			return Preferences{}, ErrInvalidPreferences{"sections", "must name " + strings.Join(PreferenceSections, ", ")}
		}
	}
	return current, nil
}

func readPreferences(ctx context.Context, db database.SQLExecutor, owner string) (Preferences, error) {
	var document string
	var revision, updated int64
	err := db.QueryRowContext(ctx, `SELECT document,revision,updated_at FROM workspace_preferences WHERE owner_subject=? AND id=?`, owner, profileID).
		Scan(&document, &revision, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultPreferences(), nil
	}
	if err != nil {
		return Preferences{}, err
	}
	p, err := decodePreferences(document)
	if err != nil {
		return Preferences{}, fmt.Errorf("stored preferences are unreadable: %w", err)
	}
	p.Revision, p.UpdatedAt = revision, time.Unix(updated, 0).UTC()
	return p, nil
}

func (r *sqliteRepository) GetPreferences(ctx context.Context) (Preferences, error) {
	owner, err := workspaceOwner(ctx)
	if err != nil {
		return Preferences{}, err
	}
	return readPreferences(ctx, r.db, owner)
}

// UpdatePreferences replaces the chosen sections at the expected revision.
// An untouched workspace has no row and is at revision 1.
func (r *sqliteRepository) UpdatePreferences(ctx context.Context, in UpdatePreferencesInput) (Preferences, error) {
	owner, err := workspaceOwner(ctx)
	if err != nil {
		return Preferences{}, err
	}
	db, ok := r.db.(sqlTransactor)
	if !ok {
		return Preferences{}, errors.New("workspace database does not support transactions")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Preferences{}, err
	}
	defer tx.Rollback()
	current, err := readPreferences(ctx, tx, owner)
	if err != nil {
		return Preferences{}, err
	}
	if current.Revision != in.ExpectedRevision {
		return Preferences{}, ErrPreferencesRevisionConflict{}
	}
	next, err := mergeSections(current, in.Preferences, in.Sections)
	if err != nil {
		return Preferences{}, err
	}
	// Only the server decides which views are built in.
	for i := range next.Calendar.SavedViews {
		view := &next.Calendar.SavedViews[i]
		view.BuiltIn = slices.ContainsFunc(builtInViews(), func(b SavedCalendarView) bool { return b.ID == view.ID })
	}
	if err := validatePreferences(next); err != nil {
		return Preferences{}, err
	}
	document, err := encodePreferences(next)
	if err != nil {
		return Preferences{}, err
	}
	now := r.clock.Now().UTC().Unix()
	result, err := tx.ExecContext(ctx, `INSERT INTO workspace_preferences(owner_subject,id,document,revision,updated_at) VALUES(?,?,?,?,?)
		ON CONFLICT(owner_subject,id) DO UPDATE SET document=excluded.document,revision=excluded.revision,updated_at=excluded.updated_at
		WHERE workspace_preferences.revision=?`,
		owner, profileID, document, current.Revision+1, now, current.Revision)
	if err != nil {
		return Preferences{}, err
	}
	if changed, err := result.RowsAffected(); err != nil {
		return Preferences{}, err
	} else if changed != 1 {
		return Preferences{}, ErrPreferencesRevisionConflict{}
	}
	if err := tx.Commit(); err != nil {
		return Preferences{}, err
	}
	return r.GetPreferences(ctx)
}
