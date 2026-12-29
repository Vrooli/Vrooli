package coreset

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vrooli/api-core/storage"
)

// installation is a temporary root with some apps, and an operator state.
func installation(t *testing.T, manifests map[string]string, state string) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	for name, manifest := range manifests {
		dir := filepath.Join(root, "scenarios", name, ".vrooli")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "service.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if state != "" {
		resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
		if err != nil {
			t.Fatal(err)
		}
		paths, err := resolver.Resolve(storage.Options{ScenarioID: "vrooli-onboarding"})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(paths.StateDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(paths.StateDir, "operator-state.json"), []byte(state), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

var someApps = map[string]string{
	"keeper":  `{"service":{"system_required":true}}`,
	"notes":   `{"service":{"name":"notes"}}`,
	"reader":  `{"service":{"system_required":false}}`,
	"damaged": `{"service":{"system_required":true}`,
}

func TestKeptUpIsTheLockedAppsAndTheOnesAlwaysOn(t *testing.T) {
	root := installation(t, someApps, `{"version":"1.4.0","apps":{
		"Notes":{"mode":"always_on"},"reader":{"mode":"when_needed"},"old":{"mode":"put_away"},"keeper":{"mode":"put_away"}}}`)
	authority, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"keeper", "notes"}; !slices.Equal(authority.Seed, want) {
		t.Fatalf("kept up = %v, want %v", authority.Seed, want)
	}
	if want := []string{"keeper"}; !slices.Equal(authority.TrustedBase, want) {
		t.Fatalf("locked = %v, want %v", authority.TrustedBase, want)
	}
}

func TestWhatOlderSettingsKeepUpStaysUpUntilTheMove(t *testing.T) {
	root := installation(t, someApps, `{"version":"1.3.0","scenarios":{"reader":{"enabled":true}},
		"core":{"seed":["Notes"],"members":[{"kind":"scenario","name":"watcher"},{"kind":"resource","name":"records"}]}}`)
	authority, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"keeper", "notes", "watcher"}; !slices.Equal(authority.Seed, want) {
		t.Fatalf("kept up = %v, want %v", authority.Seed, want)
	}
}

func TestAnAppThatWasTurnedOffStaysOffUntilTheMove(t *testing.T) {
	installation(t, nil, `{"version":"1.3.0","core":{"seed":["kept"]},
		"scenarios":{"off":{"enabled":false},"kept":{"enabled":false},"restarted":{"enabled":false,"auto_restart":true},"on":{"enabled":true}}}`)
	choices, err := LoadChoices()
	if err != nil {
		t.Fatal(err)
	}
	for app, want := range map[string]bool{"off": true, "kept": false, "restarted": false, "on": false} {
		if got := choices.Refuses(ComponentID{Kind: MemberKindScenario, Name: app}); got != want {
			t.Errorf("refuses %s = %t, want %t", app, got, want)
		}
	}
}

func TestWhatAnOlderProgramWritesAfterTheMoveDoesNotCount(t *testing.T) {
	root := installation(t, someApps, `{"version":"1.3.0","apps":{"notes":{"mode":"always_on"}},
		"core":{"seed":["reader"]},"scenarios":{"notes":{"enabled":false}}}`)
	authority, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"keeper", "notes"}; !slices.Equal(authority.Seed, want) {
		t.Fatalf("kept up = %v, want %v", authority.Seed, want)
	}
}

func TestLockedAppsAreKeptUpBeforeAnyoneChoseAnything(t *testing.T) {
	root := installation(t, someApps, "")
	authority, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"keeper"}; !slices.Equal(authority.Seed, want) || !slices.Equal(authority.TrustedBase, want) {
		t.Fatalf("a new computer keeps up %+v, want only %v", authority, want)
	}
}

func TestDamagedOperatorStateIsAnErrorNotAnEmptySet(t *testing.T) {
	root := installation(t, someApps, `{"scenarios":`)
	if authority, err := Load(root); err == nil {
		t.Fatalf("a damaged state read as %+v", authority)
	}
}

func TestChoicesRefuseWhatAPersonTurnedOff(t *testing.T) {
	installation(t, nil, `{"version":"1.4.0","apps":{"old":{"mode":"put_away"},"notes":{"mode":"always_on"}},
		"resources":{"music":{"enabled":false},"records":{"enabled":true},"unset":{}}}`)
	choices, err := LoadChoices()
	if err != nil {
		t.Fatal(err)
	}
	for member, want := range map[ComponentID]bool{
		{Kind: MemberKindScenario, Name: "old"}:     true,
		{Kind: MemberKindScenario, Name: "notes"}:   false,
		{Kind: MemberKindScenario, Name: "unknown"}: false,
		{Kind: MemberKindResource, Name: "music"}:   true,
		{Kind: MemberKindResource, Name: "records"}: false,
		{Kind: MemberKindResource, Name: "unset"}:   false,
	} {
		if got := choices.Refuses(member); got != want {
			t.Errorf("refuses %+v = %t, want %t", member, got, want)
		}
	}
}

func TestRestoredFirstIsWhatSaysSoAndEveryLockedApp(t *testing.T) {
	root := installation(t, map[string]string{
		"keeper": `{"service":{"system_required":true}}`,
		"door":   `{"service":{"restore_first":true}}`,
		"notes":  `{"service":{"name":"notes"}}`,
	}, `{"apps":{"notes":{"mode":"always_on"}}}`)
	dir := filepath.Join(root, "resources", "tunnel")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resource.json"), []byte(`{"restore_first":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	facts, err := declaredIn(root)
	if err != nil {
		t.Fatal(err)
	}
	for member, want := range map[ComponentID]bool{
		{Kind: MemberKindScenario, Name: "keeper"}: true,
		{Kind: MemberKindScenario, Name: "door"}:   true,
		{Kind: MemberKindScenario, Name: "notes"}:  false, // always on is not first
		{Kind: MemberKindResource, Name: "tunnel"}: true,
		{Kind: MemberKindScenario, Name: "tunnel"}: false,
	} {
		if facts.first[member] != want {
			t.Errorf("restored first %+v = %t, want %t", member, !want, want)
		}
	}
	if !slices.Equal(facts.locked, []string{"keeper"}) {
		t.Errorf("locked = %v; restoring first must not lock an app", facts.locked)
	}
}
