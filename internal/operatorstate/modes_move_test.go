package operatorstate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const beforeModesDocument = `{
  "version": "1.3.0",
  "updated_at": "2026-08-01T00:00:00Z",
  "trust_posture": "personal",
  "core": {"seed": ["desk"], "trusted_base": ["desk"], "members": [{"kind": "scenario", "name": "watcher"}, {"kind": "resource", "name": "records"}]},
  "scenarios": {"notes": {"enabled": true, "auto_restart": true}, "old": {"enabled": false}},
  "resources": {"music": {"enabled": false}},
  "active_profile": "maker",
  "session": {"step": 3},
  "drafts": {"here/me": {"step_id": "apps"}},
  "completion": {"selection_digest": "sha256:a", "applied_at": "2026-08-01T00:00:00Z", "degraded_acknowledgement": {"readiness_digest": "sha256:b", "acknowledged_at": "2026-08-01T00:00:00Z"}}
}
`

func serviceBeforeModes(t *testing.T) (*Service, string) {
	t.Helper()
	service, _ := testService(t)
	path, err := service.Path(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(beforeModesDocument), 0o600); err != nil {
		t.Fatal(err)
	}
	return service, path
}

func TestMigrationKeepsIntentSeparateFromActivity(t *testing.T) {
	before := BeforeModes{Off: map[string]bool{"off": true, "off-but-running": true, "off-and-ran": true}, Restarted: map[string]bool{"restarted": true}}
	changes := PlanModes(before, []AppFacts{
		{App: "locked", Locked: true, Running: true},
		{App: "kept", KeptUp: true},
		{App: "running", Running: true, EverRan: true},
		{App: "restarted", Running: true, EverRan: true},
		{App: "first-start", Running: true},
		{App: "off"},
		{App: "off-and-ran", EverRan: true},
		{App: "off-but-running", Running: true},
		{App: "ran", EverRan: true},
		{App: "never"},
	})
	got := map[string]Mode{}
	for _, change := range changes {
		if change.Why == "" {
			t.Errorf("%s has no reason", change.App)
		}
		got[change.App] = change.Mode
	}
	want := map[string]Mode{
		"kept": ModeAlwaysOn, "running": ModeWhenNeeded, "restarted": ModeAlwaysOn, "off-but-running": ModePutAway,
		"first-start": ModeWhenNeeded, "off": ModePutAway, "off-and-ran": ModePutAway, "ran": ModeWhenNeeded,
	}
	if len(got) != len(want) {
		t.Fatalf("modes = %v, want %v", got, want)
	}
	for app, mode := range want {
		if got[app] != mode {
			t.Errorf("%s = %q, want %q", app, got[app], mode)
		}
	}
}

func TestTheMoveHappensOnceAndKeepsTheRest(t *testing.T) {
	service, path := serviceBeforeModes(t)
	ctx := context.Background()
	before, err := service.ReadBeforeModes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.KeptUp) != 2 || !before.Off["old"] || !before.Restarted["notes"] || before.Off["notes"] {
		t.Fatalf("old settings read as %+v", before)
	}
	if notice := service.MoveNotice(ctx); !strings.Contains(notice, "--move-over --dry-run") {
		t.Errorf("before the move nobody is told what is left to do: %q", notice)
	}
	document, err := service.MoveToModes(ctx, currentModeSource(t, service), []ModeChange{{App: "notes", Mode: ModeAlwaysOn, Why: "test"}, {App: "old", Mode: ModePutAway, Why: "test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if notice := service.MoveNotice(ctx); notice != "" {
		t.Errorf("after the move there is still something to do: %q", notice)
	}
	if document.AppMode("notes") != ModeAlwaysOn || document.AppMode("old") != ModePutAway {
		t.Fatalf("modes = %+v", document.Scenarios)
	}
	if document.TrustPosture != "personal" || document.Resources["music"].Enabled == nil || *document.Resources["music"].Enabled {
		t.Fatalf("the move changed other settings: %+v", document)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{`"core"`, `"auto_restart"`, `"active_profile"`, `"session"`, `"drafts"`, `"degraded_acknowledgement"`} {
		if bytes.Contains(stored, []byte(gone)) {
			t.Errorf("%s is still stored: %s", gone, stored)
		}
	}
	if _, err := service.MoveToModes(ctx, currentModeSource(t, service), nil, nil); !errors.Is(err, ErrModesMoved) {
		t.Fatalf("a second move = %v, want ErrModesMoved", err)
	}
}

func moved(t *testing.T) (*Service, string) {
	t.Helper()
	service, path := serviceBeforeModes(t)
	if _, err := service.MoveToModes(t.Context(), currentModeSource(t, service), []ModeChange{{App: "notes", Mode: ModeAlwaysOn, Why: "test"}, {App: "old", Mode: ModePutAway, Why: "test"}}, nil); err != nil {
		t.Fatal(err)
	}
	return service, path
}

// olderDocument is how programs before 1.4.0 held these settings. They read
// the whole file into it, changed one setting and wrote it back. Whole sections
// they did not know they kept, and inside `scenarios` they kept only these two.
type olderDocument struct {
	Version      string `json:"version"`
	UpdatedAt    string `json:"updated_at"`
	TrustPosture string `json:"trust_posture,omitempty"`
	Core         *struct {
		Seed        []string         `json:"seed"`
		TrustedBase []string         `json:"trusted_base"`
		Members     []map[string]any `json:"members,omitempty"`
	} `json:"core,omitempty"`
	Scenarios map[string]struct {
		Enabled     *bool `json:"enabled,omitempty"`
		AutoRestart *bool `json:"auto_restart,omitempty"`
	} `json:"scenarios,omitempty"`
	Resources map[string]struct {
		Enabled *bool `json:"enabled,omitempty"`
	} `json:"resources,omitempty"`
}

func olderProgramSaves(t *testing.T, path string, change func(*olderDocument)) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var known olderDocument
	var stored, whole map[string]json.RawMessage
	if err := errors.Join(json.Unmarshal(raw, &known), json.Unmarshal(raw, &whole)); err != nil {
		t.Fatal(err)
	}
	known.Version, known.UpdatedAt = "1.3.0", "2027-01-01T00:00:00Z"
	change(&known)
	written, err := json.Marshal(known)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(written, &stored); err != nil {
		t.Fatal(err)
	}
	for section, value := range whole {
		switch section {
		case "version", "updated_at", "trust_posture", "core", "scenarios", "resources":
		default:
			stored[section] = value
		}
	}
	if written, err = json.Marshal(stored); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, written, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAnOlderProgramSavesItsSettingAndNoModeIsLost(t *testing.T) {
	service, path := moved(t)
	ctx := t.Context()
	if _, err := service.Apply(ctx, []byte(`{"jobs":{"nightly":{"app":"notes","command":["tidy"],"schedule":{"at":"02:00"},"on":true}}}`)); err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	olderProgramSaves(t, path, func(d *olderDocument) {
		d.Resources["search"] = struct {
			Enabled *bool `json:"enabled,omitempty"`
		}{&yes}
		// It can still say how an app runs. That is not its to say any more.
		d.Scenarios = map[string]struct {
			Enabled     *bool `json:"enabled,omitempty"`
			AutoRestart *bool `json:"auto_restart,omitempty"`
		}{"notes": {Enabled: &no}}
	})
	document, err := service.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if document.AppMode("notes") != ModeAlwaysOn || document.AppMode("old") != ModePutAway || len(document.Jobs) != 1 {
		t.Fatalf("an older program lost modes or jobs: %+v %+v", document.Scenarios, document.Jobs)
	}
	if enabled := document.Resources["search"].Enabled; enabled == nil || !*enabled {
		t.Fatal("the older program's own setting was lost")
	}
	if before, err := service.ReadBeforeModes(ctx); err != nil || len(before.Off)+len(before.KeptUp) != 0 {
		t.Fatalf("settings that were moved read as older ones: %+v, %v", before, err)
	}
	if before, err := service.ReadBeforeModes(ctx); err != nil || before.Moved == nil {
		t.Fatalf("the record of the move is gone: %v", err)
	}
	if document, err = service.Apply(ctx, []byte(`{"apps":{"notes":{"mode":"when_needed"}}}`)); err != nil || document.AppMode("notes") != ModeWhenNeeded {
		t.Fatalf("a mode cannot be chosen after an older program wrote: %v", err)
	}
	if stored, _ := os.ReadFile(path); bytes.Contains(stored, []byte(`"scenarios"`)) {
		t.Fatalf("the older way of saying it is still stored: %s", stored)
	}
}

// The rules the tree ships refuse an older program that says how an app runs,
// so that it cannot report a success that changes nothing.
func TestTheRulesHaveNoPlaceForTheOlderWay(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", SchemaPath))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Closed     *bool                      `json:"additionalProperties"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Closed == nil || *schema.Closed || schema.Properties["scenarios"] != nil || schema.Properties["core"] != nil || schema.Properties["apps"] == nil {
		t.Fatalf("the rules still accept the older way")
	}
}

func TestAnUndoTakesBackOnlyTheMove(t *testing.T) {
	service, path := serviceBeforeModes(t)
	ctx := t.Context()
	if _, err := service.UndoModes(ctx, nil); !errors.Is(err, ErrModesNotMoved) {
		t.Fatalf("undo before a move = %v", err)
	}
	move := func() {
		t.Helper()
		if _, err := service.MoveToModes(ctx, currentModeSource(t, service), []ModeChange{{App: "notes", Mode: ModeAlwaysOn, Why: "test"}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	move()
	for _, patch := range []string{`{"trust_posture":"shared","resources":{"search":{"enabled":true}}}`, `{"apps":{"later":{"mode":"when_needed"}}}`} {
		if _, err := service.Apply(ctx, []byte(patch)); err != nil {
			t.Fatal(err)
		}
	}
	service.cfg.MayMove = func() (bool, error) { return false, nil }
	if _, err := service.UndoModes(ctx, nil); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("an undo by a program that is not installed = %v", err)
	}
	service.cfg.MayMove = func() (bool, error) { return true, nil }

	undone, err := service.UndoModes(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(undone.Lost) != 1 || undone.Lost[0].App != "later" || undone.Lost[0].Mode != ModeWhenNeeded {
		t.Fatalf("lost = %+v, want the mode that was chosen after the move", undone.Lost)
	}
	read := func(raw []byte) map[string]any {
		t.Helper()
		document := map[string]any{}
		if err := json.Unmarshal(raw, &document); err != nil {
			t.Fatal(err)
		}
		return document
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	now, was := read(stored), read([]byte(beforeModesDocument))
	for _, field := range []string{"version", "core", "scenarios", "active_profile", "session", "drafts", "completion"} {
		if !reflect.DeepEqual(now[field], was[field]) {
			t.Errorf("%s = %v, want %v", field, now[field], was[field])
		}
	}
	if now["apps"] != nil || now["modes_move"] != nil || now["trust_posture"] != "shared" || now["resources"].(map[string]any)["search"] == nil {
		t.Errorf("the undo took back more or less than the move: %s", stored)
	}
	if replaced, _ := os.ReadFile(undone.Aside); !bytes.Contains(replaced, []byte(`"when_needed"`)) {
		t.Fatalf("the replaced settings were not kept: %s", replaced)
	}

	move()
	if _, err := service.UndoModes(ctx, nil); err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{beforeModesFile, afterModesFile} {
		if files, _ := filepath.Glob(filepath.Join(filepath.Dir(path), pattern+".*")); len(files) != 2 {
			t.Errorf("%s: kept %v, want one file for each time", pattern, files)
		}
	}
}

// What was set up after the move is newer than what the old setup recorded.
func TestAnUndoKeepsALaterCompletion(t *testing.T) {
	service, path := moved(t)
	if _, err := service.MarkApplied(t.Context(), "sha256:later", time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.UndoModes(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(stored, []byte("sha256:later")) || bytes.Contains(stored, []byte("degraded_acknowledgement")) {
		t.Fatalf("the undo put an older completion back: %s", stored)
	}
}

func TestWhatOlderSettingsKeepUpStaysUpUntilTheMove(t *testing.T) {
	service, _ := serviceBeforeModes(t)
	document, err := service.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for app, want := range map[string]Mode{"desk": ModeAlwaysOn, "watcher": ModeAlwaysOn, "records": "", "notes": ModeAlwaysOn, "old": ModePutAway} {
		if got := document.AppMode(app); got != want {
			t.Errorf("%s = %q, want %q", app, got, want)
		}
	}
}

// Programs that are installed still read the older settings. Anything built
// ahead of them must leave the file as it is, byte for byte.
func TestOnlyTheInstalledMoveChangesOlderSettings(t *testing.T) {
	service, path := serviceBeforeModes(t)
	ctx := context.Background()
	unchanged := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, ErrOlderSettings) {
			t.Errorf("%s = %v, want ErrOlderSettings", what, err)
		}
		if stored, _ := os.ReadFile(path); string(stored) != beforeModesDocument {
			t.Fatalf("%s changed the settings: %s", what, stored)
		}
		if files, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "operator-state.*modes*")); len(files) != 0 {
			t.Errorf("%s left files behind: %v", what, files)
		}
	}
	_, err := service.Apply(ctx, []byte(`{"trust_posture":"shared"}`))
	unchanged("another write", err)
	_, err = service.Apply(ctx, []byte(`{"apps":{"notes":{"mode":"put_away"}}}`))
	unchanged("choosing a mode", err)

	service.cfg.MayMove = nil // the real rule: a test program is not installed
	_, err = service.MoveToModes(ctx, currentModeSource(t, service), []ModeChange{{App: "notes", Mode: ModeAlwaysOn, Why: "test"}}, nil)
	if !errors.Is(err, ErrNotInstalled) {
		t.Errorf("a move by a program that is not installed = %v", err)
	}
	if awaits, err := service.AwaitsInstalledMove(ctx); err != nil || !awaits {
		t.Errorf("the settings do not wait for the installed program: %v, %v", awaits, err)
	}
	unchanged("a move by a program that is not installed", ErrOlderSettings)
}

func TestAModeAPersonChoseIsNotReplacedByTheMove(t *testing.T) {
	service, _ := testService(t)
	ctx := context.Background()
	if _, err := service.Apply(ctx, []byte(`{"apps":{"notes":{"mode":"put_away"}}}`)); err != nil {
		t.Fatal(err)
	}
	document, err := service.MoveToModes(ctx, currentModeSource(t, service), []ModeChange{{App: "notes", Mode: ModeAlwaysOn, Why: "test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if document.AppMode("notes") != ModePutAway {
		t.Fatalf("notes = %q, want the chosen put_away", document.AppMode("notes"))
	}
}

func TestOnlyAModeAndAWholeJobAreStored(t *testing.T) {
	service, _ := testService(t)
	ctx := context.Background()
	for name, patch := range map[string]string{
		"an unknown mode":     `{"apps":{"notes":{"mode":"sometimes"}}}`,
		"a job with no time":  `{"jobs":{"nightly":{"app":"notes","command":["tidy"],"schedule":{},"on":true}}}`,
		"a job at 25:00":      `{"jobs":{"nightly":{"app":"notes","command":["tidy"],"schedule":{"at":"25:00"},"on":true}}}`,
		"a job with a path":   `{"jobs":{"../x":{"app":"notes","command":["tidy"],"schedule":{"at":"02:00"},"on":true}}}`,
		"a job on no command": `{"jobs":{"nightly":{"app":"notes","command":[],"schedule":{"at":"02:00"},"on":true}}}`,
	} {
		if _, err := service.Apply(ctx, []byte(patch)); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
	document, err := service.Apply(ctx, []byte(`{"jobs":{"nightly":{"title":"Tidy","app":"notes","command":["tidy"],"schedule":{"at":"02:00","days":["mon"]},"on":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if document.Jobs["nightly"].Schedule.At != "02:00" {
		t.Fatalf("job = %+v", document.Jobs["nightly"])
	}
}

func TestAnOlderProgramLeavesNewerSettingsAlone(t *testing.T) {
	for _, version := range []string{"1.5.0", "1.10.0"} { // the second is smaller as text
		t.Run(version, func(t *testing.T) { leavesSettingsAlone(t, version) })
	}
}

func leavesSettingsAlone(t *testing.T, version string) {
	t.Helper()
	service, _ := testService(t)
	ctx := context.Background()
	if _, err := service.Apply(ctx, []byte(`{"apps":{"notes":{"mode":"put_away"}}}`)); err != nil {
		t.Fatal(err)
	}
	path, err := service.Path(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	newer := strings.Replace(string(stored), `"version":"`+documentVersion+`"`, `"version":"`+version+`"`, 1)
	if newer == string(stored) {
		t.Fatalf("no version to change in %s", stored)
	}
	if err := os.WriteFile(path, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Apply(ctx, []byte(`{"trust_posture":"shared"}`)); !errors.Is(err, ErrNewerSettings) {
		t.Errorf("a write = %v, want ErrNewerSettings", err)
	}
	if after, _ := os.ReadFile(path); string(after) != newer {
		t.Errorf("the settings changed: %s", after)
	}
	// Reading goes on, so what a person chose is still followed.
	if document, err := service.Load(ctx); err != nil || document.AppMode("notes") != ModePutAway {
		t.Errorf("read = %q, %v", document.AppMode("notes"), err)
	}
}

func currentModeSource(t *testing.T, s *Service) ModeSource {
	t.Helper()
	source, err := s.ReadBeforeModes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func TestMoveChecksTheReviewedSettingsUnderLock(t *testing.T) {
	service, path := serviceBeforeModes(t)
	source := currentModeSource(t, service)
	newer := strings.Replace(beforeModesDocument, "watcher", "another", 1)
	if err := os.WriteFile(path, []byte(newer), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.MoveToModes(t.Context(), source, nil, nil); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("move over changed source: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != newer {
		t.Fatal("changed settings were replaced")
	}
}

func TestMigrationCannotDowngradeFutureSettings(t *testing.T) {
	service, path := serviceBeforeModes(t)
	future := strings.Replace(beforeModesDocument, "1.3.0", "9.2.0", 1)
	if err := os.WriteFile(path, []byte(future), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReadBeforeModes(t.Context()); !errors.Is(err, ErrNewerSettings) {
		t.Fatalf("newer settings: %v", err)
	}
}

func TestFailedModeSupervisionKeepsThePreviousSettingsAndAllowsRetry(t *testing.T) {
	service, path := serviceBeforeModes(t)
	ctx := t.Context()
	changes := []ModeChange{{App: "notes", Mode: ModeAlwaysOn, Why: "prior setting"}}
	refused := errors.New("injected registry fault")
	_, err := service.MoveToModes(ctx, currentModeSource(t, service), changes, func(Document) error { return refused })
	if !errors.Is(err, refused) {
		t.Fatalf("apply error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != beforeModesDocument {
		t.Fatalf("prior document not restored: %v", err)
	}
	moved, err := service.MoveToModes(ctx, currentModeSource(t, service), changes, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.UndoModes(ctx, func(move ModesMove) error {
		if move.Identity() != moved.ModesMove.Identity() {
			t.Fatal("undo used a different migration")
		}
		return refused
	})
	if !errors.Is(err, refused) {
		t.Fatalf("undo error = %v", err)
	}
	data, err = os.ReadFile(path)
	if err != nil || !bytes.Equal(data, before) {
		t.Fatalf("failed undo changed settings: %v", err)
	}
	if _, err = service.UndoModes(ctx, nil); err != nil {
		t.Fatal(err)
	}
}
