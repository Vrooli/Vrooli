package journal

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"source-ledger/internal/policy"
	"source-ledger/internal/sourcepolicy"

	"github.com/vrooli/api-core/schedule"
)

const (
	enrichmentInterval        = 3 * time.Second
	enrichmentBatch           = 16
	embeddingPassTimeout      = 30 * time.Second
	classificationPassTimeout = 75 * time.Second
)

type EnrichmentLiveness struct {
	PendingEmbeddings, PendingClassifications   int64
	DeferredEmbeddings, DeferredClassifications int64
	OldestPendingEntryAt                        string
}

func (r *SQLiteRepository) EnrichmentLiveness(ctx context.Context) (EnrichmentLiveness, error) {
	var out EnrichmentLiveness
	err := r.read.QueryRowContext(ctx, `SELECT COUNT(DISTINCT CASE WHEN q.reason='embed' THEN e.id END),
COUNT(DISTINCT CASE WHEN q.reason='classify' THEN e.id END), COALESCE(MIN(e.created_at),''),
COUNT(DISTINCT CASE WHEN q.reason='embed' AND q.attempts>0 THEN e.id END),
COUNT(DISTINCT CASE WHEN q.reason='classify' AND q.attempts>0 THEN e.id END)
FROM journal_retry_queue q JOIN entries e ON e.id=q.entry_id
WHERE e.scope=? AND q.reason IN ('embed','classify') AND `+sourcepolicy.Visible, policy.ScopeFromContext(ctx)).
		Scan(&out.PendingEmbeddings, &out.PendingClassifications, &out.OldestPendingEntryAt, &out.DeferredEmbeddings, &out.DeferredClassifications)
	return out, err
}

func (r *SQLiteRepository) NextEnrichmentScope(ctx context.Context, after string) (string, error) {
	var next string
	err := r.read.QueryRowContext(ctx, `SELECT COALESCE(MIN(CASE WHEN e.scope>? THEN e.scope END), MIN(e.scope), '')
FROM journal_retry_queue q JOIN entries e ON e.id=q.entry_id JOIN scopes s ON s.id=e.scope
WHERE q.reason IN ('embed','classify') AND q.next_attempt_at<=? AND `+sourcepolicy.Visible, after, time.Now().UnixMilli()).Scan(&next)
	return next, err
}

// EnrichmentEligible rechecks visibility immediately before sending a queued
// entry to inference. A policy change during the pass keeps further jobs out.
func (r *SQLiteRepository) EnrichmentEligible(ctx context.Context, entryID string) (bool, error) {
	var visible bool
	err := r.read.QueryRowContext(ctx, `SELECT EXISTS(
SELECT 1 FROM entries e WHERE e.scope=? AND e.id=? AND `+sourcepolicy.Visible+`)`,
		policy.ScopeFromContext(ctx), entryID).Scan(&visible)
	return visible, err
}

// RecoverEnrichment seeds a one-time repair of legacy derived state. All new
// entries enqueue work in their original append transaction.
func RecoverEnrichment(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO journal_enrichment_recovery(id) VALUES (1)`)
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO journal_retry_queue(id,entry_id,reason,created_at)
SELECT lower(hex(randomblob(16))),e.id,'classify',e.created_at
FROM entries e
WHERE e.facet_id=? AND NOT EXISTS (SELECT 1 FROM facet_assignments a WHERE a.entry_id=e.id AND a.facet_id<>?)
  AND NOT EXISTS (SELECT 1 FROM journal_retry_queue q WHERE q.entry_id=e.id AND q.reason='classify')
UNION ALL
SELECT lower(hex(randomblob(16))),e.id,'embed',e.created_at FROM entries e
WHERE EXISTS (SELECT 1 FROM facet_texts ft WHERE ft.entry_id=e.id
              AND NOT EXISTS (SELECT 1 FROM embeddings emb WHERE emb.facet_text_id=ft.id))
  AND NOT EXISTS (SELECT 1 FROM journal_retry_queue q WHERE q.entry_id=e.id AND q.reason='embed')`, UnclassifiedFacet, UnclassifiedFacet); err != nil {
		return fmt.Errorf("recover legacy journal enrichment: %w", err)
	}
	return tx.Commit()
}

// RunEnrichment selects scopes round-robin from the registered corpora with
// pending work. Each provider leg has its own deadline and batch cap.
func (s *Service) RunEnrichment(ctx context.Context, clock schedule.Clock, logger *slog.Logger) {
	timer := clock.NewTimer(0)
	defer timer.Stop()
	var lastScope string
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C():
			next, err := s.repo.NextEnrichmentScope(ctx, lastScope)
			if err != nil && ctx.Err() == nil {
				logger.WarnContext(ctx, "select journal enrichment scope", "error", err)
			}
			if next != "" && err == nil && ctx.Err() == nil {
				lastScope = next
				s.enrichScope(policy.WithScope(ctx, next), logger)
			}
			timer.Reset(enrichmentInterval)
		}
	}
}

func (s *Service) enrichScope(ctx context.Context, logger *slog.Logger) {
	embeddingCtx, cancelEmbedding := context.WithTimeout(ctx, embeddingPassTimeout)
	embeddings, embedErr := s.ProcessEmbeddingRetries(embeddingCtx, enrichmentBatch)
	cancelEmbedding()

	classificationCtx, cancelClassification := context.WithTimeout(ctx, classificationPassTimeout)
	var classifications RetryResult
	var classifyErr error
	select {
	case s.classificationRetrySlot <- struct{}{}:
		classifications, classifyErr = s.processClassificationRetries(classificationCtx, enrichmentBatch, false)
		<-s.classificationRetrySlot
	case <-classificationCtx.Done():
		classifyErr = classificationCtx.Err()
	}
	cancelClassification()

	if ctx.Err() == nil && (embedErr != nil || classifyErr != nil || embeddings.Deferred != 0 || classifications.Deferred != 0) {
		logger.WarnContext(ctx, "journal enrichment has deferred work",
			"scope", string(policy.ScopeFromContext(ctx)),
			"embeddingDeferred", embeddings.Deferred, "embeddingError", embedErr,
			"classificationDeferred", classifications.Deferred, "classificationError", classifyErr)
	}
}
