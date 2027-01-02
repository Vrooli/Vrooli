package access

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
)

// keptEvents is how many events stay on record.
const keptEvents = 1000

// SavedKind says why an application was saved.
type SavedKind string

const (
	// SavedRemoved is a copy made right before the application was removed.
	SavedRemoved SavedKind = "removed"
	// SavedWildcard is the wildcard application while it was in order.
	SavedWildcard SavedKind = "wildcard"
)

// Saved is an Access application kept whole.
type Saved struct {
	ID          string
	Kind        SavedKind
	Application Application
	// Address is the pattern that made it matter.
	Address    string
	Reason     string
	SavedAt    time.Time
	RestoredAt time.Time
}

// Closure is an address taken off the tunnel because it was open.
type Closure struct {
	Host      string
	Reason    string
	ComesBack string
	ClosedAt  time.Time
	Tries     int
	NextTryAt time.Time
}

// Declaration is a person's decision that an address is open to everyone.
type Declaration struct {
	Host       string
	Reason     string
	DeclaredBy string
	DeclaredAt time.Time
}

// Event is one thing found or done.
type Event struct {
	At   time.Time
	Host string
	Text string
	Step *Step
}

// Notice is one message to the person.
type Notice struct {
	ID, Title, Body, Urgency string
	// Since is when the first thing it is about happened.
	Since time.Time
}

// watched is what is remembered about an address that isn't in order.
type watched struct {
	openSince, openLast, unknownSince time.Time
	told                              string
}

// Store keeps the access domain's records.
type Store struct{ db database.SQLExecutor }

// NewStore builds the store over the scenario's database.
func NewStore(db database.SQLExecutor) *Store { return &Store{db} }

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func (s *Store) exec(ctx context.Context, what, query string, args ...any) error {
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

// rows reads all of a query before it returns, because the database has one
// connection and an open cursor would hold it.
func rows[T any](ctx context.Context, s *Store, what string, scan func(*reader) T, query string, args ...any) ([]T, error) {
	found, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	defer func() { _ = found.Close() }()
	var out []T
	for found.Next() {
		r := &reader{row: found}
		item := scan(r)
		if r.err != nil {
			return nil, fmt.Errorf("%s: %w", what, r.err)
		}
		out = append(out, item)
	}
	if err := found.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return out, nil
}

// reader scans one row and keeps the first error.
type reader struct {
	row *sql.Rows
	err error
}

func (r *reader) into(targets ...any) {
	if r.err == nil {
		r.err = r.row.Scan(targets...)
	}
}

func (r *reader) time(raw string) time.Time {
	if raw == "" || r.err != nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	r.err = err
	return t
}

// Save keeps an application whole and returns its record. The same content
// saved for the same reason twice is one record, so a crash between saving and
// removing leaves no second copy.
func (s *Store) Save(ctx context.Context, kind SavedKind, app Application, address, reason string, now time.Time) (Saved, error) {
	if len(app.Raw) == 0 {
		return Saved{}, errors.New("save an Access application: nothing was read of it")
	}
	have, err := s.SavedApplications(ctx)
	if err != nil {
		return Saved{}, err
	}
	for _, h := range have {
		if h.Kind != kind || h.Address != address {
			continue
		}
		if h.Application.ID == app.ID && h.RestoredAt.IsZero() && sameContent(h.Application.Raw, app.Raw) {
			return h, nil
		}
		if kind == SavedWildcard {
			// Only the newest copy of a wildcard counts, so one that went back
			// to an older wording is saved again.
			break
		}
	}
	saved := Saved{ID: uuid.NewString(), Kind: kind, Application: app, Address: address, Reason: reason, SavedAt: now.UTC()}
	return saved, s.exec(ctx, "save an Access application",
		`INSERT INTO access_saved_applications (id, kind, application_id, name, address, body, reason, saved_at) VALUES (?,?,?,?,?,?,?,?)`,
		saved.ID, string(kind), app.ID, app.Name, address, string(app.Raw), reason, stamp(now))
}

// SavedApplications lists them, newest first.
func (s *Store) SavedApplications(ctx context.Context) ([]Saved, error) {
	return rows(ctx, s, "list the saved Access applications", func(r *reader) Saved {
		var v Saved
		var body, savedAt, restoredAt string
		r.into(&v.ID, &v.Kind, &v.Address, &body, &v.Reason, &savedAt, &restoredAt)
		if r.err == nil {
			v.Application, r.err = parseApplication(json.RawMessage(body))
		}
		v.SavedAt, v.RestoredAt = r.time(savedAt), r.time(restoredAt)
		return v
	}, `SELECT id, kind, address, body, reason, saved_at, restored_at FROM access_saved_applications ORDER BY rowid DESC`)
}

// MarkRestored records that a copy was put back.
func (s *Store) MarkRestored(ctx context.Context, id string, now time.Time) error {
	return s.exec(ctx, "mark a saved application", `UPDATE access_saved_applications SET restored_at = ? WHERE id = ?`, stamp(now), id)
}

func (s *Store) watched(ctx context.Context) (map[string]watched, error) {
	type entry struct {
		host string
		w    watched
	}
	list, err := rows(ctx, s, "read what was seen", func(r *reader) entry {
		var e entry
		var since, last, unknown string
		r.into(&e.host, &since, &last, &unknown, &e.w.told)
		e.w.openSince, e.w.openLast, e.w.unknownSince = r.time(since), r.time(last), r.time(unknown)
		return e
	}, `SELECT hostname, open_since, open_last, unknown_since, told FROM access_watch`)
	out := make(map[string]watched, len(list))
	for _, e := range list {
		out[e.host] = e.w
	}
	return out, err
}

// setWatched records what is seen at a host. The zero value forgets it.
func (s *Store) setWatched(ctx context.Context, host string, w watched) error {
	if w == (watched{}) {
		return s.exec(ctx, "forget what was seen", `DELETE FROM access_watch WHERE hostname = ?`, host)
	}
	return s.exec(ctx, "remember what was seen", `INSERT INTO access_watch (hostname, open_since, open_last, unknown_since, told) VALUES (?,?,?,?,?)
ON CONFLICT(hostname) DO UPDATE SET open_since=excluded.open_since, open_last=excluded.open_last, unknown_since=excluded.unknown_since, told=excluded.told`,
		host, stamp(w.openSince), stamp(w.openLast), stamp(w.unknownSince), w.told)
}

// Closures lists the closed addresses.
func (s *Store) Closures(ctx context.Context) (map[string]Closure, error) {
	list, err := rows(ctx, s, "list the closed addresses", func(r *reader) Closure {
		var c Closure
		var closed, next string
		r.into(&c.Host, &c.Reason, &c.ComesBack, &closed, &c.Tries, &next)
		c.ClosedAt, c.NextTryAt = r.time(closed), r.time(next)
		return c
	}, `SELECT hostname, reason, comes_back, closed_at, tries, next_try_at FROM access_closures`)
	out := make(map[string]Closure, len(list))
	for _, c := range list {
		out[c.Host] = c
	}
	return out, err
}

func (s *Store) setClosure(ctx context.Context, c Closure) error {
	return s.exec(ctx, "record a closed address", `INSERT INTO access_closures (hostname, reason, comes_back, closed_at, tries, next_try_at) VALUES (?,?,?,?,?,?)
ON CONFLICT(hostname) DO UPDATE SET reason=excluded.reason, comes_back=excluded.comes_back, tries=excluded.tries, next_try_at=excluded.next_try_at`,
		c.Host, c.Reason, c.ComesBack, stamp(c.ClosedAt), c.Tries, stamp(c.NextTryAt))
}

func (s *Store) dropClosure(ctx context.Context, host string) error {
	return s.exec(ctx, "forget a closed address", `DELETE FROM access_closures WHERE hostname = ?`, host)
}

// Declarations lists the addresses declared public.
func (s *Store) Declarations(ctx context.Context) (map[string]Declaration, error) {
	list, err := rows(ctx, s, "list the addresses declared public", func(r *reader) Declaration {
		var d Declaration
		var at string
		r.into(&d.Host, &d.Reason, &d.DeclaredBy, &at)
		d.DeclaredAt = r.time(at)
		return d
	}, `SELECT hostname, reason, declared_by, declared_at FROM access_declarations`)
	out := make(map[string]Declaration, len(list))
	for _, d := range list {
		out[d.Host] = d
	}
	return out, err
}

func (s *Store) setDeclaration(ctx context.Context, d Declaration) error {
	return s.exec(ctx, "declare an address public", `INSERT INTO access_declarations (hostname, reason, declared_by, declared_at) VALUES (?,?,?,?)
ON CONFLICT(hostname) DO UPDATE SET reason=excluded.reason, declared_by=excluded.declared_by, declared_at=excluded.declared_at`,
		d.Host, d.Reason, d.DeclaredBy, stamp(d.DeclaredAt))
}

func (s *Store) dropDeclaration(ctx context.Context, host string) error {
	return s.exec(ctx, "take a declaration back", `DELETE FROM access_declarations WHERE hostname = ?`, host)
}

func (s *Store) addEvent(ctx context.Context, e Event) error {
	step := ""
	if e.Step != nil {
		raw, err := json.Marshal(e.Step)
		if err != nil {
			return err
		}
		step = string(raw)
	}
	if err := s.exec(ctx, "record an event", `INSERT INTO access_events (at, hostname, text, step) VALUES (?,?,?,?)`, stamp(e.At), e.Host, e.Text, step); err != nil {
		return err
	}
	return s.exec(ctx, "trim the events", `DELETE FROM access_events WHERE id <= (SELECT MAX(id) FROM access_events) - ?`, keptEvents)
}

// Events lists the newest events first.
func (s *Store) Events(ctx context.Context, limit int) ([]Event, error) {
	return rows(ctx, s, "list the events", func(r *reader) Event {
		var e Event
		var at, step string
		r.into(&at, &e.Host, &e.Text, &step)
		e.At = r.time(at)
		if step != "" && r.err == nil {
			e.Step = &Step{}
			r.err = json.Unmarshal([]byte(step), e.Step)
		}
		return e
	}, `SELECT at, hostname, text, step FROM access_events ORDER BY id DESC LIMIT ?`, limit)
}

func (s *Store) addNotice(ctx context.Context, n Notice, now time.Time) error {
	return s.exec(ctx, "keep a notice", `INSERT INTO access_notices (id, title, body, urgency, created_at) VALUES (?,?,?,?,?)`,
		uuid.NewString(), n.Title, n.Body, n.Urgency, stamp(now))
}

func (s *Store) waitingNotices(ctx context.Context) ([]Notice, error) {
	return rows(ctx, s, "list the notices", func(r *reader) Notice {
		var n Notice
		var since string
		r.into(&n.ID, &n.Title, &n.Body, &n.Urgency, &since)
		n.Since = r.time(since)
		return n
	}, `SELECT id, title, body, urgency, created_at FROM access_notices ORDER BY rowid`)
}

// rewriteNotices puts one notice in the place of all that wait, or none. The
// new one goes in first: a crash in between leaves one too many, which the next
// round rewrites again.
func (s *Store) rewriteNotices(ctx context.Context, waiting []Notice, now *Notice) error {
	if now != nil {
		if err := s.addNotice(ctx, *now, now.Since); err != nil {
			return err
		}
	}
	for _, n := range waiting {
		if err := s.dropNotice(ctx, n.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) dropNotice(ctx context.Context, id string) error {
	return s.exec(ctx, "forget a sent notice", `DELETE FROM access_notices WHERE id = ?`, id)
}
