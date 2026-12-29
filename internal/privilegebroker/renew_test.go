package privilegebroker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

type renewalStub struct {
	install func(root string) error
	closed  int
}

func (s *renewalStub) InstallPrivilegeBroker(_ context.Context, root string) (SetupStatus, error) {
	return SetupStatus{Available: true}, s.install(root)
}

func (s *renewalStub) Close() error { s.closed++; return nil }

func TestTheHelperIsRenewedByTheProgramItBelongsTo(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has this helper")
	}
	dir := t.TempDir()
	installed, program := filepath.Join(dir, "helper"), filepath.Join(dir, "vrooli")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	session := &renewalStub{install: func(root string) error {
		if root != dir {
			t.Errorf("installed for %q", root)
		}
		text, err := os.ReadFile(program)
		return errors.Join(err, os.WriteFile(installed, text, 0o755))
	}}
	renewal := Renewal{Program: program, Root: dir, installed: installed, Session: func(context.Context) RenewalSession { return session }}
	needed := func(want bool) {
		t.Helper()
		if got, err := renewal.Needed(); err != nil || got != want {
			t.Fatalf("needed %v, %v; want %v", got, err, want)
		}
	}
	write(program, "older vrooli")
	needed(false) // a computer without a helper doesn't get one
	write(installed, "older")
	needed(true)
	if err := renewal.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	needed(false)
	if session.closed != 1 {
		t.Errorf("closed %d times", session.closed)
	}

	write(program, "another vrooli")
	session.install = func(string) error { return nil }
	if err := renewal.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "not renewed") {
		t.Errorf("a program that did nothing: %v", err)
	}
	session.install = func(string) error { return errors.New("refused") }
	if err := renewal.Run(t.Context()); err == nil {
		t.Error("a refused password counts as done")
	}
}

// The one of 26 November can do everything asked of it, but reads an older app
// record, and says nothing about records.
func TestAHelperOfAnotherVersionIsNamed(t *testing.T) {
	for record, old := range map[int]bool{scenarioruntime.SchemaVersion: false, scenarioruntime.SchemaVersion - 1: true, 0: true} {
		status := answered(Result{Capabilities: capabilities(), AppRecord: record}, "socket")
		if status.UpgradeRequired != old || (status.Reason != "") != old || (status.Recovery != "") != old {
			t.Errorf("record %d: %+v", record, status)
		}
	}
	if status := answered(Result{Capabilities: capabilities()[1:], AppRecord: scenarioruntime.SchemaVersion}, "socket"); !status.UpgradeRequired {
		t.Errorf("one that can do less: %+v", status)
	}
}
