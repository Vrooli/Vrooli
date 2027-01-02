package clifreshness

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/testenv"
)

// freshChild makes this process the verified build that the installed CLI just
// started, with an installed CLI to step aside for when ahead is true.
func freshChild(t *testing.T, ahead bool, start func(cli string, args []string) (int, bool, error)) {
	t.Helper()
	installedProcess(stubRefresh(t, "checkout", "checkout", nil))
	t.Setenv(EnvDepth, testExecutableBuildReceipt(t, "checkout").ContextFingerprint)
	aheadOfInstall = func(context.Context, string) (string, bool) { return "/home/person/.vrooli/bin/vrooli", ahead }
	runInstalledCLI = start
	t.Cleanup(func() { runInstalledCLI = runWithoutRefresh })
}

func TestABuildAheadOfTheInstallLetsTheInstalledCLIRunTheCommand(t *testing.T) {
	command := []string{"scenario", "restart", "demo"}
	var ran []string
	freshChild(t, true, func(cli string, args []string) (int, bool, error) {
		ran = append([]string{cli}, args...)
		return 7, true, nil
	})
	result := MaybeReexec(t.Context(), t.TempDir(), command, &bytes.Buffer{})
	if result.Disposition != RefreshReexecuted || result.ExitCode != 7 {
		t.Fatalf("result = %+v, want the installed CLI's own exit code", result)
	}
	if want := append([]string{"/home/person/.vrooli/bin/vrooli"}, command...); !reflect.DeepEqual(ran, want) {
		t.Fatalf("ran %q, want %q", ran, want)
	}
}

func TestABuildThatFitsTheInstallRunsTheCommandItself(t *testing.T) {
	freshChild(t, false, func(string, []string) (int, bool, error) {
		t.Fatal("nothing to step aside for")
		return 0, false, nil
	})
	if result := MaybeReexec(t.Context(), t.TempDir(), []string{"scenario", "restart", "demo"}, &bytes.Buffer{}); result.Disposition != RefreshContinue {
		t.Fatalf("result = %+v", result)
	}
}

func TestACommandIsBlockedWhenTheInstalledCLIDoesNotStart(t *testing.T) {
	freshChild(t, true, func(string, []string) (int, bool, error) { return 0, false, errors.New("not executable") })
	if result := MaybeReexec(t.Context(), t.TempDir(), []string{"scenario", "restart", "demo"}, &bytes.Buffer{}); result.Disposition != RefreshBlocked || result.Failure != FailureLaunchFailed {
		t.Fatalf("result = %+v", result)
	}
}

func TestABuildStepsAsideWhileTheRecordOrTheSettingsAreOlder(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	registry, err := scenarioruntime.DefaultDBPath(home)
	if err != nil {
		t.Fatal(err)
	}
	store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{DBPath: registry})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(bin, "vrooli")
	if runtime.GOOS == "windows" {
		cli += ".exe"
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	testenv.StampSQLiteUserVersion(t, registry, scenarioruntime.SchemaVersion-1)
	if got, ahead := installedCLIToStepAsideFor(t.Context(), root); ahead {
		t.Fatalf("stepped aside for %q, but nothing is installed", got)
	}
	if err := os.WriteFile(cli, []byte("installed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ahead := installedCLIToStepAsideFor(t.Context(), root); !ahead || got != cli {
		t.Fatalf("got %q, %v, want %q", got, ahead, cli)
	}
	testenv.StampSQLiteUserVersion(t, registry, scenarioruntime.SchemaVersion)
	if got, ahead := installedCLIToStepAsideFor(t.Context(), root); ahead {
		t.Fatalf("stepped aside for %q, but the registry is current", got)
	}

	settings, err := operatorstate.New(operatorstate.Config{RepoRoot: root}).Path(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	for document, want := range map[string]bool{
		`{"version":"1.3.0","core":{"seed":["notes"]}}`:           true,
		`{"version":"1.4.0","apps":{}}`:                           false,
		`{"version":"1.3.0","apps":{},"core":{"seed":["notes"]}}`: false,
		`{"version":`: false, // the command itself says what is wrong
	} {
		if err := os.WriteFile(settings, []byte(document), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ahead := installedCLIToStepAsideFor(t.Context(), root); ahead != want {
			t.Errorf("settings %s: stepped aside %v, want %v", document, ahead, want)
		}
	}
}

func TestTheInstalledProgramMovesTheSettingsItself(t *testing.T) {
	for line, want := range map[string]bool{
		"scenario mode --move-over --dry-run":     true,
		"scenario mode --move-over --plan abc123": true,
		"scenario mode --move-over --undo":        true,
		"scenario mode notes put_away":            false,
		"scenario start notes":                    false,
	} {
		if got := skipForCommand(strings.Fields(line)); got != want {
			t.Errorf("%s runs without a refresh: %v, want %v", line, got, want)
		}
	}
}
