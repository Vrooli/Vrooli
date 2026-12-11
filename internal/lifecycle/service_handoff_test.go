//go:build linux

package lifecycle

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestBackgroundServiceHandoffIsRequiredBeforePublication(t *testing.T) {
	for _, tc := range []struct {
		name         string
		placementErr error
		wantFailure  bool
	}{
		{"manager-unavailable", errors.New("fixture manager denied placement"), true},
		{"placed", nil, false},
		{"unsupported-platform", platform.ErrUnsupported, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, home := t.TempDir(), t.TempDir()
			writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
				Service: scenario.ServiceMetadata{Name: "alpha"},
				Lifecycle: scenario.Lifecycle{Develop: scenario.Phase{Steps: []scenario.PhaseStep{
					{Name: "start-api", Exec: []string{"/bin/sleep", "30"}, Background: true},
				}}},
			})
			pid, calls, scope := 0, 0, ""
			r := newLifecycleRunnerForTest(t, root, home, func(d *lifecycleDeps) {
				d.adoptIntoScope = func(spec platform.AdoptSpec) (platform.ScopeRef, string, error) {
					pid, calls, scope = spec.PID, calls+1, spec.Scope
					group, err := platform.ProcessGroupID(pid)
					if err != nil || group != pid {
						t.Fatalf("service is not its own detached group: pid=%d group=%d err=%v", pid, group, err)
					}
					if spec.Slice != platform.ServicesSlice || !strings.HasPrefix(spec.Scope, scenarioruntime.ServiceScopeName("alpha", "start-api")+"-") {
						t.Fatalf("wrong service destination: %+v", spec)
					}
					return platform.ScopeRef{Kind: platform.ScopeKindCgroup, Path: "/fixture/service"}, platform.MethodTransientUnit, tc.placementErr
				}
			})
			t.Cleanup(func() {
				if pid > 0 {
					_ = platform.SignalProcessGroup(pid, true)
				}
			})
			item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
			if err != nil {
				t.Fatal(err)
			}
			started := time.Now()
			err = r.startTrackedProcess(item, "develop", item.Manifest.Lifecycle.Develop.Steps[0], map[string]string{})
			if calls != 1 || (err != nil) != tc.wantFailure {
				t.Fatalf("handoff calls=%d error=%v, want failure=%v", calls, err, tc.wantFailure)
			}
			if time.Since(started) > 5*time.Second {
				t.Fatal("launcher waited for daemon lifetime")
			}
			records, readErr := process.ReadScenarioRecords(home, "alpha")
			if readErr != nil {
				t.Fatal(readErr)
			}
			if tc.wantFailure {
				if !errors.Is(err, tc.placementErr) {
					t.Fatalf("lost manager failure: %v", err)
				}
				if len(records) != 0 || process.IsPIDRunning(pid) {
					t.Fatalf("unplaced service survived or was published: pid=%d records=%+v", pid, records)
				}
			} else if len(records) != 1 || !process.IsPIDRunning(pid) {
				t.Fatalf("successful handoff lost detached service: pid=%d records=%+v", pid, records)
			} else if want := scenarioruntime.ServiceLaunchScopeName("alpha", "start-api", records[0].Generation); scope != want {
				t.Fatalf("service scope = %q, want generation-bound scope %q", scope, want)
			}
		})
	}
}

// A step that forks at once (a shell, `go run`, a self-re-executing
// launcher) must be placed before it runs; otherwise its first children stay
// in the caller's scope while only the root pid moves.
func TestBackgroundServiceIsPlacedBeforeItsCommandRuns(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	fixture := t.TempDir()
	forked, script := filepath.Join(fixture, "forked"), filepath.Join(fixture, "fork.sh")
	if err := os.WriteFile(script, []byte("/bin/sleep 30 & echo $! > \"$1\"; wait\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Lifecycle: scenario.Lifecycle{Develop: scenario.Phase{Steps: []scenario.PhaseStep{
			{Name: "start-api", Exec: []string{"/bin/sh", script, forked}, Background: true},
		}}},
	})
	var adopted []int
	r := newLifecycleRunnerForTest(t, root, home, func(d *lifecycleDeps) {
		d.adoptIntoScope = func(spec platform.AdoptSpec) (platform.ScopeRef, string, error) {
			adopted = append(adopted, spec.PID)
			time.Sleep(200 * time.Millisecond) // a running step would have forked by now
			if _, err := os.Stat(forked); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("step ran before its placement: %v", err)
			}
			return platform.ScopeRef{Kind: platform.ScopeKindCgroup, Path: "/fixture/service"}, platform.MethodTransientUnit, nil
		}
	})
	t.Cleanup(func() {
		for _, pid := range adopted {
			_ = platform.SignalProcessGroup(pid, true)
		}
	})
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.startTrackedProcess(item, "develop", item.Manifest.Lifecycle.Develop.Steps[0], map[string]string{}); err != nil {
		t.Fatal(err)
	}
	records, err := process.ReadScenarioRecords(home, "alpha")
	if err != nil || len(records) != 1 || len(adopted) != 1 || records[0].PID != adopted[0] {
		t.Fatalf("records=%+v adopted=%v err=%v", records, adopted, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, err := os.ReadFile(forked)
		if child, convErr := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && convErr == nil && child > 0 {
			if group, err := platform.ProcessGroupID(child); err != nil || group != records[0].PID {
				t.Fatalf("released step's child %d is outside the step's group: %d %v", child, group, err)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("released step never ran")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBackgroundServiceIsReapedWhileRunnerRemainsAlive(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "alpha"},
		Lifecycle: scenario.Lifecycle{Develop: scenario.Phase{Steps: []scenario.PhaseStep{
			{Name: "start-api", Exec: []string{"/bin/sleep", "30"}, Background: true},
		}}},
	})
	r := newLifecycleRunnerForTest(t, root, home, nil)
	item, err := scenario.Load(root, "alpha", scenario.SandboxEnv{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.startTrackedProcess(item, "develop", item.Manifest.Lifecycle.Develop.Steps[0], map[string]string{}); err != nil {
		t.Fatal(err)
	}
	records, err := process.ReadScenarioRecords(home, "alpha")
	if err != nil || len(records) != 1 {
		t.Fatalf("records=%+v err=%v", records, err)
	}
	if err := r.terminateAndAwait(t.Context(), records, false); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		stat, readErr := os.ReadFile(filepath.Join("/proc", strconv.Itoa(records[0].PID), "stat"))
		if errors.Is(readErr, os.ErrNotExist) {
			return
		}
		if readErr == nil {
			closeParen := strings.LastIndexByte(string(stat), ')')
			fields := strings.Fields(string(stat)[closeParen+2:])
			if len(fields) == 0 || fields[0] != "Z" {
				if !process.IsPIDRunning(records[0].PID) {
					return
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("PID %d remained a zombie after Stop while lifecycle runner was still alive", records[0].PID)
}

func TestAgentManagerAPIHandoffSurvivesOccupiedPreviousScopes(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	const legacyScope = "vrooli-service-agent-manager-start-api-6acf5936c54e535eab5b633b80b28d84"
	writeLifecycleFixtureManifest(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "agent-manager"},
		Lifecycle: scenario.Lifecycle{Develop: scenario.Phase{Steps: []scenario.PhaseStep{
			{Name: "start-api", Exec: []string{"/bin/sleep", "30"}, Background: true},
		}}},
	})
	occupied := map[string]bool{legacyScope: true}
	var adopted []platform.AdoptSpec
	r := newLifecycleRunnerForTest(t, root, home, func(d *lifecycleDeps) {
		d.adoptIntoScope = func(spec platform.AdoptSpec) (platform.ScopeRef, string, error) {
			adopted = append(adopted, spec)
			if occupied[spec.Scope] {
				return platform.ScopeRef{}, "", errors.New("fixture scope is still occupied")
			}
			occupied[spec.Scope] = true
			return platform.ScopeRef{Kind: platform.ScopeKindCgroup, Name: spec.Scope}, platform.MethodTransientUnit, nil
		}
	})
	t.Cleanup(func() {
		for _, spec := range adopted {
			_ = platform.SignalProcessGroup(spec.PID, true)
		}
	})
	item, err := scenario.Load(root, "agent-manager", scenario.SandboxEnv{})
	if err != nil {
		t.Fatal(err)
	}
	for launch := range 2 {
		if err := r.startTrackedProcess(item, "develop", item.Manifest.Lifecycle.Develop.Steps[0], map[string]string{}); err != nil {
			t.Fatal(err)
		}
		records, err := process.ReadScenarioRecords(home, "agent-manager")
		if err != nil || len(records) != 1 || len(adopted) != launch+1 {
			t.Fatalf("launch %d: records=%+v adopted=%+v error=%v", launch, records, adopted, err)
		}
		spec := adopted[launch]
		if spec.Scope != legacyScope+"-"+records[0].Generation || spec.Slice != platform.ServicesSlice || !spec.Containment.ManagedOOMAvoid || spec.PID != records[0].PID {
			t.Fatalf("launch %d did not publish the adopted generation: spec=%+v record=%+v", launch, spec, records[0])
		}
	}
	if !process.IsPIDRunning(adopted[0].PID) {
		t.Fatal("placing the replacement interrupted the previous process")
	}
}
