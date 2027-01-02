package capture

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	basebase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"

	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

// fakeExecutor records the last request it received and returns a
// programmable canned response. Calls counts every invocation so dry-run
// assertions can verify the executor was never reached.
type fakeExecutor struct {
	LastReq            *basexecution.ExecuteAdhocRequest
	LastOpts           *workflow.ExecuteOptions
	Calls              int
	SystemCaptureCalls int
	LastUserIdentity   string
	HadEntitlement     bool
	Resp               *basexecution.ExecuteAdhocResponse
	Err                error

	// ExportCalls counts ExportToFolder invocations so tests can assert
	// the harvest seam was (or was not) reached.
	ExportCalls   int
	LastExportID  uuid.UUID
	LastExportDir string
	// ExportLayout, when set, dictates files to create under outputDir
	// during ExportToFolder. Keys are relative paths; values are file
	// contents. Lets tests exercise harvestArtifacts deterministically
	// without standing up the real export pipeline.
	ExportLayout map[string]string
	ExportErr    error
	// ExportFunc, when set, runs after ExportLayout files are written. It
	// receives the fake itself (LastReq is already populated) so tests can
	// derive content from the request — e.g. write a timeline.json keyed by
	// the handler-generated evaluate node id for inline-DOM coverage.
	ExportFunc func(f *fakeExecutor, outputDir string) error
}

func (f *fakeExecutor) ExecuteAdhocWorkflowAPIWithOptions(
	ctx context.Context,
	req *basexecution.ExecuteAdhocRequest,
	opts *workflow.ExecuteOptions,
) (*basexecution.ExecuteAdhocResponse, error) {
	f.Calls++
	f.LastUserIdentity = monetization.UserIdentityFromContext(ctx)
	f.HadEntitlement = monetization.SnapshotFromContext(ctx) != nil
	f.LastReq = req
	f.LastOpts = opts
	if f.Err != nil {
		return nil, f.Err
	}
	if f.Resp != nil {
		return f.Resp, nil
	}
	return &basexecution.ExecuteAdhocResponse{
		ExecutionId: uuid.NewString(),
		Status:      basebase.ExecutionStatus_EXECUTION_STATUS_COMPLETED,
	}, nil
}

func (f *fakeExecutor) ExecuteSystemCaptureAdhocWorkflowAPIWithOptions(
	ctx context.Context,
	req *basexecution.ExecuteAdhocRequest,
	opts *workflow.ExecuteOptions,
) (*basexecution.ExecuteAdhocResponse, error) {
	f.SystemCaptureCalls++
	return f.ExecuteAdhocWorkflowAPIWithOptions(ctx, req, opts)
}

func (f *fakeExecutor) ExportToFolder(
	_ context.Context,
	executionID uuid.UUID,
	outputDir string,
	_ storage.StorageInterface,
) error {
	f.ExportCalls++
	f.LastExportID = executionID
	f.LastExportDir = outputDir
	if f.ExportErr != nil {
		return f.ExportErr
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}
	for relPath, content := range f.ExportLayout {
		full := filepath.Join(outputDir, relPath)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return err
		}
	}
	if f.ExportFunc != nil {
		return f.ExportFunc(f, outputDir)
	}
	return nil
}

// fakeResolver makes scenario= shorthand deterministic in tests.
type fakeResolver struct {
	URL   string
	UIURL string
	Err   error
}

type fakeReadinessResolver struct {
	Resolution ReadinessResolution
	Err        error
	Calls      int
}

func (f *fakeReadinessResolver) ResolveReadinessWaits(_ context.Context, _, _ string) (ReadinessResolution, error) {
	f.Calls++
	return f.Resolution, f.Err
}

func (f *fakeResolver) ResolveScenarioURLDefault(_ context.Context, slug string) (string, error) {
	if f.Err != nil {
		return "", f.Err
	}
	if f.URL == "" {
		return "", errors.New("no fake URL configured for slug " + slug)
	}
	return f.URL, nil
}

func (f *fakeResolver) ResolveScenarioURL(_ context.Context, slug, portKey string) (string, error) {
	if f.Err != nil {
		return "", f.Err
	}
	if portKey != "UI_PORT" || f.UIURL == "" {
		return "", errors.New("no fake UI URL configured for " + slug)
	}
	return f.UIURL, nil
}
