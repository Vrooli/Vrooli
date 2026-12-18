package research

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"

	"math-research/internal/verify"
)

const maxTextBytes = 1 << 20

var recordID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

var (
	ErrInvalid            = errors.New("invalid research input")
	ErrNotFound           = errors.New("research record not found")
	ErrConflict           = errors.New("immutable research record already exists")
	ErrPrecondition       = errors.New("research precondition failed")
	ErrCheckUnavailable   = errors.New("proof checking unavailable")
	ErrCheckerBusy        = errors.New("proof checker is already running")
	ErrCatalogUnavailable = errors.New("catalog unavailable")
	ErrProverUnavailable  = errors.New("prover handoff unavailable")
)

type Checker interface {
	Check(context.Context, []byte, []byte) (verify.Receipt, error)
}

type Service struct {
	repo    Repository
	checker Checker
	clock   schedule.NowSource
	checks  chan struct{}
	catalog catalogReader
	prover  proverEvidenceReader
}

func NewService(repo Repository, checker Checker, clock schedule.NowSource) *Service {
	return &Service{repo: repo, checker: checker, clock: clock, checks: make(chan struct{}, 1), catalog: newCatalogReader(), prover: newProverEvidenceReader()}
}

func (s *Service) RegisterProblem(ctx context.Context, p Problem) (Problem, error) {
	if err := requireID("problem ID", p.ID); err != nil {
		return Problem{}, err
	}
	parsed, err := url.Parse(p.SourceURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.Hostname() == "" || parsed.User != nil || len(p.SourceURL) > 4096 {
		return Problem{}, fmt.Errorf("%w: source URL must be an absolute HTTP or HTTPS URL without credentials", ErrInvalid)
	}
	if err := requireText("statement", p.Statement); err != nil {
		return Problem{}, err
	}
	if err := requireText("target", p.Target); err != nil {
		return Problem{}, err
	}
	p.TargetSHA256 = digest(p.Target)
	p.RegisteredAt = s.clock.Now().UTC()
	saved, err := s.repo.RegisterProblem(ctx, p)
	if err != nil {
		return Problem{}, err
	}
	if saved.SourceURL != p.SourceURL || saved.Statement != p.Statement || saved.Target != p.Target {
		return Problem{}, fmt.Errorf("%w: problem %q has different registered contents", ErrConflict, p.ID)
	}
	return saved, nil
}

func (s *Service) GetProblem(ctx context.Context, id string) (Problem, error) {
	if err := requireID("problem ID", id); err != nil {
		return Problem{}, err
	}
	return s.repo.GetProblem(ctx, id)
}

func (s *Service) CheckProof(ctx context.Context, problemID, proof string) (ProofReceipt, error) {
	problem, err := s.GetProblem(ctx, problemID)
	if err != nil {
		return ProofReceipt{}, err
	}
	receipt, err := s.check(ctx, problem, proof)
	if err != nil {
		return ProofReceipt{}, err
	}
	if err := s.repo.InsertReceipt(ctx, receipt); err != nil {
		return ProofReceipt{}, err
	}
	return receipt, nil
}

func (s *Service) ReplayProof(ctx context.Context, problemID, receiptID string) (ProofReceipt, error) {
	if err := requireID("receipt ID", receiptID); err != nil {
		return ProofReceipt{}, err
	}
	problem, err := s.GetProblem(ctx, problemID)
	if err != nil {
		return ProofReceipt{}, err
	}
	original, err := s.repo.GetReceipt(ctx, problemID, receiptID)
	if err != nil {
		return ProofReceipt{}, err
	}
	replayed, err := s.check(ctx, problem, original.Candidate)
	if err != nil {
		return ProofReceipt{}, err
	}
	if !sameCheckedProof(replayed, original) {
		return ProofReceipt{}, fmt.Errorf("%w: replay differed from receipt %q", ErrPrecondition, receiptID)
	}
	return original, nil
}

func (s *Service) check(ctx context.Context, p Problem, proof string) (ProofReceipt, error) {
	if err := requireText("proof", proof); err != nil {
		return ProofReceipt{}, err
	}
	select {
	case s.checks <- struct{}{}:
		defer func() { <-s.checks }()
	default:
		return ProofReceipt{}, ErrCheckerBusy
	}
	result, err := s.checker.Check(ctx, []byte(p.Target), []byte(proof))
	if err != nil {
		return ProofReceipt{}, fmt.Errorf("%w: %w", ErrCheckUnavailable, err)
	}
	if result.TargetSHA256 != p.TargetSHA256 || result.CandidateSHA256 != digest(proof) ||
		(result.Verdict != "verified" && result.Verdict != "rejected") {
		return ProofReceipt{}, fmt.Errorf("%w: inconsistent checker receipt", ErrCheckUnavailable)
	}
	// A worker can emit invalid UTF-8 through diagnostics. Keep the exact source hashes
	// while normalizing the display text for Proto transport.
	result.Diagnostics = strings.ToValidUTF8(result.Diagnostics, "\uFFFD")
	return ProofReceipt{
		Receipt: result, ID: uuid.NewString(), ProblemID: p.ID, Candidate: proof, CheckedAt: s.clock.Now().UTC(),
	}, nil
}

func (s *Service) PrepareAttempt(ctx context.Context, problemID, attemptID, resumeFrom string) (PreparedAttempt, error) {
	problem, err := s.GetProblem(ctx, problemID)
	if err != nil {
		return PreparedAttempt{}, err
	}
	if err := requireID("attempt ID", attemptID); err != nil {
		return PreparedAttempt{}, err
	}
	var checkpoint string
	if resumeFrom != "" {
		if resumeFrom == attemptID {
			return PreparedAttempt{}, fmt.Errorf("%w: an attempt cannot resume itself", ErrInvalid)
		}
		prior, err := s.GetAttempt(ctx, problemID, resumeFrom)
		if err != nil {
			return PreparedAttempt{}, fmt.Errorf("resume from %q: %w", resumeFrom, err)
		}
		if prior.FinishedAt.IsZero() {
			return PreparedAttempt{}, fmt.Errorf("%w: attempt %q has no finished checkpoint", ErrPrecondition, resumeFrom)
		}
		checkpoint = prior.Checkpoint
	}
	attempt, err := s.repo.PrepareAttempt(ctx, Attempt{
		ProblemID: problemID, ID: attemptID, ResumeFrom: resumeFrom, StartedAt: s.clock.Now().UTC(),
	})
	if err != nil {
		return PreparedAttempt{}, err
	}
	if attempt.ResumeFrom != resumeFrom {
		return PreparedAttempt{}, fmt.Errorf("%w: attempt %q was prepared with a different resume source", ErrConflict, attemptID)
	}
	return PreparedAttempt{Attempt: attempt, Problem: problem, ResumeCheckpoint: checkpoint}, nil
}

func (s *Service) GetAttempt(ctx context.Context, problemID, attemptID string) (Attempt, error) {
	if err := requireID("problem ID", problemID); err != nil {
		return Attempt{}, err
	}
	if err := requireID("attempt ID", attemptID); err != nil {
		return Attempt{}, err
	}
	return s.repo.GetAttempt(ctx, problemID, attemptID)
}

func (s *Service) FinishAttempt(ctx context.Context, problemID, attemptID, executionID, checkpoint, proof string) (Attempt, error) {
	if err := requireID("execution ID", executionID); err != nil {
		return Attempt{}, err
	}
	if err := requireText("checkpoint", checkpoint); err != nil {
		return Attempt{}, err
	}
	attempt, err := s.GetAttempt(ctx, problemID, attemptID)
	if err != nil {
		return Attempt{}, err
	}
	if !attempt.FinishedAt.IsZero() {
		return sameAttemptResult(attempt, executionID, checkpoint, proof)
	}
	handoff, err := s.repo.GetProverHandoff(ctx, problemID, attemptID)
	if err == nil && (handoff.ExecutionID != executionID || handoff.Proof != proof) {
		return Attempt{}, fmt.Errorf("%w: final candidate differs from the retained prover handoff", ErrConflict)
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Attempt{}, err
	}

	var receipt *ProofReceipt
	if proof != "" {
		problem, err := s.GetProblem(ctx, problemID)
		if err != nil {
			return Attempt{}, err
		}
		checked, err := s.check(ctx, problem, proof)
		if err != nil {
			return Attempt{}, err
		}
		receipt = &checked
		attempt.ProofReceiptID = checked.ID
	}
	attempt.ExecutionID = executionID
	attempt.Checkpoint = checkpoint
	attempt.FinishedAt = s.clock.Now().UTC()
	saved, err := s.repo.FinishAttempt(ctx, attempt, receipt)
	if err != nil {
		return Attempt{}, err
	}
	return sameAttemptResult(saved, executionID, checkpoint, proof)
}

func sameAttemptResult(attempt Attempt, executionID, checkpoint, proof string) (Attempt, error) {
	proofHash := ""
	if proof != "" {
		proofHash = digest(proof)
	}
	if attempt.ExecutionID != executionID || attempt.Checkpoint != checkpoint || attempt.CandidateHash != proofHash {
		return Attempt{}, fmt.Errorf("%w: attempt %q already has a different result", ErrConflict, attempt.ID)
	}
	return attempt, nil
}

func requireID(label, input string) error {
	if !recordID.MatchString(input) {
		return fmt.Errorf("%w: %s must start with a letter or digit and use at most 128 ASCII letters, digits, dots, underscores or hyphens", ErrInvalid, label)
	}
	return nil
}

func requireText(label, input string) error {
	if len(input) > maxTextBytes || !utf8.ValidString(input) || strings.TrimSpace(input) == "" {
		return fmt.Errorf("%w: %s must be non-empty UTF-8 and at most %d bytes", ErrInvalid, label, maxTextBytes)
	}
	return nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
