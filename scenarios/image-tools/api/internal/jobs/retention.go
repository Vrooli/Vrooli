package jobs

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"time"

	"image-tools/internal/access"
)

// OutputClaims orders cache eviction against the transition from a temporary
// result to a durable one. Claim the reference under a read lock, starting
// before checking the bytes and ending after the database commit.
var OutputClaims sync.RWMutex

type OutputWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// ClaimOutput participates in a revision transaction. Inputs outside out/
// already belong to durable storage and never enter the deletion candidate set.
func ClaimOutput(ctx context.Context, tx *sql.Tx, revision, ref string) error {
	if !strings.HasPrefix(ref, "out/") {
		return nil
	}
	if err := recordUse(ctx, tx, ref, false); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO output_claim(owner_key,ref,revision_id) VALUES(?,?,?)", access.Owner(ctx), ref, revision)
	return err
}

// KeepOutput records an explicit request to keep a result independently.
func KeepOutput(ctx context.Context, db OutputWriter, ref string) error {
	return recordUse(ctx, db, ref, true)
}

func recordUse(ctx context.Context, db OutputWriter, ref string, keep bool) error {
	if !strings.HasPrefix(ref, "out/") {
		return nil
	}
	_, err := db.ExecContext(ctx, `INSERT INTO output_usage(owner_key, ref, kept, last_used)
		VALUES(?,?,?,?) ON CONFLICT(owner_key,ref) DO UPDATE SET
		kept=MAX(kept,excluded.kept), last_used=excluded.last_used`,
		access.Owner(ctx), ref, keep, time.Now().UTC().Format(jobTimeFormat))
	return err
}

func (m *Manager) TouchOutput(ctx context.Context, ref string) error {
	return recordUse(ctx, m.st.db, ref, false)
}

// OutputUsage projects durable pins onto every job that names the same bytes.
// Fetch protections independently of the candidate page. The installation
// sweep sees all owners. A shared request can see only its own pins.
func (m *Manager) OutputUsage(ctx context.Context, candidates []Job) error {
	rows, err := m.st.db.QueryContext(ctx, `SELECT owner_key,ref,kept,last_used
 FROM protected_output WHERE (? OR owner_key=?)`, !access.Shared(ctx), access.Owner(ctx))
	if err != nil {
		return err
	}
	defer rows.Close()
	type key struct{ owner, ref string }
	type usage struct {
		kept bool
		at   time.Time
	}
	uses := map[key]usage{}
	for rows.Next() {
		var k key
		var u usage
		var at string
		if err := rows.Scan(&k.owner, &k.ref, &u.kept, &at); err != nil {
			return err
		}
		u.at, err = time.Parse(jobTimeFormat, at)
		if err != nil {
			return err
		}
		uses[k] = u
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range candidates {
		j := &candidates[i]
		owner := j.Owner
		if owner == "" {
			owner = access.LocalOwner
		}
		u, ok := uses[key{owner, j.ResultRef}]
		if ok {
			j.applyOutputUsage(u.kept, u.at)
		}
	}
	return nil
}

func (j *Job) applyOutputUsage(kept bool, at time.Time) {
	if kept {
		j.Meta = mergeMeta(j.Meta, map[string]string{"retention_pinned": "true"})
	}
	if j.FinishedAt == nil || at.After(*j.FinishedAt) {
		j.FinishedAt = &at
	}
}
