package workflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/apihttp"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/executionartifactlock"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/protoconv"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const executionSnapshotFileName = "execution.proto.json"

func (s *WorkflowService) executionRoot(ctx context.Context) (string, error) {
	if s == nil || s.recordings == nil {
		return "", errors.New("execution storage is not configured")
	}
	return s.recordings.Root(ctx)
}

func executionSnapshotPath(root string, executionID uuid.UUID) string {
	return filepath.Join(root, executionID.String(), executionSnapshotFileName)
}

func (s *WorkflowService) readExecutionSnapshot(ctx context.Context, row *database.ExecutionIndex) (*basexecution.Execution, error) {
	root, err := s.executionRoot(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := readSourceFile(ctx, root, filepath.Join(row.ID.String(), executionSnapshotFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, database.ErrNotFound
		}
		return nil, fmt.Errorf("read execution snapshot: %w", err)
	}
	var pb basexecution.Execution
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &pb); err != nil {
		return nil, fmt.Errorf("parse execution snapshot: %w", err)
	}
	if pb.ExecutionId != row.ID.String() || pb.WorkflowId != row.WorkflowID.String() {
		return nil, fmt.Errorf("%w: admission receipt does not identify this execution and workflow", ErrExecutionNotResumable)
	}
	return &pb, nil
}

// admissionReceipt retains the inputs needed to recover a workflow without
// retaining private HTTP values. Header names and an empty proxy message let
// recovery distinguish omitted credentials from a genuinely anonymous run.
func admissionReceipt(ctx context.Context, input *basexecution.Execution) *basexecution.Execution {
	profile := input.GetParameters().GetBrowserProfile()
	if len(profile.GetExtraHeaders()) == 0 && profile.GetProxy() == nil {
		return input
	}
	receipt := proto.Clone(input).(*basexecution.Execution)
	browser := receipt.Parameters.BrowserProfile
	if browser.Proxy != nil {
		browser.Proxy = &basbase.ProxySettings{}
	}
	lease := coredb.TestLeaseID(ctx)
	for name := range browser.ExtraHeaders {
		browser.ExtraHeaders[name] = ""
	}
	// Keep the non-secret marker only for a genuinely bound test route.
	// The current authorized request must supply the lease again on resume.
	if len(profile.ExtraHeaders) == 2 && lease != "" && coredb.TestRouteMatches(ctx, lease) {
		var mode, id string
		for k, v := range profile.ExtraHeaders {
			switch {
			case strings.EqualFold(k, apihttp.TestModeHeader):
				mode = v
			case strings.EqualFold(k, apihttp.TestLeaseHeader):
				id = v
			}
		}
		if mode == apihttp.TestModeValue && id == lease {
			browser.ExtraHeaders = map[string]string{apihttp.TestModeHeader: apihttp.TestModeValue, apihttp.TestLeaseHeader: ""}
		}
	}
	return receipt
}

// createExecution commits immutable recovery inputs before admitting a runner.
// Only the DB index changes with lifecycle; hydration joins it with this receipt.
func (s *WorkflowService) createExecution(ctx context.Context, execIndex *database.ExecutionIndex, admission *basexecution.Execution) error {
	if s == nil {
		return errors.New("workflow service is nil")
	}
	if admission == nil {
		return errors.New("execution admission is nil")
	}
	pb, err := protoconv.ExecutionToProto(execIndex)
	if err != nil {
		return err
	}
	pb.WorkflowVersion = admission.WorkflowVersion
	pb.TriggerType = admission.TriggerType
	pb.TriggerMetadata = admission.TriggerMetadata
	pb.Parameters = admission.Parameters

	root, err := s.executionRoot(ctx)
	if err != nil {
		return err
	}
	return executionartifactlock.WithLock(ctx, root, execIndex.ID, func(lockCtx context.Context) error {
		return s.createExecutionLocked(lockCtx, root, execIndex, pb)
	})
}

func (s *WorkflowService) createExecutionLocked(ctx context.Context, root string, execIndex *database.ExecutionIndex, pb *basexecution.Execution) error {
	path := executionSnapshotPath(root, execIndex.ID)
	raw, err := protojson.MarshalOptions{UseProtoNames: true, Indent: "  "}.Marshal(admissionReceipt(ctx, pb))
	if err != nil {
		return fmt.Errorf("marshal execution snapshot: %w", err)
	}
	if err := storage.WriteFileAtomic(path, raw, storage.SecretFilePerm); err != nil {
		return fmt.Errorf("commit execution %s admission metadata: %w", execIndex.ID, err)
	}
	s.recordings.RecordWrite(ctx)
	if err := s.repo.CreateExecution(ctx, execIndex); err != nil {
		if errors.Is(err, database.ErrResumeAlreadyActive) || errors.Is(err, database.ErrRequestClaimed) || errors.Is(err, database.ErrReconciliationRequired) {
			// The repository guarantees this rejection rolled back the new index
			// row. Remove only the snapshot just written for this fresh ID; other
			// database errors may have an uncertain commit outcome and keep theirs.
			if cleanupErr := os.Remove(path); cleanupErr != nil && !os.IsNotExist(cleanupErr) {
				return fmt.Errorf("index execution %s after metadata commit: %w; remove rejected admission snapshot: %v", execIndex.ID, err, cleanupErr)
			}
			_ = os.Remove(filepath.Dir(path)) // Remove only if empty; never recursively delete evidence.
		}
		// A database error may have an uncertain commit outcome. Keep the sole
		// recovery receipt, report its ID, and never start the runner on error.
		return fmt.Errorf("index execution %s after metadata commit: %w", execIndex.ID, err)
	}
	return nil
}

// HydrateExecutionProto returns the public execution record. The index owns
// lifecycle and identity. Only explicitly public receipt fields cross the wire.
func (s *WorkflowService) HydrateExecutionProto(ctx context.Context, row *database.ExecutionIndex) (*basexecution.Execution, error) {
	out, err := protoconv.ExecutionToProto(row)
	if err != nil {
		return nil, err
	}
	receipt, err := s.readExecutionSnapshot(ctx, row)
	switch {
	case errors.Is(err, database.ErrNotFound), errors.Is(err, ErrExecutionNotResumable):
		// A missing or unrelated receipt cannot contribute any details.
		return out, nil
	case err != nil:
		return nil, err
	}
	out.WorkflowVersion = receipt.WorkflowVersion
	out.TriggerType = receipt.TriggerType
	if schedule := receipt.GetTriggerMetadata().GetScheduleId(); schedule != "" {
		out.TriggerMetadata = &basexecution.TriggerMetadata{ScheduleId: &schedule}
	}
	if result := receipt.GetResult(); result != nil {
		out.Result = &basexecution.ExecutionResult{
			Success:       result.Success,
			StepsExecuted: result.StepsExecuted,
			StepsFailed:   result.StepsFailed,
		}
	}
	out.Parameters = publicExecutionParameters(receipt.Parameters)
	return out, nil
}

// Keep the conditions a person can inspect and reuse in Workbench. Recovery
// reads the private receipt separately, including the original store and inputs.
func publicExecutionParameters(input *basexecution.ExecutionParameters) *basexecution.ExecutionParameters {
	if input == nil {
		return nil
	}
	out := &basexecution.ExecutionParameters{
		ViewportWidth:       input.ViewportWidth,
		ViewportHeight:      input.ViewportHeight,
		Headless:            input.Headless,
		TimeoutMs:           input.TimeoutMs,
		ArtifactConfig:      input.ArtifactConfig,
		ContinueOnError:     input.ContinueOnError,
		NavigationWaitUntil: input.NavigationWaitUntil,
	}
	if b := input.BrowserProfile; b != nil {
		out.BrowserProfile = &basbase.BrowserProfile{MotionPreference: b.MotionPreference, Simulation: b.Simulation}
		if f := b.Fingerprint; f != nil {
			out.BrowserProfile.Fingerprint = &basbase.FingerprintSettings{
				ViewportWidth:  f.ViewportWidth,
				ViewportHeight: f.ViewportHeight,
				Locale:         f.Locale,
				TimezoneId:     f.TimezoneId,
				ColorScheme:    f.ColorScheme,
			}
		}
	}
	// Scenario to Cloud verifies the admitted target using exactly these
	// three scalar fields. Do not expose general environment entries or
	// arbitrary nested objects under a target key.
	machine := input.Env["cl2_target_machine_id"].GetStringValue()
	node := input.Env["cl2_target_node_id"].GetStringValue()
	generation := input.Env["cl2_target_generation"].GetIntValue()
	if machine != "" && node != "" && generation > 0 {
		out.Env = map[string]*commonv1.JsonValue{
			"cl2_target_machine_id": input.Env["cl2_target_machine_id"],
			"cl2_target_node_id":    input.Env["cl2_target_node_id"],
			"cl2_target_generation": input.Env["cl2_target_generation"],
		}
	}
	return out
}
