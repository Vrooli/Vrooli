package assistance

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/jobs"
	"nutrition-planner/internal/providers"
)

const maxImportTime = 12 * time.Second

var ErrImportBusy = errors.New("meal import is busy")

type importFetcher interface {
	Fetch(context.Context, string) (providers.URLFetchResult, error)
}

type ImageReader interface {
	ReadText(context.Context, string, []byte) (string, error)
}

type ImportService struct {
	repo      ImportRepository
	fetcher   importFetcher
	ocr       ImageReader
	extractor Extractor
	clock     schedule.Clock
	mu        sync.Mutex
	active    map[importRunKey]context.CancelFunc
}

type importRunKey struct {
	id       string
	attempt  int
	testMode bool
}

func NewImportService(repo ImportRepository, fetcher importFetcher, ocr ImageReader, clock schedule.Clock, extractor Extractor) *ImportService {
	return &ImportService{repo: repo, fetcher: fetcher, ocr: ocr, extractor: extractor, clock: clock, active: make(map[importRunKey]context.CancelFunc)}
}

func (s *ImportService) Stage(ctx context.Context, workspaceID string, source ImportSource) (ImportJob, error) {
	// Include the source identity in the operation hash. Reopening an identical
	// source returns the original snapshot without another network request.
	input, err := json.Marshal([]any{workspaceID, source})
	if err != nil {
		return ImportJob{}, err
	}
	return s.repo.Stage(ctx, ImportJob{ID: fmt.Sprintf("%x", sha256.Sum256(input)), WorkspaceID: workspaceID, Source: source})
}

func (s *ImportService) Get(ctx context.Context, workspaceID, id string) (ImportJob, error) {
	current, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil || !current.interrupted(s.clock.Now()) {
		return current, err
	}
	next := current
	next.State, next.ErrorCode, next.LeaseUntil = jobs.Failed, "interrupted", 0
	return s.replace(ctx, current, next)
}

func (s *ImportService) Run(ctx context.Context, workspaceID, id string, expectedAttempts int) (ImportJob, error) {
	current, err := s.Get(ctx, workspaceID, id)
	if err != nil || current.Attempts != expectedAttempts || !runnable(current.State) {
		return current, err
	}
	if current.Attempts == math.MaxInt32 {
		return current, ErrImportAttemptsOutOfRange
	}

	timeout := maxImportTime
	if current.Source.Kind == "image" {
		timeout = 45 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	next := current
	next.State, next.Attempts, next.ErrorCode = jobs.Running, current.Attempts+1, ""
	next.LeaseUntil = s.clock.Now().Add(timeout + 10*time.Second).Unix()
	key := importRunKey{id, next.Attempts, database.IsTestMode(ctx)}

	// Pair the durable claim with its worker's cancel function. The short
	// lock never covers provider work.
	s.mu.Lock()
	if len(s.active) >= 3 {
		s.mu.Unlock()
		return ImportJob{}, ErrImportBusy
	}
	claimed, err := s.repo.Replace(ctx, current, next)
	if claimed {
		s.active[key] = cancel
	}
	s.mu.Unlock()
	if err != nil {
		return ImportJob{}, err
	}
	if !claimed {
		return s.Get(ctx, workspaceID, id)
	}
	defer func() {
		s.mu.Lock()
		delete(s.active, key)
		s.mu.Unlock()
	}()

	done := next
	done.Result, done.ErrorCode = s.prepare(runCtx, current.Source)
	done.State, done.LeaseUntil = jobs.WaitingForReview, 0
	if done.ErrorCode != "" {
		done.State = jobs.Failed
	}
	// A transport disconnect can interrupt processing. Keep the same routed
	// DB context and persist the resulting state even after that disconnect.
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer finishCancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.replace(finishCtx, next, done)
}

func runnable(state jobs.State) bool {
	return state == jobs.Queued || state == jobs.Failed || state == jobs.Canceled
}

func (s *ImportService) Cancel(ctx context.Context, workspaceID, id string, expectedAttempts int) (ImportJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.Get(ctx, workspaceID, id)
	if err != nil || current.State == jobs.Canceled || current.Attempts != expectedAttempts {
		return current, err
	}
	next := current
	next.State, next.ErrorCode, next.LeaseUntil = jobs.Canceled, "", 0
	next.Result = ImportedRecipe{}
	updated, err := s.replace(ctx, current, next)
	if cancel := s.active[importRunKey{id, current.Attempts, database.IsTestMode(ctx)}]; updated.State == jobs.Canceled && cancel != nil {
		cancel()
	}
	return updated, err
}

func (s *ImportService) replace(ctx context.Context, before, after ImportJob) (ImportJob, error) {
	updated, err := s.repo.Replace(ctx, before, after)
	if err != nil {
		return ImportJob{}, err
	}
	if !updated {
		return s.repo.Get(ctx, before.WorkspaceID, before.ID)
	}
	return after, nil
}

func (s *ImportService) prepare(ctx context.Context, source ImportSource) (ImportedRecipe, string) {
	if source.Kind == "image" {
		return s.readImage(ctx, source)
	}
	if source.Kind != "url" {
		result := parseTextRecipe(source.Text)
		result.SourceDigest = sourceDigest(source.Text)
		if (source.Kind == "notes" || source.Kind == "attachment") && s.extractor != nil {
			if proposal, err := s.extractor.Extract(ctx, source.Text); err == nil {
				result = mergeAssistedProposal(result, proposal)
			}
		}
		return result, ""
	}
	fetched, err := s.fetcher.Fetch(ctx, source.Name)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return ImportedRecipe{}, "interrupted"
		case errors.Is(err, providers.ErrUnsupportedScheme), errors.Is(err, providers.ErrBlockedDestination):
			return ImportedRecipe{}, "blocked_url"
		case errors.Is(err, providers.ErrResponseTooLarge):
			return ImportedRecipe{}, "source_too_large"
		default:
			return ImportedRecipe{}, "fetch_failed"
		}
	}
	result, code := parseFetchedRecipe(fetched.MediaType, fetched.Body)
	result.FinalURL, result.ObservedAt = fetched.FinalURL, fetched.FetchedAt.UTC().Format(time.RFC3339)
	return result, code
}

func mergeAssistedProposal(result ImportedRecipe, proposal MealProposal) ImportedRecipe {
	if proposal.Name != "" {
		result.Proposal.Name = proposal.Name
	}
	if len(proposal.Ingredients) != 0 {
		result.Proposal.Ingredients = append([]string(nil), proposal.Ingredients...)
	}
	seen := make(map[string]bool, len(result.Proposal.Questions)+len(proposal.Questions))
	questions := make([]string, 0, len(result.Proposal.Questions)+len(proposal.Questions))
	for _, question := range append(proposal.Questions, result.Proposal.Questions...) {
		if question != "" && !seen[question] {
			seen[question] = true
			questions = append(questions, question)
		}
	}
	result.Proposal.Questions = questions
	return result
}

func sourceDigest(text string) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(text)))
}
