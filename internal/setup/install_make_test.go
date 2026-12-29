package setup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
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
	check := firstEventIndex(events, "check-source")
	if check <= firstEventIndex(events, "build") || installStart <= check {
		t.Fatalf("install must verify the staged CLI before publication: %v", events)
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
	check := firstEventIndex(events, "check-source")
	prepare := firstEventIndex(events, "prepare-bundle:")
	rebaseline := firstEventIndex(events, "rebaseline:")
	if resumeStatus < 0 || build <= resumeStatus || check <= build || prepare <= check || rebaseline <= prepare {
		t.Fatalf("rebaseline must check recovery before building and prepare the fresh bundle before transition: %v", events)
	}
	if !strings.HasPrefix(events[rebaseline], "rebaseline:"+f.snapshotRoot+string(filepath.Separator)+"rebaseline-bundle.") || !strings.HasSuffix(events[rebaseline], "/vrooli") {
		t.Fatalf("rebaseline candidate is not in the runtime-owned prepared bundle location: %v", events)
	}
}

func TestMakeReviewedRebaseline(t *testing.T) {
	for _, tc := range []struct{ target, fail string }{
		{"rebaseline-check", ""}, {"rebaseline", ""}, {"rebaseline-dry-run", ""}, {"rebaseline-dry-run", "snapshot"},
		{"rebaseline-check", "retained"}, {"rebaseline", "retained"},
		{"rebaseline-check", "copy"}, {"rebaseline-dry-run", "retained"},
		{"rebaseline", "snapshot"}, {"rebaseline", "verifier"},
	} {
		t.Run(tc.target+"/"+tc.fail, func(t *testing.T) {
			f := newInstallMakeFixture(t)
			_, output, err := f.run("rebaseline-prepare", "")
			if err != nil {
				t.Fatalf("prepare: %v\n%s", err, output)
			}
			_, pin, found := strings.Cut(strings.TrimSpace(output), "VROOLI_REVIEWED_BUNDLE=")
			if !found || len(pin) != 64 {
				t.Fatalf("missing candidate digest in %q", output)
			}
			if err := os.Remove(filepath.Join(f.root, "events")); err != nil {
				t.Fatal(err)
			}
			t.Setenv("VROOLI_REVIEWED_BUNDLE", pin)
			events, output, err := f.run(tc.target, tc.fail)
			if containsEvent(events, "build") || containsEvent(events, "check-source") {
				t.Fatalf("rebuilt instead of using the selected candidate: %v", events)
			}
			if tc.fail != "" {
				if err == nil || containsEvent(events, "rebaseline:") || containsEvent(events, "plan:") || containsEvent(events, "preflight") || !containsEvent(events, "reject:"+tc.fail) {
					t.Fatalf("expected refusal at %s: %v %v\n%s", tc.fail, events, err, output)
				}
				return
			}
			if err != nil {
				t.Fatalf("select bundle: %v %v\n%s", events, err, output)
			}
			want := "verifier verify:retained prepare-bundle verify:copy preflight"
			if tc.target == "rebaseline" || tc.target == "rebaseline-dry-run" {
				want = "verifier resume-status verify:retained prepare-bundle verify:snapshot rebaseline"
				if tc.target == "rebaseline-dry-run" {
					want = strings.TrimSuffix(want, "rebaseline") + "plan"
				}
			}
			for i, event := range events {
				if strings.HasPrefix(event, "prepare-bundle:") || strings.HasPrefix(event, "plan:") || strings.HasPrefix(event, "rebaseline:") {
					events[i], _, _ = strings.Cut(event, ":")
				}
			}
			if got := strings.Join(events, " "); got != want {
				t.Fatalf("wanted %q, got %q", want, got)
			}
			f.assertNoSourcePointer(t)
		})
	}
}

func TestMakeReviewedBundleSelectionFailsClosed(t *testing.T) {
	for _, target := range []string{"rebaseline-check", "rebaseline", "rebaseline-dry-run"} {
		for _, pin := range []string{"", "../escape", strings.Repeat("c", 63), strings.Repeat("G", 64), strings.Repeat("a", 64)} {
			t.Run(target+"/"+pin, func(t *testing.T) {
				t.Setenv("VROOLI_REVIEWED_BUNDLE", pin)
				if pin == strings.Repeat("a", 64) {
					t.Setenv("VROOLI_EXPECTED_SOURCE", "")
				}
				f := newInstallMakeFixture(t)
				events, output, err := f.run(target, "")
				if err == nil || !strings.Contains(output, "VROOLI_REVIEWED_BUNDLE") || containsEvent(events, "build") || containsEvent(events, "verifier") {
					t.Fatalf("invalid selection reached a build: %v %v\n%s", events, err, output)
				}
			})
		}
	}
}

func TestMakeRejectsStaleCheckoutBuild(t *testing.T) {
	for _, target := range []string{"install", "rebaseline"} {
		t.Run(target, func(t *testing.T) {
			f := newInstallMakeFixture(t)
			events, output, err := f.run(target, "stale-source")
			if err == nil || countEvents(events, "build") != 2 || events[len(events)-1] != "check-source" {
				t.Fatalf("must stop at the failed source check: %v\n%s", events, output)
			}
			f.assertNoSourcePointer(t)
		})
	}
}

func TestMakeRebaselineChecksTheRequestedSourceBeforeCapturingABundle(t *testing.T) {
	for _, pin := range []string{strings.Repeat("c", 64), "", "one argument"} {
		t.Run("pin="+pin, func(t *testing.T) {
			t.Setenv("VROOLI_EXPECTED_SOURCE", pin)
			f := newInstallMakeFixture(t)
			events, output, err := f.run("rebaseline", "wrong-candidate")
			if err == nil || countEvents(events, "build") != 1 || events[len(events)-1] != "pin:"+pin {
				t.Fatalf("expected rejection before bundle preparation: %v\n%s", events, output)
			}
			f.assertNoSourcePointer(t)
		})
	}
}

func TestMakeInstallQualificationFailureDoesNotInstallOrPublishSourceRoot(t *testing.T) {
	for _, failure := range []string{"root-build", "root-vet", "module-build", "module-vet", "builder", "project-build"} {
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
	f := installMakeFixture{root: filepath.Join(t.TempDir(), "operator checkout")}
	t.Cleanup(func() {
		if snapshots, err := os.ReadDir(f.snapshotRoot); err != nil || len(snapshots) != 0 {
			t.Errorf("temporary snapshots after make: %v, %v", snapshots, err)
		}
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
	write(filepath.Join(f.root, "supervisory-module/go.mod"), "module example.test/supervisory\n", 0o600)
	write(filepath.Join(f.bin, "checkout-builder"), `#!/bin/sh
set -eu
if [ "$TEST_FAILURE" = inherited-root ]; then
  [ "$VROOLI_SOURCE_ROOT" = "$PWD" ] && [ "$VROOLI_ROOT" = "$PWD" ] || { echo "foreign source root" >&2; exit 97; }
fi
[ "$1" = build ] || { echo "unexpected CLI invocation: $*" >&2; exit 90; }
[ "$VROOLI_LOCAL_REFRESH" = 0 ] || { echo "build could delegate to installed CLI" >&2; exit 98; }
printf 'build\n' >> "$TEST_EVENTS"
stage="$VROOLI_BUILD_DIR"
case "$stage" in /*) ;; *) echo "build needs an absolute output for compiler snapshots" >&2; exit 95;; esac
mkdir -p "$stage"
cat > "$stage"/vrooli <<'SCRIPT'
#!/bin/sh
set -eu
if [ "$#" = 3 ] && [ "$1 $2" = "version --check-source" ] && [ "$TEST_FAILURE" = wrong-candidate ]; then
  printf 'pin:%s\n' "$3" >> "$TEST_EVENTS"
  exit 3
fi
if [ "$*" = "version --check-source" ]; then
  [ "$VROOLI_LOCAL_REFRESH" = 0 ] || { echo "candidate can refresh away from private build" >&2; exit 96; }
  [ ! -e "$(dirname "$0")/.vrooli-builder" ] || exit 98
  printf 'check-source\n' >> "$TEST_EVENTS"
  case "$TEST_FAILURE" in
    stale-source) exit 3 ;;
    drift-once) case "$0" in */build-1/vrooli) exit 3 ;; esac ;;
    check-error) exit 1 ;;
  esac
  exit 0
fi
if [ "$*" = "runtime update preflight" ]; then
  [ "$VROOLI_LOCAL_REFRESH" = 0 ] || exit 95
  printf 'preflight\n' >> "$TEST_EVENTS"
  exit 0
fi
[ "$0" = "$4" ] || { echo "the new vrooli does not lead its own install" >&2; exit 97; }
if [ "${5-}" = --dry-run ]; then
  printf 'plan:%s\n' "$4" >> "$TEST_EVENTS"
  [ "$TEST_FAILURE" != admission ]
  exit
fi
printf 'rebaseline:%s\n' "$4" >> "$TEST_EVENTS"
SCRIPT
chmod +x "$stage"/vrooli
[ "$TEST_FAILURE" != project-build ] || exit 96
cp "$(command -v atomic-install)" "$stage"/vrooli-atomic-install
`, 0o700)
	write(filepath.Join(f.bin, "atomic-install"), `#!/bin/sh
set -eu
case "$1" in
  --check-project-bundle)
    [ -x "$2/vrooli" ] || exit 94
    printf 'qualify-project:%s\n' "$2" >> "$TEST_EVENTS"
    [ "$TEST_FAILURE" != admission ]
    ;;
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
    if [ "$TEST_FAILURE" = pending ]; then echo pending; else echo none; fi
    ;;
  --snapshot-root) printf '%s\n' "$TEST_SNAPSHOT_ROOT" ;;
  --retain-reviewed-bundle)
    pin=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
    mkdir -p "$3/$pin"
    cp "$2/vrooli" "$2/vrooli-atomic-install" "$3/$pin/"
    echo "VROOLI_REVIEWED_BUNDLE=$pin"
    ;;
  --prepare-bundle)
    if [ -n "${VROOLI_REVIEWED_BUNDLE:-}" ]; then
      [ "$(basename "$0")" = verifier ] || exit 91
    fi
    [ -x "$2/vrooli" ] || exit 94
    printf 'prepare-bundle:%s\n' "$3" >> "$TEST_EVENTS"
    mkdir -p "$3"
    : > "$3/SHA256SUMS"
    cp "$2/vrooli" "$2/vrooli-atomic-install" "$3/"
    ;;
  --verify-bundle)
    [ -x "$2/vrooli" ] || exit 90
    case "$2" in
      */reviewed/"$3") step=retained ;;
      */.rebaseline.*/reviewed) step=copy ;;
      "$TEST_SNAPSHOT_ROOT"/*) step=snapshot ;;
      *) exit 98 ;;
    esac
    if [ -n "${VROOLI_REVIEWED_BUNDLE:-}" ]; then
      [ "$(basename "$0")" = verifier ] && [ "$3" = "$VROOLI_REVIEWED_BUNDLE" ] || exit 91
    fi
    printf 'verify:%s\n' "$step" >> "$TEST_EVENTS"
    if [ "$TEST_FAILURE" = "$step" ]; then printf 'reject:%s\n' "$step" >> "$TEST_EVENTS"; exit 93; fi
    ;;
  *) echo "unexpected atomic-install invocation: $*" >&2; exit 91 ;;
esac
`, 0o700)
	write(filepath.Join(f.bin, "go"), `#!/bin/sh
set -eu
case "$1" in
build|vet)
  if [ "$1" = build ] && [ "$2" = -o ] && [ "${4:-}" = ./cmd/vrooli ] && [ "$#" = 4 ]; then
    [ "$TEST_FAILURE" != builder ] || exit 90
    cp "$(dirname "$0")/checkout-builder" "$3"
    exit 0
  fi
  if [ "$1" = build ] && [ "$2" = -o ] && [ "${4:-}" = ./cmd/vrooli-atomic-install ]; then
    printf 'verifier\n' >> "$TEST_EVENTS"
    if [ "$TEST_FAILURE" = verifier ]; then printf 'reject:verifier\n' >> "$TEST_EVENTS"; exit 93; fi
    cp "$(dirname "$0")/atomic-install" "$3"
    exit 0
  fi
  location=root
  case "$PWD" in */supervisory-module) location=module;; esac
  printf 'qualify:%s:%s\n' "$location" "$1" >> "$TEST_EVENTS"
  if [ "$TEST_FAILURE" = multi-failure ]; then
    case "$location-$1" in root-vet|module-build) exit 92;; esac
  fi
  if [ "$TEST_FAILURE" = full-gate ] && [ "$location" = module ] && [ "${GOOS-}" = darwin ]; then exit 92; fi
  [ "$TEST_FAILURE" != "$location-$1" ]
  ;;
test)
  printf 'test:%s\n' "$*" >> "$TEST_EVENTS"
  case "$PWD" in */supervisory-module) exit 0;; esac
  [ "$TEST_FAILURE" != full-gate ]
  ;;
run)
  if [ "$2" = ./cmd/vrooli-atomic-install ]; then
    printf 'recover:%s:%s\n' "$3" "$4" >> "$TEST_EVENTS"
    exit 0
  fi
  if [ "$2" = ./cmd/vrooli ] && [ "$3" = runtime ] && [ "$4" = update ] && [ "$5" = resume ]; then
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
		"INSTALL_DIR="+f.installDir, "SOURCE_ROOT_POINTER="+f.sourcePointer)
	cmd.Dir = f.root
	cmd.Env = append(os.Environ(), "HOME="+f.home, "PATH="+f.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"TEST_EVENTS="+filepath.Join(f.root, "events"), "TEST_FAILURE="+failure, "TEST_SNAPSHOT_ROOT="+f.snapshotRoot, "VROOLI_LOCAL_REFRESH=1", "MAKEFLAGS=", "MFLAGS=")
	if failure == "inherited-root" {
		cmd.Args = append(cmd.Args, "VROOLI_ROOT=/other", "VROOLI_SOURCE_ROOT=/other")
		cmd.Env = append(cmd.Env, "VROOLI_ROOT=/foreign", "VROOLI_SOURCE_ROOT=/foreign")
	}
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

func TestMakeDryRunsStopBeforePublication(t *testing.T) {
	for _, tc := range []struct{ target, final string }{{"install-dry-run", "qualify-project:"}, {"rebaseline-dry-run", "plan:"}} {
		for _, failure := range []string{"", "stale-source", "admission", "pending"} {
			if failure == "pending" && tc.target == "install-dry-run" {
				continue
			}
			t.Run(tc.target+"/"+failure, func(t *testing.T) {
				f := newInstallMakeFixture(t)
				events, out, err := f.run(tc.target, failure)
				if (err != nil) != (failure != "") || containsEvent(events, "install-bundle:") || containsEvent(events, "rebaseline:") || slices.Contains(events, "resume") {
					t.Fatalf("unsafe or unexpected result: %v %v %s", err, events, out)
				}
				if failure == "pending" {
					if !slices.Equal(events, []string{"verifier", "resume-status"}) {
						t.Fatal(events)
					}
				} else if !containsEvent(events, "check-source") || containsEvent(events, tc.final) != (failure != "stale-source") {
					t.Fatal(events)
				}
				f.assertNoSourcePointer(t)
			})
		}
	}
}

func TestMakeRebuildsOnlyForSourceDrift(t *testing.T) {
	for _, target := range []string{"install-dry-run", "rebaseline-dry-run", "rebaseline-prepare"} {
		t.Run(target, func(t *testing.T) {
			f := newInstallMakeFixture(t)
			events, out, err := f.run(target, "drift-once")
			if err != nil || countEvents(events, "build") != 2 || countEvents(events, "check-source") != 2 {
				t.Fatalf("failed to recover from source drift: %v %v %s", err, events, out)
			}
			f.assertNoSourcePointer(t)
		})
	}
	f := newInstallMakeFixture(t)
	events, out, err := f.run("install-dry-run", "check-error")
	if err == nil || countEvents(events, "build") != 1 || containsEvent(events, "qualify-project:") {
		t.Fatalf("unexpected retry or qualification: %v %v %s", err, events, out)
	}
}

func TestMakeBindsBuildToInvokingCheckout(t *testing.T) {
	for _, target := range []string{"install-dry-run", "rebaseline-dry-run", "rebaseline-prepare"} {
		t.Run(target, func(t *testing.T) {
			f := newInstallMakeFixture(t)
			if events, out, err := f.run(target, "inherited-root"); err != nil || !containsEvent(events, "check-source") {
				t.Fatalf("%v %v %s", err, events, out)
			}
		})
	}
}

func TestMakeSupervisoryInventory(t *testing.T) {
	for _, tc := range []struct {
		name, contents string
		valid          bool
	}{
		{"missing", "", false},
		{"empty", "  # nothing\n\n", false},
		{"parent", "../other\n", false},
		{"root", ".\n", false},
		{"not a module", "tools\n", false},
		{"multiple fields", "supervisory-module tools\n", false},
		{"duplicate", "supervisory-module\nsupervisory-module\n", false},
		{"whitespace", "  # boot modules\r\n  supervisory-module  \r\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInstallMakeFixture(t)
			inventory := filepath.Join(f.root, "tools/supervisory-modules.txt")
			if tc.contents == "" {
				if err := os.Remove(inventory); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(inventory, []byte(tc.contents), 0600); err != nil {
				t.Fatal(err)
			}
			events, out, err := f.run("install-dry-run", "")
			if (err == nil) != tc.valid || containsEvent(events, "build") != tc.valid || tc.valid && countEvents(events, "qualify:module:vet") != 1 {
				t.Fatalf("inventory %q: %v %v %s", tc.contents, events, err, out)
			}
		})
	}
}

func TestMakeEveryFreshBundleChecksAllSupervisoryModules(t *testing.T) {
	for _, target := range []string{"install", "install-dry-run", "rebaseline", "rebaseline-dry-run", "rebaseline-prepare"} {
		t.Run(target, func(t *testing.T) {
			f := newInstallMakeFixture(t)
			events, out, err := f.run(target, "multi-failure")
			if err == nil || containsEvent(events, "build") || !containsEvent(events, "qualify:root:vet") || !containsEvent(events, "qualify:module:build") || !strings.Contains(out, "supervisory-module") {
				t.Fatalf("failed to surface both independent blockers before building: %v %v %s", err, events, out)
			}
			f.assertNoSourcePointer(t)
		})
	}
}

func TestMakeRecoveryPrecedesFreshBuildGates(t *testing.T) {
	f := newInstallMakeFixture(t)
	if err := os.Remove(filepath.Join(f.root, "tools/supervisory-modules.txt")); err != nil {
		t.Fatal(err)
	}
	// A stale shared installer must not tell us to start a fresh transition.
	stale := filepath.Join(f.root, ".vrooli", "build", "vrooli-atomic-install")
	if err := os.MkdirAll(filepath.Dir(stale), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("#!/bin/sh\necho none\n"), 0700); err != nil {
		t.Fatal(err)
	}
	events, out, err := f.run("rebaseline", "pending")
	if err != nil || !slices.Equal(events, []string{"verifier", "resume-status", "resume"}) {
		t.Fatalf("recovery must not need a new build: %v %v %s", err, events, out)
	}
}

func TestMakeFullSupervisoryGateReportsIndependentFailures(t *testing.T) {
	f := newInstallMakeFixture(t)
	for _, script := range []string{"install/bridge_node_test.sh", "scenarios/vrooli-bridge/bootstrap/bootstrap_test.sh"} {
		path := filepath.Join(f.root, script)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("exit 1\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	events, out, err := f.run("verify-supervisory", "full-gate")
	if err == nil || countEvents(events, "test:") != 2 {
		t.Fatalf("tests: %v %v %s", events, err, out)
	}
	for _, want := range []string{".:test", "supervisory-module:darwin/amd64", "install/bridge_node_test.sh", "scenarios/vrooli-bridge/bootstrap/bootstrap_test.sh"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing failure %q: %s", want, out)
		}
	}
}

func TestMakeOrdinaryRecoveryUsesCheckoutCoordinator(t *testing.T) {
	for _, action := range []string{"resume", "abort"} {
		t.Run(action, func(t *testing.T) {
			f := newInstallMakeFixture(t)
			if err := os.Remove(filepath.Join(f.root, "tools/supervisory-modules.txt")); err != nil {
				t.Fatal(err)
			}
			target := "install-" + action
			events, out, err := f.run(target, "")
			if err != nil || !slices.Equal(events, []string{"recover:--" + action + "-bundle:" + f.installDir}) {
				t.Fatalf("recovery: %v %v %s", events, err, out)
			}
			t.Setenv("VROOLI_REVIEWED_BUNDLE", strings.Repeat("f", 64))
			if _, _, err := f.run(target, ""); err == nil {
				t.Fatal("ignored a conflicting build selection")
			}
		})
	}
}
