package setup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
)

// Execute the real make install graph with the CLI and Go tool replaced in a
// private checkout. These checks do not mutate the developer's installation.
func TestMakeInstallRunsBuildAndQualificationBeforePublishingSourceRoot(t *testing.T) {
	f := newInstallMakeFixture(t)
	events, output, err := f.run("install", "")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, output)
	}
	if !containsEvent(events, "build") {
		t.Fatalf("project build missing: %v", events)
	}
	for _, event := range []string{"qualify:root:build", "qualify:root:vet", "qualify:module:build", "qualify:module:vet"} {
		if !containsEvent(events, event) {
			t.Fatalf("qualification event %q missing: %v", event, events)
		}
	}
	installStart := firstEventIndex(events, "install-bundle:")
	if installStart < 0 {
		t.Fatalf("project bundle installer was not invoked: %v", events)
	}
	for _, event := range events[installStart:] {
		if strings.HasPrefix(event, "qualify:") || event == "build" {
			t.Fatalf("installation began before build and qualification completed: %v", events)
		}
	}
	if got, want := countEvents(events, "install-bundle:"), 1; got != want {
		t.Fatalf("project bundle install calls = %d, want %d: %v", got, want, events)
	}
	pointer, err := os.ReadFile(f.sourcePointer)
	if err != nil || strings.TrimSpace(string(pointer)) != f.root {
		t.Fatalf("source-root pointer = %q, %v; want %q", pointer, err, f.root)
	}
	if !strings.HasPrefix(events[installStart], "install-bundle:"+filepath.Join(f.root, ".vrooli", "build", ".install.")) || !strings.HasSuffix(events[installStart], ":"+f.installDir+":"+f.sourcePointer+":"+f.root) {
		t.Fatalf("bundle source/destinations are not bound to this checkout and runtime home: %v", events)
	}
}

func TestMakeInstallSurvivesSharedRootReplacement(t *testing.T) {
	f := newInstallMakeFixture(t)
	events, output, err := f.run("install", "replace-shared")
	if err != nil || countEvents(events, "install-bundle:") != 1 {
		t.Fatalf("install lost its root image during checkout refresh: %v %v\n%s", events, err, output)
	}
}

func TestMakeRebaselinePreparesACompleteBundleBeforeOperatorCommand(t *testing.T) {
	f := newInstallMakeFixture(t)
	events, output, err := f.run("rebaseline", "")
	if err != nil {
		t.Fatalf("rebaseline: %v\n%s", err, output)
	}
	resumeStatus := firstEventIndex(events, "resume-status")
	build := firstEventIndex(events, "build")
	prepare := firstEventIndex(events, "prepare-bundle:")
	rebaseline := firstEventIndex(events, "rebaseline:")
	if resumeStatus < 0 || build <= resumeStatus || prepare <= build || rebaseline <= prepare {
		t.Fatalf("rebaseline must check recovery before building and prepare the fresh bundle before transition: %v", events)
	}
	if !strings.HasPrefix(events[rebaseline], "rebaseline:"+f.snapshotRoot+string(filepath.Separator)+"rebaseline-bundle.") || !strings.HasSuffix(events[rebaseline], "/vrooli") {
		t.Fatalf("rebaseline candidate is not in the runtime-owned prepared bundle location: %v", events)
	}
}

func TestMakeInstallQualificationFailureDoesNotInstallOrPublishSourceRoot(t *testing.T) {
	for _, failure := range []string{"root-build", "root-vet", "module-build", "module-vet", "project-build"} {
		t.Run(failure, func(t *testing.T) {
			f := newInstallMakeFixture(t)
			events, output, err := f.run("install", failure)
			if err == nil {
				t.Fatalf("install accepted qualification failure: %v\n%s", events, output)
			}
			if countEvents(events, "install-bundle:") != 0 {
				t.Fatalf("failed qualification reached atomic install: %v", events)
			}
			f.assertNoSourcePointer(t)
		})
	}
}

func TestMakeInstallFailureDoesNotPublishSourceRoot(t *testing.T) {
	f := newInstallMakeFixture(t)
	events, output, err := f.run("install", "install")
	if err == nil {
		t.Fatalf("install failure injection unexpectedly succeeded: %v\n%s", events, output)
	}
	if got := countEvents(events, "install-bundle:"); got != 1 {
		t.Fatalf("failed project bundle install invocation was not observed: %v", events)
	}
	f.assertNoSourcePointer(t)
}

type installMakeFixture struct {
	root          string
	bin           string
	home          string
	installDir    string
	sourcePointer string
	snapshotRoot  string
}

func newInstallMakeFixture(t *testing.T) installMakeFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("root make installation uses POSIX shell")
	}
	if _, err := exec.LookPath("make"); err != nil {
		t.Fatal("make is required to verify installation behavior")
	}
	f := installMakeFixture{root: t.TempDir()}
	t.Cleanup(func() {
		for _, prefix := range []string{".install.", ".rebaseline."} {
			matches, _ := filepath.Glob(filepath.Join(f.root, ".vrooli", "build", prefix+"*"))
			if len(matches) > 0 {
				t.Errorf("leaked build directories: %v", matches)
			}
		}
	})
	f.bin = filepath.Join(f.root, "test-bin")
	f.home = filepath.Join(f.root, "home")
	f.installDir = filepath.Join(f.home, ".vrooli", "bin")
	f.sourcePointer = filepath.Join(f.home, ".vrooli", "source-root")
	f.snapshotRoot = filepath.Join(f.home, ".vrooli", "state", "root-rebaseline", "snapshots")
	if err := os.MkdirAll(f.home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(f.snapshotRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	repo := testkitgo.ProjectRoot(t)
	for _, path := range []string{"Makefile", "mk/toolchain.mk"} {
		body, err := os.ReadFile(filepath.Join(repo, path))
		if err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(f.root, path), string(body), 0o600)
	}
	write(filepath.Join(f.root, "tools/supervisory-modules.txt"), "supervisory-module\n", 0o600)
	if err := os.Mkdir(filepath.Join(f.root, "supervisory-module"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(f.bin, "vrooli"), `#!/bin/sh
set -eu
[ "$1" = build ] || { echo "unexpected CLI invocation: $*" >&2; exit 90; }
printf 'build\n' >> "$TEST_EVENTS"
stage="$VROOLI_BUILD_DIR"
case "$stage" in /*) ;; *) echo "build needs an absolute output for compiler snapshots" >&2; exit 95;; esac
mkdir -p "$stage"
cat > "$stage"/vrooli <<'SCRIPT'
#!/bin/sh
set -eu
printf 'rebaseline:%s\n' "$4" >> "$TEST_EVENTS"
SCRIPT
chmod +x "$stage"/vrooli
[ "$TEST_FAILURE" != project-build ] || exit 96
cat > "$stage"/vrooli-atomic-install <<'SCRIPT'
#!/bin/sh
set -eu
case "$1" in
  --install-project-bundle)
    if [ "$TEST_FAILURE" = replace-shared ]; then rm -f .vrooli/build/vrooli; fi
    [ -x "$2/vrooli" ] || { echo "missing built root: $2/vrooli" >&2; exit 94; }
    printf 'install-bundle:%s:%s:%s:%s\n' "$2" "$3" "$4" "$5" >> "$TEST_EVENTS"
    [ "$TEST_FAILURE" != install ] || exit 93
    mkdir -p "$(dirname "$4")"
    printf '%s\n' "$5" > "$4"
    ;;
  --rebaseline-status)
    printf 'resume-status\n' >> "$TEST_EVENTS"
    printf 'none\n'
    ;;
  --snapshot-root) printf '%s\n' "$TEST_SNAPSHOT_ROOT" ;;
  --prepare-bundle)
    [ -x "$2/vrooli" ] || exit 94
    printf 'prepare-bundle:%s\n' "$3" >> "$TEST_EVENTS"
    mkdir -p "$3"
    : > "$3/SHA256SUMS"
    : > "$3/vrooli"
    ;;
  *) echo "unexpected atomic-install invocation: $*" >&2; exit 91 ;;
esac
SCRIPT
chmod +x "$stage"/vrooli-atomic-install
`, 0o700)
	write(filepath.Join(f.bin, "go"), `#!/bin/sh
set -eu
case "$1" in
build|vet)
  location=root
  case "$PWD" in */supervisory-module) location=module;; esac
  printf 'qualify:%s:%s\n' "$location" "$1" >> "$TEST_EVENTS"
  [ "$TEST_FAILURE" != "$location-$1" ]
  ;;
run)
  if [ "$2" = ./cmd/vrooli-atomic-install ] && [ "$3" = --rebaseline-status ]; then
    printf 'resume-status\n' >> "$TEST_EVENTS"
    printf 'none\n'
  elif [ "$2" = ./cmd/vrooli ] && [ "$3" = runtime ] && [ "$4" = update ] && [ "$5" = resume ] && [ "$6" = --status ]; then
    printf 'resume-status\n' >> "$TEST_EVENTS"
    printf 'none\n'
  elif [ "$2" = ./cmd/vrooli ] && [ "$3" = runtime ] && [ "$4" = update ] && [ "$5" = resume ]; then
    printf 'resume\n' >> "$TEST_EVENTS"
  else
    echo "unexpected go run: $*" >&2
    exit 91
  fi
  ;;
*) echo "unexpected go invocation: $*" >&2; exit 92;;
esac
`, 0o700)
	return f
}

func (f installMakeFixture) run(target, failure string) ([]string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "make", "--no-print-directory", "-j4", target,
		"VROOLI="+filepath.Join(f.bin, "vrooli"), "INSTALL_DIR="+f.installDir, "SOURCE_ROOT_POINTER="+f.sourcePointer)
	cmd.Dir = f.root
	cmd.Env = append(os.Environ(), "HOME="+f.home, "PATH="+f.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"TEST_EVENTS="+filepath.Join(f.root, "events"), "TEST_FAILURE="+failure, "TEST_SNAPSHOT_ROOT="+f.snapshotRoot, "MAKEFLAGS=", "MFLAGS=")
	output, err := cmd.CombinedOutput()
	events, _ := os.ReadFile(filepath.Join(f.root, "events"))
	return strings.FieldsFunc(strings.TrimSpace(string(events)), func(r rune) bool { return r == '\n' }), string(output), err
}

func (f installMakeFixture) assertNoSourcePointer(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(f.sourcePointer); !os.IsNotExist(err) {
		t.Fatalf("incomplete installation published source pointer: %v", err)
	}
}

func containsEvent(events []string, want string) bool { return firstEventIndex(events, want) >= 0 }

func firstEventIndex(events []string, prefix string) int {
	for i, event := range events {
		if strings.HasPrefix(event, prefix) {
			return i
		}
	}
	return -1
}

func countEvents(events []string, prefix string) int {
	count := 0
	for _, event := range events {
		if strings.HasPrefix(event, prefix) {
			count++
		}
	}
	return count
}
