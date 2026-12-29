package handlers_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/storage"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace/workspaceconnect"
	"workspace-sandbox/internal/driver"
	"workspace-sandbox/internal/handlers"
	"workspace-sandbox/internal/replayseal"
	"workspace-sandbox/internal/repositorytest"
	"workspace-sandbox/internal/types"
)

type protectedCopyDriver struct{ driver.Driver }

func (d protectedCopyDriver) RequiredContainment() driver.ContainmentLevel {
	return driver.ContainmentRequired
}
func (d protectedCopyDriver) Capabilities() driver.DriverCapabilities {
	caps := d.Driver.Capabilities()
	caps.Protected = true
	return caps
}

// TestRepositoryTestRPCExecutesOnlyPinnedFixtureSuite verifies the complete
// typed Workspace Sandbox operation with a disposable Go fixture repository.
// It skips only when the host cannot prove required process containment.
func TestRepositoryTestRPCExecutesOnlyPinnedFixtureSuite(t *testing.T) {
	e := newCopyE2E(t)
	fixture := filepath.Join(e.projectRoot, "fixture-repository")
	if err := os.MkdirAll(fixture, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixture, "go.mod"), []byte("module fixture\n\ngo 1.21.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const sentinel = "LM22_FIXTURE_PRIVATE_SOURCE_SENTINEL"
	fixtureSource := `package fixture

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
)

func TestKnownGoodObjective(t *testing.T) {
	t.Log("` + sentinel + `")
	if 2+2 != 4 {
		t.Fatal("arithmetic mismatch")
	}
	if got := runtime.GOMAXPROCS(0); got != 2 {
		t.Fatalf("GOMAXPROCS = %d, want bounded 2", got)
	}
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(6, &limit); err != nil {
		t.Fatalf("getrlimit RLIMIT_NPROC: %v", err)
	}
	if limit.Cur != 128 {
		t.Fatalf("RLIMIT_NPROC = %d, want hard budget 128", limit.Cur)
	}
	var active, peak int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n := atomic.AddInt32(&active, 1)
			for {
				p := atomic.LoadInt32(&peak)
				if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
					break
				}
			}
			runtime.Gosched()
			atomic.AddInt32(&active, -1)
		}()
	}
	wg.Wait()
	if atomic.LoadInt32(&peak) == 0 || runtime.GOMAXPROCS(0) != 2 {
		t.Fatalf("concurrent runtime bound not honored: peak=%d gomaxprocs=%d", peak, runtime.GOMAXPROCS(0))
	}
}
`
	if err := os.WriteFile(filepath.Join(fixture, "answer_test.go"), []byte(fixtureSource), 0o600); err != nil {
		t.Fatal(err)
	}

	// Keep workspace creation on the existing copy driver while making the
	// process execution handler require the host's actual protected backend.
	baseDriver := e.handlers.Driver()
	e.handlers.DriverSlot.Store(protectedCopyDriver{Driver: baseDriver})
	available, _, probeErr := driver.IsBwrapAvailable(context.Background(), e.handlers.Starter)
	if probeErr != nil || !available {
		t.Skipf("network-denied protected process containment unavailable: %v", probeErr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	service := e.handlers.Service
	sourceSandbox, err := service.Create(ctx, &types.CreateRequest{Name: "LM22 fixture source", ProjectRoot: e.projectRoot, ScopePath: fixture, Owner: "lm22-fixture-source", NoLock: testBool(true)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = service.Delete(context.Background(), sourceSandbox.ID) }()
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		t.Fatal(err)
	}
	scenarioID, err := storage.ScenarioNamespace("workspace-sandbox")
	if err != nil {
		t.Fatal(err)
	}
	sealRoot, err := resolver.Path(storage.Options{ScenarioID: scenarioID}, storage.ClassData, "replay-seals")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { makeTreeWritable(sealRoot) })
	sealOwner, err := replayseal.NewOwner(sealRoot, func(ctx context.Context, sandboxID string) (string, error) {
		id, err := uuid.Parse(sandboxID)
		if err != nil {
			return "", err
		}
		return service.GetWorkspacePath(ctx, id)
	})
	if err != nil {
		t.Fatal(err)
	}
	seal, err := sealOwner.Create(ctx, sourceSandbox.ID.String(), "lm22-fixture", replayseal.RoleSource)
	if err != nil {
		t.Fatal(err)
	}

	sandboxOwner := handlers.NewConnectHandler(service, e.handlers)
	rpcPath, rpcHandler := workspaceconnect.NewWorkspaceSandboxServiceHandler(sandboxOwner)
	router := http.NewServeMux()
	router.Handle(rpcPath, rpcHandler)
	server := httptest.NewServer(router)
	defer server.Close()
	client := workspaceconnect.NewWorkspaceSandboxServiceClient(server.Client(), server.URL)
	type suiteRun struct {
		key    string
		result *workspacev1.StartRepositoryTestResponse
		err    error
	}
	runSuite := func(key string) suiteRun {
		request := &workspacev1.StartRepositoryTestRequest{OperationIdempotencyKey: key, CaseId: "lm22-fixture", SealDigest: seal.Digest, BaseTreeDigest: seal.Digest, SuiteId: "go-test-all-v1", SuiteDigest: repositorySuiteDigest(), TimeoutSeconds: 60}
		started, err := client.StartRepositoryTest(ctx, connect.NewRequest(request))
		if err != nil {
			return suiteRun{key: key, err: fmt.Errorf("StartRepositoryTest: %w", err)}
		}
		result := started.Msg
		// One wait is shorter than the suite may take, so wait again until it ends.
		for result.GetOutcome() == workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_RUNNING {
			waited, waitErr := client.WaitRepositoryTest(ctx, connect.NewRequest(&workspacev1.WaitRepositoryTestRequest{OperationId: result.GetOperationId(), CaseId: result.GetCaseId(), BaseTreeDigest: result.GetBaseTreeDigest(), SuiteDigest: result.GetSuiteDigest(), WaitSeconds: 30}))
			if waitErr != nil {
				return suiteRun{key: key, err: fmt.Errorf("WaitRepositoryTest: %w", waitErr)}
			}
			result = &workspacev1.StartRepositoryTestResponse{OperationId: waited.Msg.GetOperationId(), CaseId: waited.Msg.GetCaseId(), BaseTreeDigest: waited.Msg.GetBaseTreeDigest(), SuiteId: waited.Msg.GetSuiteId(), SuiteDigest: waited.Msg.GetSuiteDigest(), Outcome: waited.Msg.GetOutcome(), ResultDigest: waited.Msg.GetResultDigest(), SourceIntactBefore: waited.Msg.GetSourceIntactBefore(), SourceIntactAfter: waited.Msg.GetSourceIntactAfter(), CleanupComplete: waited.Msg.GetCleanupComplete(), CleanupDigest: waited.Msg.GetCleanupDigest(), Detail: waited.Msg.GetDetail()}
		}
		return suiteRun{key: key, result: result}
	}
	// Run two objective suites concurrently through the real protected handler.
	// Each fixture asserts GOMAXPROCS=2, RLIMIT_NPROC=128, and a concurrent
	// goroutine workload, proving the executor bound fits the hard budget.
	runs := make(chan suiteRun, 2)
	for _, key := range []string{"fixture-suite-run", "fixture-suite-run-concurrent"} {
		go func(key string) { runs <- runSuite(key) }(key)
	}
	for i := 0; i < 2; i++ {
		run := <-runs
		if run.err != nil {
			t.Fatalf("%s: %v", run.key, run.err)
		}
		result := run.result
		if result.GetOutcome() != workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_PASSED || result.GetResultDigest() == "" || !result.GetSourceIntactBefore() || !result.GetSourceIntactAfter() || !result.GetCleanupComplete() || result.GetCleanupDigest() == "" {
			t.Fatalf("objective suite %s did not produce a clean pinned receipt: %+v", run.key, result)
		}
		if strings.Contains(result.GetDetail(), sentinel) {
			t.Fatalf("response detail for %s exposed raw test output: %q", run.key, result.GetDetail())
		}
	}
	operationRoot, err := resolver.Path(storage.Options{ScenarioID: scenarioID}, storage.ClassData, "repository-tests")
	if err != nil {
		t.Fatal(err)
	}
	operations, err := os.ReadFile(filepath.Join(operationRoot, "operations.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(operations), sentinel) {
		t.Fatal("durable Workspace Sandbox operation record exposed raw test output")
	}
	left, err := service.List(ctx, &types.ListFilter{Tags: []string{"lm22-repository-test"}, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, remaining := range left.Sandboxes {
		if strings.HasPrefix(remaining.Owner, "lm22-repository-test/") {
			if remaining.Status != types.StatusDeleted {
				t.Fatalf("objective suite sandbox is not deleted: owner=%q status=%q", remaining.Owner, remaining.Status)
			}
		}
	}
}

func repositorySuiteDigest() string { return repositorytest.SuiteDigest() }
func testBool(value bool) *bool     { return &value }

func makeTreeWritable(root string) {
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		mode := os.FileMode(0o600)
		if entry.IsDir() {
			mode = 0o700
		}
		_ = os.Chmod(path, mode)
		return nil
	})
}
