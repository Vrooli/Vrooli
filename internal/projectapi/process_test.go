package projectapi

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

// A port held by another program is left alone for the launch to report.
func TestOnlyTheProjectAPIIsStopped(t *testing.T) {
	programs := map[int]string{
		11: "/Users/owner/vrooli/.vrooli/build/vrooli-api (deleted)",
		22: "/usr/sbin/nginx",
		44: "/Users/owner/vrooli/.vrooli-displaced-vrooli-api (deleted)",
		55: "/opt/product-vrooli-api (deleted)",
		66: "/opt/.vrooli-displaced-vrooli-api-helper (deleted)",
	}
	gone := map[int]bool{}
	host := Host{
		Listeners: func(int) []int { return []int{11, 22, 33, 44, 55, 66} },
		Program: func(pid int) (string, error) {
			if programs[pid] == "" {
				return "", errors.New("gone")
			}
			return programs[pid], nil
		},
		Stop:  func(pid int, _ bool) error { gone[pid] = true; return nil },
		Alive: func(pid int) bool { return !gone[pid] },
		Grace: time.Second,
	}
	if stopped := host.StopAll(DefaultPort); !slices.Equal(stopped, []int{11, 44}) || len(gone) != 2 {
		t.Fatalf("stopped %v, signalled %v; want only the API and the one it displaced", stopped, gone)
	}
}

func TestOnlyThisVroolisOwnOlderAPIIsOutdated(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
	if err != nil {
		t.Fatal(err)
	}
	installed, built := filepath.Join(bin, Program), Built(root)
	for _, dir := range []string{bin, filepath.Dir(built)} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(exe string) string {
		return Host{Listeners: func(int) []int { return []int{1} }, Program: func(int) (string, error) { return exe, nil }}.Outdated(DefaultPort, root, home)
	}
	if ask(built) != "" {
		t.Error("nothing is installed that could take its place")
	}
	if err := os.WriteFile(installed, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for exe, want := range map[string]bool{
		installed:                  false,
		installed + deletedProgram: true, // replaced by an install
		filepath.Join(bin, ".vrooli-displaced-vrooli-api (deleted)"): true,
		built:                                true,
		"/home/other/.vrooli/bin/vrooli-api": false, // another Vrooli on this computer
		filepath.Join(bin, "nginx"):          false,
	} {
		if got := ask(exe) == exe; got != want {
			t.Errorf("%s outdated = %v, want %v", exe, got, want)
		}
	}
}
