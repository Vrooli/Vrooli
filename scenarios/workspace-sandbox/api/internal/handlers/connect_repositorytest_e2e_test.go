package handlers_test

import (
	"context"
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
	if err := os.WriteFile(filepath.Join(fixture, "answer_test.go"), []byte("package fixture\n\nimport \"testing\"\n\nfunc TestKnownGoodObjective(t *testing.T) { t.Log(\""+sentinel+"\"); if 2+2 != 4 { t.Fatal(\"arithmetic mismatch\") } }\n"), 0o600); err != nil {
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
	request := &workspacev1.StartRepositoryTestRequest{OperationIdempotencyKey: "fixture-suite-run", CaseId: "lm22-fixture", SealDigest: seal.Digest, BaseTreeDigest: seal.Digest, SuiteId: "go-test-all-v1", SuiteDigest: repositorySuiteDigest(), TimeoutSeconds: 60}
	started, err := client.StartRepositoryTest(ctx, connect.NewRequest(request))
	if err != nil {
		t.Fatalf("StartRepositoryTest: %v", err)
	}
	result := started.Msg
	// One wait is shorter than the suite may take, so wait again until it ends.
	for result.GetOutcome() == workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_RUNNING {
		waited, waitErr := client.WaitRepositoryTest(ctx, connect.NewRequest(&workspacev1.WaitRepositoryTestRequest{OperationId: result.GetOperationId(), CaseId: result.GetCaseId(), BaseTreeDigest: result.GetBaseTreeDigest(), SuiteDigest: result.GetSuiteDigest(), WaitSeconds: 30}))
		if waitErr != nil {
			t.Fatalf("WaitRepositoryTest: %v", waitErr)
		}
		result = &workspacev1.StartRepositoryTestResponse{OperationId: waited.Msg.GetOperationId(), CaseId: waited.Msg.GetCaseId(), BaseTreeDigest: waited.Msg.GetBaseTreeDigest(), SuiteId: waited.Msg.GetSuiteId(), SuiteDigest: waited.Msg.GetSuiteDigest(), Outcome: waited.Msg.GetOutcome(), ResultDigest: waited.Msg.GetResultDigest(), SourceIntactBefore: waited.Msg.GetSourceIntactBefore(), SourceIntactAfter: waited.Msg.GetSourceIntactAfter(), CleanupComplete: waited.Msg.GetCleanupComplete(), CleanupDigest: waited.Msg.GetCleanupDigest(), Detail: waited.Msg.GetDetail()}
	}
	if result.GetOutcome() != workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_PASSED || result.GetResultDigest() == "" || !result.GetSourceIntactBefore() || !result.GetSourceIntactAfter() || !result.GetCleanupComplete() || result.GetCleanupDigest() == "" {
		t.Fatalf("objective suite did not produce a clean pinned receipt: %+v", result)
	}
	if strings.Contains(result.GetDetail(), sentinel) {
		t.Fatalf("response detail exposed raw test output: %q", result.GetDetail())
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
