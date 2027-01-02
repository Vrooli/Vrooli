package controlplane

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/resources"
	resourcecontrol "github.com/vrooli/vrooli/internal/resources/control"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestResourceHealthLeavesAnUnstartedComputerAlone(t *testing.T) {
	root := t.TempDir()
	door := Open(root, filepath.Join(root, "home"))
	door.dbPath = filepath.Join(root, "new", "runtime.db")
	got, err := door.ResourceHealth(t.Context())
	if err != nil || len(got) != 0 {
		t.Fatalf("new computer returned %+v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Dir(door.dbPath)); !os.IsNotExist(err) {
		t.Fatalf("checking a new computer created a runtime path or made it inaccessible: %v", err)
	}
}

func TestResourceHealthReadsSupervisorObservations(t *testing.T) {
	h := newHome(t)
	check := func(want State) {
		t.Helper()
		results, err := h.door.ResourceHealth(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if got := results["records"].State; got != want {
			t.Fatalf("want %q, got %q", want, got)
		}
		data, err := json.Marshal(results)
		if err != nil || strings.Contains(string(data), "private diagnostic") {
			t.Fatal("health exposed a private diagnostic", err)
		}
	}
	check("")
	ok := false
	seen := scenarioruntime.EngineState{Engine: "records", Installed: true, Running: true, Healthy: &ok, Message: "private diagnostic"}
	h.seen(seen)
	check(StateTrouble)
	h.clock.Advance(time.Second)
	ok = true
	h.seen(seen)
	check(StateRunning)
	h.clock.Advance(resources.StatusStaleAfter + time.Second)
	check(StateUnknown)
}

func TestResourceHealthEvidence(t *testing.T) {
	now := time.Now()
	yes, no := true, false
	for _, tc := range []struct {
		name     string
		set      func(*scenarioruntime.EngineState)
		want     State
		degraded bool
	}{
		{"not installed", func(s *scenarioruntime.EngineState) { s.Installed = false }, StateNotInstalled, false},
		{"stopped", func(s *scenarioruntime.EngineState) { s.Running = false }, StateStopped, false},
		{"not observed", func(s *scenarioruntime.EngineState) { s.StatusCode = resourcecontrol.StatusCodeNotObserved }, StateUnknown, false},
		{"missing timestamp", func(s *scenarioruntime.EngineState) { s.ObservedAt = time.Time{} }, StateUnknown, false},
		{"future", func(s *scenarioruntime.EngineState) { s.ObservedAt = now.Add(time.Second) }, StateUnknown, false},
		{"process alone", func(s *scenarioruntime.EngineState) { s.Healthy = nil }, StateUnknown, false},
		{"serving alone", func(s *scenarioruntime.EngineState) { s.Healthy = nil; s.Serving = &yes }, StateRunning, false},
		{"serves slowly", func(s *scenarioruntime.EngineState) { s.Healthy = &no; s.Serving = &yes }, StateRunning, true},
		{"mode changed", func(s *scenarioruntime.EngineState) { s.ModeDrift = true }, StateRunning, true},
		{"serving denied", func(s *scenarioruntime.EngineState) { s.Serving = &no }, StateTrouble, false},
		{"failed driver", func(s *scenarioruntime.EngineState) { s.ProbeError = "private diagnostic" }, StateTrouble, false},
		{"failed check", func(s *scenarioruntime.EngineState) { s.StatusCode = resourcecontrol.StatusCodeTimeout }, StateTrouble, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seen := scenarioruntime.EngineState{Engine: "records", Installed: true, Running: true, Healthy: &yes, StatusCode: resourcecontrol.StatusCodeOK, ObservedAt: now}
			tc.set(&seen)
			got := resourceHealth(seen, now)
			if got.State != tc.want || got.Degraded != tc.degraded || !got.ObservedAt.Equal(seen.ObservedAt) {
				t.Fatalf("got %+v, want %s degraded=%v", got, tc.want, tc.degraded)
			}
		})
	}
}
