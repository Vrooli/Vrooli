package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	coredb "github.com/vrooli/api-core/database"
)

type database interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Journal has one source of truth. Its zero value is an in-memory journal for
// ephemeral services. Persistent services never mirror receipts in memory.
type Journal struct {
	db             database
	lost, testLost atomic.Uint64
	mu             sync.Mutex
	records        []Record
}

func New(db database) Journal { return Journal{db: db} }

// LostWrites counts missing receipts since startup on this database route.
type History struct {
	Records    []Record `json:"records"`
	LostWrites uint64   `json:"lost_writes,omitempty"`
}

var ErrUnavailable = errors.New("device audit history unavailable")

func (j *Journal) failures(ctx context.Context) *atomic.Uint64 {
	if coredb.IsTestMode(ctx) {
		return &j.testLost
	}
	return &j.lost
}

const columns = `id, actor, device_id, transport, causation_id, operation_id, lease_id, verb, outcome,
 profile_id, method, attempts, provider_state, before_lock_state, after_lock_state, created_at,
 redaction_verified, redaction_opted_out, interactive, evidence_backed, details_json`

// Append runs after the effect. Disconnecting the viewer cannot cancel the
// receipt. A failed write must not cause the caller to repeat the effect.
func (j *Journal) Append(ctx context.Context, v Record) {
	if j.db == nil {
		v.Details = maps.Clone(v.Details)
		j.mu.Lock()
		j.records = append(j.records, v)
		j.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := j.insert(ctx, v); err != nil {
		lost := j.failures(ctx).Add(1)
		// Driver errors can contain field values or host paths.
		slog.ErrorContext(ctx, "device audit write failed", "lost_writes", lost, "test", coredb.IsTestMode(ctx), "timeout", errors.Is(err, context.DeadlineExceeded))
	}
}

func (j *Journal) insert(ctx context.Context, v Record) error {
	var details string
	if len(v.Details) > 0 {
		encoded, err := json.Marshal(v.Details)
		if err != nil {
			return err
		}
		details = string(encoded)
	}
	_, err := j.db.ExecContext(ctx, `INSERT INTO device_control_audits (`+columns+`)
  VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		v.ID, v.Actor, v.DeviceID, v.Transport, v.CausationID, v.OperationID, v.LeaseID, v.Verb, v.Outcome,
		v.ProfileID, v.Method, v.Attempts, v.ProviderState, v.BeforeLockState, v.AfterLockState, v.CreatedAt.UTC().Format(time.RFC3339Nano),
		v.RedactionVerified, v.RedactionOptedOut, v.Interactive, v.EvidenceBacked, details)
	return err
}

// List returns the newest receipts first. A partial read cannot stand in for
// clean history. Session and device restrictions intersect.
func (j *Journal) List(ctx context.Context, session string, devices map[string]struct{}) (History, error) {
	result := History{Records: []Record{}}
	if j.db == nil {
		j.mu.Lock()
		defer j.mu.Unlock()
		for _, v := range slices.Backward(j.records) {
			if _, ok := devices[v.DeviceID]; len(devices) > 0 && !ok {
				continue
			}
			if session != "" && v.LeaseID != session {
				continue
			}
			v.Details = maps.Clone(v.Details)
			result.Records = append(result.Records, v)
		}
		return result, nil
	}
	query := `SELECT ` + columns + ` FROM device_control_audits WHERE 1`
	args := make([]any, 0, len(devices)+1)
	if session != "" {
		query += " AND lease_id = ?"
		args = append(args, session)
	}
	if len(devices) > 0 {
		query += " AND device_id IN (?" + strings.Repeat(",?", len(devices)-1) + ")"
		for id := range devices {
			args = append(args, id)
		}
	}
	rows, err := j.db.QueryContext(ctx, query+" ORDER BY created_at DESC, rowid DESC", args...)
	if err != nil {
		return History{}, ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		var v Record
		var created, details string
		if err := rows.Scan(&v.ID, &v.Actor, &v.DeviceID, &v.Transport, &v.CausationID, &v.OperationID, &v.LeaseID, &v.Verb, &v.Outcome,
			&v.ProfileID, &v.Method, &v.Attempts, &v.ProviderState, &v.BeforeLockState, &v.AfterLockState, &created,
			&v.RedactionVerified, &v.RedactionOptedOut, &v.Interactive, &v.EvidenceBacked, &details); err != nil {
			return History{}, ErrUnavailable
		}
		if details != "" && json.Unmarshal([]byte(details), &v.Details) != nil {
			return History{}, ErrUnavailable
		}
		v.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return History{}, ErrUnavailable
		}
		result.Records = append(result.Records, v)
	}
	if rows.Err() != nil {
		return History{}, ErrUnavailable
	}
	result.LostWrites = j.failures(ctx).Load()
	return result, nil
}
