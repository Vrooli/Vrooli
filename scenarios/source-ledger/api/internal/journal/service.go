package journal

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"source-ledger/internal/inference"
	"source-ledger/internal/policy"
	"source-ledger/internal/sourcepolicy"

	"github.com/vrooli/api-core/provenance"
)

// MaxConsecutiveInferenceFailures ends a retry pass early so an unavailable
// inference route is probed a few times per pass, not once per queued item.
const MaxConsecutiveInferenceFailures = 3

// A classification job is retired once it has stopped making progress. An
// inference *error* is transient (a provider may be reloading), so it earns a
// generous cap. A non-error result that is empty or the unclassified sentinel
// is the classifier's own answer: it will not change on the next attempt, so it
// is retired quickly instead of being retried on every pass forever.
const (
	maxClassificationErrorAttempts      = 20
	maxClassificationDefinitiveAttempts = 3
)

var errInferenceUnavailable = errors.New("journal inference unavailable")

type Service struct {
	repo                    Repository
	inference               inference.Client
	facets                  FacetResolver
	embeddingRetrySlot      chan struct{}
	classificationRetrySlot chan struct{}
}

func (s *Service) CountInWindow(ctx context.Context, from, to time.Time) (int64, error) {
	return s.repo.CountInWindow(ctx, from, to)
}

// FacetResolver is the journal's narrow policy seam. The facets domain owns
// the seeded vocabulary and assignment history; journal only consumes it.
type FacetResolver interface {
	Validate(context.Context, string) error
	MatchRule(context.Context, string, string, string, string, string) (string, string, bool, error)
}

func NewService(repo Repository, client inference.Client, facetResolvers ...FacetResolver) *Service {
	s := &Service{repo: repo, inference: client, embeddingRetrySlot: make(chan struct{}, 1), classificationRetrySlot: make(chan struct{}, 1)}
	if len(facetResolvers) > 0 {
		s.facets = facetResolvers[0]
	}
	return s
}

func (s *Service) Append(ctx context.Context, e Entry) (Entry, error) {
	if err := e.Source.Validate(); err != nil {
		return Entry{}, err
	}
	if e.Submitter == (sourcepolicy.Submitter{}) {
		e.Submitter = sourcepolicy.SubmitterFromContext(ctx, "")
	}
	e.Scope = string(policy.NormalizeScope(e.Scope))
	if e.isDenominatorReviewReceipt() {
		if err := stampIndependentReviewer(ctx, &e); err != nil {
			return Entry{}, err
		}
	}
	if e.RequestKey != "" {
		e.ImportKey = "request:" + e.RequestKey
	}

	// An empty verification status means this entry has not passed a provenance
	// seam yet — a direct caller rather than the Connect handler. Derive the
	// full attribution here so both seams persist identical correlation.
	if strings.TrimSpace(e.Attribution.VerificationStatus) == "" {
		e.Attribution, e.Correlation = AttributionFrom(provenance.FromContext(ctx), e.Attribution)
	}
	// Direct callers may provide the scope on the entry rather than on the
	// request context. Carry it into policy validation before any facet lookup.
	ctx = policy.WithScope(ctx, e.Scope)
	// Import keys are content-addressed. Resolve them before classification or
	// embedding so replaying a large source file is cheap and cannot create
	// duplicate inference work.
	if e.ImportKey != "" {
		if existing, found, err := s.repo.FindByImportKey(ctx, e.ImportKey); err != nil {
			return Entry{}, err
		} else if found {
			if e.RequestKey != "" && !e.matchesReplay(existing) {
				return Entry{}, ErrAppendConflict
			}
			existing.Existing = true
			return existing, nil
		}
	}
	// The immutable entry, deterministic classification, text view and pending
	// inference work are one commit. No model is consulted on the append path.
	retry := []string{"embed"}
	e.FacetID = strings.TrimSpace(e.FacetID)
	if e.FacetID == "" {
		facet, actor, matched, err := s.ruleFacet(ctx, e)
		if err != nil {
			return Entry{}, err
		}
		if matched {
			e.FacetID, e.initialFacetActor = facet, actor
		} else {
			e.FacetID = UnclassifiedFacet
			retry = append(retry, "classify")
		}
	} else if e.FacetID != UnclassifiedFacet {
		e.initialFacetActor = "explicit"
	}
	if e.initialFacetActor != "" {
		if s.facets == nil {
			// Unconfigured domain callers may store a facet label. There is
			// no scoped facet vocabulary to refer to in their repository.
			e.initialFacetActor = ""
		} else if err := s.facets.Validate(ctx, e.FacetID); err != nil {
			return Entry{}, err
		}
	}
	e.FacetTexts = []FacetText{{Kind: TopicFacetKind, Text: e.Body}}
	return s.repo.Append(ctx, e, retry)
}

func (s *Service) Get(ctx context.Context, id string) (Entry, error) { return s.repo.Get(ctx, id) }
func (s *Service) List(ctx context.Context, limit int) ([]Entry, error) {
	return s.repo.List(ctx, limit)
}

func (s *Service) ListAfter(ctx context.Context, cursor string, limit int) ([]Entry, error) {
	return s.repo.ListAfter(ctx, cursor, limit)
}

func (s *Service) ListByRun(ctx context.Context, runID string, limit int) ([]Entry, error) {
	return s.repo.ListByRun(ctx, runID, limit)
}

func (s *Service) FindByImportKey(ctx context.Context, key string) (Entry, bool, error) {
	return s.repo.FindByImportKey(ctx, key)
}

// ProcessClassificationRetries replays failed inference through an append-only
// facet assignment. It never changes an immutable entries row; successful
// retry work is acknowledged only after its assignment is persisted.
func (s *Service) ProcessClassificationRetries(ctx context.Context, limit int) (RetryResult, error) {
	select {
	case s.classificationRetrySlot <- struct{}{}:
		defer func() { <-s.classificationRetrySlot }()
	case <-ctx.Done():
		return RetryResult{}, ctx.Err()
	}
	return s.processClassificationRetries(ctx, limit, true)
}

func (s *Service) processClassificationRetries(ctx context.Context, limit int, reconcile bool) (RetryResult, error) {
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 500)
	if s.facets == nil {
		return RetryResult{}, nil
	}
	// The explicit repair operation can reconstruct missing historical retries.
	// The regular worker drains the transactional outbox directly.
	if reconcile {
		if _, err := s.repo.EnqueueUnclassified(ctx); err != nil {
			return RetryResult{}, err
		}
	}
	resolved, err := s.repo.PruneResolvedClassificationRetries(ctx)
	if err != nil {
		return RetryResult{}, err
	}
	result := RetryResult{AlreadyResolved: resolved}
	items, err := s.repo.ClassificationRetries(ctx, limit)
	if err != nil {
		return result, err
	}
	consecutiveFailures := 0
	for _, item := range items {
		visible, err := s.repo.EnrichmentEligible(ctx, item.Entry.ID)
		if err != nil {
			return result, err
		}
		if !visible {
			continue
		}
		facet, actorID, matched, err := s.ruleFacet(ctx, item.Entry)
		if err != nil {
			return result, err
		}
		if !matched {
			callCtx, cancel := context.WithTimeout(ctx, inference.GenerationTimeout)
			facet, err = s.classify(callCtx, item.Entry.Body, item.Entry.Kind)
			cancel()
			actorID = "classifier"
		}
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		facet = strings.TrimSpace(facet)
		if err != nil || facet == "" || facet == UnclassifiedFacet || s.facets.Validate(ctx, facet) != nil {
			// Only an inference error feeds the "provider is down" streak: a
			// non-error empty/unclassified result is the classifier's own
			// answer and returns instantly, so it must not end the pass early
			// and leave the rest of the batch unexamined.
			attemptCap := maxClassificationDefinitiveAttempts
			if err != nil {
				attemptCap = maxClassificationErrorAttempts
				consecutiveFailures++
			}
			if item.Attempts >= attemptCap-1 {
				// Terminal: this job has stopped making progress. Retire it so a
				// permanently unplaceable entry is not retried on every pass
				// forever. The entry keeps its unclassified facet, so an explicit
				// repair can requeue it.
				if rerr := s.repo.RetireClassificationRetry(ctx, item.ID); rerr != nil {
					return result, rerr
				}
				result.Retired++
			} else {
				if derr := s.repo.DeferClassificationRetry(ctx, item.ID); derr != nil {
					return result, derr
				}
				result.Deferred++
			}
			if consecutiveFailures >= MaxConsecutiveInferenceFailures {
				break
			}
			continue
		}
		consecutiveFailures = 0
		assigned, err := s.repo.CompleteClassificationRetry(ctx, item, facet, actorID)
		if err != nil {
			return result, err
		}
		if assigned {
			result.Processed++
		} else {
			result.AlreadyResolved++
		}
	}
	return result, nil
}

func (s *Service) classify(ctx context.Context, body, kind string) (string, error) {
	if s.inference == nil {
		return "", errInferenceUnavailable
	}
	if contextual, ok := s.inference.(inference.ContextualClassifier); ok {
		return contextual.ClassifyEntry(ctx, body, kind)
	}
	return s.inference.Classify(ctx, body)
}

func (s *Service) ruleFacet(ctx context.Context, e Entry) (string, string, bool, error) {
	if s.facets == nil {
		return "", "", false, nil
	}
	facet, ruleID, matched, err := s.facets.MatchRule(ctx, e.Scope, e.Body, e.Attribution.SourceRuntime, e.Kind, e.Import.Path)
	if err != nil || !matched {
		return "", "", matched, err
	}
	return facet, "rule:" + ruleID, true, nil
}

// ProcessEmbeddingRetries fills only missing derived vectors, then removes the
// operational retry records. Journal prose and facet-text rows stay immutable.
func (s *Service) ProcessEmbeddingRetries(ctx context.Context, limit int) (RetryResult, error) {
	// One owner pass at a time prevents scheduled and explicit retries from
	// re-embedding the same facet concurrently. Cancellation never claims work.
	select {
	case s.embeddingRetrySlot <- struct{}{}:
		defer func() { <-s.embeddingRetrySlot }()
	case <-ctx.Done():
		return RetryResult{}, ctx.Err()
	}
	if s.inference == nil {
		return RetryResult{}, errInferenceUnavailable
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	resolved, err := s.repo.PruneResolvedEmbeddingRetries(ctx)
	if err != nil {
		return RetryResult{}, err
	}
	result := RetryResult{AlreadyResolved: resolved}
	items, err := s.repo.EmbeddingRetries(ctx, limit)
	if err != nil {
		return result, err
	}
	consecutiveFailures := 0
	for _, item := range items {
		visible, err := s.repo.EnrichmentEligible(ctx, item.Entry.ID)
		if err != nil {
			return result, err
		}
		if !visible {
			continue
		}
		complete := true
		for _, facetText := range item.Entry.FacetTexts {
			callCtx, cancel := context.WithTimeout(ctx, inference.EmbeddingTimeout)
			vector, err := s.inference.Embed(callCtx, facetText.Text, inference.EmbeddingClustering)
			cancel()
			if err != nil || len(vector) == 0 {
				// A cancelled pass is not an embedding failure: stop without
				// touching the queue order of work that never ran.
				if ctx.Err() != nil {
					return result, ctx.Err()
				}
				complete = false
				break
			}
			if err := s.repo.StoreFacetEmbedding(ctx, facetText.ID, vector); err != nil {
				return result, err
			}
		}
		if !complete {
			if err := s.repo.DeferEmbeddingRetries(ctx, item.Entry.ID); err != nil {
				return result, err
			}
			result.Deferred++
			consecutiveFailures++
			// A route that fails repeatedly is down or throttling; walking the
			// rest of a 500-item batch only adds load to it and waits out a
			// timeout per item. The remaining items stay queued untouched.
			if consecutiveFailures >= MaxConsecutiveInferenceFailures {
				return result, nil
			}
			continue
		}
		consecutiveFailures = 0
		if err := s.repo.AcknowledgeEmbeddingRetries(ctx, item.Entry.ID); err != nil {
			return result, err
		}
		result.Processed++
	}
	return result, nil
}

func (s *Service) ListRecent(ctx context.Context, kind string, limit int) ([]Entry, error) {
	return s.repo.ListRecent(ctx, kind, limit)
}

func (s *Service) GetByRequestKey(ctx context.Context, key string) (Entry, error) {
	e, found, err := s.repo.FindByImportKey(ctx, "request:"+key)
	if err != nil {
		return Entry{}, err
	}
	if !found {
		return Entry{}, sql.ErrNoRows
	}
	return e, nil
}
