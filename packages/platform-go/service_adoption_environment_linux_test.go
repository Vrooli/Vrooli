//go:build linux

package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUnresolvedAdoptionStopsAtDeadline(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	ref, err := waitForSystemdScope(ctx, "unresolved", nil)
	if !errors.Is(err, context.DeadlineExceeded) || ref.Path != "" {
		t.Fatalf("missing scope must not produce a placement: %+v, %v", ref, err)
	}
}

func TestServiceAdoptionWaitsForQueuedScope(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("MARKER", filepath.Join(dir, "job"))
	// A successful StartTransientUnit queues the job. The first read can
	// precede placement, and the job must not be submitted a second time.
	for name, script := range map[string]string{
		"busctl":    "[ ! -e \"$MARKER\" ] || exit 25\necho queued > \"$MARKER\"",
		"systemctl": "read state < \"$MARKER\" || exit 26\nif [ \"$state\" = queued ]; then echo placed > \"$MARKER\"; exit 0; fi\necho /fixture/vrooli-services.slice/fixture-service.scope",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	ref, err := adoptThroughManager(AdoptSpec{PID: os.Getpid(), Scope: "fixture-service", Slice: ServicesSlice}, "fixture-service.scope")
	if err != nil || ref.Path != "/fixture/vrooli-services.slice/fixture-service.scope" {
		t.Fatalf("queued scope should resolve: %+v, %v", ref, err)
	}
}

// Exercise the real busctl argv/environment boundary without contacting a
// manager or moving any process. A bounded native worker deliberately has no
// login-session environment; a stale bus from another uid is equally invalid.
func TestServiceAdoptionUsesOwnUserManagerEnvironment(t *testing.T) {
	for _, stale := range []bool{false, true} {
		t.Run(fmt.Sprint(stale), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			t.Setenv("XDG_RUNTIME_DIR", "")
			t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
			if stale {
				t.Setenv("XDG_RUNTIME_DIR", "/run/user/not-this-uid")
				t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/run/user/not-this-uid/bus")
			}
			t.Setenv("VROOLI_AGENT_SESSION_ID", "must-remain-bound")
			want := map[string]string{}
			for _, e := range userManagerEnv(nil) {
				k, v, _ := strings.Cut(e, "=")
				want[k] = v
			}
			script := fmt.Sprintf("#!/bin/sh\n[ \"$XDG_RUNTIME_DIR\" = '%s' ] && [ \"$DBUS_SESSION_BUS_ADDRESS\" = '%s' ] || { echo wrong-manager-environment >&2; exit 23; }\n[ \"$VROOLI_AGENT_SESSION_ID\" = must-remain-bound ] || exit 24\n[ \"$1\" = --user ] && [ \"$6\" = StartTransientUnit ] || exit 25\n", want["XDG_RUNTIME_DIR"], want["DBUS_SESSION_BUS_ADDRESS"])
			script += "case \" $* \" in *' Before as 1 vrooli-agents.slice '*) ;; *) echo missing-shutdown-order >&2; exit 26;; esac\n"
			if err := os.WriteFile(filepath.Join(dir, "busctl"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte("#!/bin/sh\nprintf '/fixture/vrooli-services.slice/fixture-service.scope\\n'\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			ref, err := adoptThroughManager(AdoptSpec{PID: 123, Scope: "fixture-service", Slice: ServicesSlice, Containment: Containment{ManagedOOMAvoid: true}}, "fixture-service.scope")
			if err != nil {
				t.Fatalf("service handoff failed: %v", err)
			}
			if ref.Path != "/fixture/vrooli-services.slice/fixture-service.scope" {
				t.Fatalf("unexpected scope: %+v", ref)
			}
			if os.Getenv("XDG_RUNTIME_DIR") != map[bool]string{true: "/run/user/not-this-uid", false: ""}[stale] {
				t.Fatal("manager client changed caller environment")
			}
		})
	}
}

// startedBySystemd says which kind of system a test is on.
func startedBySystemd(t *testing.T, yes bool) {
	t.Helper()
	prior := systemdMark
	t.Cleanup(func() { systemdMark = prior })
	systemdMark = t.TempDir()
	if !yes {
		systemdMark = filepath.Join(systemdMark, "missing")
	}
}

func TestServiceAdoptionIsUnsupportedOnlyWithoutSystemd(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	asked := filepath.Join(dir, "asked")
	for _, name := range []string{"busctl", "systemctl"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho x >>'"+asked+"'\necho manager-denied >&2; exit 17\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	spec := AdoptSpec{PID: 123, Scope: "fixture-service", Slice: ServicesSlice}

	startedBySystemd(t, false)
	if ref, method, err := AdoptIntoScope(spec); !errors.Is(err, ErrUnsupported) || method != MethodNone || ref.Kind != ScopeKindNone {
		t.Errorf("without systemd: %+v, %s, %v", ref, method, err)
	}
	if _, err := os.Stat(asked); err == nil {
		t.Error("a manager that is not there was asked")
	}

	startedBySystemd(t, true)
	if _, _, err := AdoptIntoScope(spec); err == nil || errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), "manager-denied") {
		t.Errorf("with systemd: %v", err)
	}
}

func TestServiceAdoptionRetainsManagerAndFallbackFailures(t *testing.T) {
	startedBySystemd(t, true)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for name, body := range map[string]string{"busctl": "echo manager-denied >&2; exit 17", "systemctl": "echo /fixture"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	prior := cgroupMount
	cgroupMount = t.TempDir()
	t.Cleanup(func() { cgroupMount = prior })
	_, _, err := AdoptIntoScope(AdoptSpec{PID: 123, Scope: "fixture-service", Slice: ServicesSlice, Containment: Containment{ManagedOOMAvoid: true}})
	if err == nil || !strings.Contains(err.Error(), "manager-denied") || !strings.Contains(err.Error(), "managed OOM preference requires") {
		t.Fatalf("lost adoption failure: %v", err)
	}
}

func TestServiceAdoptionRetriesOccupiedScopeWithUniqueUnit(t *testing.T) {
	startedBySystemd(t, true)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	busctl := "#!/bin/sh\ncase \"$8\" in fixture-service.scope) echo 'Call failed: Unit fixture-service.scope was already loaded or has a fragment file.' >&2; exit 1;; esac\n"
	if err := os.WriteFile(filepath.Join(dir, "busctl"), []byte(busctl), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte("#!/bin/sh\nprintf '/fixture/%s\\n' \"$NF\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, _, err := AdoptIntoScope(AdoptSpec{PID: 4321, Scope: "fixture-service", Slice: ServicesSlice, Containment: Containment{ManagedOOMAvoid: true}})
	if err != nil {
		t.Fatalf("occupied unit should retry with a process-specific scope: %v", err)
	}
}
