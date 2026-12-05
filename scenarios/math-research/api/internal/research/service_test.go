package research

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	"math-research/internal/verify"
)

type checkerFunc func(context.Context, []byte, []byte) (verify.Receipt, error)

func (f checkerFunc) Check(ctx context.Context, target, candidate []byte) (verify.Receipt, error) {
	return f(ctx, target, candidate)
}

// [REQ:MATH-P0-001] [REQ:MATH-P0-002]
func TestDurableProofReceiptsAndAttemptResume(t *testing.T) {
	ctx := t.Context()
	var calls int
	toolchain := "fixture-lean"
	checker := checkerFunc(func(_ context.Context, target, candidate []byte) (verify.Receipt, error) {
		calls++
		if string(target) != "def MathResearchTarget.Goal : Prop := True\n" {
			t.Fatalf("wrong target bytes %q", target)
		}
		if string(candidate) == "checker failure" {
			return verify.Receipt{}, errors.New("environment disappeared")
		}
		return verify.Receipt{
			Verdict: "verified", TargetSHA256: digest(string(target)), CandidateSHA256: digest(string(candidate)),
			LeanToolchain: toolchain, MathlibCommit: strings.Repeat("a", 40), CheckerSHA256: strings.Repeat("b", 64),
			Axioms: []string{"propext"},
		}, nil
	})

	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "research.db"), storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	open := func() (*Service, *database.RoutedDB) {
		t.Helper()
		db, err := database.Open(ctx, database.Config{
			Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(Schema)); err != nil {
			t.Fatal(err)
		}
		return NewService(NewSQLiteRepository(db), checker, schedule.System()), db
	}
	svc, db := open()
	problem := Problem{
		ID: "true", SourceURL: "https://example.com/true", Statement: "True.\r\n",
		Target: "def MathResearchTarget.Goal : Prop := True\n",
	}
	original, err := svc.RegisterProblem(ctx, problem)
	if err != nil {
		t.Fatal(err)
	}
	again, err := svc.RegisterProblem(ctx, problem)
	if err != nil || again != original {
		t.Fatalf("same problem registration changed the record: %#v, %v", again, err)
	}
	edited := problem
	edited.Target += "\n"
	if _, err := svc.RegisterProblem(ctx, edited); !errors.Is(err, ErrConflict) {
		t.Fatalf("target mutation accepted: %v", err)
	}
	prepared, err := svc.PrepareAttempt(ctx, problem.ID, "first", "")
	if err != nil || prepared.Attempt.Status() != "pending" || prepared.Problem != original {
		t.Fatalf("prepare attempt: %#v, %v", prepared, err)
	}
	if _, err := svc.PrepareAttempt(ctx, problem.ID, "second", "first"); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("pending attempt used as a resume source: %v", err)
	}
	if _, err := svc.FinishAttempt(ctx, problem.ID, "first", "run-1", "found True.intro\n", "checker failure"); !errors.Is(err, ErrCheckUnavailable) {
		t.Fatalf("checker failure was not surfaced: %v", err)
	}
	pending, err := svc.GetAttempt(ctx, problem.ID, "first")
	if err != nil || pending.Status() != "pending" {
		t.Fatalf("checker failure finalized the attempt: %#v, %v", pending, err)
	}
	finished, err := svc.FinishAttempt(ctx, problem.ID, "first", "run-1", "found True.intro\n", "by trivial\n")
	if err != nil || finished.Status() != "finished" || finished.Verdict != "verified" || finished.ProofReceiptID == "" {
		t.Fatalf("finish attempt: %#v, %v", finished, err)
	}
	callsBeforeRetry := calls
	againFinished, err := svc.FinishAttempt(ctx, problem.ID, "first", "run-1", "found True.intro\n", "by trivial\n")
	if err != nil || againFinished != finished || calls != callsBeforeRetry {
		t.Fatalf("finish retry changed the result or rechecked proof: %#v, %v", againFinished, err)
	}
	if _, err := svc.FinishAttempt(ctx, problem.ID, "first", "run-1", "edited checkpoint", "by trivial\n"); !errors.Is(err, ErrConflict) {
		t.Fatalf("finished checkpoint mutation accepted: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	svc, db = open()
	t.Cleanup(func() { _ = db.Close() })
	resumed, err := svc.PrepareAttempt(ctx, problem.ID, "second", "first")
	if err != nil || resumed.ResumeCheckpoint != finished.Checkpoint || resumed.Attempt.ResumeFrom != "first" || resumed.Problem != original {
		t.Fatalf("checkpoint and target failed to survive reopening the database: %#v, %v", resumed, err)
	}
	if _, err := svc.PrepareAttempt(ctx, problem.ID, "second", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("resume source mutation accepted: %v", err)
	}
	replayed, err := svc.ReplayProof(ctx, problem.ID, finished.ProofReceiptID)
	if err != nil || replayed.ID != finished.ProofReceiptID || replayed.Candidate != "by trivial\n" || calls != callsBeforeRetry+1 {
		t.Fatalf("independent replay failed: %#v, %v", replayed, err)
	}
	toolchain = "different-lean"
	if _, err := svc.ReplayProof(ctx, problem.ID, finished.ProofReceiptID); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("changed Lean toolchain matched original receipt: %v", err)
	}
}
