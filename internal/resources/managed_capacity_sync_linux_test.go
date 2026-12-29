//go:build linux

package resources

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/process"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
)

func TestManagedCapacitySyncDeclaration(t *testing.T) {
	m, err := manifestpkg.Load(defaultResourceManifestPath("../..", "ollama"))
	if err != nil {
		t.Fatal(err)
	}
	const probe = "http://127.0.0.1:11434/api/ps"
	c, err := ollamaCapacityCompanion(m, probe)
	if err != nil || c.Name != "capacity-sync" {
		t.Fatalf("Ollama reporter declaration: %+v, %v", c, err)
	}
	if _, err := ollamaCapacityCompanion(m, "http://127.0.0.1:21434/api/ps"); err == nil {
		t.Fatal("private listener accepted in place of the host edge")
	}
	alternate := c
	alternate.Command = "other-cli"
	recursive := c
	recursive.Args = []string{"capacity-sync", "refresh"}
	for _, companions := range [][]ResourceCompanion{nil, {c, c}, {alternate}, {recursive}} {
		m.Companions = companions
		if _, err := ollamaCapacityCompanion(m, probe); err == nil {
			t.Fatalf("accepted %+v", companions)
		}
	}
}

func TestManagedCapacitySyncRefreshWaitsForLifecycleOwner(t *testing.T) {
	t.Setenv(activityNetworkJoinedEnv, "")
	unlock, err := acquireManagedServiceLifecycleLock(t.Context(), "ollama")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if _, err := RefreshOllamaCapacitySync(ctx, "", true); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("refresh ignored the in-progress lifecycle owner: %v", err)
	}
}

// Use real child process handles, executable replacement by rename, and a
// private supervisor record. Stub the parent token and scope operations.
func capacitySyncFixture(t *testing.T, args ...string) (managedCapacitySync, int) {
	t.Helper()
	parent := os.Getpid()
	incarnation, err := process.Incarnation(parent)
	if err != nil {
		t.Fatal(err)
	}
	state := ManagedServiceState{
		PID: parent, Incarnation: incarnation, InstanceID: "test-parent",
		ArtifactVersion: "fixture", ArtifactSHA256: "fixture",
		OwnershipTokenHash: resourceenv.ManagedServiceTokenHash("fixture"),
	}
	dir := t.TempDir()
	supervisor := newManagedServiceSupervisor(filepath.Join(dir, "service.json"), "")
	if err := supervisor.writeState(state); err != nil {
		t.Fatal(err)
	}
	readEnv, find := readManagedServiceEnvironment, findExistingCompanion
	t.Cleanup(func() { readManagedServiceEnvironment, findExistingCompanion = readEnv, find })
	readManagedServiceEnvironment = func(pid int) (map[string]string, error) {
		if pid != parent {
			t.Fatal("tried to read an unrelated owner")
		}
		return map[string]string{managedServiceOwnershipTokenEnv: "fixture"}, nil
	}
	c := ResourceCompanion{Name: "capacity-sync", Args: []string{"-test.run=^TestCompanionHelperProcess$", "--", "capacity-sync"}}
	if len(args) == 0 {
		args = []string{c.Name, "--parent-pid", strconv.Itoa(parent)}
	}
	bin, reporter := startCompanionHelper(t, args...)
	pid := reporter.Process.Pid
	trackCapacitySync(t, dir, pid)
	findExistingCompanion = func(resource string, got ResourceCompanion, path string, parentPID int) (int, error) {
		if resource != "ollama" || got.Name != c.Name || path != bin || parentPID != parent {
			t.Fatal("searched for a different owner")
		}
		tracked, _ := readCompanionPID(filepath.Join(dir, c.Name+".pid"))
		return tracked, nil
	}
	copyExecutable(t, os.Args[0], bin+".new")
	if err := os.Rename(bin+".new", bin); err != nil {
		t.Fatal(err)
	}
	installed, err := os.Stat(bin)
	if err != nil {
		t.Fatal(err)
	}
	return managedCapacitySync{
		resource: "ollama", companion: c, dir: dir, bin: bin, installed: installed,
		supervisor: supervisor, parent: state,
	}, pid
}

func trackCapacitySync(t *testing.T, dir string, pid int) {
	t.Helper()
	for _, ext := range []string{".pid", ".state"} {
		if err := os.WriteFile(filepath.Join(dir, "capacity-sync"+ext), []byte(strconv.Itoa(pid)), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestManagedCapacitySyncRefreshReplacesOnlyOutdatedReporter(t *testing.T) {
	o, old := capacitySyncFixture(t)
	_, sibling := startCompanionHelper(t, "activity-edge")
	replacements := 0
	find := findExistingCompanion
	pending := true
	findExistingCompanion = func(resource string, c ResourceCompanion, path string, parentPID int) (int, error) {
		if replacements > 0 && pending {
			pending = false
			return 0, nil
		}
		return find(resource, c, path, parentPID)
	}
	replace := func(retired int) error {
		if retired != old || process.IsPIDRunning(old) || !process.IsPIDRunning(sibling.Process.Pid) {
			t.Fatal("replacement must follow old reporter exit and leave the edge alive")
		}
		replacements++
		cmd := exec.Command(o.bin, companionLaunchArgs(o.resource, o.companion, o.dir, o.parent.PID)...)
		cmd.Env = append(os.Environ(), companionHelperEnv+"=1")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		trackCapacitySync(t, o.dir, cmd.Process.Pid)
		return nil
	}
	check, err := o.refresh(t.Context(), true, replace)
	if err != nil || check.Action != "would_refresh" || check.PID != old || !process.IsPIDRunning(old) || replacements != 0 {
		t.Fatalf("check acted on the stale reporter: %+v, %v", check, err)
	}
	result, err := o.refresh(t.Context(), false, replace)
	if err != nil || result.Action != "refreshed" || result.PreviousPID != old || result.PID == old ||
		result.ParentPID != o.parent.PID || !process.IsPIDRunning(result.PID) || !process.IsPIDRunning(sibling.Process.Pid) {
		t.Fatalf("replacement: %+v, %v", result, err)
	}
	again, err := o.refresh(t.Context(), false, replace)
	if err != nil || again.Action != "current" || again.PID != result.PID || replacements != 1 {
		t.Fatalf("second refresh changed a current reporter: %+v, %v", again, err)
	}
}

func TestManagedCapacitySyncRefreshRefusesAmbiguity(t *testing.T) {
	o, old := capacitySyncFixture(t)
	refuse := func(ctx context.Context, owner managedCapacitySync, want string) {
		t.Helper()
		_, err := owner.refresh(ctx, false, func(int) error { t.Fatal("started a second reporter"); return nil })
		if err == nil || !strings.Contains(err.Error(), want) || !process.IsPIDRunning(old) {
			t.Fatalf("expected refusal containing %q with reporter alive, got %v", want, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	refuse(ctx, o, "canceled")
	other := o
	other.parent.InstanceID = "other-owner"
	refuse(t.Context(), other, "owner changed")
	other = o
	other.bin = o.bin + ".missing"
	refuse(t.Context(), other, "installed")
	if err := os.WriteFile(filepath.Join(o.dir, "capacity-sync.state"), []byte("1"), 0600); err != nil {
		t.Fatal(err)
	}
	refuse(t.Context(), o, "matching")
	trackCapacitySync(t, o.dir, old)
	findExistingCompanion = func(string, ResourceCompanion, string, int) (int, error) {
		return uniqueCompanionScopePID([]int{old, old + 1})
	}
	refuse(t.Context(), o, "ambiguous")
}

func TestManagedCapacitySyncRefreshRejectsFlattenedArgv(t *testing.T) {
	o, old := capacitySyncFixture(t, "capacity-sync --parent-pid", strconv.Itoa(os.Getpid()))
	_, err := o.refresh(t.Context(), false, func(int) error { t.Fatal("replaced ambiguous argv"); return nil })
	if err == nil || !strings.Contains(err.Error(), "argv") || !process.IsPIDRunning(old) {
		t.Fatalf("ambiguous argv must leave the reporter alone: %v", err)
	}
}

func TestManagedCapacitySyncRefreshRequiresReplacementProof(t *testing.T) {
	o, old := capacitySyncFixture(t)
	// A launcher returning nil without publishing a new process must never
	// turn the retired reporter's tracking files into a success receipt.
	result, err := o.refresh(t.Context(), false, func(int) error { return nil })
	if err == nil || result.Action == "refreshed" || process.IsPIDRunning(old) {
		t.Fatalf("missing replacement: %+v, %v", result, err)
	}
}
