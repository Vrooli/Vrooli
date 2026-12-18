package handlers

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"
	"agent-manager/internal/repository"
	"agent-manager/internal/workflowcatalog"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
)

func TestMathWorkflowReconciliationRequiresReviewedReplacement(t *testing.T) {
	ctx := t.Context()
	_, router, repos, _ := setupTestHandlerWithRunnerAndRepos(t, runner.NewMockRunner(domain.RunnerTypeClaudeCode))
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "agent-manager")
	t.Setenv("PROJECT_ROOT", fixture.Root)

	const owner = "math-research"
	const key = "math-research/prove"
	const workflowFile = ".vrooli/agent-manager/prove-workflow.json"
	scenarioRoot := filepath.Join(fixture.Root, "scenarios", owner)
	repocontracttest.WriteFile(t, filepath.Join(scenarioRoot, ".vrooli/service.json"), `{"dependencies":{"scenarios":{"agent-manager":{"config":{"declarations":{"reconcile":true,"sources":[".vrooli/agent-manager/prove-workflow.json",".vrooli/agent-manager/sibling-profile.json"]}}}}}}`)
	repocontracttest.WriteFile(t, filepath.Join(scenarioRoot, ".vrooli/agent-manager/sibling-profile.json"), `{"schemaVersion":"agent-profile/v1","name":"sibling","profileKey":"math-research/sibling","roleRef":"code.default"}`)
	authored, err := os.ReadFile(filepath.Join("..", "..", "..", "..", owner, workflowFile))
	if err != nil {
		t.Fatal(err)
	}
	source := bytes.Replace(authored, []byte(`"promptRef": {"skillId": "math-research-proof-research"}`), []byte(`"promptTemplate": "Fixture without Prompt Manager"`), 1)
	if bytes.Equal(source, authored) {
		t.Fatal("fixture did not replace the external prompt")
	}
	sourcePath := filepath.Join(scenarioRoot, workflowFile)
	repocontracttest.WriteFile(t, sourcePath, string(source))
	parsed, err := workflowcatalog.Parse(source, nil)
	if err != nil || domain.HasBlockingDiagnostic(parsed.Diagnostics) {
		t.Fatalf("fixture parse: %v %v", err, parsed)
	}
	oldDigest := "sha256:" + strings.Repeat("a", 64)
	old := &domain.WorkflowRevision{Owner: owner, Key: key, SemanticVersion: "1.0.0", Digest: oldDigest, Definition: parsed.Definition, SourceUpdatedAt: time.Now()}
	if err := repos.Workflows.ActivateBatch(ctx, []*domain.WorkflowRevision{old}); err != nil {
		t.Fatal(err)
	}
	profile := &domain.AgentProfile{ID: uuid.New(), Name: "prover", ProfileKey: "math-research/prover", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := repos.Profiles.Create(ctx, profile); err != nil {
		t.Fatal(err)
	}

	principal := identity.Principal{Kind: identity.ActorAgent, Subject: "agent-run", Verified: true, Scopes: []string{"agent-manager:write", "agent-declaration:reconcile"}}
	call := func(body *apipb.ReconcileScenarioDeclarationsRequest) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceReconcileScenarioDeclarationsProcedure, bytes.NewReader(encodeProtoJSON(t, body)))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		response := httptest.NewRecorder()
		AgentOperationMiddleware(router).ServeHTTP(response, req)
		return response
	}
	status := func(body *apipb.ReconcileScenarioDeclarationsRequest, want int, detail string) {
		t.Helper()
		response := call(body)
		if response.Code != want || !strings.Contains(response.Body.String(), detail) {
			t.Fatalf("reconcile status=%d detail=%s, want %d with %q", response.Code, response.Body.String(), want, detail)
		}
	}
	request := &apipb.ReconcileScenarioDeclarationsRequest{Scenario: owner, ExpectedWorkflowDigest: parsed.Digest, ExpectedActiveWorkflowDigest: oldDigest}
	status(&apipb.ReconcileScenarioDeclarationsRequest{Scenario: owner}, http.StatusForbidden, "verified human operator")
	status(request, http.StatusForbidden, "math-research-workflow-reconciliation")
	principal.Grant = &identity.OperationGrant{
		ID: "reviewed-grant", Approver: "operator", ExpiresAt: time.Now().Add(time.Hour),
		Operations: []string{"declarations.reconcile_math_workflow"},
		Targets:    []string{"agent-manager:declaration/math-research/prove/" + strings.TrimPrefix(oldDigest, "sha256:") + "/" + strings.TrimPrefix(parsed.Digest, "sha256:")},
	}
	status(&apipb.ReconcileScenarioDeclarationsRequest{Scenario: owner}, http.StatusForbidden, "verified human operator")
	status(&apipb.ReconcileScenarioDeclarationsRequest{Scenario: "other", ExpectedWorkflowDigest: parsed.Digest, ExpectedActiveWorkflowDigest: oldDigest}, http.StatusBadRequest, "Math Research")
	principal.Grant.ExpiresAt = time.Now().Add(-time.Second)
	status(request, http.StatusForbidden, "reconciliation authority required")
	principal.Grant.ExpiresAt = time.Now().Add(time.Hour)
	status(&apipb.ReconcileScenarioDeclarationsRequest{Scenario: owner, ExpectedWorkflowDigest: oldDigest, ExpectedActiveWorkflowDigest: parsed.Digest}, http.StatusForbidden, "reconciliation authority required")
	repocontracttest.WriteFile(t, sourcePath, strings.Replace(string(source), "Fixture without Prompt Manager", "Changed after review", 1))
	status(request, http.StatusBadRequest, "differs from the reviewed revision")
	repocontracttest.WriteFile(t, sourcePath, string(source))
	status(request, http.StatusOK, "WORKFLOW_RECONCILE_STATUS_ACTIVATED")
	status(request, http.StatusOK, "WORKFLOW_RECONCILE_STATUS_UNCHANGED")

	profiles, err := repos.Profiles.List(ctx, repository.ListFilter{})
	if err != nil || len(profiles) != 1 || profiles[0].ID != profile.ID {
		t.Fatalf("scoped reconcile changed profiles: %+v %v", profiles, err)
	}
	competing := &domain.WorkflowRevision{Owner: owner, Key: key, SemanticVersion: "1.0.2", Digest: "sha256:" + strings.Repeat("b", 64), Definition: parsed.Definition, SourceUpdatedAt: time.Now()}
	if err := repos.Workflows.ActivateBatch(ctx, []*domain.WorkflowRevision{competing}); err != nil {
		t.Fatal(err)
	}
	status(request, http.StatusBadRequest, "active revision changed after review")
	active, err := repos.Workflows.GetActive(ctx, owner, key)
	if err != nil || active == nil || active.Digest != competing.Digest {
		t.Fatalf("stale review displaced newer active revision: %+v %v", active, err)
	}

	broaderSource := bytes.Replace(source, []byte(`"paths": ["prover-workspace"]`), []byte(`"paths": ["data"]`), 1)
	broader, err := workflowcatalog.Parse(broaderSource, nil)
	if err != nil || broader.Digest == parsed.Digest || domain.HasBlockingDiagnostic(broader.Diagnostics) {
		t.Fatalf("broader workflow fixture: %v %v", err, broader)
	}
	repocontracttest.WriteFile(t, sourcePath, string(broaderSource))
	principal.Grant.Targets = []string{"agent-manager:declaration/math-research/prove/" + strings.TrimPrefix(competing.Digest, "sha256:") + "/" + strings.TrimPrefix(broader.Digest, "sha256:")}
	status(&apipb.ReconcileScenarioDeclarationsRequest{Scenario: owner, ExpectedWorkflowDigest: broader.Digest, ExpectedActiveWorkflowDigest: competing.Digest}, http.StatusBadRequest, "writes limited to prover-workspace")
}
