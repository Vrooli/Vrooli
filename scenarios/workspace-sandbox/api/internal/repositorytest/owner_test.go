package repositorytest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPinnedSuiteRejectsUnpinnedOrChangedRepositoryIdentity(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module fixture\n\ngo 1.23\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("fixture tree"))
	digest := hex.EncodeToString(sum[:])
	base := Request{OperationIdempotencyKey: "fixture-run", CaseID: "lm22-fixture", SealDigest: digest, BaseTreeDigest: digest, SuiteID: SuiteGoTestAll, SuiteDigest: SuiteDigest()}
	if err := Validate(base); err != nil {
		t.Fatalf("valid pinned fixture: %v", err)
	}
	changed := base
	changed.SuiteDigest = "changed"
	if err := Validate(changed); err == nil {
		t.Fatal("accepted an unpinned suite identity")
	}
	changed = base
	changed.BaseTreeDigest = "different"
	if err := Validate(changed); err == nil {
		t.Fatal("accepted a tree identity different from the owner seal")
	}
	if got := PinnedSuite(); got.Command != "go" || len(got.Args) != 3 || got.Args[0] != "test" || got.Args[1] != "-json" || got.Args[2] != "./..." {
		t.Fatalf("allowlisted command changed: %#v", got)
	}
}

func TestOwnerReturnsCleanupPinnedObjectiveResultAndRejectsKeyReuse(t *testing.T) {
	root := t.TempDir()
	sum := sha256.Sum256([]byte("isolated known-good fixture repository"))
	digest := hex.EncodeToString(sum[:])
	request := Request{OperationIdempotencyKey: "fixture-run", CaseID: "lm22-fixture", SealDigest: digest, BaseTreeDigest: digest, SuiteID: SuiteGoTestAll, SuiteDigest: SuiteDigest()}
	called := 0
	owner, err := NewOwner(root, func(_ context.Context, _ string, got Request, suite Descriptor) (Result, error) {
		called++
		if got.BaseTreeDigest != digest || suite.ID != SuiteGoTestAll || suite.Command != "go" {
			t.Fatalf("runner inputs escaped pinned suite: %#v %#v", got, suite)
		}
		return Result{Outcome: Passed, ResultDigest: "fixture-result", SourceIntactBefore: true, SourceIntactAfter: true, CleanupComplete: true, CleanupDigest: "fixture-cleanup"}, nil
	}, func(_ context.Context, got Request) error {
		if got.SealDigest != digest {
			return errors.New("wrong seal")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	started, replayed, err := owner.Start(context.Background(), request)
	if err != nil || replayed || started.Outcome != Running {
		t.Fatalf("start=%#v replayed=%v err=%v", started, replayed, err)
	}
	terminal, err := owner.Wait(context.Background(), started.ID, request.CaseID, digest, request.SuiteDigest, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if terminal.Outcome != Passed || !terminal.Result.CleanupComplete || terminal.Result.CleanupDigest == "" || !terminal.Result.SourceIntactAfter {
		t.Fatalf("terminal result=%#v", terminal)
	}
	changed := request
	changed.TimeoutSeconds = 200
	if _, _, err := owner.Start(context.Background(), changed); !errors.Is(err, ErrConflict) {
		t.Fatalf("idempotency key reuse err=%v", err)
	}
	if called != 1 {
		t.Fatalf("suite executions=%d, want one", called)
	}
}
