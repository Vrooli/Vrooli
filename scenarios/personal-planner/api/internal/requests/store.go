package requests

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/apps"
	"personal-planner/internal/calendar"
	"personal-planner/internal/work"
	"personal-planner/internal/workspace"
)

// DB is a workspace database that can run transactions.
type DB interface {
	database.SQLExecutor
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

// Place runs a placement pass now (autoplace.Placer.Run), so a request's
// answer already says where it went. A failed pass leaves the request saved;
// the background runner places it later.
type Place func(context.Context) error

// Store owns time requests and the owner's per-app policies.
type Store struct {
	db      DB
	clock   schedule.Clock
	place   Place
	reminds Reminds
	newID   func() string
}

// NewStore answers each change with a placement pass in db, so a request's
// answer already says where it went.
func NewStore(db DB, clock schedule.Clock, reminds Reminds) *Store {
	return &Store{db: db, clock: clock, place: PlaceNow(db, clock, reminds), reminds: reminds, newID: uuid.NewString}
}

// Limits on what an app may send.
const (
	maxTitleRunes   = 140
	maxNoteRunes    = 500
	maxRouteBytes   = 2000
	maxWindows      = 16
	maxMinutes      = 480
	defaultUnfitDay = "Jan 2"
)

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// validate checks an upsert against the app's registration and resolves
// its defaults.
func validate(app apps.App, in Input) (Input, error) {
	switch {
	case !identifier.MatchString(in.ExternalID):
		return in, ErrInvalid{"external_id", "use 1-128 letters, digits, '.', '_', ':' or '-'"}
	case !identifier.MatchString(in.SourceRevision):
		return in, ErrInvalid{"source_revision", "use 1-128 letters, digits, '.', '_', ':' or '-'"}
	case strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Title) != in.Title || utf8.RuneCountInString(in.Title) > maxTitleRunes || strings.ContainsAny(in.Title, "\x00\r\n"):
		return in, ErrInvalid{"title", fmt.Sprintf("must be 1 to %d printable characters", maxTitleRunes)}
	case utf8.RuneCountInString(in.Note) > maxNoteRunes || strings.ContainsRune(in.Note, 0):
		return in, ErrInvalid{"note", fmt.Sprintf("must be at most %d characters", maxNoteRunes)}
	case len(in.OpenRoute) > maxRouteBytes || !apps.ValidRoute(in.OpenRoute):
		return in, ErrInvalid{"open_url", "must be a path inside the app or an http(s) address"}
	case in.Minutes < 0 || in.Minutes > maxMinutes:
		return in, ErrInvalid{"minutes", fmt.Sprintf("must be between 1 and %d, or 0 for the kind's default", maxMinutes)}
	case in.Hint != "" && in.Hint != PolicyAuto && in.Hint != PolicyAsk:
		return in, ErrInvalid{"placement_hint", "must be auto or ask"}
	case len(in.Preferred) > maxWindows:
		return in, ErrInvalid{"preferred", fmt.Sprintf("at most %d windows", maxWindows)}
	}
	kind, ok := app.Kind(in.Kind)
	if !ok {
		return in, ErrInvalid{"kind", "is not one of the app's registered kinds"}
	}
	in.Kind = kind.ID
	for field, date := range map[string]string{"earliest_local_date": in.EarliestDate, "due_local_date": in.DueDate} {
		if date == "" {
			continue
		}
		if parsed, err := time.Parse(time.DateOnly, date); err != nil || parsed.Format(time.DateOnly) != date {
			return in, ErrInvalid{field, "must be YYYY-MM-DD"}
		}
	}
	if in.EarliestDate != "" && in.DueDate != "" && in.DueDate < in.EarliestDate {
		return in, ErrInvalid{"due_local_date", "must not be before earliest_local_date"}
	}
	if in.NotBefore != 0 || in.NotAfter != 0 {
		if in.NotBefore < 0 || in.NotAfter > 1440 || in.NotBefore >= in.NotAfter {
			return in, ErrInvalid{"not_before_minute", "time-of-day bounds must satisfy 0 <= not_before < not_after <= 1440"}
		}
	}
	for i, w := range in.Preferred {
		field := fmt.Sprintf("preferred[%d]", i)
		if w.StartMinute < 0 || w.EndMinute > 1440 || w.StartMinute >= w.EndMinute {
			return in, ErrInvalid{field, "needs 0 <= start_minute < end_minute <= 1440"}
		}
		if w.Strength < 0 || w.Strength > 1 {
			return in, ErrInvalid{field + ".strength", "must be between 0 and 1"}
		}
		for _, day := range w.Weekdays {
			if day < 1 || day > 7 {
				return in, ErrInvalid{field + ".weekdays", "use ISO weekdays 1 (Monday) to 7"}
			}
		}
	}
	if in.NeedsMe == nil {
		needsMe := app.NeedsMe
		in.NeedsMe = &needsMe
	}
	return in, nil
}

// requestingApp is the registered app behind a caller.
func requestingApp(appID string) (apps.App, error) {
	app, ok := apps.Get(appID)
	if !ok || !app.RequestsTime() {
		return apps.App{}, ErrUnknownApp
	}
	return app, nil
}

// Upsert records an app's request and places it. Repeating the same
// (external id, source revision) changes nothing.
func (s *Store) Upsert(ctx context.Context, appID string, in Input) (View, error) {
	app, err := requestingApp(appID)
	if err != nil {
		return View{}, err
	}
	if !app.AcceptsRequests() {
		return View{}, ErrUnknownApp
	}
	in, err = validate(app, in)
	if err != nil {
		return View{}, err
	}
	changed := false
	err = s.write(ctx, func(tx *sql.Tx) error {
		changed, err = s.upsertTx(ctx, tx, app.ID, in)
		return err
	})
	if err != nil {
		return View{}, err
	}
	if changed {
		s.placeNow(ctx)
	}
	return s.Get(ctx, app.ID, in.ExternalID)
}

// upsertTx writes the request inside tx and reports whether it changed.
func (s *Store) upsertTx(ctx context.Context, tx *sql.Tx, appID string, in Input) (bool, error) {
	preferred, err := json.Marshal(nonNil(in.Preferred))
	if err != nil {
		return false, err
	}
	now := s.clock.Now().UTC().Format(time.RFC3339Nano)
	var id, revision, status string
	err = tx.QueryRowContext(ctx, `SELECT id,source_revision,status FROM time_requests WHERE app_id=? AND external_id=?`, appID, in.ExternalID).Scan(&id, &revision, &status)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		next, err := nextRevision(ctx, tx)
		if err != nil {
			return false, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO time_requests(id,app_id,external_id,source_revision,title,note,open_route,kind,minutes,earliest_date,due_date,
			preferred_json,needs_me,hint,not_before,not_after,status,revision,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,'open',?,?,?)`,
			s.newID(), appID, in.ExternalID, in.SourceRevision, in.Title, in.Note, in.OpenRoute, in.Kind, in.Minutes, in.EarliestDate, in.DueDate,
			string(preferred), *in.NeedsMe, in.Hint, in.NotBefore, in.NotAfter, next, now, now)
		return true, err
	case err != nil:
		return false, err
	case revision == in.SourceRevision && status != "withdrawn":
		return false, nil
	}
	next, err := nextRevision(ctx, tx)
	if err != nil {
		return false, err
	}
	// A new revision replaces the facts. It reopens a request the app had
	// withdrawn; the owner's "no" stands.
	_, err = tx.ExecContext(ctx, `UPDATE time_requests SET source_revision=?,title=?,note=?,open_route=?,kind=?,minutes=?,earliest_date=?,due_date=?,
		preferred_json=?,needs_me=?,hint=?,not_before=?,not_after=?,status=CASE WHEN status='withdrawn' THEN 'open' ELSE status END,
		revision=?,updated_at=? WHERE id=?`, in.SourceRevision, in.Title, in.Note, in.OpenRoute, in.Kind, in.Minutes, in.EarliestDate, in.DueDate,
		string(preferred), *in.NeedsMe, in.Hint, in.NotBefore, in.NotAfter, next, now, id)
	return true, err
}

// Withdraw records that the app no longer needs the time.
func (s *Store) Withdraw(ctx context.Context, appID, externalID string) (View, error) {
	if _, err := requestingApp(appID); err != nil {
		return View{}, err
	}
	changed := false
	err := s.write(ctx, func(tx *sql.Tx) error {
		var err error
		changed, err = s.withdrawTx(ctx, tx, appID, externalID)
		return err
	})
	if err != nil {
		return View{}, err
	}
	if changed {
		s.placeNow(ctx)
	}
	return s.Get(ctx, appID, externalID)
}

func (s *Store) withdrawTx(ctx context.Context, tx *sql.Tx, appID, externalID string) (bool, error) {
	var id, status string
	err := tx.QueryRowContext(ctx, `SELECT id,status FROM time_requests WHERE app_id=? AND external_id=?`, appID, externalID).Scan(&id, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil || status == "withdrawn" {
		return false, err
	}
	next, err := nextRevision(ctx, tx)
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE time_requests SET status='withdrawn',revision=?,updated_at=? WHERE id=?`, next, s.clock.Now().UTC().Format(time.RFC3339Nano), id)
	return true, err
}

// Decide is the owner's answer to a request that asked first: yes lets the
// planner place it, no declines it.
func (s *Store) Decide(ctx context.Context, id string, approve bool) (View, error) {
	err := s.write(ctx, func(tx *sql.Tx) error {
		r, err := loadRow(ctx, tx, `WHERE r.id=?`, id)
		if err != nil {
			return err
		}
		policies, err := readPolicies(ctx, tx)
		if err != nil {
			return err
		}
		if r.state(policies) != stateWaitingRow {
			return ErrNotWaiting
		}
		next, err := nextRevision(ctx, tx)
		if err != nil {
			return err
		}
		query := `UPDATE time_requests SET approved=1,revision=?,updated_at=? WHERE id=?`
		if !approve {
			query = `UPDATE time_requests SET status='declined',revision=?,updated_at=? WHERE id=?`
		}
		_, err = tx.ExecContext(ctx, query, next, s.clock.Now().UTC().Format(time.RFC3339Nano), id)
		return err
	})
	if err != nil {
		return View{}, err
	}
	s.placeNow(ctx)
	views, err := s.views(ctx, s.db, `WHERE r.id=?`, id)
	if err != nil || len(views) == 0 {
		return View{}, errors.Join(err, ErrNotFound)
	}
	return views[0], nil
}

// Reopen takes back the owner's answer to a request that asked first, so
// it waits again. It is refused once the app withdrew the request or the
// owner's policy no longer asks.
func (s *Store) Reopen(ctx context.Context, id string) (View, error) {
	err := s.write(ctx, func(tx *sql.Tx) error {
		r, err := loadRow(ctx, tx, `WHERE r.id=?`, id)
		if err != nil {
			return err
		}
		if r.status == "withdrawn" {
			return ErrNotWaiting
		}
		policies, err := readPolicies(ctx, tx)
		if err != nil {
			return err
		}
		r.approved, r.status = false, "open"
		if r.state(policies) != stateWaitingRow {
			return ErrNotWaiting
		}
		next, err := nextRevision(ctx, tx)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE time_requests SET approved=0,status='open',revision=?,updated_at=? WHERE id=?`,
			next, s.clock.Now().UTC().Format(time.RFC3339Nano), id)
		return err
	})
	if err != nil {
		return View{}, err
	}
	s.placeNow(ctx)
	return s.GetByID(ctx, id)
}

// Get reads one of an app's requests.
func (s *Store) Get(ctx context.Context, appID, externalID string) (View, error) {
	views, err := s.views(ctx, s.db, `WHERE r.app_id=? AND r.external_id=?`, appID, externalID)
	if err != nil {
		return View{}, err
	}
	if len(views) == 0 {
		return View{}, ErrNotFound
	}
	return views[0], nil
}

// GetByID reads one request by Planner's id.
func (s *Store) GetByID(ctx context.Context, id string) (View, error) {
	views, err := s.views(ctx, s.db, `WHERE r.id=?`, id)
	if err != nil {
		return View{}, err
	}
	if len(views) == 0 {
		return View{}, ErrNotFound
	}
	return views[0], nil
}

// List is an app's sync pull (appID "" lists every app, for the owner):
// requests whose revision is after since, and the highest revision seen.
func (s *Store) List(ctx context.Context, appID string, since int64) ([]View, int64, error) {
	where, args := `WHERE r.revision>?`, []any{since}
	if appID != "" {
		where, args = where+` AND r.app_id=?`, append(args, appID)
	}
	views, err := s.views(ctx, s.db, where, args...)
	if err != nil {
		return nil, 0, err
	}
	latest := since
	for _, view := range views {
		latest = max(latest, view.Revision)
	}
	return views, latest, nil
}

// Waiting lists the requests waiting for the owner's yes or no.
func (s *Store) Waiting(ctx context.Context) ([]View, error) {
	views, err := s.views(ctx, s.db, `WHERE r.status='open'`)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(views, func(v View) bool { return v.State != StateWaiting }), nil
}

// Apps lists every registered app that requests time, with the owner's policy.
func (s *Store) Apps(ctx context.Context) ([]AppView, error) {
	policies, err := readPolicies(ctx, s.db)
	if err != nil {
		return nil, err
	}
	open := map[string]int{}
	views, err := s.views(ctx, s.db, `WHERE r.status='open'`)
	if err != nil {
		return nil, err
	}
	for _, view := range views {
		switch view.State {
		case StatePlaced, StateWaiting, StateUnplaceable:
			open[view.AppID]++
		}
	}
	var out []AppView
	for _, app := range apps.All() {
		if !app.RequestsTime() {
			continue
		}
		out = append(out, AppView{App: app, Policy: policies[app.ID], Effective: effectivePolicy(app, policies[app.ID]), OpenRequests: open[app.ID]})
	}
	return out, nil
}

// SetPolicy records the owner's choice for an app; "" returns it to the
// app's default. Placement follows at once.
func (s *Store) SetPolicy(ctx context.Context, appID, policy string) (AppView, error) {
	app, err := requestingApp(appID)
	if err != nil {
		return AppView{}, err
	}
	if policy != "" && policy != PolicyAuto && policy != PolicyAsk && policy != PolicyOff {
		return AppView{}, ErrInvalid{"policy", "must be auto, ask or off"}
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		if policy == "" {
			_, err := tx.ExecContext(ctx, `DELETE FROM request_app_policies WHERE app_id=?`, app.ID)
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO request_app_policies(app_id,policy,updated_at) VALUES(?,?,?)
			ON CONFLICT(app_id) DO UPDATE SET policy=excluded.policy,updated_at=excluded.updated_at`, app.ID, policy, s.clock.Now().UTC().Format(time.RFC3339Nano))
		return err
	})
	if err != nil {
		return AppView{}, err
	}
	s.placeNow(ctx)
	all, err := s.Apps(ctx)
	if err != nil {
		return AppView{}, err
	}
	index := slices.IndexFunc(all, func(a AppView) bool { return a.ID == app.ID })
	return all[index], nil
}

func effectivePolicy(app apps.App, owner string) string {
	if owner != "" {
		return owner
	}
	return app.Placement
}

func (s *Store) placeNow(ctx context.Context) {
	if s.place != nil {
		_ = s.place(ctx)
	}
}

func (s *Store) write(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

func nextRevision(ctx context.Context, db database.SQLExecutor) (int64, error) {
	var revision int64
	err := db.QueryRowContext(ctx, `INSERT INTO time_request_counter(id,revision) VALUES('default',1)
		ON CONFLICT(id) DO UPDATE SET revision=revision+1 RETURNING revision`).Scan(&revision)
	return revision, err
}

func readPolicies(ctx context.Context, db database.SQLExecutor) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_id,policy FROM request_app_policies`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var app, policy string
		if err := rows.Scan(&app, &policy); err != nil {
			return nil, err
		}
		out[app] = policy
	}
	return out, rows.Err()
}

func nonNil(windows []Window) []Window {
	if windows == nil {
		return []Window{}
	}
	return windows
}

// row is one stored request.
type row struct {
	id, app, externalID, sourceRevision, title, note, route, kind string
	minutes                                                       int
	earliest, due                                                 string
	preferred                                                     []Window
	needsMe                                                       bool
	hint                                                          string
	notBefore, notAfter                                           int
	status                                                        string
	approved                                                      bool
	syncedRevision                                                string
	placed                                                        []Block
	outcome, digest                                               string
	revision                                                      int64
	created, updated                                              time.Time
}

const rowColumns = `r.id,r.app_id,r.external_id,r.source_revision,r.title,r.note,r.open_route,r.kind,r.minutes,r.earliest_date,r.due_date,
	r.preferred_json,r.needs_me,r.hint,r.not_before,r.not_after,r.status,r.approved,r.synced_revision,r.placed_json,r.outcome,r.view_digest,
	r.revision,r.created_at,r.updated_at`

func scanRow(scanner interface{ Scan(...any) error }) (row, error) {
	var r row
	var preferred, placed, created, updated string
	err := scanner.Scan(&r.id, &r.app, &r.externalID, &r.sourceRevision, &r.title, &r.note, &r.route, &r.kind, &r.minutes, &r.earliest, &r.due,
		&preferred, &r.needsMe, &r.hint, &r.notBefore, &r.notAfter, &r.status, &r.approved, &r.syncedRevision, &placed, &r.outcome, &r.digest,
		&r.revision, &created, &updated)
	if err != nil {
		return row{}, err
	}
	if err := json.Unmarshal([]byte(preferred), &r.preferred); err != nil {
		return row{}, fmt.Errorf("time request %s preferred windows: %w", r.id, err)
	}
	if err := json.Unmarshal([]byte(placed), &r.placed); err != nil {
		return row{}, fmt.Errorf("time request %s placement: %w", r.id, err)
	}
	r.created, _ = time.Parse(time.RFC3339Nano, created)
	r.updated, _ = time.Parse(time.RFC3339Nano, updated)
	return r, nil
}

func loadRows(ctx context.Context, db database.SQLExecutor, where string, args ...any) ([]row, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+rowColumns+` FROM time_requests r `+where+` ORDER BY r.revision,r.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []row
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadRow(ctx context.Context, db database.SQLExecutor, where string, args ...any) (row, error) {
	rows, err := loadRows(ctx, db, where, args...)
	if err != nil {
		return row{}, err
	}
	if len(rows) == 0 {
		return row{}, ErrNotFound
	}
	return rows[0], nil
}

// The request's own standing before the planner's result is known.
const (
	stateWaitingRow = "waiting"
	stateActiveRow  = "active"
)

// state is the request's standing from its own record and the owner's policy.
func (r row) state(policies map[string]string) string {
	app, _ := apps.Get(r.app)
	switch {
	case r.status == "withdrawn":
		return StateWithdrawn
	case r.status == "declined" || policies[r.app] == PolicyOff:
		return StateDeclined
	}
	placementPolicy := policies[r.app]
	if placementPolicy == "" {
		placementPolicy = r.hint
	}
	if placementPolicy == "" {
		placementPolicy = app.Placement
	}
	if placementPolicy == PolicyAsk && !r.approved {
		return stateWaitingRow
	}
	return stateActiveRow
}

// lengthMinutes is the request's length: its own, else its kind's default.
func (r row) lengthMinutes() int {
	if r.minutes > 0 {
		return r.minutes
	}
	app, _ := apps.Get(r.app)
	if kind, ok := app.Kind(r.kind); ok {
		return kind.DefaultMinutes
	}
	return workspace.DefaultFlexibleMinutes
}

func (r row) originRef() string { return apps.OriginRef(r.app, r.externalID) }

// views composes each matching request's view from its record, the owner's
// policy and what the planner did with its work.
func (s *Store) views(ctx context.Context, db database.SQLExecutor, where string, args ...any) ([]View, error) {
	rows, err := loadRows(ctx, db, where, args...)
	if err != nil {
		return nil, err
	}
	return composeViews(ctx, db, rows, s.clock.Now(), s.reminds)
}

func composeViews(ctx context.Context, db database.SQLExecutor, rows []row, now time.Time, reminds Reminds) ([]View, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	policies, err := readPolicies(ctx, db)
	if err != nil {
		return nil, err
	}
	refs := make([]string, 0, len(rows))
	for _, r := range rows {
		refs = append(refs, r.originRef())
	}
	items, err := work.OriginWorkItems(ctx, db, refs)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	today, err := ownerToday(ctx, db, now)
	if err != nil {
		return nil, err
	}
	blocks, err := calendar.WorkBlocks(ctx, db, ids, today)
	if err != nil {
		return nil, err
	}
	standings, err := calendar.FlexibleStandings(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	covered := map[string]bool{}
	remindsFor := func(app string) (bool, error) {
		if reminds == nil {
			return false, nil
		}
		if ok, seen := covered[app]; seen {
			return ok, nil
		}
		ok, err := reminds(ctx, db, app)
		covered[app] = ok
		return ok, err
	}
	out := make([]View, 0, len(rows))
	for _, r := range rows {
		view := View{ID: r.id, AppID: r.app, ExternalID: r.externalID, SourceRevision: r.sourceRevision, Title: r.title, Note: r.note,
			Kind: r.kind, OpenRoute: r.route, Minutes: r.lengthMinutes(), NeedsMe: r.needsMe, DueDate: r.due, Revision: r.revision, UpdatedAt: r.updated}
		switch state := r.state(policies); state {
		case stateWaitingRow:
			view.State = StateWaiting
		case stateActiveRow:
			if r.needsMe {
				item, ok := items[r.originRef()]
				if ok && item.Status != work.StatusCancelled {
					view.WorkItemID = item.ID
				}
				view.State, view.Blocks, view.UnfitReason = workStanding(item, ok, standings[item.ID], blocks[item.ID])
			} else {
				view.State, view.Blocks, view.UnfitReason = r.ownStanding()
			}
		default:
			view.State = state
		}
		// Only placed work that needs the owner has a reminder to give.
		if view.State == StatePlaced && r.needsMe {
			if view.PlannerReminds, err = remindsFor(r.app); err != nil {
				return nil, fmt.Errorf("read reminder coverage: %w", err)
			}
		}
		out = append(out, view)
	}
	return out, nil
}

// workStanding reads a needs-me request's state from its work item.
func workStanding(item work.WorkItem, exists bool, standing calendar.FlexibleStanding, allocations []calendar.Allocation) (string, []Block, string) {
	switch {
	case !exists:
		return StateUnplaceable, nil, "Not placed yet."
	case item.Status == work.StatusComplete:
		return StateDone, nil, ""
	case item.Status != work.StatusOpen && item.Status != work.StatusInProgress && item.Status != work.StatusBlocked,
		item.Decision == work.DecisionSomeday:
		return StateDeclined, nil, ""
	}
	var blocks []Block
	for _, a := range allocations {
		if !a.Dated {
			blocks = append(blocks, Block{LocalDate: a.LocalDate, StartMinute: a.StartMinutes, Minutes: a.DurationMinutes, Pinned: !a.Flexible})
		}
	}
	switch standing.Outcome {
	case calendar.FlexibleUnplaced:
		if len(blocks) == 0 {
			return StateUnplaceable, nil, "No free time fits in the next four weeks."
		}
	case calendar.FlexibleLate:
		return StatePlaced, blocks, unfitBy(standing.DueDate)
	}
	if len(blocks) == 0 {
		return StateUnplaceable, nil, "Not placed yet."
	}
	return StatePlaced, blocks, ""
}

// ownStanding reads a request that does not need the owner from its record.
func (r row) ownStanding() (string, []Block, string) {
	switch r.outcome {
	case calendar.FlexiblePlaced:
		return StatePlaced, r.placed, ""
	case calendar.FlexibleLate:
		return StatePlaced, r.placed, unfitBy(r.due)
	case calendar.FlexibleUnplaced:
		return StateUnplaceable, nil, "No free time fits in the next four weeks."
	}
	return StateUnplaceable, nil, "Not placed yet."
}

// unfitBy is the owner-facing reason for work placed after its due day.
func unfitBy(due string) string {
	day, err := time.Parse(time.DateOnly, due)
	if err != nil {
		return "Won't fit by its due day."
	}
	return "Won't fit by " + day.Format(defaultUnfitDay) + "."
}

// ownerToday is today in the owner's timezone, as the placer last saw it.
func ownerToday(ctx context.Context, db database.SQLExecutor, now time.Time) (string, error) {
	state, err := calendar.ReadPlacementState(ctx, db)
	if err != nil {
		return "", err
	}
	location, err := workspace.ReadTimezone(ctx, db, state.OwnerSubject)
	if err != nil {
		return "", err
	}
	return now.In(location).Format(time.DateOnly), nil
}

// digest fingerprints a view so a change advances its revision.
func digest(view View) string {
	view.Revision, view.UpdatedAt = 0, time.Time{}
	raw, _ := json.Marshal(view)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

// Placed is one placed stretch of a request that does not need the owner;
// the calendar shows it beside the owner's time without counting it.
type Placed struct {
	RequestID, AppID, Title, OpenRoute, DueDate string
	Block                                       Block
	Late                                        bool
}

// PlacedBeside lists the placed stretches of requests that do not need the
// owner on days start..end (YYYY-MM-DD, inclusive).
func PlacedBeside(ctx context.Context, db database.SQLExecutor, start, end string) ([]Placed, error) {
	rows, err := loadRows(ctx, db, `WHERE r.needs_me=0 AND r.status='open' AND r.outcome IN ('placed','late')`)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil, nil
		}
		return nil, err
	}
	var out []Placed
	for _, r := range rows {
		for _, b := range r.placed {
			if b.LocalDate >= start && b.LocalDate <= end {
				out = append(out, Placed{RequestID: r.id, AppID: r.app, Title: r.title, OpenRoute: r.route, DueDate: r.due, Block: b,
					Late: r.outcome == calendar.FlexibleLate})
			}
		}
	}
	return out, nil
}
