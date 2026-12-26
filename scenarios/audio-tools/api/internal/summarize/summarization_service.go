package summarize

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"audio-tools/internal/text/normalizer"

	"github.com/vrooli/api-core/schedule"
)

const (
	defaultSummarizeConcurrency  = 2
	autoSummarizeFailureCooldown = 30 * time.Second
	briefSummaryWordLimit        = 40
)

// ErrSummarizeCoolingDown is returned by SummarizationService.Summarize when
// the auto path is in backoff after a recent failure.
var ErrSummarizeCoolingDown = errors.New("summarization cooling down after a recent failure")

var ErrBriefSummaryWordLimit = fmt.Errorf("local brief summary exceeded its %d-word limit", briefSummaryWordLimit)

// ValidateSpokenWordBudget checks the delivered local Brief text. The lexical
// limit counts whitespace-delimited groups independently of provider tokens.
func ValidateSpokenWordBudget(level, summary string) error {
	if level == "heavy" && len(strings.Fields(summary)) > briefSummaryWordLimit {
		return ErrBriefSummaryWordLimit
	}
	return nil
}

// ErrSummarizeBudgetInThink / ErrSummarizeTruncated / ErrSummarizeEmptyAfterStrip
// / ErrSummarizeTrulyEmpty are the four categorized empty-result sentinels used
// by the service and error-message helpers. Each names a distinct failure mode
// so logs and user-facing banners can say something actionable.
var (
	ErrSummarizeBudgetInThink   = summarizeError("budget exhausted inside <think>")
	ErrSummarizeTruncated       = summarizeError("response truncated (done_reason=length)")
	ErrSummarizeEmptyAfterStrip = summarizeError("empty after stripping <think> block")
	ErrSummarizeTrulyEmpty      = summarizeError("truly empty response from model")
)

type summarizeError string

func (e summarizeError) Error() string { return string(e) }

// SummarizeRequest is the input to SummarizationService.Summarize.
type SummarizeRequest struct {
	EventID string
	Path    string
	Text    string
	// Level is normally supplied by the persisted config. The evaluation owner
	// sets it from the already-frozen case while the public handler leaves it
	// empty.
	Level string
	// RuntimeContextTier is reserved for the owner evaluation path. Public
	// summarize handlers leave it zero, so normal callers continue to use the
	// persistent resource policy. A nonzero tier is still checked by
	// resource-ollama before provider execution.
	RuntimeContextTier int
	// Rights decision identity is supplied only by an owner-verified evaluation
	// path. Both values must be present together; resource-ollama rechecks them
	// at provider execution.
	RightsDecisionSHA256   string
	RightsEvaluatedAt      string
	RightsReceiptSHA256    string
	PolicyFileSHA256       string
	ExpectedRole           string
	ExpectedModel          string
	ExpectedArtifactDigest string
}

// SummarizeResult carries the summary and diagnostic fields.
type SummarizeResult struct {
	Summary              string
	Paragraphs           []string
	Config               SummarizeConfig
	ElapsedMs            int64
	Model                string
	TotalDurationNS      int64
	LoadDurationNS       int64
	PromptEvalCount      int
	PromptEvalDurationNS int64
	EvalDurationNS       int64
	// Diagnostics carried from the underlying Summarizer response so the
	// unified tts-summarize log line can distinguish real empty responses from
	// token-budget-exhausted truncation.
	DoneReason string
	EvalCount  int
	RawLen     int
}

type summarizeInflightKey struct {
	eventID    string
	evaluation SummarizeRequest
}

func (req SummarizeRequest) inflightKey() summarizeInflightKey {
	key := summarizeInflightKey{eventID: req.EventID}
	if req.ExpectedRole != "" {
		// Evaluation requests may reuse a case ID while changing model, policy or
		// context. Share a result only when the whole pinned request matches.
		key.evaluation = req
	}
	return key
}

type summarizeFuture struct {
	done   chan struct{}
	result SummarizeResult
	err    error
}

// SummarizationService coordinates Ollama summarization with cooldown,
// inflight deduplication, and empty-summary classification.
type SummarizationService struct {
	summarizer *Summarizer
	getConfig  func() SummarizeConfig
	sem        chan struct{}
	clk        schedule.Clock

	mu          sync.Mutex
	inflight    map[summarizeInflightKey]*summarizeFuture
	autoBackoff map[string]time.Time
}

// NewSummarizationService constructs a service backed by the given summarizer
// and config accessor, using the system clock for backoff bookkeeping.
func NewSummarizationService(summarizer *Summarizer, getConfig func() SummarizeConfig) *SummarizationService {
	return NewSummarizationServiceWith(summarizer, getConfig, schedule.System())
}

// NewSummarizationServiceWith is the clock-injected constructor. Tests
// pass scheduletest.FakeClock to drive the autoBackoff TTL deterministically.
func NewSummarizationServiceWith(summarizer *Summarizer, getConfig func() SummarizeConfig, clk schedule.Clock) *SummarizationService {
	if clk == nil {
		clk = schedule.System()
	}
	return &SummarizationService{
		summarizer:  summarizer,
		getConfig:   getConfig,
		sem:         make(chan struct{}, defaultSummarizeConcurrency),
		clk:         clk,
		inflight:    make(map[summarizeInflightKey]*summarizeFuture),
		autoBackoff: make(map[string]time.Time),
	}
}

func (s *SummarizationService) now() time.Time {
	if s.clk == nil {
		return schedule.System().Now()
	}
	return s.clk.Now()
}

func (s *SummarizationService) Summarize(ctx context.Context, req SummarizeRequest) (SummarizeResult, error) {
	if s == nil || s.summarizer == nil {
		return SummarizeResult{}, errors.New("summarizer unavailable")
	}

	cfg := s.getConfig()
	if req.ExpectedRole != "" && cfg.Model != req.ExpectedRole {
		return SummarizeResult{Config: cfg}, fmt.Errorf("caller role mismatch: got %q, want %q", cfg.Model, req.ExpectedRole)
	}
	if strings.TrimSpace(req.Level) != "" {
		if req.Level != "light" && req.Level != "moderate" && req.Level != "heavy" {
			return SummarizeResult{Config: cfg}, fmt.Errorf("unsupported summary level %q", req.Level)
		}
		cfg.Level = req.Level
	}
	if req.Path == "auto" {
		if blocked := s.autoBackoffUntil(req.EventID); !blocked.IsZero() && s.now().Before(blocked) {
			return SummarizeResult{Config: cfg}, ErrSummarizeCoolingDown
		}
	}

	key := req.inflightKey()
	s.mu.Lock()
	if future, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		return waitForSummarizeFuture(ctx, future)
	}
	future := &summarizeFuture{done: make(chan struct{})}
	s.inflight[key] = future
	s.mu.Unlock()

	result, err := s.run(ctx, req, cfg)

	s.mu.Lock()
	delete(s.inflight, key)
	if err != nil && req.Path == "auto" && isDeadlineExceededError(err) {
		s.autoBackoff[req.EventID] = s.now().Add(autoSummarizeFailureCooldown)
	} else if err == nil {
		delete(s.autoBackoff, req.EventID)
	}
	future.result = result
	future.err = err
	close(future.done)
	s.mu.Unlock()

	return result, err
}

func (s *SummarizationService) autoBackoffUntil(eventID string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	until := s.autoBackoff[eventID]
	if !until.IsZero() && s.now().After(until) {
		delete(s.autoBackoff, eventID)
		return time.Time{}
	}
	return until
}

func (s *SummarizationService) run(ctx context.Context, req SummarizeRequest, cfg SummarizeConfig) (SummarizeResult, error) {
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return SummarizeResult{Config: cfg}, ctx.Err()
	}
	defer func() { <-s.sem }()

	// Capture exact source spans before speech normalization so a rescue can
	// preserve the original wording and provenance boundaries.
	var preservationFacts []SourceAssignment
	if cfg.Level != "heavy" {
		preservationFacts = ExtractSourceAssignments(req.Text)
	}
	normalized := normalizer.NormalizeTextForSpeech(req.Text)
	if strings.TrimSpace(normalized) == "" {
		return SummarizeResult{Config: cfg}, errors.New("normalized text is empty")
	}

	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	started := s.now()
	resp, err := s.summarizer.SummarizeAtContextTierWithExecutionIdentity(runCtx, normalized, cfg.Model, cfg.Level, req.RuntimeContextTier, req.ExpectedModel, req.ExpectedArtifactDigest, req.RightsDecisionSHA256, req.RightsEvaluatedAt, req.RightsReceiptSHA256, req.PolicyFileSHA256)
	elapsedMs := s.now().Sub(started).Milliseconds()
	if err != nil {
		return SummarizeResult{
			Config:               cfg,
			ElapsedMs:            elapsedMs,
			Model:                resp.Model,
			TotalDurationNS:      resp.TotalDurationNS,
			LoadDurationNS:       resp.LoadDurationNS,
			PromptEvalCount:      resp.PromptEvalCount,
			PromptEvalDurationNS: resp.PromptEvalDurationNS,
			EvalDurationNS:       resp.EvalDurationNS,
			DoneReason:           resp.DoneReason,
			EvalCount:            resp.EvalCount,
			RawLen:               len(resp.RawContent),
		}, err
	}

	summary := strings.TrimSpace(resp.Content)
	result := SummarizeResult{
		Config:               cfg,
		ElapsedMs:            elapsedMs,
		Model:                resp.Model,
		TotalDurationNS:      resp.TotalDurationNS,
		LoadDurationNS:       resp.LoadDurationNS,
		PromptEvalCount:      resp.PromptEvalCount,
		PromptEvalDurationNS: resp.PromptEvalDurationNS,
		EvalDurationNS:       resp.EvalDurationNS,
		DoneReason:           resp.DoneReason,
		EvalCount:            resp.EvalCount,
		RawLen:               len(resp.RawContent),
	}
	if summary == "" {
		return result, classifyEmptySummary(resp)
	}
	if err := ValidateSpokenWordBudget(cfg.Level, summary); err != nil {
		return result, err
	}
	// Detail-oriented levels can restore exact source assignments. Brief is
	// a takeaway and has no assignment spans to append.
	summary = PreserveSourceAssignments(preservationFacts, summary)

	result.Summary = summary
	result.Paragraphs = normalizer.SplitIntoSpeechParagraphs(summary)
	return result, nil
}

// classifyEmptySummary picks the most descriptive sentinel error for an empty
// result so the unified error message and metrics can tell apart token-budget
// starvation from an actually-empty model response.
func classifyEmptySummary(resp SummarizerResponse) error {
	raw := resp.RawContent
	startsInThink := strings.HasPrefix(raw, "<think>")
	hadThinkBlock := strings.Contains(raw, "<think>")
	truncated := resp.DoneReason == "length"

	switch {
	case truncated && startsInThink:
		return ErrSummarizeBudgetInThink
	case truncated:
		return ErrSummarizeTruncated
	case hadThinkBlock:
		// Closed think block but no content after strip.
		return ErrSummarizeEmptyAfterStrip
	default:
		return ErrSummarizeTrulyEmpty
	}
}

func waitForSummarizeFuture(ctx context.Context, future *summarizeFuture) (SummarizeResult, error) {
	select {
	case <-ctx.Done():
		return SummarizeResult{}, ctx.Err()
	case <-future.done:
		return future.result, future.err
	}
}

func isDeadlineExceededError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "context deadline exceeded")
}

// SummarizeErrorMessage maps service errors to user-facing strings.
func SummarizeErrorMessage(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrSummarizeBudgetInThink):
		return "Model spent its entire token budget on internal reasoning. Try a shorter input or a non-reasoning model."
	case errors.Is(err, ErrSummarizeTruncated):
		return "Model response was truncated before producing a summary. Increase the token budget or try a smaller level."
	case errors.Is(err, ErrBriefSummaryWordLimit):
		return fmt.Sprintf("The local model returned more than %d words for a brief summary. Try a shorter input or a more detailed summary level.", briefSummaryWordLimit)
	case errors.Is(err, ErrSummarizeEmptyAfterStrip):
		return "Model produced only reasoning, no summary. Try a different model."
	case errors.Is(err, ErrSummarizeTrulyEmpty):
		return "Summarizer returned empty response."
	case errors.Is(err, ErrSummarizeCoolingDown):
		return "Summarization is cooling down after a recent timeout"
	case isDeadlineExceededError(err):
		return "Summarization timed out before Ollama returned a result"
	default:
		return fmt.Sprintf("Summarization failed: %v", err)
	}
}
