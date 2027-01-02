package surfaces

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

type Database interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// A recorder belongs to this API incarnation and an exact human turn. Only
// the cursor is volatile. Every accepted step is independently durable.
type recorder struct {
	db     Database
	active sync.Map // recordingKey -> *cursor
}
type recordingKey struct{ owner, surface string }
type cursor struct {
	mu        sync.Mutex
	id, epoch string
	lease     [32]byte
	expires   time.Time
	deadline  *time.Timer
	count     int
	pointer   browserCapture
}

// Expiring a disconnected tab drops its in-memory cursor. The durable timeline
// closes at its last successful action, including after an API restart. Avoid
// retaining a request, principal, or lease token in the timer.
func (r *recorder) track(key recordingKey, c *cursor) {
	c.deadline = time.AfterFunc(time.Until(c.expires), func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if !time.Now().Before(c.expires) {
			r.active.CompareAndDelete(key, c)
		}
	})
}

func (r *recorder) retire(key recordingKey, c *cursor) {
	if c.deadline != nil {
		c.deadline.Stop()
	}
	r.active.CompareAndDelete(key, c)
}

func (q request) key() recordingKey { return recordingKey{q.owner, q.id} }

func (r *recorder) current(q request) *cursor {
	current, ok := r.active.Load(q.key())
	if !ok {
		return nil
	}
	c := current.(*cursor)
	if c.lease != sha256.Sum256([]byte(q.token)) {
		return nil
	}
	return c
}

func (s *service) start(_ http.ResponseWriter, q request) (any, error) {
	if err := empty(q); err != nil {
		return nil, err
	}
	epoch, expires, err := s.humanTurn(q)
	if err != nil {
		return nil, err
	}
	kind := "browser"
	var initial *recordings.Event
	if q.browser() {
		target, err := s.browsers.Get(q.owner, q.browserID)
		if err != nil {
			return nil, err
		}
		if target.URL != "" && target.URL != "about:blank" {
			v := recordings.NavigationEvent(target.URL)
			initial = &v
		}
	} else if q.desktop != nil {
		kind = "desktop"
	} else {
		target, err := s.native.NativeSurface(q.Context(), q.id, q.owner)
		if err != nil {
			return nil, err
		}
		kind = target.Kind
	}
	r := s.recordings
	c := &cursor{id: uuid.NewString(), epoch: epoch, lease: sha256.Sum256([]byte(q.token)), expires: expires}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Duplicate starts on the same turn refer to the same recording.
	for {
		prior, loaded := r.active.LoadOrStore(q.key(), c)
		if !loaded {
			break
		}
		p := prior.(*cursor)
		p.mu.Lock()
		if current, ok := r.active.Load(q.key()); ok && current == p {
			// A delayed request must never replace a newer control turn.
			if turn, _, err := s.humanTurn(q); err != nil || turn != epoch {
				p.mu.Unlock()
				return nil, errInactive
			}
			if p.epoch == epoch {
				p.mu.Unlock()
				return r.read(q, p.id)
			}
			r.retire(q.key(), p)
		}
		p.mu.Unlock()
	}
	if turn, _, err := s.humanTurn(q); err != nil || turn != epoch {
		r.retire(q.key(), c)
		return nil, errInactive
	}
	result, err := r.begin(q, c, kind, initial)
	if err != nil {
		r.retire(q.key(), c)
	} else {
		r.track(q.key(), c)
	}
	return result, err
}

func (r *recorder) begin(q request, c *cursor, kind string, initial *recordings.Event) (recordings.Snapshot, error) {
	ctx := q.Context()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return recordings.Snapshot{}, err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	if _, err = tx.ExecContext(ctx, `UPDATE surface_recordings SET stopped_ms=`+recordings.LastAction+`, interrupted=1
        WHERE owner_key=? AND surface_id=? AND stopped_ms IS NULL`, q.owner, q.id); err != nil {
		return recordings.Snapshot{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO surface_recordings(id,owner_key,surface_id,kind,control_id,started_ms,expires_ms)
        VALUES(?,?,?,?,?,?,?)`, c.id, q.owner, q.id, kind, c.epoch, now, c.expires.UnixMilli()); err != nil {
		return recordings.Snapshot{}, err
	}
	if initial != nil {
		payload, err := json.Marshal(initial)
		if err != nil {
			return recordings.Snapshot{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO surface_actions(recording_id,sequence,at_ms,payload) VALUES(?,1,?,?)", c.id, now, string(payload)); err != nil {
			return recordings.Snapshot{}, err
		}
		c.count = 1
	}
	if err := tx.Commit(); err != nil {
		return recordings.Snapshot{}, err
	}
	return r.read(q, c.id)
}

func (r *recorder) renew(w http.ResponseWriter, q request, epoch string, expires *time.Time) {
	c := r.current(q)
	if c == nil || expires == nil || epoch != c.epoch {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if r.current(q) != c || !expires.After(c.expires) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(q.Context()), 2*time.Second)
	defer cancel()
	if _, err := r.db.ExecContext(ctx, "UPDATE surface_recordings SET expires_ms=? WHERE id=? AND stopped_ms IS NULL", expires.UnixMilli(), c.id); err != nil {
		w.Header().Set("X-Surface-Recording-Error", "interrupted")
		r.retire(q.key(), c)
		return
	}
	c.expires = *expires
	c.deadline.Reset(time.Until(c.expires))
}

// Another authorized client may transfer a human turn outside the Studio
// routes. Reconcile on history reads without issuing a frame or input.
func (s *service) reconcileRecording(q request) {
	r := s.recordings
	value, ok := r.active.Load(q.key())
	if !ok {
		return
	}
	c := value.(*cursor)
	c.mu.Lock()
	defer c.mu.Unlock()
	if current, _ := r.active.Load(q.key()); current != c {
		return
	}
	var controlID, driver string
	switch {
	case q.desktop != nil:
		target := q.desktop.State(q.Context())
		controlID, driver = target.ControlID, target.Driver
	case q.browser():
		target, err := s.browsers.Get(q.owner, q.browserID)
		if err != nil {
			return
		}
		controlID, driver = target.ControlID, target.Driver
	default:
		target, _ := s.native.NativeSurface(q.Context(), q.id, q.owner)
		controlID, driver = target.ControlID, target.Driver
	}
	if driver != "human" || controlID != c.epoch {
		_ = r.finish(q, c, true)
	}
}

// perform serializes successful recorded effects with stop. An acknowledged
// input is never returned as failed solely because storage failed afterwards.
func (r *recorder) perform(w http.ResponseWriter, q request, step recordings.Event, apply func(*recordings.Event, *cursor) (any, error)) (any, error) {
	c := r.current(q)
	if c == nil || step.Action == "" {
		return apply(nil, nil)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if r.current(q) != c {
		return apply(nil, nil)
	}
	result, err := apply(&step, c)
	if err != nil {
		return nil, err
	}
	if step.Action == "" {
		return result, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(q.Context()), 2*time.Second)
	defer cancel()
	data, err := json.Marshal(step)
	if err == nil {
		_, err = r.db.ExecContext(ctx, `INSERT INTO surface_actions(recording_id,sequence,at_ms,payload) VALUES(?,?,?,?)`, c.id, c.count+1, time.Now().UnixMilli(), string(data))
	}
	if err != nil {
		w.Header().Set("X-Surface-Recording-Error", "interrupted")
		_ = r.finish(q, c, true)
	} else {
		c.count++
	}
	return result, nil
}

func (r *recorder) finish(q request, c *cursor, interrupted bool) error {
	interrupted = interrupted || c.pointer.drag != nil
	ctx, cancel := context.WithTimeout(context.WithoutCancel(q.Context()), 2*time.Second)
	defer cancel()
	_, err := r.db.ExecContext(ctx, `UPDATE surface_recordings SET stopped_ms=CASE WHEN ? THEN `+recordings.LastAction+` ELSE min(?,expires_ms) END,interrupted=? WHERE id=? AND owner_key=? AND surface_id=? AND stopped_ms IS NULL`, interrupted, time.Now().UnixMilli(), interrupted, c.id, q.owner, q.id)
	if err == nil || interrupted {
		r.retire(q.key(), c)
	}
	return err
}

func (r *recorder) disconnect(w http.ResponseWriter, q request) {
	c := r.current(q)
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := r.finish(q, c, false); err != nil {
		r.retire(q.key(), c)
		w.Header().Set("X-Surface-Recording-Error", "interrupted")
	}
}

func (s *service) stop(_ http.ResponseWriter, q request) (any, error) {
	if err := empty(q); err != nil {
		return nil, err
	}
	epoch, _, err := s.humanTurn(q)
	if err != nil {
		return nil, err
	}
	r := s.recordings
	c := r.current(q)
	if c == nil || c.epoch != epoch {
		return nil, errInactive
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := r.finish(q, c, false); err != nil {
		return nil, err
	}
	return r.read(q, c.id)
}

func (r *recorder) currentID(q request) string {
	if c, ok := r.active.Load(q.key()); ok {
		return c.(*cursor).id
	}
	return ""
}

func (r *recorder) read(q request, id string) (recordings.Snapshot, error) {
	return recordings.Read(q.Context(), r.db, q.owner, q.id, id, r.currentID(q))
}

func (s *service) timeline(_ http.ResponseWriter, q request) (any, error) {
	id := q.URL.Query().Get("recording_id")
	if id != "" && !validID(id) {
		return nil, errInvalid
	}
	s.reconcileRecording(q)
	return s.recordings.read(q, id)
}
func (s *service) recordingsList(_ http.ResponseWriter, q request) (any, error) {
	s.reconcileRecording(q)
	r := s.recordings
	items, err := recordings.List(q.Context(), r.db, q.owner, q.id, r.currentID(q))
	if err != nil {
		return nil, err
	}
	return map[string]any{"recordings": items}, nil
}
