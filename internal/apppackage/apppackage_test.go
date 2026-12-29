package apppackage

import (
	"debug/buildinfo"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/platform-go/managedservice"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/scenario"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const manifest = `{"service":{"name":"tide-notes","version":"1.2.0"},
"components":{"api":{"role":"api","build":{"kind":"go_module","dir":"api"},"run":{"argv":["{{bin.api}}"],"cwd":"api"}}}}`

func sourceApp(t *testing.T, manifest string) (string, scenario.Scenario) {
	t.Helper()
	return sourceAppNamed(t, "tide-notes", manifest)
}

func sourceAppNamed(t *testing.T, id, manifest string) (string, scenario.Scenario) {
	t.Helper()
	root := t.TempDir()
	testkitgo.WriteRepoContract(t, root, "scenarios")
	app := filepath.Join(root, "scenarios", id)
	write(t, filepath.Join(app, ".vrooli", "service.json"), manifest)
	write(t, filepath.Join(app, "api", "go.mod"), "module tide-notes-api\n\ngo 1.24\n")
	write(t, filepath.Join(app, "api", "main.go"), "package main\n\nfunc main() {}\n")
	write(t, filepath.Join(app, "config", "words.json"), "{}")
	// None of these is part of a release.
	write(t, filepath.Join(app, "data", "live.db"), "somebody's notes")
	write(t, filepath.Join(app, ".env"), "SECRET=1")
	write(t, filepath.Join(app, "config", "gen.go"), "package config\n")
	item, err := scenario.LoadFrom(root, "", id, scenario.SandboxEnv{})
	if err != nil {
		t.Fatal(err)
	}
	return root, item
}

func TestBuildCarriesProgramsAndNothingPrivate(t *testing.T) {
	root, app := sourceApp(t, manifest)
	stage := filepath.Join(t.TempDir(), "stage")
	request := Request{Root: root, App: app, Stage: stage, Publisher: component.VrooliPublisher, License: "MIT", ReleasedAt: time.Date(2026, 12, 24, 1, 2, 3, 4, time.UTC)}
	entry, err := Build(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Kind != component.KindApp || entry.ID != "tide-notes" || entry.Version != "1.2.0" || entry.OS != runtime.GOOS || entry.Arch != runtime.GOARCH || entry.ReleasedAt != "2026-12-24T01:02:03Z" {
		t.Fatalf("entry %+v", entry)
	}
	tree := filepath.Join(t.TempDir(), "tree")
	if err := entry.Unpack(t.Context(), filepath.Join(stage, ArchiveFile), tree); err != nil {
		t.Fatal(err)
	}
	var files []string
	if err := filepath.WalkDir(tree, func(path string, item os.DirEntry, err error) error {
		if err == nil && !item.IsDir() {
			relative, _ := filepath.Rel(tree, path)
			files = append(files, filepath.ToSlash(relative))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	program := "api/tide-notes-api"
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	if want := []string{".vrooli/app-package.json", ".vrooli/service.json", program, "config/words.json"}; !slices.Equal(files, want) {
		t.Fatalf("package holds %v, want %v", files, want)
	}
	if left, err := os.ReadDir(stage); err != nil || len(left) != 2 {
		t.Fatalf("the stage holds more than the package and its entry: %v %v", left, err)
	}
	if _, err := Build(t.Context(), request); err == nil {
		t.Fatal("a stage in use was written over")
	}
}

// An added app cannot build what it installs on other computers.
func TestBuildCarriesTheProgramsForOtherComputers(t *testing.T) {
	tried := 0
	for _, program := range managedservice.All() {
		if program.Carried == "" {
			continue
		}
		tried++
		root, app := sourceAppNamed(t, program.Scenario, strings.NewReplacer("tide-notes", program.Scenario, `{"api":`, `{"`+program.Component+`":`).Replace(manifest))
		request := Request{Root: root, App: app, Stage: filepath.Join(t.TempDir(), "stage"), Publisher: component.VrooliPublisher, License: "MIT", ReleasedAt: time.Now()}
		if _, err := Build(t.Context(), request); err == nil || !strings.Contains(err.Error(), program.Label) {
			t.Fatalf("a package without the %s: %v", program.Label, err)
		}
		write(t, filepath.Join(app.Path, "api", filepath.FromSlash(program.Package), "main.go"), "package main\n\nfunc main() {}\n")
		request.Stage = filepath.Join(t.TempDir(), "stage")
		entry, err := Build(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		tree := filepath.Join(t.TempDir(), "tree")
		if err := entry.Unpack(t.Context(), filepath.Join(request.Stage, ArchiveFile), tree); err != nil {
			t.Fatal(err)
		}
		built := map[string]string{}
		for _, target := range program.Targets {
			info, err := buildinfo.ReadFile(filepath.Join(tree, filepath.FromSlash(program.CarriedAt(target))))
			if err != nil {
				t.Fatalf("%s: %v", target, err)
			}
			for _, setting := range info.Settings {
				built[setting.Key] = setting.Value
			}
			if got := built["GOOS"] + "/" + built["GOARCH"]; got != target {
				t.Errorf("the program for %s is made for %s", target, got)
			}
		}
	}
	if tried == 0 {
		t.Skip("no app installs a program on other computers")
	}
}

func TestBuildRefusesAnAppThatCouldNotRunFromAPackage(t *testing.T) {
	for name, tc := range map[string]struct{ from, to, says string }{
		"setup steps":            {`"components"`, `"lifecycle":{"setup":{"steps":[{"name":"x","run":"true"}]}},"components"`, "setup steps"},
		"data in its own folder": {`"cwd":"api"`, `"cwd":"api","data_dirs":["data"]`, "an update would lose"},
		"another kind of build":  {`"kind":"go_module"`, `"kind":"python"`, "cannot be packaged yet"},
		"another program":        {`"{{bin.api}}"`, `"bash"`, "not started from its own program"},
	} {
		root, app := sourceApp(t, strings.Replace(manifest, tc.from, tc.to, 1))
		_, err := Build(t.Context(), Request{Root: root, App: app, Stage: filepath.Join(t.TempDir(), "stage"), Publisher: "Vrooli", License: "MIT", ReleasedAt: time.Now()})
		if err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBuildRefusesLinks(t *testing.T) {
	root, app := sourceApp(t, manifest)
	if err := os.Symlink("/etc/hostname", filepath.Join(app.Path, "config", "link")); err != nil {
		t.Skip(err)
	}
	if _, err := Build(t.Context(), Request{Root: root, App: app, Stage: filepath.Join(t.TempDir(), "stage"), Publisher: "Vrooli", License: "MIT", ReleasedAt: time.Now()}); err == nil {
		t.Fatal("a link went into a package")
	}
}

// stages are finished packages to try for real, with the command to try them:
//
//	VROOLI_START_CHECK_BINARY=<vrooli> VROOLI_START_CHECK_GOOD=<stage> VROOLI_START_CHECK_BAD=<stage> go test -run StartCheckWithRealApps ./internal/apppackage
func TestStartCheckWithRealApps(t *testing.T) {
	binary := os.Getenv("VROOLI_START_CHECK_BINARY")
	if binary == "" {
		t.Skip("set VROOLI_START_CHECK_BINARY and the stages to start real apps")
	}
	root := testkitgo.ProjectRoot(t)
	for name, want := range map[string]bool{"VROOLI_START_CHECK_GOOD": true, "VROOLI_START_CHECK_BAD": false} {
		from := os.Getenv(name)
		if from == "" {
			continue
		}
		stage := t.TempDir()
		for _, file := range []string{ArchiveFile, EntryFile} {
			if err := copyFile(filepath.Join(from, file), filepath.Join(stage, file)); err != nil {
				t.Fatal(err)
			}
		}
		var entry component.Entry
		raw, err := os.ReadFile(filepath.Join(stage, EntryFile))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &entry); err != nil {
			t.Fatal(err)
		}
		app, err := scenario.LoadFrom(root, "", entry.ID, scenario.SandboxEnv{})
		if err != nil {
			t.Fatal(err)
		}
		result, err := CheckStart(t.Context(), StartRequest{Root: root, Binary: binary, App: app, Stage: stage, Entry: entry})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s started=%t %s", entry.ID, result.Started, result.Reason)
		if result.Started != want || (component.RequireStarted(stage, entry) == nil) != want {
			t.Errorf("%s started=%t, want %t: %s", entry.ID, result.Started, want, result.Reason)
		}
	}
}

func TestAnAppThatIsTriedReachesNothingOfThisComputer(t *testing.T) {
	home, root := filepath.Join(t.TempDir(), "home"), filepath.Join(t.TempDir(), "root")
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", "/of/this/computer")
	t.Setenv("VROOLI_API_PORT", "8092")
	got := map[string]string{}
	testkitgo.WriteRepoContract(t, root, "scenarios")
	private, err := PrivateEnv(home, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range private {
		name, value, _ := strings.Cut(entry, "=")
		got[name] = value
	}
	for _, name := range []string{"HOME", "USERPROFILE", "VROOLI_HOME", "VROOLI_RESOURCE_STORAGE_ROOT", "VROOLI_RESOURCE_ARTIFACT_DIR", "VROOLI_AUTH_SOCKET"} {
		if inner, err := filepath.Rel(home, got[name]); err != nil || !filepath.IsLocal(inner) {
			t.Errorf("%s = %q is not in the private home", name, got[name])
		}
	}
	if got["VROOLI_API_PORT"] != "9" || got["VROOLI_CREDENTIAL_BACKEND"] != "encrypted-file" || got["VROOLI_RUNTIME_SUPERVISOR"] != "off" {
		t.Errorf("it can reach this computer's Vrooli: %v", got)
	}
}

func TestStartCheckSaysWhatAnAppNeedsBesideIt(t *testing.T) {
	root, app := sourceApp(t, strings.Replace(manifest, `"components"`, `"dependencies":{"resources":{"postgres":{"required":true,"startup_policy":"must_start"},"ollama":{"startup_policy":"try_start"}}},"components"`, 1))
	stage := t.TempDir()
	entry := component.Entry{SHA256: strings.Repeat("a", 64)}
	result, err := CheckStart(t.Context(), StartRequest{Root: root, Binary: filepath.Join(stage, "never-run"), App: app, Stage: stage, Entry: entry})
	if err != nil {
		t.Fatal(err)
	}
	if result.Started || !strings.Contains(result.Reason, "needs postgres beside it") {
		t.Fatalf("result %+v", result)
	}
	if err := component.RequireStarted(stage, entry); err == nil || !strings.Contains(err.Error(), "postgres") {
		t.Fatalf("the app may be offered: %v", err)
	}
}
