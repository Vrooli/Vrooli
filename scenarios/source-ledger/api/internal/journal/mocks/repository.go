package mocks

import (
	"context"
	"database/sql"
	"time"

	"source-ledger/internal/journal"
)

// Repository is a controllable append-only repository double for journal tests.
type Repository struct {
	AppendOut    journal.Entry
	AppendErr    error
	GetOut       journal.Entry
	GetErr       error
	ListOut      []journal.Entry
	ListErr      error
	Appends      []journal.Entry
	Retries      [][]string
	RetryItems   []journal.RetryItem
	Acknowledged []string
	RetiredItems []string
	Pruned       int
	Reconciled   int
}

func (r *Repository) Append(_ context.Context, entry journal.Entry, retries []string) (journal.Entry, error) {
	r.Appends = append(r.Appends, entry)
	r.Retries = append(r.Retries, append([]string(nil), retries...))
	if r.AppendErr != nil {
		return journal.Entry{}, r.AppendErr
	}
	if r.AppendOut.ID != "" {
		return r.AppendOut, nil
	}
	return entry, nil
}

func (r *Repository) Get(context.Context, string) (journal.Entry, error) {
	if r.GetErr != nil {
		return journal.Entry{}, r.GetErr
	}
	if r.GetOut.ID == "" {
		return journal.Entry{}, sql.ErrNoRows
	}
	return r.GetOut, nil
}

func (r *Repository) List(context.Context, int) ([]journal.Entry, error) {
	if r.ListErr != nil {
		return nil, r.ListErr
	}
	return append([]journal.Entry(nil), r.ListOut...), nil
}

func (r *Repository) ListAfter(ctx context.Context, _ string, limit int) ([]journal.Entry, error) {
	return r.List(ctx, limit)
}

func (r *Repository) ListByRun(_ context.Context, runID string, _ int) ([]journal.Entry, error) {
	var out []journal.Entry
	for _, entry := range r.ListOut {
		if entry.Correlation.RunID == runID {
			out = append(out, entry)
		}
	}
	return out, r.ListErr
}

func (r *Repository) FindByImportKey(_ context.Context, key string) (journal.Entry, bool, error) {
	for _, entry := range r.Appends {
		if entry.ImportKey == key {
			entry.Existing = true
			return entry, true, nil
		}
	}
	return journal.Entry{}, false, nil
}

func (r *Repository) ClassificationRetries(context.Context, int) ([]journal.RetryItem, error) {
	return append([]journal.RetryItem(nil), r.RetryItems...), nil
}

func (r *Repository) CompleteClassificationRetry(_ context.Context, item journal.RetryItem, _, _ string) (bool, error) {
	r.Acknowledged = append(r.Acknowledged, item.ID)
	return true, nil
}

func (r *Repository) DeferClassificationRetry(context.Context, string) error { return nil }

func (r *Repository) RetireClassificationRetry(_ context.Context, id string) error {
	r.RetiredItems = append(r.RetiredItems, id)
	return nil
}

func (r *Repository) PruneResolvedClassificationRetries(context.Context) (int, error) {
	return r.Pruned, nil
}

func (r *Repository) EnqueueUnclassified(context.Context) (int, error) {
	r.Reconciled++
	return r.Reconciled, nil
}

func (r *Repository) NextEnrichmentScope(context.Context, string) (string, error) {
	return "", nil
}

func (r *Repository) EnrichmentEligible(context.Context, string) (bool, error) { return true, nil }

func (r *Repository) EmbeddingRetries(context.Context, int) ([]journal.RetryItem, error) {
	return append([]journal.RetryItem(nil), r.RetryItems...), nil
}

func (r *Repository) StoreFacetEmbedding(context.Context, string, []float64) error { return nil }

func (r *Repository) AcknowledgeEmbeddingRetries(_ context.Context, id string) error {
	r.Acknowledged = append(r.Acknowledged, id)
	return nil
}

func (r *Repository) DeferEmbeddingRetries(context.Context, string) error { return nil }

func (r *Repository) PruneResolvedEmbeddingRetries(context.Context) (int, error) {
	return r.Pruned, nil
}

var _ journal.Repository = (*Repository)(nil)

func (r *Repository) ListRecent(ctx context.Context, kind string, limit int) ([]journal.Entry, error) {
	entries, err := r.List(ctx, 0)
	if err != nil {
		return nil, err
	}
	out := []journal.Entry{}
	for i := len(entries) - 1; i >= 0 && len(out) < limit; i-- {
		if kind == "" || entries[i].Kind == kind {
			out = append(out, entries[i])
		}
	}
	return out, nil
}

func (r *Repository) CountInWindow(_ context.Context, from, to time.Time) (int64, error) {
	var count int64
	for _, e := range r.ListOut {
		if !e.CreatedAt.Before(from) && e.CreatedAt.Before(to) {
			count++
		}
	}
	return count, r.ListErr
}
