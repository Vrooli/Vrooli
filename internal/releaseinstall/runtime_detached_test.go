package releaseinstall

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/nodestate"
)

func TestRuntimeRefusesToSwitchWithMissingTaskRecord(t *testing.T) {
	root := t.TempDir()
	cfg, state := filepath.Join(root, "config"), filepath.Join(root, "state")
	var registered bool
	var failure error
	observed := 0
	check := func() error {
		return verifyDetachedTask(cfg, state, func(name, expected string) (platform.WindowsTaskObservation, error) {
			if name != nodestate.AgentServiceName || expected != "" {
				t.Fatal("unexpected task observation")
			}
			observed++
			return platform.WindowsTaskObservation{Registered: registered}, failure
		})
	}
	if err := check(); err != nil || observed != 0 {
		t.Fatal("a fresh account should not need access to the scheduler", err)
	}
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}
	registered = true
	if err := check(); err == nil {
		t.Fatal("switched despite a surviving native task")
	}
	registered = false
	failure = errors.New("scheduler unavailable")
	if !errors.Is(check(), failure) {
		t.Fatal("treated failed observation as proof of absence")
	}
	failure = nil
	if err := check(); err != nil {
		t.Fatal(err)
	}
	path := nodestate.WindowsTaskDefinitionPath(cfg, nodestate.AgentServiceName)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("unowned"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := check(); err == nil || observed != 3 {
		t.Fatal("unaccounted definition allowed a release switch")
	}
}
