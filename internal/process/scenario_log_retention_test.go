package process

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestScenarioLogPathsPreferCurrentAndFallbackToLatestLifecycleOperation(t *testing.T) {
	home := t.TempDir()
	current, err := ScenarioLifecycleLogPath(home, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(current), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(current, []byte("current\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	retainedDir, err := LifecycleRunLogsDir(home, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(retainedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	retainedNames := []string{
		"20260101-010000.000000001-111.start.setup.log",
		"20260102-010000.000000001-111.restart.setup.log",
		"20260102-010000.000000001-111.restart.develop.log",
	}
	for _, name := range retainedNames {
		if err := os.WriteFile(filepath.Join(retainedDir, name), []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	paths, err := ScenarioLogPaths(home, "alpha", "", false, false)
	if err != nil || len(paths) != 1 || paths[0] != current {
		t.Fatalf("current lifecycle log paths = %v, %v", paths, err)
	}
	if err := os.Remove(current); err != nil {
		t.Fatal(err)
	}
	paths, err = ScenarioLogPaths(home, "alpha", "", false, false)
	want := []string{
		filepath.Join(retainedDir, retainedNames[2]),
		filepath.Join(retainedDir, retainedNames[1]),
	}
	if err != nil || len(paths) != len(want) {
		t.Fatalf("retained lifecycle log paths = %v, %v; want %v", paths, err, want)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("retained lifecycle log paths = %v, want %v", paths, want)
		}
	}
}

func TestLifecycleLogPathsReportMissingCurrentAndRetainedLogs(t *testing.T) {
	_, err := LifecycleLogPaths(t.TempDir(), "alpha")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing lifecycle logs error = %v, want os.ErrNotExist", err)
	}
}
