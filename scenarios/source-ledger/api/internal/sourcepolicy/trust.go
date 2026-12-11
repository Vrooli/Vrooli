package sourcepolicy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
	"source-ledger/internal/access"
)

type rowReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

const revisionSQL = `COALESCE((SELECT MAX(revision) FROM source_trust_decisions WHERE scope=?),0)`

func Revision(ctx context.Context, db rowReader, scope string) (int64, error) {
	var revision int64
	err := db.QueryRowContext(ctx, `SELECT `+revisionSQL, scope).Scan(&revision)
	return revision, err
}

type queryReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type Repository struct {
	db     database.SQLTxExecutor
	reader queryReader
}

func NewRepository(db database.SQLTxExecutor, readers ...queryReader) *Repository {
	repo := &Repository{db: db, reader: db}
	if len(readers) > 0 {
		repo.reader = readers[0]
	}
	return repo
}

var ErrConflict = errors.New("source trust revision changed")

type Target struct{ Kind, ID, Version string }

func TargetFromProto(p *sharedv1.TrustTarget) Target {
	switch id := p.GetIdentifier().(type) {
	case *sharedv1.TrustTarget_SourceId:
		return Target{Kind: "publisher", ID: id.SourceId}
	case *sharedv1.TrustTarget_Artifact:
		return Target{Kind: "artifact", ID: id.Artifact.GetUri(), Version: id.Artifact.GetVersion()}
	case *sharedv1.TrustTarget_EvidenceChainId:
		return Target{Kind: "chain", ID: id.EvidenceChainId}
	case *sharedv1.TrustTarget_EntryId:
		return Target{Kind: "entry", ID: id.EntryId}
	default:
		return Target{}
	}
}

func (t Target) Proto() *sharedv1.TrustTarget {
	target := &sharedv1.TrustTarget{}
	switch t.Kind {
	case "publisher":
		target.Identifier = &sharedv1.TrustTarget_SourceId{SourceId: t.ID}
	case "artifact":
		target.Identifier = &sharedv1.TrustTarget_Artifact{Artifact: &sharedv1.ArtifactTarget{Uri: t.ID, Version: t.Version}}
	case "chain":
		target.Identifier = &sharedv1.TrustTarget_EvidenceChainId{EvidenceChainId: t.ID}
	case "entry":
		target.Identifier = &sharedv1.TrustTarget_EntryId{EntryId: t.ID}
	}
	return target
}

type Decision struct {
	Target     Target
	State      sharedv1.TrustState
	Reason     string
	Reviewer   string
	RecordedAt time.Time
	Revision   int64
}

func (d Decision) Proto() *sharedv1.TrustDecision {
	return &sharedv1.TrustDecision{Target: d.Target.Proto(), State: d.State, Reason: d.Reason,
		ReviewerId: d.Reviewer, RecordedAt: timestamppb.New(d.RecordedAt), Revision: d.Revision}
}

func (d Decision) validate(expected int64) error {
	if expected < 0 || expected == math.MaxInt64 || d.Reviewer == "" || !validField(d.Reviewer, 256) ||
		strings.TrimSpace(d.Reason) == "" || len(d.Reason) > 2048 || strings.ContainsRune(d.Reason, 0) ||
		d.State < sharedv1.TrustState_TRUST_STATE_UNREVIEWED || d.State > sharedv1.TrustState_TRUST_STATE_QUARANTINED {
		return ErrInvalid
	}
	limit := 256
	switch d.Target.Kind {
	case "publisher", "chain", "entry":
	case "artifact":
		limit = 2048
	default:
		return ErrInvalid
	}
	if d.Target.ID == "" || !validField(d.Target.ID, limit) || !validField(d.Target.Version, 256) ||
		(d.Target.Kind != "artifact" && d.Target.Version != "") {
		return ErrInvalid
	}
	return nil
}

func affectedEntries(t Target, scope string) (string, []any) {
	switch t.Kind {
	case "publisher":
		return `e.scope=? AND e.id IN (
  SELECT entry_id FROM journal_source_references WHERE scope=? AND source_id=?
  UNION SELECT entry_id FROM journal_submitters WHERE principal_id=?
)`, []any{scope, scope, t.ID, t.ID}
	case "artifact":
		if t.Version == "" {
			return `sr.scope=? AND sr.artifact_uri=?`, []any{scope, t.ID}
		}
		return `sr.scope=? AND sr.artifact_uri=? AND sr.artifact_version=?`, []any{scope, t.ID, t.Version}
	case "chain":
		return `sr.scope=? AND sr.evidence_chain_id=?`, []any{scope, t.ID}
	default:
		return `e.scope=? AND e.id=?`, []any{scope, t.ID}
	}
}

// Exact entries can be accepted after review. Authenticated publishers can
// inherit acceptance of their source, artifact, or chain. Claimed provenance
// on an import cannot earn that boost on its own. Negative decisions win
// across all matching targets, and quarantine wins over dispute.
const refreshEntryTrust = `
INSERT INTO entry_source_trust(entry_id,scope,state)
SELECT e.id,e.scope,MAX(
  COALESCE(exact.state,1),
  CASE WHEN actual.state>=3 THEN actual.state ELSE 1 END,
  CASE WHEN pub.state=2 AND NOT COALESCE(w.principal_id=sr.source_id AND (e.import_key IS NULL OR e.import_key GLOB 'request:*'),0) THEN 1 ELSE COALESCE(pub.state,1) END,
  CASE WHEN uri.state=2 AND NOT COALESCE(w.principal_id=sr.source_id AND (e.import_key IS NULL OR e.import_key GLOB 'request:*'),0) THEN 1 ELSE COALESCE(uri.state,1) END,
  CASE WHEN version.state=2 AND NOT COALESCE(w.principal_id=sr.source_id AND (e.import_key IS NULL OR e.import_key GLOB 'request:*'),0) THEN 1 ELSE COALESCE(version.state,1) END,
  CASE WHEN chain.state=2 AND NOT COALESCE(w.principal_id=sr.source_id AND (e.import_key IS NULL OR e.import_key GLOB 'request:*'),0) THEN 1 ELSE COALESCE(chain.state,1) END
)
FROM entries e
LEFT JOIN journal_source_references sr ON sr.entry_id=e.id
LEFT JOIN journal_submitters w ON w.entry_id=e.id
LEFT JOIN current_source_trust exact ON exact.scope=e.scope AND exact.target_kind='entry' AND exact.target_id=e.id AND exact.artifact_version=''
LEFT JOIN current_source_trust actual ON actual.scope=e.scope AND actual.target_kind='publisher' AND actual.target_id=w.principal_id AND actual.artifact_version=''
LEFT JOIN current_source_trust pub ON pub.scope=e.scope AND pub.target_kind='publisher' AND pub.target_id=sr.source_id AND pub.artifact_version=''
LEFT JOIN current_source_trust uri ON uri.scope=e.scope AND uri.target_kind='artifact' AND uri.target_id=sr.artifact_uri AND uri.artifact_version=''
LEFT JOIN current_source_trust version ON version.scope=e.scope AND version.target_kind='artifact' AND version.target_id=sr.artifact_uri AND version.artifact_version=sr.artifact_version
LEFT JOIN current_source_trust chain ON chain.scope=e.scope AND chain.target_kind='chain' AND chain.target_id=sr.evidence_chain_id AND chain.artifact_version=''
`

const refreshConflict = ` ON CONFLICT(entry_id) DO UPDATE SET state=excluded.state`

// StoreObservation persists attribution and any inherited trust within the
// journal append transaction. Unreviewed observations need no trust row.
func StoreObservation(ctx context.Context, tx *sql.Tx, id, scope string, source Reference, writer Submitter) (sharedv1.TrustState, error) {
	if err := storeSubmitter(ctx, tx, id, writer); err != nil {
		return 0, err
	}
	if err := storeReference(ctx, tx, id, scope, source); err != nil {
		return 0, err
	}
	state := sharedv1.TrustState_TRUST_STATE_UNREVIEWED
	if source == (Reference{}) && writer == (Submitter{}) {
		return state, nil
	}
	err := tx.QueryRowContext(ctx, refreshEntryTrust+
		" WHERE e.id=? AND EXISTS(SELECT 1 FROM source_trust_decisions WHERE scope=?)"+
		refreshConflict+" RETURNING state", id, scope).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return state, nil
	}
	return state, err
}

func (r *Repository) Set(ctx context.Context, scope string, next Decision, expected int64) (Decision, int, error) {
	if err := next.validate(expected); err != nil {
		return Decision{}, 0, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Decision{}, 0, err
	}
	defer tx.Rollback()
	next.Revision = expected + 1
	if next.RecordedAt.IsZero() {
		next.RecordedAt = time.Now().UTC()
	}
	// Check the revision in the first write statement to acquire the SQLite
	// writer slot before taking any read snapshot.
	row, err := tx.ExecContext(ctx, `INSERT INTO source_trust_decisions(scope,revision,target_kind,target_id,artifact_version,state,reason,reviewer_id,recorded_at)
SELECT ?,?,?,?,?,?,?,?,? WHERE `+revisionSQL+`=?`,
		scope, next.Revision, next.Target.Kind, next.Target.ID, next.Target.Version,
		next.State, next.Reason, next.Reviewer, next.RecordedAt.Format(time.RFC3339Nano), scope, expected)
	if err != nil {
		return Decision{}, 0, err
	}
	if count, err := row.RowsAffected(); err != nil {
		return Decision{}, 0, err
	} else if count == 0 {
		return Decision{}, 0, ErrConflict
	}
	if err := access.CheckWriteRevision(ctx, tx, scope); err != nil {
		return Decision{}, 0, err
	}
	if next.Target.Kind == "entry" {
		var found bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM entries WHERE scope=? AND id=?)`, scope, next.Target.ID).Scan(&found); err != nil {
			return Decision{}, 0, err
		}
		if !found {
			return Decision{}, 0, fmt.Errorf("%w: observation does not exist in this corpus", ErrInvalid)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO current_source_trust(scope,target_kind,target_id,artifact_version,state)
VALUES (?,?,?,?,?) ON CONFLICT DO UPDATE SET state=excluded.state`,
		scope, next.Target.Kind, next.Target.ID, next.Target.Version, next.State); err != nil {
		return Decision{}, 0, err
	}
	where, args := affectedEntries(next.Target, scope)
	if _, err := tx.ExecContext(ctx, refreshEntryTrust+" WHERE "+where+refreshConflict, args...); err != nil {
		return Decision{}, 0, err
	}
	var invalidated int
	if next.State == sharedv1.TrustState_TRUST_STATE_QUARANTINED {
		invalidated, err = invalidateSummaries(ctx, tx, scope)
		if err != nil {
			return Decision{}, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Decision{}, 0, err
	}
	return next, invalidated, nil
}

func invalidateSummaries(ctx context.Context, tx *sql.Tx, scope string) (int, error) {
	rows, err := tx.QueryContext(ctx, `
WITH RECURSIVE ancestors(id) AS (
  SELECT edge.parent_id
  FROM quarantined_source_entries q
  JOIN tree_edges edge ON edge.child_kind='entry' AND edge.child_id=q.entry_id
  JOIN summaries parent ON parent.id=edge.parent_id AND parent.scope=q.scope
  WHERE q.scope=?
  UNION
  SELECT edge.parent_id
  FROM ancestors child
  JOIN tree_edges edge ON edge.child_kind='summary' AND edge.child_id=child.id
  JOIN summaries parent ON parent.id=edge.parent_id AND parent.scope=?
)
DELETE FROM tree_edges WHERE parent_id IN (SELECT id FROM ancestors)
RETURNING parent_id`, scope, scope)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	ids := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	values := make([]string, 0, len(ids))
	for id := range ids {
		values = append(values, id)
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM summaries WHERE scope=? AND id IN (SELECT value FROM json_each(?))`, scope, string(raw))
	return len(ids), err
}

func (r *Repository) List(ctx context.Context, scope string, after int64, limit int) ([]Decision, int64, error) {
	if after < 0 || limit < 0 || limit > 500 {
		return nil, 0, ErrInvalid
	}
	if limit == 0 {
		limit = 100
	}
	rows, err := r.reader.QueryContext(ctx, `
WITH head(revision) AS (SELECT `+revisionSQL+`), page AS (
  SELECT revision,target_kind,target_id,artifact_version,state,reason,reviewer_id,recorded_at
  FROM source_trust_decisions WHERE scope=? AND revision>? ORDER BY revision LIMIT ?
)
SELECT head.revision,COALESCE(page.revision,0),COALESCE(page.target_kind,''),COALESCE(page.target_id,''),
       COALESCE(page.artifact_version,''),COALESCE(page.state,0),COALESCE(page.reason,''),
       COALESCE(page.reviewer_id,''),COALESCE(page.recorded_at,'')
FROM head LEFT JOIN page ON 1=1 ORDER BY page.revision`, scope, scope, after, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var decisions []Decision
	var revision int64
	for rows.Next() {
		var d Decision
		var at string
		if err := rows.Scan(&revision, &d.Revision, &d.Target.Kind, &d.Target.ID, &d.Target.Version, &d.State, &d.Reason, &d.Reviewer, &at); err != nil {
			return nil, 0, err
		}
		if d.Revision != 0 {
			d.RecordedAt, err = time.Parse(time.RFC3339Nano, at)
			if err != nil {
				return nil, 0, err
			}
			decisions = append(decisions, d)
		}
	}
	return decisions, revision, rows.Err()
}
