package access

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/api-core/database"
	"time"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

const (
	Local Mode = "local-personal"
	Team  Mode = "team"
)

type Mode string

type Permission string

const (
	Read   Permission = "read"
	Append Permission = "append"
	Manage Permission = "manage"
	Audit  Permission = "audit"
)

const LocalOwner = "installation-owner"

type Grant struct {
	Issuer      string       `json:"issuer,omitempty"`
	Realm       string       `json:"realm,omitempty"`
	Provider    string       `json:"provider"`
	Kind        string       `json:"kind"`
	Subject     string       `json:"subject"`
	Permissions []Permission `json:"permissions"`
	ExpiresAt   time.Time    `json:"expires_at,omitempty"`
}

type Policy struct {
	Mode          Mode      `json:"mode"`
	Tenant        string    `json:"tenant,omitempty"`
	Owner         string    `json:"owner"`
	OwnerIssuer   string    `json:"owner_issuer,omitempty"`
	OwnerRealm    string    `json:"owner_realm,omitempty"`
	OwnerProvider string    `json:"owner_provider,omitempty"`
	ValidUntil    time.Time `json:"valid_until,omitempty"`
	Grants        []Grant   `json:"grants,omitempty"`
}

type Snapshot struct {
	Policy
	Revision               int64
	authorizationExpiresAt time.Time
}

type Repository interface {
	Current(context.Context, string) (Snapshot, error)
	Replace(context.Context, string, Policy, int64, string, string, time.Time) (int64, error)
}

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type SQLiteRepository struct {
	writer database.SchemaExecer
	reader queryRower
}

func NewSQLiteRepository(writer database.SchemaExecer, reader queryRower) *SQLiteRepository {
	return &SQLiteRepository{writer: writer, reader: reader}
}

var (
	ErrUnknownScope = errors.New("unknown corpus")
	ErrConflict     = errors.New("corpus policy revision changed")
)

func (r *SQLiteRepository) Current(ctx context.Context, scope string) (Snapshot, error) {
	var snap Snapshot
	var raw sql.NullString
	err := r.reader.QueryRowContext(ctx, `SELECT COALESCE(a.revision,0),a.policy_json
FROM scopes s LEFT JOIN corpus_access_revisions a ON a.scope=s.id AND a.revision=(
  SELECT MAX(revision) FROM corpus_access_revisions WHERE scope=s.id
)
WHERE s.id=?`, scope).Scan(&snap.Revision, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, ErrUnknownScope
	}
	if err != nil {
		return Snapshot{}, err
	}
	if !raw.Valid {
		snap.Policy = Policy{Mode: Local, Owner: LocalOwner}
		return snap, nil
	}
	if err := json.Unmarshal([]byte(raw.String), &snap.Policy); err != nil {
		return Snapshot{}, fmt.Errorf("decode corpus access policy: %w", err)
	}
	if err := snap.Policy.validate(); err != nil {
		return Snapshot{}, fmt.Errorf("invalid stored corpus policy: %w", err)
	}
	return snap, nil
}

func (r *SQLiteRepository) Replace(ctx context.Context, scope string, policy Policy, expected int64, actor, reason string, now time.Time) (int64, error) {
	raw, err := json.Marshal(policy)
	if err != nil {
		return 0, err
	}
	// The conditional insert is a single SQLite write statement. Checking the
	// revision and recording the replacement use the same writer snapshot.
	result, err := r.writer.ExecContext(ctx, `INSERT INTO corpus_access_revisions(scope,revision,policy_json,changed_at,changed_by,reason)
SELECT id,?+1,?,?,?,? FROM scopes
WHERE id=? AND COALESCE((SELECT MAX(revision) FROM corpus_access_revisions WHERE scope=?),0)=?`,
		expected, string(raw), now.UTC().Format(time.RFC3339Nano), actor, reason, scope, scope, expected)
	if err != nil {
		return 0, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, ErrConflict
	}
	return expected + 1, nil
}

// NextTeamCompactionScope selects one team corpus with current policy and a
// facet that permits compaction. Personal maintenance retains its own cadence.
func (r *SQLiteRepository) NextTeamCompactionScope(ctx context.Context, after string) (string, error) {
	var scope string
	err := r.reader.QueryRowContext(ctx, `WITH eligible AS (
SELECT s.id FROM scopes s JOIN corpus_access_revisions a
 ON a.scope=s.id AND a.revision=(SELECT MAX(revision) FROM corpus_access_revisions WHERE scope=s.id)
WHERE json_extract(a.policy_json,'$.mode')='team'
 AND julianday(json_extract(a.policy_json,'$.valid_until'))>julianday('now')
 AND EXISTS (SELECT 1 FROM facet_policies f WHERE f.scope=s.id AND f.compaction_eligible=1))
SELECT COALESCE(MIN(CASE WHEN id>? THEN id END),MIN(id),'') FROM eligible`, after).Scan(&scope)
	return scope, err
}

// CheckWriteRevision fences an authorized write inside its data transaction.
// Internal work that was not admitted through the request gate has no request
// revision and relies on the worker's own scope selection.
func CheckWriteRevision(ctx context.Context, tx *sql.Tx, scope string) error {
	authorized, ok := ctx.Value(revisionKey{}).(authorizationRevision)
	if !ok {
		return nil
	}
	if scope != authorized.scope {
		return ErrDenied
	}
	var latest int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(revision),0) FROM corpus_access_revisions WHERE scope=?`, scope).Scan(&latest); err != nil {
		return err
	}
	if latest != authorized.access {
		return ErrConflict
	}
	if !authorized.expiresAt.IsZero() && !time.Now().Before(authorized.expiresAt) {
		return ErrExpired
	}
	return nil
}
