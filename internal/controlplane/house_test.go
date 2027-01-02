package controlplane

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.RunWithIsolatedStorage(m)) }

// home is a small computer for a test: its own files, settings, record and
// time. The vrooli command is replaced by one that writes down what was asked
// and does it to the record.
type home struct {
	t     *testing.T
	door  *Door
	store *scenarioruntime.SQLiteStore
	clock *testenv.Clock
	state string
	asked []string
	fail  map[string]error
	// silent apps start and never answer.
	silent map[string]bool
	// answers is what an engine says when it is asked, by engine. The default is
	// that it answers.
	answers map[string]string
}

func newHome(t *testing.T) *home {
	t.Helper()
	root := t.TempDir()
	h := &home{t: t, clock: testenv.NewClock(time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)), fail: map[string]error{}, silent: map[string]bool{}, answers: map[string]string{}}
	h.state = filepath.Join(root, "settings", operatorstate.StateFile)
	db := filepath.Join(root, "runtime.db")
	store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{DBPath: db, Clock: h.clock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	h.store = store
	h.door = Open(root, filepath.Join(root, "home"))
	h.door.dbPath, h.door.now = db, h.clock.Now
	h.door.state = operatorstate.New(operatorstate.Config{RepoRoot: root, Now: h.clock.Now, MayMove: func() (bool, error) { return true, nil }, StatePath: func(context.Context) (string, error) { return h.state, nil }})
	h.door.command = h.vrooli
	return h
}

func (h *home) write(path string, value any) {
	h.t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

type fields = map[string]any

// app adds an app. needs is "engine" for one it must have, "engine?" for a wish
// and "@app" for another app.
func (h *home) app(id string, service fields, needs ...string) {
	h.t.Helper()
	engines, apps := fields{}, fields{}
	for _, need := range needs {
		name, wish := strings.CutSuffix(need, "?")
		group := engines
		if other, isApp := strings.CutPrefix(name, "@"); isApp {
			name, group = other, apps
		}
		group[name] = fields{"enabled": true, "required": !wish}
	}
	metadata := fields{"name": id}
	for key, value := range service {
		metadata[key] = value
	}
	h.write(filepath.Join(h.door.root, "scenarios", id, ".vrooli", "service.json"),
		fields{"service": metadata, "dependencies": fields{"resources": engines, "scenarios": apps}})
}

func (h *home) settings(document fields) {
	whole := fields{"version": "1.4.0"}
	maps.Copy(whole, document)
	h.write(h.state, whole)
}

func (h *home) modeOf(app string) Mode {
	h.t.Helper()
	document, err := h.door.state.Load(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return document.AppMode(app)
}

func (h *home) start(app, policy string) scenarioruntime.Instance {
	h.t.Helper()
	instance, err := h.store.CreateLease(h.t.Context(), scenarioruntime.Instance{Scenario: app, Status: scenarioruntime.StatusRunning, SupervisionPolicy: policy}, time.Hour)
	if err != nil {
		h.t.Fatal(err)
	}
	return instance
}

func (h *home) healthy(instance scenarioruntime.Instance, status string) {
	h.t.Helper()
	at := h.clock.Now()
	if _, err := h.store.UpsertHealthSnapshot(h.t.Context(), scenarioruntime.HealthSnapshot{InstanceID: instance.InstanceID, Scenario: instance.Scenario, Status: status, CheckedAt: &at}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) running(app string) (scenarioruntime.Instance, bool) {
	h.t.Helper()
	instances, err := h.store.ListInstances(h.t.Context(), scenarioruntime.InstanceFilter{Scenario: app, Statuses: scenarioruntime.ActiveInstanceStatuses()})
	if err != nil {
		h.t.Fatal(err)
	}
	if len(instances) == 0 {
		return scenarioruntime.Instance{}, false
	}
	return instances[0], true
}

// vrooli stands in for the installed command.
func (h *home) vrooli(_ context.Context, args ...string) ([]byte, error) {
	line := strings.Join(args, " ")
	h.asked = append(h.asked, line)
	if err := h.fail[line]; err != nil {
		return []byte(err.Error()), err
	}
	switch {
	case len(args) == 3 && args[0] == "resource" && args[1] == "status":
		return []byte(cmp.Or(h.answers[args[2]], `{"running":true,"healthy":true,"serving":true}`)), nil
	case len(args) >= 3 && args[0] == "scenario" && args[1] == "start":
		app := args[2]
		if _, active := h.running(app); active {
			return nil, nil
		}
		policy := scenarioruntime.SupervisionPolicyManaged
		if h.modeOf(app) == operatorstate.ModeWhenNeeded {
			policy = scenarioruntime.SupervisionPolicyDemand
		}
		instance := h.start(app, policy)
		if !h.silent[app] {
			h.healthy(instance, scenarioruntime.HealthStatusHealthy)
		}
	case len(args) >= 3 && args[0] == "scenario" && args[1] == "stop":
		if instance, active := h.running(args[2]); active {
			if _, err := h.store.StopLease(h.t.Context(), instance.InstanceID, instance.Generation, "asked"); err != nil {
				h.t.Fatal(err)
			}
		}
	}
	return []byte("ok"), nil
}

func (h *home) askedFor(want ...string) {
	h.t.Helper()
	if !slices.Equal(h.asked, want) {
		h.t.Fatalf("the vrooli command was asked for %q, want %q", h.asked, want)
	}
	h.asked = nil
}

func (h *home) seen(state scenarioruntime.EngineState) {
	h.t.Helper()
	state.ObservedAt = h.clock.Now()
	if err := h.store.RecordEngineState(h.t.Context(), state); err != nil {
		h.t.Fatal(err)
	}
}

// engine copies a real engine's file under another name, so that the fixture
// is always a valid one.
func (h *home) engine(name, plain string, needs ...string) {
	h.t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "resources", "redis", "resource.json"))
	if err != nil {
		h.t.Fatal(err)
	}
	file := fields{}
	if err := json.Unmarshal(raw, &file); err != nil {
		h.t.Fatal(err)
	}
	file["name"], file["display_name"], file["plain_name"], file["dependencies"] = name, strings.ToUpper(name), plain, needs
	h.write(filepath.Join(h.door.root, "resources", name, "resource.json"), file)
}

func (h *home) engineState(id string) Engine {
	h.t.Helper()
	engines, err := h.door.Engines(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, engine := range engines {
		if engine.ID == id {
			return engine
		}
	}
	h.t.Fatalf("no engine %s in %+v", id, engines)
	return Engine{}
}

func (h *home) appState(id string) App {
	h.t.Helper()
	app, err := h.door.App(h.t.Context(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return app
}

var errRefused = errors.New("the port is taken")

func (h *home) enginePath(name string) string {
	return filepath.Join(h.door.root, "resources", name, "resource.json")
}

func (h *home) engineFile(name string) fields {
	h.t.Helper()
	raw, err := os.ReadFile(h.enginePath(name))
	if err != nil {
		h.t.Fatal(err)
	}
	file := fields{}
	if err := json.Unmarshal(raw, &file); err != nil {
		h.t.Fatal(err)
	}
	return file
}

func (h *home) writeEngine(name string, file fields) {
	h.t.Helper()
	h.write(h.enginePath(name), file)
}
