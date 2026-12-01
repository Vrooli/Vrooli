package validationbroker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace/workspaceconnect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

type repositoryTestIdentityFixture struct {
	identity *validationv1.SourceIdentity
	verified int
	root     string
}

func (f *repositoryTestIdentityFixture) Resolve(context.Context, *validationv1.ValidationIntent) (*validationv1.SourceIdentity, error) {
	return f.identity, nil
}
func (f *repositoryTestIdentityFixture) ResolveReplaySeal(context.Context, *validationv1.WorkspaceSandboxSealReference) (string, error) {
	return f.root, nil
}
func (f *repositoryTestIdentityFixture) VerifyReplaySeal(_ context.Context, ref *validationv1.WorkspaceSandboxSealReference) error {
	if ref.GetRole() != validationv1.WorkspaceSandboxSealRole_WORKSPACE_SANDBOX_SEAL_ROLE_SOURCE || ref.GetSealDigest() != strings.TrimPrefix(f.identity.GetIdentity(), "sha256:") {
		return errors.New("wrong fixture source seal")
	}
	f.verified++
	return nil
}

type repositoryTestRunnerFixture struct {
	result        RepositoryTestResult
	starts, waits int
	request       RepositoryTestRequest
}

func (f *repositoryTestRunnerFixture) Start(_ context.Context, req RepositoryTestRequest) (RepositoryTestResult, error) {
	f.starts++
	f.request = req
	result := f.result
	result.OperationID = "ws-owner-op"
	return result, nil
}
func (f *repositoryTestRunnerFixture) Wait(context.Context, RepositoryTestResult, time.Duration) (RepositoryTestResult, error) {
	f.waits++
	return f.result, nil
}

func fixtureDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func TestRepositoryTestValidationPersistsOwnerResultAndCorpusReceipt(t *testing.T) {
	for _, outcome := range []struct {
		name             string
		sandboxOutcome   RepositoryTestOutcome
		ownerTreeDigest  string
		wantReceipt      validationv1.ReceiptState
		wantOwnerOutcome validationv1.RepositoryTestOutcome
	}{
		{name: "known-good fixture", sandboxOutcome: RepositoryTestPassed, wantReceipt: validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED, wantOwnerOutcome: validationv1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_PASSED},
		{name: "objective assertion red", sandboxOutcome: RepositoryTestFailed, wantReceipt: validationv1.ReceiptState_RECEIPT_STATE_FAILED, wantOwnerOutcome: validationv1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_FAILED},
		{name: "mismatched Workspace Sandbox tree is not admitted", sandboxOutcome: RepositoryTestPassed, ownerTreeDigest: fixtureDigest("different-tree"), wantReceipt: validationv1.ReceiptState_RECEIPT_STATE_FAILED, wantOwnerOutcome: validationv1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_INFRASTRUCTURE_FAILED},
	} {
		t.Run(outcome.name, func(t *testing.T) {
			const sentinel = "LM22_FIXTURE_PRIVATE_SOURCE_SENTINEL"
			fixtureRoot := t.TempDir()
			if err := os.WriteFile(filepath.Join(fixtureRoot, "go.mod"), []byte("module fixture\n\ngo 1.21.0\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(fixtureRoot, "answer_test.go"), []byte("package fixture\n\nimport \"testing\"\n\nfunc TestObjective(t *testing.T) { t.Log(\""+sentinel+"\"); if 2+2 != 4 { t.Fatal(\"bad arithmetic\") } }\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			baseBytes, _ := os.ReadFile(filepath.Join(fixtureRoot, "go.mod"))
			testBytes, _ := os.ReadFile(filepath.Join(fixtureRoot, "answer_test.go"))
			sum := sha256.Sum256(append(append([]byte("go.mod\x00"), baseBytes...), append([]byte("answer_test.go\x00"), testBytes...)...))
			treeDigest := hex.EncodeToString(sum[:])
			identity := &validationv1.SourceIdentity{SchemaVersion: 1, Identity: "sha256:" + treeDigest}
			resolver := &repositoryTestIdentityFixture{identity: identity, root: fixtureRoot}
			intent := &validationv1.ValidationIntent{
				SchemaVersion: ReceiptSchemaVersion, IntentId: uuid.NewString(), IdempotencyKey: "fixture-" + outcome.name, CallerScenario: "lm22-test",
				Targets: []*commonv1.ValidationTarget{{Kind: commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_PROJECT, Id: "lm22-fixture"}},
				Purpose: validationv1.ValidationPurpose_VALIDATION_PURPOSE_PHASE, RequiredStrength: validationv1.ValidationStrength_VALIDATION_STRENGTH_TARGETED,
				ExpectedIdentity: identity, EvidencePolicy: &validationv1.EvidencePolicy{},
				ContentInputs:           []*validationv1.ContentInputRoot{{Name: "source", WorkspaceSandboxSeal: &validationv1.WorkspaceSandboxSealReference{CaseId: "lm22-fixture", Role: validationv1.WorkspaceSandboxSealRole_WORKSPACE_SANDBOX_SEAL_ROLE_SOURCE, SealDigest: treeDigest}, Selections: []*validationv1.InputSelection{{Glob: "**", Required: true}}}},
				RepositoryTestExecution: &validationv1.RepositoryTestExecution{CaseId: "lm22-fixture", BaseTreeDigest: treeDigest, SuiteId: repositoryTestSuiteID, SuiteDigest: repositoryTestSuiteDigest, TimeoutSeconds: 60},
				ReusePolicy:             &validationv1.ReusePolicy{Mode: validationv1.ReuseMode_REUSE_MODE_NEVER}, ConcurrencyPolicy: &validationv1.ConcurrencyPolicy{Mode: validationv1.ConcurrencyMode_CONCURRENCY_MODE_EXCLUSIVE},
				DeadlinePolicy: &validationv1.DeadlinePolicy{MaximumAttempts: 1, ExecutionBudget: durationpb.New(60 * time.Second)},
			}
			terminalOutcome := workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_PASSED
			if outcome.sandboxOutcome == RepositoryTestFailed {
				terminalOutcome = workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_FAILED
			}
			rpcOwner := &repositoryTestRPCFixture{terminalOutcome: terminalOutcome, resultDigest: fixtureDigest("fixture-result"), cleanupDigest: fixtureDigest("fixture-cleanup"), detail: "code=suite_passed packages=1 tests=1 passed=1 failed=0 skipped=0"}
			if outcome.ownerTreeDigest != "" {
				rpcOwner.baseTreeDigest = outcome.ownerTreeDigest
			}
			if outcome.sandboxOutcome == RepositoryTestFailed {
				rpcOwner.detail = "code=suite_failed packages=1 tests=1 passed=0 failed=1 skipped=0"
			}
			rpcPath, rpcHandler := workspaceconnect.NewWorkspaceSandboxServiceHandler(rpcOwner)
			rpcRouter := http.NewServeMux()
			rpcRouter.Handle(rpcPath, rpcHandler)
			rpcServer := httptest.NewServer(rpcRouter)
			defer rpcServer.Close()
			runner := LiveRepositoryTestRunner{Resolver: fixedScenarioURL(rpcServer.URL), HTTPClient: rpcServer.Client()}
			repo := NewRepository(testsqllite(t))
			producer := NewRunProducer(nil, resolver).WithRepositoryTestRunner(runner)
			service := NewService(repo, producer)
			service.SetProducer(producer)
			service.SetIdentityResolver(resolver)
			created, err := service.CreateValidation(context.Background(), connect.NewRequest(&validationv1.CreateValidationRequest{Intent: intent}))
			if err != nil {
				t.Fatalf("CreateValidation: %v", err)
			}
			waited, err := service.WaitValidation(context.Background(), connect.NewRequest(&validationv1.WaitValidationRequest{ReceiptId: created.Msg.GetReceipt().GetReceiptId(), WaitId: "fixture-observer", Timeout: durationpb.New(10 * time.Second)}))
			if err != nil {
				t.Fatalf("WaitValidation: %v", err)
			}
			stored, err := repo.Get(context.Background(), created.Msg.GetReceipt().GetReceiptId())
			if err != nil {
				t.Fatal(err)
			}
			storedIntent, err := repo.GetIntent(context.Background(), stored.GetReceiptId())
			if err != nil {
				t.Fatal(err)
			}
			if waited.Msg.GetReceipt().GetState() != outcome.wantReceipt || stored.GetState() != outcome.wantReceipt || stored.GetRepositoryTestResult().GetOutcome() != outcome.wantOwnerOutcome {
				t.Fatalf("receipt state/outcome=%s/%s owner result=%#v", stored.GetState(), stored.GetRepositoryTestResult().GetOutcome(), stored.GetRepositoryTestResult())
			}
			storedBytes, err := proto.Marshal(stored)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(storedBytes), sentinel) {
				t.Fatal("Test Genie durable receipt exposed fixture source/output sentinel")
			}
			if rpcOwner.start == nil || rpcOwner.start.GetBaseTreeDigest() != treeDigest || rpcOwner.start.GetSealDigest() != treeDigest || rpcOwner.start.GetSuiteDigest() != repositoryTestSuiteDigest || rpcOwner.wait == nil || resolver.verified < 2 || stored.GetRepositoryTestResult().GetCleanupDigest() != fixtureDigest("fixture-cleanup") || stored.GetRepositoryTestResult().GetOperationId() != "owner-op" {
				t.Fatalf("owner pin/cleanup missing start=%#v wait=%#v verifications=%d result=%#v", rpcOwner.start, rpcOwner.wait, resolver.verified, stored.GetRepositoryTestResult())
			}
			evidence, err := ReadRepositoryValidationEvidence(context.Background(), repo, stored.GetReceiptId())
			if outcome.ownerTreeDigest != "" {
				if err == nil {
					t.Fatalf("mismatched Workspace Sandbox tree admitted as evidence: %#v", evidence)
				}
				if _, evidenceErr := GetRepositoryTestEvidence(context.Background(), repo, stored.GetReceiptId()); evidenceErr == nil {
					t.Fatal("mismatched Workspace Sandbox tree produced corpus evidence")
				}
			} else {
				if err != nil {
					t.Fatalf("ReadRepositoryValidationEvidence: %v", err)
				}
				if evidence.EvidenceDigest == "" || evidence.ReceiptDigest == "" || evidence.IntentDigest == "" || evidence.SourceIdentity != identity.GetIdentity() || storedIntent.GetRepositoryTestExecution().GetSuiteDigest() != repositoryTestSuiteDigest {
					t.Fatalf("digest-pinned Test Genie receipt = %#v", evidence)
				}
				projection, err := GetRepositoryTestEvidence(context.Background(), repo, stored.GetReceiptId())
				if err != nil {
					t.Fatalf("GetRepositoryTestEvidence: %v", err)
				}
				if projection.AdmittedSourceTree != treeDigest || projection.ObservedSourceTree != treeDigest || projection.SuiteID != repositoryTestSuiteID || projection.SuiteDigest != repositoryTestSuiteDigest || projection.Outcome != outcome.wantOwnerOutcome || projection.WorkspaceSandboxOperationID != "owner-op" || projection.ResultDigest != fixtureDigest("fixture-result") || projection.CleanupDigest != fixtureDigest("fixture-cleanup") || !projection.SourceIntactBefore || !projection.SourceIntactAfter || !projection.CleanupComplete {
					t.Fatalf("body-free corpus evidence projection=%#v", projection)
				}
				readResponse, err := service.GetRepositoryTestEvidence(context.Background(), connect.NewRequest(&validationv1.GetRepositoryTestEvidenceRequest{ReceiptId: stored.GetReceiptId()}))
				if err != nil {
					t.Fatalf("GetRepositoryTestEvidence RPC: %v", err)
				}
				if readResponse.Msg.GetIntentDigest() != projection.IntentDigest || readResponse.Msg.GetReceiptDigest() != projection.ReceiptDigest || readResponse.Msg.GetCleanupDigest() != projection.CleanupDigest || readResponse.Msg.GetWorkspaceSandboxOperationId() != "owner-op" {
					t.Fatalf("RPC evidence differs from owner projection: %+v", readResponse.Msg)
				}
			}
		})
	}
}
