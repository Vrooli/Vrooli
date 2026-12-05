package research

import (
	"context"
	"time"

	"math-research/internal/verify"
)

type Problem struct {
	ID              string
	SourceURL       string
	Statement       string
	StatementSHA256 string
	Target          string
	TargetSHA256    string
	RegisteredAt    time.Time
	Review          *StatementReview
}

type ProofReceipt struct {
	verify.Receipt
	ID        string
	ProblemID string
	Candidate string
	CheckedAt time.Time
}

type Attempt struct {
	ProblemID      string
	ID             string
	ResumeFrom     string
	StartedAt      time.Time
	FinishedAt     time.Time
	ExecutionID    string
	Checkpoint     string
	ProofReceiptID string
	Verdict        string
	CandidateHash  string
}

func (a Attempt) Status() string {
	if a.FinishedAt.IsZero() {
		return "pending"
	}
	return "finished"
}

type PreparedAttempt struct {
	Attempt          Attempt
	Problem          Problem
	ResumeCheckpoint string
}

// Repository adapts the storage engine to immutable problem, receipt, and attempt operations.
type Repository interface {
	RegisterProblem(context.Context, Problem) (Problem, error)
	GetProblem(context.Context, string) (Problem, error)
	InsertCatalogSnapshot(context.Context, CatalogSnapshot) (CatalogSnapshot, error)
	GetCatalogSnapshot(context.Context, string) (CatalogSnapshot, error)
	InsertStatementReview(context.Context, StatementReview) (StatementReview, error)
	InsertReceipt(context.Context, ProofReceipt) error
	GetReceipt(context.Context, string, string) (ProofReceipt, error)
	PrepareAttempt(context.Context, Attempt) (Attempt, error)
	GetAttempt(context.Context, string, string) (Attempt, error)
	FinishAttempt(context.Context, Attempt, *ProofReceipt) (Attempt, error)
	GetProverHandoff(context.Context, string, string) (ProverHandoff, error)
	RetainProverHandoff(context.Context, string, string, ProverHandoff) (ProverHandoff, error)
	ProofProvenanceRepository
	ReviewedClaimsRepository
	PeerReviewsRepository
}
