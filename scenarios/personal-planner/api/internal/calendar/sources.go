package calendar

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"personal-planner/internal/apps"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

// Source identities. Rows are derived from live registries on every read;
// only the owner's choices (kind, colour, mute) are stored.
const (
	SourcePlannerTasks    = "planner.tasks"
	SourcePlannerRoutines = "planner.routines"
	appSourcePrefix       = "app:"
	calendarSourcePrefix  = "calendar:"
	machineSourcePrefix   = "machine:"

	SourceKindMe  = "me"
	SourceKindFYI = "fyi"

	SourceGroupPlanner  = "planner"
	SourceGroupCalendar = "calendar"
	SourceGroupApp      = "app"
	SourceGroupMachine  = "machine"
)

// NutritionPlannerApp is the app that owns events with a nutrition or meal origin.
const NutritionPlannerApp = "nutrition-planner"

func AppSourceID(appID string) string { return appSourcePrefix + appID }

func MachineSourceID(group string) string { return machineSourcePrefix + group }

func ConnectedCalendarSourceID(connectionID, calendarID string) string {
	return calendarSourcePrefix + connectionID + ":" + calendarID
}

// sourceColorPalette is the ordered set of colour tokens a source may use.
// Defaults are assigned from it in source order so two sources never share
// a colour until the palette is exhausted.
var sourceColorPalette = []string{"tasks", "routine", "work", "personal", "family", "portfolio", "nooch", "health", "content", "agent", "train", "backup", "deploy"}

// plannerSourceColors names the token Planner's own sources start with.
// Apps start with the colour token in the app registry (internal/apps);
// other sources take the next unused palette token.
var plannerSourceColors = map[string]string{SourcePlannerTasks: "tasks", SourcePlannerRoutines: "routine"}

func SourceColorTokens() []string { return slices.Clone(sourceColorPalette) }

// AppSource is a registered app that can put items on the calendar.
type AppSource struct {
	ID, Name string
	// ColorToken and ActivityColorToken are the registry's starting colours
	// for the app's work row and machine row.
	ColorToken, ActivityColorToken string
	// Work apps send items for the owner to do (an app source, default me).
	// Activity apps report machine work (a machine source, always FYI). An
	// app may do both and then appears in both groups.
	Work, Activity bool
}

// AppRegistry lists registered apps; it is supplied by the composition root
// so this package stays independent of the intake boundary.
type AppRegistry func(context.Context) ([]AppSource, error)

type CalendarSource struct {
	ID, Group, GroupLabel, Name, Kind, ColorToken string
	ConnectionID, SyncStatus                      string
	Locked, Muted, ReadOnly, Shared, Primary      bool
	LastSyncAt                                    time.Time
	Revision                                      int64
}

type UpdateSourceInput struct {
	ID               string
	ExpectedRevision int64
	Kind, ColorToken *string
	Muted            *bool
}

type ErrSourceNotFound struct{ ID string }

func (e ErrSourceNotFound) Error() string { return fmt.Sprintf("calendar source %q not found", e.ID) }

type ErrSourceRevisionConflict struct{ ID string }

func (e ErrSourceRevisionConflict) Error() string {
	return fmt.Sprintf("calendar source %q changed; reload before changing it", e.ID)
}

type sourceSetting struct {
	kind, color string
	muted       bool
	revision    int64
}

// connectedCalendar is one provider calendar recorded by the last sync.
type connectedCalendar struct {
	connectionID, connectionName, status, calendarID, summary, accessRole string
	primary                                                               bool
	lastSync                                                              time.Time
}

func (c connectedCalendar) shared() bool {
	return !c.primary && c.accessRole != "owner"
}

func (c connectedCalendar) defaultKind() string {
	if c.shared() {
		return SourceKindFYI
	}
	return SourceKindMe
}

func readSourceSettings(ctx context.Context, db database.SQLExecutor) (map[string]sourceSetting, error) {
	rows, err := db.QueryContext(ctx, `SELECT source_id,kind,color_token,muted,revision FROM calendar_source_settings`)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return map[string]sourceSetting{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := map[string]sourceSetting{}
	for rows.Next() {
		var id string
		var s sourceSetting
		if err := rows.Scan(&id, &s.kind, &s.color, &s.muted, &s.revision); err != nil {
			return nil, err
		}
		out[id] = s
	}
	return out, rows.Err()
}

func readConnectedCalendars(ctx context.Context, db database.SQLExecutor) ([]connectedCalendar, error) {
	rows, err := db.QueryContext(ctx, `SELECT c.id,c.display_name,c.status,c.last_sync_at,p.calendar_id,p.summary,p.access_role,p.primary_calendar
		FROM provider_calendars p JOIN provider_connections c ON c.id=p.connection_id
		WHERE c.status<>'disconnected' ORDER BY c.display_name,c.id,p.primary_calendar DESC,p.summary,p.calendar_id`)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	var out []connectedCalendar
	for rows.Next() {
		var c connectedCalendar
		var last string
		if err := rows.Scan(&c.connectionID, &c.connectionName, &c.status, &last, &c.calendarID, &c.summary, &c.accessRole, &c.primary); err != nil {
			return nil, err
		}
		if last != "" {
			c.lastSync, _ = time.Parse(time.RFC3339Nano, last)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// sourceKinds resolves the effective kind of every source id for capacity.
type sourceKinds struct {
	settings map[string]sourceSetting
	defaults map[string]string
}

func loadSourceKinds(ctx context.Context, db database.SQLExecutor) (sourceKinds, error) {
	settings, err := readSourceSettings(ctx, db)
	if err != nil {
		return sourceKinds{}, err
	}
	calendars, err := readConnectedCalendars(ctx, db)
	if err != nil {
		return sourceKinds{}, err
	}
	defaults := make(map[string]string, len(calendars))
	for _, c := range calendars {
		defaults[ConnectedCalendarSourceID(c.connectionID, c.calendarID)] = c.defaultKind()
	}
	return sourceKinds{settings: settings, defaults: defaults}, nil
}

func (k sourceKinds) kind(id string) string {
	if id == SourcePlannerTasks {
		return SourceKindMe
	}
	if strings.HasPrefix(id, machineSourcePrefix) {
		return SourceKindFYI
	}
	if s, ok := k.settings[id]; ok && s.kind != "" {
		return s.kind
	}
	if kind, ok := k.defaults[id]; ok {
		return kind
	}
	return SourceKindMe
}

// counts reports whether busy time from the source counts against the day.
func (k sourceKinds) counts(id string) bool { return k.kind(id) == SourceKindMe }

func (r *sqliteRepository) ListSources(ctx context.Context, apps []AppSource) ([]CalendarSource, error) {
	return listSources(ctx, r.db, apps)
}

func listSources(ctx context.Context, db database.SQLExecutor, apps []AppSource) ([]CalendarSource, error) {
	settings, err := readSourceSettings(ctx, db)
	if err != nil {
		return nil, err
	}
	calendars, err := readConnectedCalendars(ctx, db)
	if err != nil {
		return nil, err
	}
	sources := []CalendarSource{
		{ID: SourcePlannerTasks, Group: SourceGroupPlanner, Name: "Your tasks & blocks", Kind: SourceKindMe, Locked: true},
		{ID: SourcePlannerRoutines, Group: SourceGroupPlanner, Name: "Routines", Kind: SourceKindMe},
	}
	for _, c := range calendars {
		sources = append(sources, CalendarSource{
			ID: ConnectedCalendarSourceID(c.connectionID, c.calendarID), Group: SourceGroupCalendar, GroupLabel: c.connectionName,
			Name: c.summary, Kind: c.defaultKind(), ReadOnly: true, Shared: c.shared(), Primary: c.primary,
			ConnectionID: c.connectionID, SyncStatus: c.status, LastSyncAt: c.lastSync,
		})
	}
	preferred := maps.Clone(plannerSourceColors)
	for _, app := range apps {
		if app.Work {
			sources = append(sources, CalendarSource{ID: AppSourceID(app.ID), Group: SourceGroupApp, Name: app.Name, Kind: SourceKindMe, ReadOnly: true})
			preferred[AppSourceID(app.ID)] = app.ColorToken
		}
	}
	for _, app := range apps {
		if app.Activity {
			sources = append(sources, CalendarSource{ID: MachineSourceID(app.ID), Group: SourceGroupMachine, Name: app.Name, Kind: SourceKindFYI, ReadOnly: true, Locked: true})
			preferred[MachineSourceID(app.ID)] = app.ActivityColorToken
		}
	}
	used := map[string]bool{}
	for i := range sources {
		s := &sources[i]
		if saved, ok := settings[s.ID]; ok {
			s.Revision, s.Muted = saved.revision, saved.muted
			if saved.kind != "" && !s.Locked {
				s.Kind = saved.kind
			}
			if saved.color != "" {
				s.ColorToken = saved.color
			}
		}
		if s.ColorToken == "" {
			if token := preferred[s.ID]; token != "" && !used[token] {
				s.ColorToken = token
			}
		}
		if s.ColorToken != "" {
			used[s.ColorToken] = true
		}
	}
	for i := range sources {
		if sources[i].ColorToken == "" {
			sources[i].ColorToken = nextSourceColor(used, i)
			used[sources[i].ColorToken] = true
		}
	}
	return sources, nil
}

func nextSourceColor(used map[string]bool, position int) string {
	for _, token := range sourceColorPalette {
		if !used[token] {
			return token
		}
	}
	return sourceColorPalette[position%len(sourceColorPalette)]
}

func (r *sqliteRepository) UpdateSource(ctx context.Context, in UpdateSourceInput, apps []AppSource) (CalendarSource, error) {
	var updated CalendarSource
	err := r.transact(ctx, func(tx *sql.Tx) error {
		sources, err := listSources(ctx, tx, apps)
		if err != nil {
			return err
		}
		index := slices.IndexFunc(sources, func(s CalendarSource) bool { return s.ID == in.ID })
		if index < 0 {
			return ErrSourceNotFound{in.ID}
		}
		current := sources[index]
		if current.Revision != in.ExpectedRevision {
			return ErrSourceRevisionConflict{in.ID}
		}
		if in.Kind != nil && current.Locked && *in.Kind != current.Kind {
			return ErrInvalidAllocation{"kind", "this source always needs you"}
		}
		settings, err := readSourceSettings(ctx, tx)
		if err != nil {
			return err
		}
		next := settings[in.ID]
		if in.Kind != nil {
			next.kind = *in.Kind
		}
		if in.ColorToken != nil {
			next.color = *in.ColorToken
		}
		if in.Muted != nil {
			next.muted = *in.Muted
		}
		now := r.clock.Now().UTC().Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_source_settings(source_id,kind,color_token,muted,revision,updated_at) VALUES(?,?,?,?,1,?)
			ON CONFLICT(source_id) DO UPDATE SET kind=excluded.kind,color_token=excluded.color_token,muted=excluded.muted,revision=revision+1,updated_at=excluded.updated_at`,
			in.ID, next.kind, next.color, next.muted, now); err != nil {
			return fmt.Errorf("save calendar source: %w", err)
		}
		// A kind change moves busy time in or out of capacity; open proposals
		// on affected days go stale through their constraint digests.
		sources, err = listSources(ctx, tx, apps)
		if err != nil {
			return err
		}
		updated = sources[index]
		return nil
	})
	return updated, err
}

func validateSourceUpdate(in UpdateSourceInput) error {
	if strings.TrimSpace(in.ID) == "" {
		return ErrInvalidAllocation{"id", "required"}
	}
	if in.ExpectedRevision < 0 {
		return ErrInvalidAllocation{"expected_revision", "must not be negative"}
	}
	if in.Kind == nil && in.ColorToken == nil && in.Muted == nil {
		return ErrInvalidAllocation{"source", "change at least one of kind, color_token or muted"}
	}
	if in.Kind != nil && *in.Kind != SourceKindMe && *in.Kind != SourceKindFYI {
		return ErrInvalidAllocation{"kind", "must be me or fyi"}
	}
	if in.ColorToken != nil && !slices.Contains(sourceColorPalette, *in.ColorToken) {
		return ErrInvalidAllocation{"color_token", "must be one of the palette tokens"}
	}
	return nil
}

// PortfolioApp is Portfolio's app id. Portfolio is always a listed app
// source: its actions reach the Inbox, Today and the calendar.
const PortfolioApp = "portfolio"

// WorkSourceIDs names the source row each work item belongs to: the
// registered app its origin reference names ("<app>:<record>", internal/apps),
// else Planner's own tasks row. The feed, Work and Today all use this one rule.
func WorkSourceIDs(ctx context.Context, db database.SQLExecutor, workIDs []string) (map[string]string, error) {
	out := make(map[string]string, len(workIDs))
	for _, id := range workIDs {
		out[id] = SourcePlannerTasks
	}
	if len(workIDs) == 0 {
		return out, nil
	}
	ids := make([]any, 0, len(workIDs))
	for _, id := range workIDs {
		ids = append(ids, id)
	}
	in := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	return out, scanWorkApps(ctx, db, out, `SELECT id,origin_ref FROM work_items WHERE origin_ref<>'' AND id IN (`+in+`)`, ids, apps.OriginApp)
}

// scanWorkApps sets each row's app source. Stores that predate the table or
// column have no app-owned work.
func scanWorkApps(ctx context.Context, db database.SQLExecutor, out map[string]string, query string, args []any, app func(string) string) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") || strings.Contains(err.Error(), "no such column") {
			return nil
		}
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, value string
		if err := rows.Scan(&id, &value); err != nil {
			return err
		}
		if name := app(value); name != "" {
			out[id] = AppSourceID(name)
		}
	}
	return rows.Err()
}
