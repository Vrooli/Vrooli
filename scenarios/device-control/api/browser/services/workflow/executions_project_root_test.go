package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	sessionprofilepersistence "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

func TestProfileVersionForReuseTracksIdentityAndContextRevision(t *testing.T) {
	profile := &sessionprofilepersistence.SessionProfile{
		ID:           "profile-a",
		StorageState: json.RawMessage(`{"cookies":[{"name":"identity","value":"first"}],"origins":[]}`),
	}
	initial := profileVersionForReuse(profile)
	if initial == "" {
		t.Fatal("profile context version is empty")
	}

	touched := *profile
	touched.UpdatedAt = time.Now().UTC()
	touched.LastUsedAt = touched.UpdatedAt
	if got := profileVersionForReuse(&touched); got != initial {
		t.Fatalf("usage-only timestamp change altered context version: %q != %q", got, initial)
	}

	otherIdentity := *profile
	otherIdentity.ID = "profile-b"
	if got := profileVersionForReuse(&otherIdentity); got == initial {
		t.Fatal("different profile identity received the same context version")
	}

	changedState := *profile
	changedState.StorageState = json.RawMessage(`{"cookies":[{"name":"identity","value":"second"}],"origins":[]}`)
	if got := profileVersionForReuse(&changedState); got == initial {
		t.Fatal("changed storage state received the same context version")
	}
}

func TestDetachedExecutionContextPreservesTestModeWithoutRequestCancellation(t *testing.T) {
	parent, cancel := context.WithCancel(coredb.WithTestMode(context.Background()))
	cancel()

	ctx := detachedExecutionContext(parent)
	if !coredb.IsTestMode(ctx) {
		t.Fatal("detached execution context lost routed test-mode marker")
	}
	if err := ctx.Err(); err != nil {
		t.Fatalf("detached execution context inherited request cancellation: %v", err)
	}
}

type executionProjectCatalogStub struct {
	workflow *database.WorkflowIndex
	project  *database.ProjectIndex
	err      error
}

func (s executionProjectCatalogStub) GetWorkflow(context.Context, uuid.UUID) (*database.WorkflowIndex, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.workflow, nil
}

func (s executionProjectCatalogStub) GetProject(context.Context, uuid.UUID) (*database.ProjectIndex, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.project, nil
}

func TestExecutionProjectRootUsesPersistedProjectFolder(t *testing.T) {
	t.Parallel()

	projectID := uuid.New()
	root, err := executionProjectRoot(context.Background(), executionProjectCatalogStub{
		workflow: &database.WorkflowIndex{ID: uuid.New(), ProjectID: &projectID},
		project:  &database.ProjectIndex{ID: projectID, FolderPath: " /workspace/audio-tools "},
	}, uuid.New())
	if err != nil {
		t.Fatalf("executionProjectRoot() error = %v", err)
	}
	if root != "/workspace/audio-tools" {
		t.Fatalf("executionProjectRoot() = %q, want project folder", root)
	}
}

func TestExecutionProjectRootAllowsProjectlessWorkflows(t *testing.T) {
	t.Parallel()

	root, err := executionProjectRoot(context.Background(), executionProjectCatalogStub{
		workflow: &database.WorkflowIndex{ID: uuid.New()},
	}, uuid.New())
	if err != nil {
		t.Fatalf("executionProjectRoot() error = %v", err)
	}
	if root != "" {
		t.Fatalf("executionProjectRoot() = %q, want empty root", root)
	}
}

func TestExecutionProjectRootPropagatesLookupFailure(t *testing.T) {
	t.Parallel()

	want := errors.New("catalog unavailable")
	_, err := executionProjectRoot(context.Background(), executionProjectCatalogStub{err: want}, uuid.New())
	if !errors.Is(err, want) {
		t.Fatalf("executionProjectRoot() error = %v, want %v", err, want)
	}
}

func TestValidateProjectRootRejectsRelativePaths(t *testing.T) {
	t.Parallel()

	if err := validateProjectRoot(""); err != nil {
		t.Fatalf("validateProjectRoot(\"\") error = %v, want nil", err)
	}
	if err := validateProjectRoot("/workspace/scenarios/audio-tools/bas"); err != nil {
		t.Fatalf("validateProjectRoot(absolute) error = %v, want nil", err)
	}
	// A relative root resolves against the server's working directory, not the
	// caller's, and silently selects the wrong selector manifest.
	err := validateProjectRoot("../../../scenarios/audio-tools/bas")
	if err == nil {
		t.Fatal("validateProjectRoot(relative) error = nil, want rejection")
	}
	if got := err.Error(); !strings.Contains(got, "absolute") {
		t.Fatalf("validateProjectRoot(relative) error = %q, want mention of absolute-path requirement", got)
	}
}
