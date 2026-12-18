package sandbox_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"workspace-sandbox/internal/audit"
	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/repository"
	"workspace-sandbox/internal/sandbox"
	"workspace-sandbox/internal/testutil/mocks"
	"workspace-sandbox/internal/testutil/mocks/sandboxiface"
	"workspace-sandbox/internal/types"

	"github.com/vrooli/api-core/schedule"
)

type orderedDriver struct {
	*mocks.FakeDriver
	events *[]string
}

func (d *orderedDriver) Unmount(ctx context.Context, sb *types.Sandbox) error {
	*d.events = append(*d.events, "unmount")
	return d.FakeDriver.Unmount(ctx, sb)
}

func (d *orderedDriver) Cleanup(ctx context.Context, sb *types.Sandbox) error {
	*d.events = append(*d.events, "cleanup")
	return d.FakeDriver.Cleanup(ctx, sb)
}

type existingArchiveRepository struct {
	repository.ArchiveRepository
	archive *types.DiffArchive
}

func (r existingArchiveRepository) Get(context.Context, uuid.UUID) (*types.DiffArchive, error) {
	return r.archive, nil
}

func (r existingArchiveRepository) GetPreparedApproval(context.Context, uuid.UUID) (*types.PreparedApproval, error) {
	return nil, nil
}

func serviceForTeardownOrder(id uuid.UUID, events *[]string, stopErr error) *sandbox.Service {
	repo := mocks.NewFakeRepository()
	repo.SetSandbox(&types.Sandbox{
		ID: id, Status: types.StatusActive, ScopePath: "/project", ProjectRoot: "/project",
		MergedDir: "/sandbox/merged", UpperDir: "/sandbox/upper", Version: 1,
	})
	driver := &orderedDriver{FakeDriver: mocks.NewFakeDriver(), events: events}
	clock := schedule.System()
	svc := sandbox.NewService(repo, driver, sandbox.ServiceConfig{}, clock, audit.NewRepoEmitter(repo.LogAuditEvent, clock), process.NewOSExecStarter(),
		sandbox.WithDisposableScenarioTeardown(func(context.Context, uuid.UUID) error {
			*events = append(*events, "scenario-stop")
			return stopErr
		}),
		sandbox.WithArchive(existingArchiveRepository{archive: &types.DiffArchive{SandboxID: id}}, nil),
		sandbox.WithProcFS(&sandboxiface.FakeProcFS{}),
	)
	return svc
}

func TestDisposableScenarioCleanupPrecedesSandboxUnmount(t *testing.T) {
	var events []string
	id := uuid.New()
	service := serviceForTeardownOrder(id, &events, nil)
	if _, err := service.Stop(context.Background(), id); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if !reflect.DeepEqual(events, []string{"scenario-stop", "unmount"}) {
		t.Fatalf("events=%v, want scenario stop before unmount", events)
	}
}

func TestDisposableScenarioCleanupPrecedesSandboxDelete(t *testing.T) {
	var events []string
	id := uuid.New()
	service := serviceForTeardownOrder(id, &events, nil)
	if err := service.Delete(context.Background(), id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !reflect.DeepEqual(events, []string{"scenario-stop", "cleanup"}) {
		t.Fatalf("events=%v, want scenario stop before cleanup", events)
	}
}

func TestDisposableStopFailureBlocksUnmountAndDelete(t *testing.T) {
	for _, action := range []string{"stop", "delete"} {
		t.Run(action, func(t *testing.T) {
			id := uuid.New()
			var events []string
			service := serviceForTeardownOrder(id, &events, errors.New("stop not acknowledged"))
			if action == "stop" {
				if _, err := service.Stop(context.Background(), id); err == nil {
					t.Fatal("Stop succeeded despite disposable cleanup failure")
				}
			} else if err := service.Delete(context.Background(), id); err == nil {
				t.Fatal("Delete succeeded despite disposable cleanup failure")
			}
			if !reflect.DeepEqual(events, []string{"scenario-stop"}) {
				t.Fatalf("events=%v, cleanup must fail before unmount/delete", events)
			}
		})
	}
}

// Compile guard: the archive double only implements Get because the tests
// arrange an already archived sandbox; other repository operations are not
// reached in that path.
var _ repository.ArchiveRepository = existingArchiveRepository{}
