package resources

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// sweepStore records what the sweep writes.
type sweepStore struct {
	scenarioruntime.EngineStateRepository
	mu   sync.Mutex
	seen []string
}

func (s *sweepStore) RecordEngineState(_ context.Context, state scenarioruntime.EngineState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, state.Engine)
	return nil
}

func (s *sweepStore) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.seen
	s.seen = nil
	slices.Sort(out)
	return out
}

func TestSweepLooksOftenAtWhatRunsAndSeldomAtTheRest(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	store := &sweepStore{}
	var mu sync.Mutex
	busy, most := 0, 0
	sweep := &StatusSweep{
		Store: store, Now: func() time.Time { return now }, Logf: t.Logf,
		Resources: func() ([]Resource, error) {
			items := []Resource{{Name: "running", Driver: manifestpkg.DriverManagedService}, {Name: "stopped", Driver: manifestpkg.DriverManagedService}, {Name: "tool", Driver: manifestpkg.DriverExternalCLI}}
			for _, name := range []string{"broken", "x1", "x2", "x3", "x4"} {
				items = append(items, Resource{Name: name})
			}
			return items, nil
		},
		Observe: func(_ context.Context, item Resource) (scenarioruntime.EngineState, error) {
			mu.Lock()
			busy++
			most = max(most, busy)
			mu.Unlock()
			time.Sleep(2 * time.Millisecond)
			mu.Lock()
			busy--
			mu.Unlock()
			if item.Name == "broken" {
				return scenarioruntime.EngineState{}, errors.New("unreadable")
			}
			return scenarioruntime.EngineState{Engine: item.Name, Running: item.Name != "stopped"}, nil
		},
	}
	round := func(want ...string) {
		t.Helper()
		if err := sweep.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := store.take(); !slices.Equal(got, want) {
			t.Fatalf("looked at %v, want %v", got, want)
		}
	}
	round("running", "stopped", "tool", "x1", "x2", "x3", "x4")
	if most > statusSweepConcurrency {
		t.Fatalf("%d looks at once, want at most %d", most, statusSweepConcurrency)
	}
	round()
	now = now.Add(runningEngineInterval)
	round("running")
	now = now.Add(quietResourceInterval)
	round("running", "stopped", "tool", "x1", "x2", "x3", "x4")
}

func TestLastKnownSaysWhenNobodyHasLooked(t *testing.T) {
	controller, _ := toolFixture(t)
	report, err := controller.LastKnownStatuses(t.Context())
	if err != nil || len(report.Items) != 1 {
		t.Fatalf("report = %+v, %v", report, err)
	}
	if got := report.Items[0]; got.StatusCode != resourcecontrol.StatusCodeNotObserved || !got.ObservedAt.IsZero() {
		t.Fatalf("a resource nobody looked at reads %+v", got)
	}
	path, err := scenarioruntime.DefaultDBPath(controller.Home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading made a registry: %v", err)
	}
}

func TestAChangeIsRecordedAtOnce(t *testing.T) {
	controller, item := toolFixture(t)
	yes := true
	control := controller.resourceControl()
	var failure error
	control.DriverRunFn = func(context.Context, Resource, ResourceManifest, string, []string, io.Writer, io.Writer) error {
		return failure
	}
	control.DriverStatusFn = func(ctx context.Context, item Resource, _ ResourceManifest, _ bool) (Status, error) {
		if !observationOnly(ctx) {
			t.Error("a look for the record audits artifact bytes")
		}
		return Status{Resource: item, Installed: true, Running: true, Healthy: &yes}, nil
	}
	seen := func() Status {
		t.Helper()
		report, err := controller.LastKnownStatuses(t.Context())
		if err != nil || len(report.Items) != 1 {
			t.Fatalf("report = %+v, %v", report, err)
		}
		return report.Items[0]
	}
	failure = errors.New("refused")
	if err := control.RunContext(t.Context(), item.Name, []string{"start"}, io.Discard, io.Discard); err == nil {
		t.Fatal("the refusal was lost")
	}
	if got := seen(); !got.ObservedAt.IsZero() {
		t.Fatalf("a tool that refused was looked at: %+v", got)
	}
	failure = nil
	if err := control.RunContext(t.Context(), item.Name, []string{"start"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := seen(); !got.Running || got.Healthy == nil || !*got.Healthy || time.Since(got.ObservedAt) > time.Minute {
		t.Fatalf("the operation left no fresh state: %+v", got)
	}
}

func TestStartWaitsForASleepThatIsUnderWay(t *testing.T) {
	controller, _ := toolFixture(t)
	ctx := t.Context()
	store, err := controller.openRegistry(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.RecordEngineState(ctx, scenarioruntime.EngineState{Engine: "engine", Installed: true, Running: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.ExtendEngineIdle(ctx, []string{"engine"}, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.ClaimEngineSleep(ctx, "engine", nil); err != nil || !ok {
		t.Fatalf("claim = %t, %v", ok, err)
	}
	impatient, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := controller.waitUntilNotStopping(impatient, "engine"); !errors.Is(err, scenarioruntime.ErrEngineStopping) {
		t.Fatalf("a start in the middle of a stop = %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- controller.waitUntilNotStopping(ctx, "engine") }()
	if err := store.ReleaseEngineSleep(ctx, "engine"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the start never went on after the stop was over")
	}
}

// toolFixture is a root with one resource whose program is not installed.
func toolFixture(t *testing.T) (*Controller, Resource) {
	t.Helper()
	root, home := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "resources", "zz-made-up")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"zz-made-up","cli":{"enabled":false},"driver":"external-cli","binary":"zz-made-up-program","requirements":{},"privilege":"none","bundling":"host","platforms":{"linux":"supported","macos":"supported","windows":"supported"}}`
	if err := os.WriteFile(filepath.Join(dir, "resource.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	controller := NewController(root, home)
	report, err := controller.DiscoverReport()
	if err != nil || len(report.Items) != 1 {
		t.Fatalf("fixture = %+v, %v", report, err)
	}
	return controller, report.Items[0]
}
