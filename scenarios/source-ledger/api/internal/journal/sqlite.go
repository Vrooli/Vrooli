package journal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"source-ledger/internal/access"
	"source-ledger/internal/policy"
	"source-ledger/internal/sourcepolicy"
	vectorcodec "source-ledger/internal/vector"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
)

var ErrAppendConflict = errors.New("journal append conflicts with predecessor or request key")

type enrichmentReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type SQLiteRepository struct {
	db   database.SQLTxExecutor
	read enrichmentReader
}

func NewSQLiteRepository(db database.SQLTxExecutor, readers ...enrichmentReader) *SQLiteRepository {
	repository := &SQLiteRepository{db: db, read: db}
	if len(readers) > 0 {
		repository.read = readers[0]
	}
	return repository
}
func (r *SQLiteRepository) Append(ctx context.Context, e Entry, retries []string) (Entry, error) {
	if e.Scope == "" {
		e.Scope = "agent-memory"
	}
	ctx = policy.WithScope(ctx, e.Scope)
	if e.ImportKey != "" {
		var id string
		err := r.db.QueryRowContext(ctx, `SELECT id FROM entries WHERE scope=? AND import_key=?`, e.Scope, e.ImportKey).Scan(&id)
		if err == nil {
			existing, err := r.Get(ctx, id)
			if err == nil && e.RequestKey != "" && !e.matchesReplay(existing) {
				return Entry{}, ErrAppendConflict
			}
			existing.Existing = true
			return existing, err
		}
		if err != sql.ErrNoRows {
			return Entry{}, err
		}
	}
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Entry{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if e.ExpectedLatest != nil {
		var latest string
		err := tx.QueryRowContext(ctx, `SELECT e.id FROM entries e JOIN journal_entry_positions p ON p.entry_id=e.id
WHERE e.scope=? AND e.kind=? ORDER BY e.created_at DESC,p.position DESC LIMIT 1`, e.Scope, e.Kind).Scan(&latest)
		if err != nil && err != sql.ErrNoRows {
			return Entry{}, err
		}
		if latest != *e.ExpectedLatest {
			return Entry{}, ErrAppendConflict
		}
	}
	var importKey any
	if e.ImportKey != "" {
		importKey = e.ImportKey
	}
	importedAt := ""
	if !e.Import.ImportedAt.IsZero() {
		importedAt = e.Import.ImportedAt.Format(time.RFC3339Nano)
	}
	insert := `INSERT INTO entries (id,scope,body,facet_id,kind,actor_id,actor_kind,source_runtime,verification_status,harness_session_id,harness_kind,run_id,workflow_execution_id,import_key,source_harness,source_path,imported_at,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`
	if e.ImportKey != "" {
		insert += ` ON CONFLICT (scope, import_key) WHERE import_key IS NOT NULL DO NOTHING`
	}
	result, err := tx.ExecContext(ctx, insert, e.ID, e.Scope, e.Body, e.FacetID, e.Kind, e.Attribution.ActorID, e.Attribution.ActorKind, e.Attribution.SourceRuntime, e.Attribution.VerificationStatus, e.Attribution.HarnessSessionID, e.Attribution.HarnessKind, e.Correlation.RunID, e.Correlation.WorkflowExecutionID, importKey, e.Import.Harness, e.Import.Path, importedAt, e.CreatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return Entry{}, fmt.Errorf("append entry: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return Entry{}, err
	}
	if inserted == 0 {
		if err := tx.Rollback(); err != nil {
			return Entry{}, err
		}
		existing, found, err := r.FindByImportKey(ctx, e.ImportKey)
		if err != nil {
			return Entry{}, err
		}
		if !found || (e.RequestKey != "" && !e.matchesReplay(existing)) {
			return Entry{}, ErrAppendConflict
		}
		existing.Existing = true
		return existing, nil
	}
	e.Trust, err = sourcepolicy.StoreObservation(ctx, tx, e.ID, e.Scope, e.Source, e.Submitter)
	if err != nil {
		return Entry{}, fmt.Errorf("append source attribution: %w", err)
	}
	if e.Evidence != "" || e.RoutingHint != "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO journal_observation_context (entry_id,evidence,routing_hint) VALUES (?,?,?)`, e.ID, e.Evidence, e.RoutingHint)
		if err != nil {
			return Entry{}, fmt.Errorf("append observation context: %w", err)
		}
	}
	if e.initialFacetActor != "" {
		_, err := tx.ExecContext(ctx, `INSERT INTO facet_assignments(id,entry_id,facet_id,assigned_at,actor_id) VALUES(?,?,?,?,?)`, uuid.NewString(), e.ID, e.FacetID, time.Now().UTC().Format(time.RFC3339Nano), e.initialFacetActor)
		if err != nil {
			return Entry{}, fmt.Errorf("append initial facet assignment: %w", err)
		}
	}
	for i := range e.FacetTexts {
		f := &e.FacetTexts[i]
		if f.ID == "" {
			f.ID = uuid.NewString()
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO facet_texts (id,entry_id,kind,text,embedding_ref) VALUES (?,?,?,?,?)`, f.ID, e.ID, f.Kind, f.Text, f.EmbeddingRef)
		if err != nil {
			return Entry{}, err
		}
		if len(f.Vector) > 0 {
			_, err = tx.ExecContext(ctx, `INSERT INTO embeddings (id,facet_text_id,vector_json,vector_blob,created_at) VALUES (?,?,?,?,?)`, uuid.NewString(), f.ID, "", vectorcodec.Encode(f.Vector), e.CreatedAt.Format(time.RFC3339Nano))
			if err != nil {
				return Entry{}, err
			}
		}
	}
	for _, reason := range retries {
		_, err = tx.ExecContext(ctx, `INSERT INTO journal_retry_queue (id,entry_id,reason,created_at) VALUES (?,?,?,?)`, uuid.NewString(), e.ID, reason, e.CreatedAt.Format(time.RFC3339Nano))
		if err != nil {
			return Entry{}, err
		}
	}
	if err := access.CheckWriteRevision(ctx, tx, e.Scope); err != nil {
		return Entry{}, err
	}
	return e, tx.Commit()
}

func (r *SQLiteRepository) Get(ctx context.Context, id string) (Entry, error) {
	entries, err := r.list(ctx, `WHERE e.id = ? AND e.scope = ?`, 1, id, policy.ScopeFromContext(ctx))
	if err != nil {
		return Entry{}, err
	}
	if len(entries) == 0 {
		return Entry{}, sql.ErrNoRows
	}
	return entries[0], nil
}

func (r *SQLiteRepository) List(ctx context.Context, limit int) ([]Entry, error) {
	return r.list(ctx, "WHERE e.scope = ?", limit, policy.ScopeFromContext(ctx))
}

func (r *SQLiteRepository) CountInWindow(ctx context.Context, from, to time.Time) (int64, error) {
	var count int64
	query := `SELECT COUNT(*) FROM entries e WHERE e.scope = ? AND e.created_at >= ? AND e.created_at < ?`
	if visibleEvidence(ctx) {
		query += " AND " + sourcepolicy.Visible
	}
	err := r.db.QueryRowContext(ctx, query, policy.ScopeFromContext(ctx), from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano)).Scan(&count)
	return count, err
}

func (r *SQLiteRepository) ListAfter(ctx context.Context, cursor string, limit int) ([]Entry, error) {
	scope := policy.ScopeFromContext(ctx)
	where := entryPositionsJoin + ` WHERE e.scope = ?`
	args := []any{scope}
	if cursor != "" {
		where += ` AND p.position > (
SELECT cp.position FROM entries ce JOIN journal_entry_positions cp ON cp.entry_id=ce.id WHERE ce.id = ? AND ce.scope = ?)`
		args = append(args, cursor, scope)
	}
	return r.listOrdered(ctx, where, "p.position ASC", limit, args...)
}

func (r *SQLiteRepository) ListByRun(ctx context.Context, runID string, limit int) ([]Entry, error) {
	if runID == "" {
		return nil, nil
	}
	return r.list(ctx, "WHERE e.run_id = ? AND e.scope = ?", limit, runID, policy.ScopeFromContext(ctx))
}

func (r *SQLiteRepository) FindByImportKey(ctx context.Context, key string) (Entry, bool, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT id FROM entries WHERE scope=? AND import_key=?`, policy.ScopeFromContext(ctx), key).Scan(&id)
	if err == sql.ErrNoRows {
		return Entry{}, false, nil
	}
	if err != nil {
		return Entry{}, false, err
	}
	e, err := r.Get(ctx, id)
	return e, err == nil, err
}

func (r *SQLiteRepository) ClassificationRetries(ctx context.Context, limit int) ([]RetryItem, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := r.read.QueryContext(ctx, `SELECT q.id,e.id,e.scope,e.body,e.facet_id,e.kind,e.actor_id,e.actor_kind,e.source_runtime,e.verification_status,e.harness_session_id,e.harness_kind,e.run_id,e.workflow_execution_id,e.import_key,e.source_harness,e.source_path,e.imported_at,e.created_at,q.attempts
FROM journal_retry_queue q JOIN entries e ON e.id=q.entry_id
WHERE q.reason='classify' AND e.scope=? AND q.next_attempt_at<=? AND `+sourcepolicy.Visible+` AND NOT EXISTS (SELECT 1 FROM facet_assignments a WHERE a.entry_id=e.id AND a.facet_id<>?)
ORDER BY q.created_at,q.id LIMIT ?`, policy.ScopeFromContext(ctx), time.Now().UnixMilli(), UnclassifiedFacet, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RetryItem
	for rows.Next() {
		var item RetryItem
		var created string
		var importKey, importedAt sql.NullString
		if err := rows.Scan(&item.ID, &item.Entry.ID, &item.Entry.Scope, &item.Entry.Body, &item.Entry.FacetID, &item.Entry.Kind, &item.Entry.Attribution.ActorID, &item.Entry.Attribution.ActorKind, &item.Entry.Attribution.SourceRuntime, &item.Entry.Attribution.VerificationStatus, &item.Entry.Attribution.HarnessSessionID, &item.Entry.Attribution.HarnessKind, &item.Entry.Correlation.RunID, &item.Entry.Correlation.WorkflowExecutionID, &importKey, &item.Entry.Import.Harness, &item.Entry.Import.Path, &importedAt, &created, &item.Attempts); err != nil {
			return nil, err
		}
		item.Reason = "classify"
		item.Entry.ImportKey = importKey.String
		if importedAt.Valid && importedAt.String != "" {
			item.Entry.Import.ImportedAt, _ = time.Parse(time.RFC3339Nano, importedAt.String)
		}
		item.Entry.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *SQLiteRepository) EnqueueUnclassified(ctx context.Context) (int, error) {
	result, err := r.db.ExecContext(ctx, `INSERT INTO journal_retry_queue(id,entry_id,reason,created_at)
SELECT lower(hex(randomblob(16))),e.id,'classify',?
FROM entries e
WHERE e.scope=? AND e.facet_id=? AND NOT EXISTS (SELECT 1 FROM facet_assignments a WHERE a.entry_id=e.id AND a.facet_id<>?)
  AND NOT EXISTS (SELECT 1 FROM journal_retry_queue q WHERE q.entry_id=e.id AND q.reason='classify')`,
		time.Now().UTC().Format(time.RFC3339Nano), policy.ScopeFromContext(ctx), UnclassifiedFacet, UnclassifiedFacet)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	return int(n), err
}

func (r *SQLiteRepository) DeferClassificationRetry(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, deferRetrySQL+` WHERE id=? AND reason='classify' AND EXISTS (SELECT 1 FROM entries WHERE id=journal_retry_queue.entry_id AND scope=?)`,
		time.Now().UnixMilli(), id, policy.ScopeFromContext(ctx))
	return err
}

// RetireClassificationRetry drops a classification job that has stopped making
// progress. Retiring the queue row is not destructive: the entry keeps its
// unclassified facet, so an explicit repair (EnqueueUnclassified) can requeue it
// later. Without this, an entry the classifier can never place stays queued and
// is retried on every enrichment pass forever, spending an inference call each
// time and flooding the log.
func (r *SQLiteRepository) RetireClassificationRetry(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM journal_retry_queue WHERE id=? AND reason='classify' AND EXISTS (SELECT 1 FROM entries WHERE id=journal_retry_queue.entry_id AND scope=?)`,
		id, policy.ScopeFromContext(ctx))
	return err
}

// CompleteClassificationRetry gives an explicit assignment precedence even
// when it arrives while the inference request is running.
func (r *SQLiteRepository) CompleteClassificationRetry(ctx context.Context, item RetryItem, facetID, actorID string) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT INTO facet_assignments(id,entry_id,facet_id,assigned_at,actor_id)
SELECT ?,e.id,?,?,? FROM journal_retry_queue q JOIN entries e ON e.id=q.entry_id
WHERE q.id=? AND q.reason='classify' AND e.id=? AND e.scope=? AND `+sourcepolicy.Visible+`
  AND NOT EXISTS (SELECT 1 FROM facet_assignments a WHERE a.entry_id=e.id AND a.facet_id<>?)`,
		uuid.NewString(), facetID, time.Now().UTC().Format(time.RFC3339Nano), actorID, item.ID, item.Entry.ID, policy.ScopeFromContext(ctx), UnclassifiedFacet)
	if err != nil {
		return false, err
	}
	assigned, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM journal_retry_queue WHERE id=? AND reason='classify' AND EXISTS (
SELECT 1 FROM entries e WHERE e.id=journal_retry_queue.entry_id AND e.scope=? AND `+sourcepolicy.Visible+`)`, item.ID, policy.ScopeFromContext(ctx)); err != nil {
		return false, err
	}
	return assigned != 0, tx.Commit()
}

func (r *SQLiteRepository) PruneResolvedClassificationRetries(ctx context.Context) (int, error) {
	// A sentinel assignment records that classification was attempted and failed,
	// not that it succeeded. Treating it as resolved retired the retry row and
	// stranded the entry outside the facet vocabulary permanently.
	result, err := r.db.ExecContext(ctx, `DELETE FROM journal_retry_queue WHERE reason='classify' AND EXISTS (SELECT 1 FROM entries e WHERE e.id=journal_retry_queue.entry_id AND e.scope=?) AND EXISTS (SELECT 1 FROM facet_assignments a WHERE a.entry_id=journal_retry_queue.entry_id AND a.facet_id<>?)`, policy.ScopeFromContext(ctx), UnclassifiedFacet)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	return int(n), err
}

func (r *SQLiteRepository) EmbeddingRetries(ctx context.Context, limit int) ([]RetryItem, error) {
	// Fetch the two queue ends with index-backed limits. Old work keeps
	// moving and a large historical backlog doesn't strand new captures.
	oldest, err := r.pendingEmbeddingIDs(ctx, limit/2+limit%2, false)
	if err != nil {
		return nil, err
	}
	newest, err := r.pendingEmbeddingIDs(ctx, limit/2, true)
	if err != nil {
		return nil, err
	}
	entryIDs := make([]string, 0, len(oldest)+len(newest))
	seen := make(map[string]struct{}, len(oldest)+len(newest))
	for i := range oldest {
		entryIDs = append(entryIDs, oldest[i])
		if i < len(newest) {
			entryIDs = append(entryIDs, newest[i])
		}
	}
	items := make([]RetryItem, 0, len(entryIDs))
	for _, entryID := range entryIDs {
		if _, duplicate := seen[entryID]; duplicate {
			continue
		}
		seen[entryID] = struct{}{}
		missing, err := r.missingFacetTexts(ctx, entryID)
		if err != nil {
			return nil, err
		}
		items = append(items, RetryItem{Reason: "embed", Entry: Entry{ID: entryID, FacetTexts: missing}})
	}
	return items, nil
}

func (r *SQLiteRepository) pendingEmbeddingIDs(ctx context.Context, limit int, newest bool) ([]string, error) {
	if limit == 0 {
		return nil, nil
	}
	order := "q.created_at,q.id"
	if newest {
		order = "q.created_at DESC,q.id DESC"
	}
	rows, err := r.read.QueryContext(ctx, `SELECT q.entry_id FROM journal_retry_queue q JOIN entries e ON e.id=q.entry_id
WHERE q.reason='embed' AND e.scope=? AND q.next_attempt_at<=? AND `+sourcepolicy.Visible+` ORDER BY `+order+` LIMIT ?`, policy.ScopeFromContext(ctx), time.Now().UnixMilli(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *SQLiteRepository) missingFacetTexts(ctx context.Context, entryID string) ([]FacetText, error) {
	rows, err := r.read.QueryContext(ctx, `SELECT ft.id,ft.kind,ft.text,ft.embedding_ref FROM facet_texts ft WHERE ft.entry_id=? AND NOT EXISTS (SELECT 1 FROM embeddings e WHERE e.facet_text_id=ft.id) ORDER BY ft.id`, entryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var texts []FacetText
	for rows.Next() {
		var ft FacetText
		if err := rows.Scan(&ft.ID, &ft.Kind, &ft.Text, &ft.EmbeddingRef); err != nil {
			return nil, err
		}
		texts = append(texts, ft)
	}
	return texts, rows.Err()
}

// Backoff is durable and capped at four minutes, so a bad provider response
// cannot monopolize a bounded batch or keep probing a failed route on restart.
const deferRetrySQL = `UPDATE journal_retry_queue
SET next_attempt_at=? + 15000*(1 << MIN(attempts,4)), attempts=attempts+1`

func (r *SQLiteRepository) DeferEmbeddingRetries(ctx context.Context, entryID string) error {
	_, err := r.db.ExecContext(ctx, deferRetrySQL+` WHERE entry_id=? AND reason='embed' AND EXISTS (SELECT 1 FROM entries e WHERE e.id=journal_retry_queue.entry_id AND e.scope=?)`, time.Now().UnixMilli(), entryID, policy.ScopeFromContext(ctx))
	return err
}

func (r *SQLiteRepository) StoreFacetEmbedding(ctx context.Context, facetTextID string, vector []float64) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO embeddings(id,facet_text_id,vector_json,vector_blob,created_at) SELECT ?,?,?,?,? WHERE NOT EXISTS (SELECT 1 FROM embeddings WHERE facet_text_id=?)`, uuid.NewString(), facetTextID, "", vectorcodec.Encode(vector), time.Now().UTC().Format(time.RFC3339Nano), facetTextID)
	return err
}

func (r *SQLiteRepository) AcknowledgeEmbeddingRetries(ctx context.Context, entryID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM journal_retry_queue WHERE entry_id=? AND reason='embed'`, entryID)
	return err
}

func (r *SQLiteRepository) PruneResolvedEmbeddingRetries(ctx context.Context) (int, error) {
	result, err := r.db.ExecContext(ctx, `DELETE FROM journal_retry_queue WHERE reason='embed' AND EXISTS (SELECT 1 FROM entries e WHERE e.id=journal_retry_queue.entry_id AND e.scope=?) AND NOT EXISTS (SELECT 1 FROM facet_texts ft WHERE ft.entry_id=journal_retry_queue.entry_id AND NOT EXISTS (SELECT 1 FROM embeddings e WHERE e.facet_text_id=ft.id))`, policy.ScopeFromContext(ctx))
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	return int(n), err
}

func (r *SQLiteRepository) ListRecent(ctx context.Context, kind string, limit int) ([]Entry, error) {
	where := entryPositionsJoin + " WHERE e.scope = ?"
	args := []any{policy.ScopeFromContext(ctx)}
	if kind != "" {
		where += " AND e.kind = ?"
		args = append(args, kind)
	}
	return r.listOrdered(ctx, where, "e.created_at DESC,p.position DESC", limit, args...)
}

const entryPositionsJoin = "JOIN journal_entry_positions p ON p.entry_id=e.id"

func (r *SQLiteRepository) list(ctx context.Context, where string, limit int, args ...any) ([]Entry, error) {
	return r.listOrdered(ctx, where, "e.created_at ASC,e.id ASC", limit, args...)
}

func (r *SQLiteRepository) listOrdered(ctx context.Context, where, order string, limit int, args ...any) ([]Entry, error) {
	if limit <= 0 {
		return nil, nil
	}
	if visibleEvidence(ctx) {
		where += " AND " + sourcepolicy.Visible
	}
	q := `SELECT e.id,e.scope,e.body,e.facet_id,e.kind,e.actor_id,e.actor_kind,e.source_runtime,e.verification_status,e.harness_session_id,e.harness_kind,e.run_id,e.workflow_execution_id,e.import_key,e.source_harness,e.source_path,e.imported_at,e.created_at,COALESCE(oc.evidence,''),COALESCE(oc.routing_hint,''),` +
		sourcepolicy.ReferenceFields + `,` + sourcepolicy.TrustFields + `,` + sourcepolicy.SubmitterFields +
		` FROM entries e LEFT JOIN journal_observation_context oc ON oc.entry_id=e.id ` +
		sourcepolicy.ReferenceJoin + sourcepolicy.TrustJoin + sourcepolicy.SubmitterJoin + where + ` ORDER BY ` + order + ` LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var created string
		var importKey, importedAt sql.NullString
		fields := []any{&e.ID, &e.Scope, &e.Body, &e.FacetID, &e.Kind, &e.Attribution.ActorID, &e.Attribution.ActorKind, &e.Attribution.SourceRuntime, &e.Attribution.VerificationStatus, &e.Attribution.HarnessSessionID, &e.Attribution.HarnessKind, &e.Correlation.RunID, &e.Correlation.WorkflowExecutionID, &importKey, &e.Import.Harness, &e.Import.Path, &importedAt, &created, &e.Evidence, &e.RoutingHint}
		fields = append(fields, e.Source.Destinations()...)
		fields = append(fields, &e.Trust)
		fields = append(fields, e.Submitter.Destinations()...)
		if err = rows.Scan(fields...); err != nil {
			return nil, err
		}
		e.ImportKey = importKey.String
		if importedAt.Valid && importedAt.String != "" {
			e.Import.ImportedAt, _ = time.Parse(time.RFC3339Nano, importedAt.String)
		}
		e.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		facetTexts, err := r.listFacetTexts(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].FacetTexts = facetTexts
	}
	return out, nil
}

func (r *SQLiteRepository) listFacetTexts(ctx context.Context, entryID string) ([]FacetText, error) {
	fs, err := r.db.QueryContext(ctx, `SELECT id,kind,text,embedding_ref FROM facet_texts WHERE entry_id=? ORDER BY id`, entryID)
	if err != nil {
		return nil, err
	}
	defer fs.Close()

	var facetTexts []FacetText
	for fs.Next() {
		var facetText FacetText
		if err := fs.Scan(&facetText.ID, &facetText.Kind, &facetText.Text, &facetText.EmbeddingRef); err != nil {
			return nil, err
		}
		facetTexts = append(facetTexts, facetText)
	}
	if err := fs.Err(); err != nil {
		return nil, err
	}
	return facetTexts, nil
}
