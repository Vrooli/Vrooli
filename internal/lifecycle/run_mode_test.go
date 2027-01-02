package lifecycle

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/runtimesupervisor"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// modeRunner starts fixtures under the given modes. An app that is not listed
// has none.
func modeRunner(t *testing.T, root, home string, modes map[string]operatorstate.Mode) *Runner {
	t.Helper()
	t.Setenv(runtimesupervisor.ModeEnv, runtimesupervisor.ModeOff)
	runner := newA38LifecycleRunner(t, root, home)
	runner.deps.appMode = func(_ context.Context, item scenario.Scenario) (operatorstate.Mode, error) {
		return modes[item.Slug], nil
	}
	return runner
}

func runtimeStore(t *testing.T, home string) *scenarioruntime.SQLiteStore {
	t.Helper()
	store, err := scenarioruntime.NewSQLiteStore(context.Background(), scenarioruntime.Config{HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func liveInstance(t *testing.T, home, app string) (scenarioruntime.Instance, bool) {
	t.Helper()
	instances, err := runtimeStore(t, home).ListInstances(context.Background(), scenarioruntime.InstanceFilter{Scenario: app, Statuses: scenarioruntime.ActiveInstanceStatuses()})
	if err != nil {
		t.Fatal(err)
	}
	if len(instances) == 0 {
		return scenarioruntime.Instance{}, false
	}
	return instances[0], true
}

func writeAppNeeding(t *testing.T, root, name string, needs ...string) {
	t.Helper()
	dependencies := map[string]scenario.Dependency{}
	for _, need := range needs {
		dependencies[need] = scenario.Dependency{Enabled: true, Required: true}
	}
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: name}, Dependencies: scenario.Dependencies{Scenarios: dependencies},
	})
}

func TestAPutAwayAppRefusesEveryStart(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeAppNeeding(t, root, "old")
	writeAppNeeding(t, root, "parent", "old")
	runner := modeRunner(t, root, home, map[string]operatorstate.Mode{"old": operatorstate.ModePutAway})

	starts := map[string]func() error{
		"by name": func() error { _, err := runner.StartContext(context.Background(), "old", StartOptions{}); return err },
		"as something another app needs": func() error {
			_, err := runner.StartContext(context.Background(), "parent", StartOptions{})
			return err
		},
		"as a restart": func() error { _, err := runner.Restart("old", StartOptions{}); return err },
	}
	for name, start := range starts {
		err := start()
		if err == nil {
			t.Fatalf("%s: a put-away app started", name)
		}
		if !strings.Contains(err.Error(), "vrooli scenario mode old always_on") {
			t.Errorf("%s: %q does not say how to bring it back", name, err)
		}
		if _, running := liveInstance(t, home, "old"); running {
			t.Errorf("%s: the refusal left something running", name)
		}
	}
	if err := starts["by name"](); !errors.Is(err, operatorstate.ErrPutAway) {
		t.Errorf("refusal = %v, want ErrPutAway", err)
	}
}

func TestAWhenNeededAppStaysAwakeOneQuietSpellAfterAStart(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeAppNeeding(t, root, "sleeper")
	runner := modeRunner(t, root, home, map[string]operatorstate.Mode{"sleeper": operatorstate.ModeWhenNeeded})

	for _, attempt := range []string{"started", "found running"} {
		if _, err := runner.StartContext(context.Background(), "sleeper", StartOptions{}); err != nil {
			t.Fatalf("%s: %v", attempt, err)
		}
		if instance, ok := liveInstance(t, home, "sleeper"); !ok || instance.SupervisionPolicy != scenarioruntime.SupervisionPolicyDemand {
			t.Fatalf("%s: instance = %+v, want one that may sleep", attempt, instance)
		}
	}
	store := runtimeStore(t, home)
	soon, err := store.ClaimDemandStopCandidates(context.Background(), time.Now().Add(scenarioruntime.DemandIdleGrace-time.Minute), "test")
	if err != nil || len(soon) != 0 {
		t.Fatalf("put to sleep inside its quiet spell: %+v, %v", soon, err)
	}
	later, err := store.ClaimDemandStopCandidates(context.Background(), time.Now().Add(scenarioruntime.DemandIdleGrace+time.Minute), "test")
	if err != nil || len(later) != 1 {
		t.Fatalf("never sleeps: %+v, %v", later, err)
	}
}

func TestAnAlwaysOnAppNeverSleepsEvenWhenAnotherAppStartedIt(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeAppNeeding(t, root, "shared")
	writeAppNeeding(t, root, "parent", "shared")
	runner := modeRunner(t, root, home, map[string]operatorstate.Mode{"shared": operatorstate.ModeAlwaysOn})
	if _, err := runner.StartContext(context.Background(), "parent", StartOptions{}); err != nil {
		t.Fatal(err)
	}
	if instance, ok := liveInstance(t, home, "shared"); !ok || instance.SupervisionPolicy != scenarioruntime.SupervisionPolicyManaged {
		t.Fatalf("instance = %+v, want one that is kept up", instance)
	}
}

func TestUnreadableSettingsDoNotKeepAppsOff(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeAppNeeding(t, root, "notes")
	runner := modeRunner(t, root, home, nil)
	runner.deps.appMode = func(context.Context, scenario.Scenario) (operatorstate.Mode, error) {
		return "", errors.New("decode operator state: unexpected end of JSON input")
	}
	if _, err := runner.StartContext(context.Background(), "notes", StartOptions{}); err != nil {
		t.Fatalf("a damaged settings file kept an app off: %v", err)
	}
}

func TestAShadowCopyIsNotBoundByTheMode(t *testing.T) {
	runner := modeRunner(t, t.TempDir(), t.TempDir(), map[string]operatorstate.Mode{"old": operatorstate.ModePutAway})
	if _, err := runner.admitMode(context.Background(), scenario.Scenario{Slug: "old", Variant: "shadow"}, &StartOptions{}); err != nil {
		t.Fatalf("a test copy was refused: %v", err)
	}
}
