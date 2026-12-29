package validationprovider

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/workflows"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	"google.golang.org/protobuf/types/known/structpb"
)

// A provider run also references source definitions and raw timelines.
// Consume only the provider's checksummed summary of the selected execution.
// Its owner-controlled path is reconstructed from identity before opening.
func artifactEvidence(run *validationv1.ValidationRun, request Request) ([]*domainv1.LayeredEvidence, error) {
	var detail structpb.Struct
	native := run.GetTerminalResult().GetNativeDetail()
	if native == nil || native.UnmarshalTo(&detail) != nil {
		return nil, fmt.Errorf("provider did not retain a workflow observation")
	}
	execution := structValue(&detail, "execution")
	if request.IsolationLeaseID == "" || stringValue(structValue(execution, "isolation"), "lease_id") != request.IsolationLeaseID {
		return nil, fmt.Errorf("provider workflow used another isolation lease")
	}
	runs := execution.GetFields()["runs"].GetListValue().GetValues()
	if len(runs) != 1 || numberValue(execution, "selected") != 1 || numberValue(execution, "executed") != 1 || numberValue(execution, "passed") != 1 {
		return nil, fmt.Errorf("provider did not execute exactly the selected workflow")
	}
	observed := runs[0].GetStructValue()
	assetID, executionID := stringValue(observed, "asset_id"), stringValue(observed, "execution_id")
	path := catalogWorkflowPath(request.ScenarioPath, request.WorkflowPath)
	if assetID == "" || executionID == "" || !filepath.IsLocal(path) || stringValue(observed, "asset_path") != path ||
		!boolValue(observed, "success") || stringValue(observed, "status") != "completed" || stringValue(observed, "error") != "" ||
		boolValue(observed, "dry_run") || boolValue(observed, "refused") || boolValue(observed, "skipped") {
		return nil, fmt.Errorf("provider did not complete the selected workflow")
	}
	artifact := structValue(observed, "artifact")
	refs := artifact.GetFields()["references"].GetListValue().GetValues()
	if len(refs) != 1 {
		return nil, fmt.Errorf("provider must retain one redacted workflow summary")
	}
	ref := refs[0].GetStructValue()
	if stringValue(ref, "kind") != "workflow-summary" || !boolValue(ref, "redacted") || stringValue(ref, "media_type") != "application/json" ||
		stringValue(ref, "id") != assetID+":latest" || stringValue(ref, "uri") != stringValue(artifact, "latest") {
		return nil, fmt.Errorf("provider summary lacks verified provenance or redaction")
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return nil, fmt.Errorf("resolve provider storage: %w", err)
	}
	dir, err := resolver.ArtifactPath(storage.Options{ScenarioID: "workflow-health"}, workflows.RunArtifact(request.ScenarioPath, run.GetRunId(), assetID))
	if err != nil || filepath.ToSlash(filepath.Join(dir, "latest.json")) != stringValue(ref, "uri") {
		return nil, fmt.Errorf("provider summary is outside the selected run")
	}
	data, err := readSummary(dir)
	if err != nil {
		return nil, fmt.Errorf("could not read the provider-owned workflow summary")
	}
	checksum := fmt.Sprintf("sha256:%x", sha256.Sum256(data))
	if checksum != stringValue(ref, "checksum") {
		return nil, fmt.Errorf("provider workflow summary checksum mismatch")
	}
	var summary workflows.WorkflowSummary
	if err := json.Unmarshal(data, &summary); err != nil {
		return nil, fmt.Errorf("invalid provider workflow summary")
	}
	projection, err := summary.SummaryBytes()
	if err != nil || !bytes.Equal(data, projection) || summary.Error != "" {
		return nil, fmt.Errorf("provider workflow summary includes fields outside its redacted projection")
	}
	if summary.RunID != run.GetRunId() || summary.AssetID != assetID || summary.AssetPath != path || summary.ExecutionID != executionID ||
		!summary.Success || summary.Status != "completed" || summary.StartedAt.IsZero() || summary.CompletedAt.Before(summary.StartedAt) ||
		summary.Summary.PassedAssertions == 0 || int(summary.Summary.PassedAssertions) > summary.Summary.Entries {
		return nil, fmt.Errorf("provider summary does not prove an assertion for the selected execution")
	}
	binding := workflows.DesktopValidationContext{
		ContextID: request.ContextID, ScenarioName: request.ScenarioName, ArtifactDigest: request.ArtifactDigest, TargetID: request.Target.GetTargetId(),
		WorkflowID: assetID, ProfileID: request.ProfileID, IsolationLeaseID: request.IsolationLeaseID,
	}
	if summary.Desktop == nil || *summary.Desktop != binding || binding.ContextID == "" || binding.TargetID == "" || request.WorkflowID == "" {
		return nil, fmt.Errorf("provider workflow does not match the desktop target, profile and artifact")
	}
	cellID := request.CellID
	if request.ResumeIsolationRestart {
		cellID = strings.TrimSuffix(cellID, ":restart")
	}
	observation := &domainv1.WorkflowObservation{RunId: request.MatrixRunID, CellId: cellID, ProviderRunId: run.GetRunId(), ExecutionId: executionID, PassedAssertions: summary.Summary.PassedAssertions,
		Context: &domainv1.ValidationContext{ContextId: binding.ContextID, ScenarioName: binding.ScenarioName, ArtifactDigest: binding.ArtifactDigest, TargetId: binding.TargetID,
			JourneyId: request.WorkflowID, ProfileId: binding.ProfileID, IsolationLeaseId: binding.IsolationLeaseID}}
	media := "application/json"
	return []*domainv1.LayeredEvidence{{Kind: domainv1.LayeredEvidence_KIND_BAS_WORKFLOW, EvidenceId: "workflow-" + run.GetRunId() + "-" + executionID,
		Uri:    validationmatrix.WorkflowSummaryURI(observation),
		Sha256: checksum, Redacted: true, MediaType: &media, Workflow: observation}}, nil
}

func readSummary(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat("latest.json")
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return nil, fmt.Errorf("summary must be a bounded regular file")
	}
	file, err := root.Open("latest.json")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, fmt.Errorf("invalid workflow summary size")
	}
	return data, nil
}
