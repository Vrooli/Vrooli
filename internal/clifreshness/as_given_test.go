package clifreshness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/buildinfo"
)

func TestAComputerWithoutGoRunsTheProgramItWasGiven(t *testing.T) {
	// This computer's own Go, outside the home, isn't what is tested.
	previous := usualFolders
	t.Cleanup(func() { usualFolders = previous })
	usualFolders = func(goos, home, appData string) []string {
		return slices.DeleteFunc(previous(goos, home, appData), func(dir string) bool { return !strings.HasPrefix(dir, home) })
	}
	program := func(mode os.FileMode) func(string) error {
		return func(path string) error { return os.WriteFile(path, []byte("#!/bin/sh\nexit 1\n"), mode) }
	}
	for name, tc := range map[string]struct {
		at         string // below the home
		put        func(path string) error
		leftHere   func(local string) string // what an own build left
		emptyPath  bool
		other      error // instead of "no Go"
		git        bool
		runs, says bool
		gorootAt   string
	}{
		"no Go":                              {runs: true},
		"no Go, in a git checkout":           {git: true, runs: true, says: true},
		"no Go, but a build made here":       {leftHere: func(local string) string { return local }},
		"no Go, but the receipt of a build":  {leftHere: buildinfo.VersionedBuildReceiptPath},
		"no Go, and an empty PATH":           {emptyPath: true, runs: true},
		"Vrooli's own Go, and an empty PATH": {emptyPath: true, at: ".vrooli/bin/go", put: program(0o700)}, "no Go, but another fault": {other: errors.New("the folder can't be read")},
		"a Go that fails":                      {at: "tools/go", put: program(0o700)},
		"a Go that can't be started":           {at: "tools/go", put: program(0o600)},
		"a dead link to Go":                    {at: "tools/go", put: func(path string) error { return os.Symlink("/nowhere/go", path) }},
		"Vrooli's own Go":                      {at: ".vrooli/bin/go", put: program(0o700)},
		"Vrooli's own Go without its launcher": {at: ".vrooli/opt/go", put: func(path string) error { return os.Mkdir(path, 0o700) }},
		"a Go that GOROOT names":               {at: "sdk/go", put: func(path string) error { return os.Mkdir(path, 0o700) }, gorootAt: "sdk/go"},
		"a Go in the person's own folder":      {at: ".local/bin/go", put: program(0o600)},
	} {
		t.Run(name, func(t *testing.T) {
			calls := stubRefresh(t, "checkout", "embedded", nil)
			root, home := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
			t.Setenv("PATH", filepath.Join(home, "tools")+string(os.PathListSeparator)+filepath.Join(home, "gone"))
			t.Setenv("GOROOT", goroot(home, tc.gorootAt))
			if tc.at != "" {
				path := filepath.Join(home, tc.at)
				if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), tc.put(path)); err != nil {
					t.Fatal(err)
				}
			}
			installedProcess(calls)
			if tc.emptyPath {
				t.Setenv("PATH", "")
			}
			if tc.leftHere != nil {
				local := tc.leftHere(LocalCLIPath(root))
				if err := errors.Join(os.MkdirAll(filepath.Dir(local), 0o700), program(0o700)(local)); err != nil {
					t.Fatal(err)
				}
			}
			fault := fmt.Errorf("capture build environment: %w", &exec.Error{Name: "go", Err: exec.ErrNotFound})
			if tc.other != nil {
				fault = tc.other
			}
			if tc.git {
				if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			buildContextFn = func(context.Context, string) (buildinfo.GoBuildContext, error) {
				return buildinfo.GoBuildContext{}, fault
			}
			var stderr bytes.Buffer
			result := MaybeReexec(t.Context(), root, []string{"node", "join"}, &stderr)
			if runs := result.Disposition == RefreshContinue; runs != tc.runs {
				t.Fatalf("result = %+v, want it to run: %v", result, tc.runs)
			}
			if tc.runs && (stderr.Len() > 0) != tc.says {
				t.Errorf("said %q", stderr.String())
			}
			if calls.built != 0 || CurrentProcessVerified() {
				t.Errorf("built %d, verified %v", calls.built, CurrentProcessVerified())
			}
		})
	}
}

func goroot(home, at string) string {
	if at == "" {
		return ""
	}
	return filepath.Join(home, at)
}

func TestAComputerThatWasGivenTwoVersionsSaysSo(t *testing.T) {
	previousFolders, previousBuilt := usualFolders, builtFrom
	t.Cleanup(func() { usualFolders, builtFrom = previousFolders, previousBuilt })
	usualFolders = func(string, string, string) []string { return nil }
	home, tools := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	t.Setenv("PATH", tools)
	t.Setenv("GOROOT", "")
	for name, tc := range map[string]struct {
		together, withGo, want bool
	}{
		"both of one version":            {together: true},
		"a program of another version":   {want: true},
		"the same, but it can build one": {withGo: true},
	} {
		t.Run(name, func(t *testing.T) {
			builtFrom = func(string) (bool, error) { return tc.together, nil }
			if tc.withGo {
				if err := os.WriteFile(filepath.Join(tools, "go"), nil, 0o700); err != nil {
					t.Fatal(err)
				}
				defer os.Remove(filepath.Join(tools, "go"))
			}
			if got := GivenApart(t.TempDir()); got != tc.want {
				t.Fatalf("apart = %v, want %v", got, tc.want)
			}
		})
	}
}
