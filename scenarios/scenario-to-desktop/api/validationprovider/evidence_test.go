package validationprovider

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/workflows"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/types/known/anypb"
)

type summaryProvider struct {
	bindingCaptureProvider
	run *validationv1.ValidationRun
}

func (p *summaryProvider) GetValidationRun(context.Context, *connect.Request[validationv1.GetValidationRunRequest]) (*connect.Response[validationv1.GetValidationRunResponse], error) {
	if p.run == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("readback interrupted"))
	}
	return connect.NewResponse(&validationv1.GetValidationRunResponse{Run: p.run}), nil
}

func TestProviderRequiresBoundObservedChecksummedSummary(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	root := t.TempDir()
	digest := "sha256:" + strings.Repeat("a", 64)
	request := Request{MatrixRunID: "matrix", CellID: "cell", ScenarioName: "demo", ScenarioPath: root,
		WorkflowPath: "bas/cases/save.json", WorkflowID: "save", Target: &domainv1.AppTarget{TargetId: "desktop-1"},
		ProfileID: "normal", ContextID: "desktop-validation-cell", ArtifactDigest: digest, IsolationLeaseID: "matrix:cell"}
	provider := &summaryProvider{}
	path, handler := validationconnect.NewDurableValidationRunServiceHandler(provider)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	client := NewClient(fixedURLResolver(server.URL), server.Client())
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	require.NoError(t, err)
	dir, err := resolver.EnsureArtifactDir(storage.Options{ScenarioID: "workflow-health"}, workflows.RunArtifact(root, "provider-run", "asset"), 0o700)
	require.NoError(t, err)
	file := filepath.Join(dir, "latest.json")
	now := time.Now().UTC()
	for _, example := range []string{"complete", "readback interrupted", "wrong run", "wrong cell", "wrong scenario", "cancelled", "wrong parent", "zero assertions", "changed target", "changed artifact", "wrong isolation", "wrong profile", "wrong workflow", "no redaction", "corrupted checksum", "opaque field", "dry run", "foreign file"} {
		t.Run(example, func(t *testing.T) {
			summary := workflows.WorkflowSummary{
				RunID: "provider-run", AssetID: "asset", AssetPath: request.WorkflowPath, ExecutionID: "exec", Success: true, Status: "completed",
				StartedAt: now, CompletedAt: now, Summary: workflows.TimelineCounts{Entries: 4, PassedAssertions: 1},
				Desktop: &workflows.DesktopValidationContext{ContextID: request.ContextID, ScenarioName: "demo", ArtifactDigest: digest, TargetID: "desktop-1", WorkflowID: "asset", ProfileID: "normal", IsolationLeaseID: "matrix:cell"},
			}
			switch example {
			case "zero assertions":
				summary.Summary.PassedAssertions = 0
			case "changed target":
				summary.Desktop.TargetID = "desktop-2"
			case "changed artifact":
				summary.Desktop.ArtifactDigest += "b"
			case "wrong isolation":
				summary.Desktop.IsolationLeaseID = "other"
			case "wrong profile":
				summary.Desktop.ProfileID = "offline"
			case "wrong workflow":
				summary.AssetPath = "bas/cases/launch.json"
			}
			raw, err := summary.SummaryBytes()
			require.NoError(t, err)
			if example == "opaque field" {
				raw = append([]byte(`{"private":"log",`), raw[1:]...)
			}
			require.NoError(t, os.WriteFile(file, raw, 0o600))
			checksum := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
			if example == "corrupted checksum" {
				checksum += "c"
			}
			uri := filepath.ToSlash(file)
			if example == "foreign file" {
				uri = filepath.ToSlash(filepath.Join(t.TempDir(), "latest.json"))
				require.NoError(t, os.WriteFile(uri, raw, 0o600))
			}
			ref := map[string]any{"id": "asset:latest", "kind": "workflow-summary", "uri": uri, "media_type": "application/json", "checksum": checksum, "redacted": example != "no redaction"}
			observed := map[string]any{"asset_id": "asset", "execution_id": "exec", "asset_path": request.WorkflowPath, "status": "completed", "success": true, "dry_run": example == "dry run", "skipped": false, "refused": false, "artifact": map[string]any{"latest": uri, "references": []any{ref}}}
			isolation := map[string]any{"installed": true, "lease_id": "matrix:cell", "primary_during_test_mode_requests": 0, "primary_root_writes_during_test_mode": 0}
			detail := mustStruct(t, map[string]any{"execution": map[string]any{"selected": 1, "executed": 1, "passed": 1, "runs": []any{observed}, "isolation": isolation}})
			native, err := anypb.New(detail)
			require.NoError(t, err)
			provider.run = &validationv1.ValidationRun{RunId: "provider-run", Scenario: "demo", Path: root, ParentRunId: "matrix", IdempotencyKey: "scenario-to-desktop:matrix:cell",
				State: validationv1.ValidationRunState_VALIDATION_RUN_STATE_SUCCEEDED, TerminalResult: &validationv1.ValidateScenarioResponse{Scenario: "demo", Status: validationv1.ValidationStatus_VALIDATION_STATUS_PASSED, NativeDetail: native}}
			switch example {
			case "readback interrupted":
				provider.run = nil
			case "wrong run":
				provider.run.RunId = "other"
			case "wrong cell":
				provider.run.IdempotencyKey += "2"
			case "wrong scenario":
				provider.run.Scenario = "other"
			case "cancelled":
				provider.run.CancellationRequested = true
			case "wrong parent":
				provider.run.ParentRunId = "other"
			}
			result := client.Execute(t.Context(), request)
			if example != "complete" {
				require.False(t, result.Passed)
				require.NotEmpty(t, result.Reason)
				require.Empty(t, result.Evidence)
				return
			}
			require.True(t, result.Passed, result.Reason)
			require.Len(t, result.Evidence, 1)
			evidence := result.Evidence[0]
			require.NotContains(t, evidence.GetUri(), root)
			require.Equal(t, "workflow-health://run/provider-run/summary/exec", evidence.GetUri())
			require.Equal(t, uint32(1), evidence.GetWorkflow().GetPassedAssertions())
			require.Equal(t, "save", evidence.GetWorkflow().GetContext().GetJourneyId())
			require.Equal(t, "cell", evidence.GetWorkflow().GetCellId())
			require.Equal(t, checksum, evidence.GetSha256())
		})
	}
}
