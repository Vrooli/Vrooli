package replaytest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"workspace-sandbox/internal/replayseal"
)

func validRequest() Request {
	content := []byte("module.exports = true;\n")
	fileHash := sha256.Sum256(content)
	fileDigest := hex.EncodeToString(fileHash[:])
	records := []digestRecord{{RelativePath: "acceptance.cjs", SHA256: fileDigest, Size: len(content)}}
	body, _ := json.Marshal(records)
	bundleHash := sha256.Sum256(body)
	sealHash := sha256.Sum256([]byte("candidate"))
	return Request{OperationIdempotencyKey: "op-test-1", CaseID: "case-1", Role: replayseal.RoleCandidate, SealDigest: hex.EncodeToString(sealHash[:]), EvaluatorBundleID: "bundle-1", EvaluatorBundleDigest: hex.EncodeToString(bundleHash[:]), Files: []File{{RelativePath: "acceptance.cjs", Content: content, SHA256: fileDigest}}, EntryPoint: "acceptance.cjs", TimeoutSeconds: 10}
}

func TestValidateBindsFilesAndRejectsUnsafePaths(t *testing.T) {
	req := validRequest()
	req.EvaluatorBundleID = "case-1@bundle-version:sha256"
	req.CaseID = "544"
	req.OperationIdempotencyKey = "2-test-genie-f9"
	if err := Validate(req); err != nil {
		t.Fatal(err)
	}
	req.Files[0].RelativePath = "../answer"
	if err := Validate(req); err == nil {
		t.Fatal("unsafe path accepted")
	}
}

func TestStartIsIdempotentAndRejectsChangedPayload(t *testing.T) {
	root := t.TempDir()
	starts := 0
	o, err := NewOwner(root, func(context.Context, string, Request) (Result, error) {
		starts++
		return Result{Outcome: Passed, ResultDigest: "result", SealIntactBefore: true, SealIntactAfter: true}, nil
	}, func(context.Context, Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	req := validRequest()
	first, replayed, err := o.Start(context.Background(), req)
	if err != nil || replayed {
		t.Fatalf("first start = %+v replay=%v err=%v", first, replayed, err)
	}
	second, replayed, err := o.Start(context.Background(), req)
	if err != nil || !replayed || second.ID != first.ID {
		t.Fatalf("retry = %+v replay=%v err=%v", second, replayed, err)
	}
	changed := req
	changed.EntryPoint = "acceptance.cjs"
	changed.Files = append([]File(nil), req.Files...)
	changed.Files[0].Content = []byte("changed")
	hash := sha256.Sum256(changed.Files[0].Content)
	changed.Files[0].SHA256 = hex.EncodeToString(hash[:])
	records := []digestRecord{{RelativePath: "acceptance.cjs", SHA256: changed.Files[0].SHA256, Size: len(changed.Files[0].Content)}}
	body, _ := json.Marshal(records)
	bundleHash := sha256.Sum256(body)
	changed.EvaluatorBundleDigest = hex.EncodeToString(bundleHash[:])
	if _, _, err := o.Start(context.Background(), changed); err != ErrConflict {
		t.Fatalf("changed key error=%v, want conflict", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := o.Wait(ctx, first.ID, req.CaseID, req.SealDigest, time.Second)
	if err != nil || got.Outcome != Passed || got.ResultDigest != "result" {
		t.Fatalf("wait = %+v err=%v", got, err)
	}
	if starts != 1 {
		t.Fatalf("executor called %d times, want 1", starts)
	}
}

func TestConcurrentIndependentReplayOperationsOverlapAndRemainDistinct(t *testing.T) {
	root := t.TempDir()
	started := make(chan string, 2)
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	var mu sync.Mutex
	seen := map[string]bool{}
	o, err := NewOwner(root, func(ctx context.Context, id string, req Request) (Result, error) {
		mu.Lock()
		seen[id] = true
		mu.Unlock()
		started <- id
		select {
		case <-release:
			return Result{Outcome: Passed, ResultDigest: "result-" + req.OperationIdempotencyKey, SealIntactBefore: true, SealIntactAfter: true}, nil
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}, func(context.Context, Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	firstRequest := validRequest()
	secondRequest := validRequest()
	secondRequest.OperationIdempotencyKey = "owner-concurrency-second"
	first, replayed, err := o.Start(context.Background(), firstRequest)
	if err != nil || replayed {
		t.Fatalf("first start = %+v replayed=%v err=%v", first, replayed, err)
	}
	second, replayed, err := o.Start(context.Background(), secondRequest)
	if err != nil || replayed {
		t.Fatalf("second start = %+v replayed=%v err=%v", second, replayed, err)
	}
	if first.ID == second.ID {
		t.Fatal("distinct replay keys returned the same operation id")
	}

	observed := map[string]bool{}
	for range 2 {
		select {
		case id := <-started:
			observed[id] = true
		case <-time.After(time.Second):
			t.Fatal("both independent evaluators did not start before either was released")
		}
	}
	if !observed[first.ID] || !observed[second.ID] {
		t.Fatalf("started operation ids = %v, want both %s and %s", observed, first.ID, second.ID)
	}

	close(release)
	for _, op := range []Operation{first, second} {
		got, err := o.Wait(context.Background(), op.ID, op.Request.CaseID, op.Request.SealDigest, time.Second)
		if err != nil || got.Outcome != Passed || got.ResultDigest == "" {
			t.Fatalf("wait for %s = %+v err=%v", op.ID, got, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || !seen[first.ID] || !seen[second.ID] {
		t.Fatalf("executors observed = %v, want both operation ids", seen)
	}
}

func TestRestartMarksInFlightOperationInterrupted(t *testing.T) {
	root := t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})
	o, err := NewOwner(root, func(context.Context, string, Request) (Result, error) {
		close(entered)
		<-release
		return Result{Outcome: Passed}, nil
	}, func(context.Context, Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	started, _, err := o.Start(context.Background(), validRequest())
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	// Simulate a provider restart after the durable RUNNING write. The old
	// executor still belongs to this test process. Copy its durable startup
	// file into a new provider root, then release and join the old goroutine.
	restartedRoot := filepath.Join(t.TempDir(), "restart")
	if err := os.MkdirAll(restartedRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	persisted, err := os.ReadFile(filepath.Join(root, "operations.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restartedRoot, "operations.json"), persisted, 0o600); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewOwner(restartedRoot, func(context.Context, string, Request) (Result, error) {
		t.Fatal("interrupted operation was restarted implicitly")
		return Result{}, nil
	}, func(context.Context, Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	got, err := restarted.Wait(context.Background(), started.ID, started.Request.CaseID, started.Request.SealDigest, 0)
	if err != nil || got.Outcome != Interrupted || got.ResultDigest == "" || !got.SealIntactBefore || !got.SealIntactAfter {
		t.Fatalf("restart state = %+v err=%v", got, err)
	}
	close(release)
	if _, err := o.Wait(context.Background(), started.ID, started.Request.CaseID, started.Request.SealDigest, time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(restartedRoot, "operations.json")); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRejectsTamperedPersistedEvaluatorMetadata(t *testing.T) {
	root := t.TempDir()
	o, err := NewOwner(root, func(context.Context, string, Request) (Result, error) {
		return Result{Outcome: Passed, ResultDigest: "result", SealIntactBefore: true, SealIntactAfter: true}, nil
	}, func(context.Context, Request) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	started, _, err := o.Start(context.Background(), validRequest())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.Wait(context.Background(), started.ID, started.Request.CaseID, started.Request.SealDigest, time.Second); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "operations.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var operations []Operation
	if err := json.Unmarshal(body, &operations); err != nil {
		t.Fatal(err)
	}
	if len(operations[0].Request.Files[0].Content) != 0 {
		t.Fatal("evaluator bytes were persisted with the operation receipt")
	}
	operations[0].Request.Files[0].SHA256 = strings.Repeat("0", 64)
	body, err = json.Marshal(operations)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewOwner(root, func(context.Context, string, Request) (Result, error) { return Result{Outcome: Passed}, nil }); err == nil {
		t.Fatal("tampered persisted evaluator metadata was accepted")
	}
}
