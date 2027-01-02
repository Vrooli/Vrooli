package cliinstall

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestLedgerRetiresOnlyTheMatchedAgentAfterConfirmation(t *testing.T) {
	_, home := newUninstallTestService(t)
	dir := filepath.Join(home, "tasks")
	entry := InstallEntry{Kind: EntryService, Scope: ScopeAgent, ServiceManager: "windows-task", ServiceName: "Bridge", Path: filepath.Join(dir, "Bridge.xml"), Prefix: dir}
	other := entry
	other.ServiceName, other.Path = "helper", filepath.Join(dir, "helper.xml")
	if err := RecordInstallEntries(home, entry, other); err != nil {
		t.Fatal(err)
	}
	foreign := entry
	foreign.ServiceName = "someone-else"
	calls := 0
	remove := func() error { calls++; return nil }
	if err := RetireAgentService(t.Context(), home, foreign, remove); err == nil || calls != 0 {
		t.Fatalf("foreign entry changed a task: %v", err)
	}
	lost := errors.New("native reply lost")
	if err := RetireAgentService(t.Context(), home, entry, func() error { return lost }); !errors.Is(err, lost) {
		t.Fatalf("lost reply: %v", err)
	}
	record, err := LoadInstallRecord(home)
	if err != nil || !slices.Contains(record.Entries, entry) {
		t.Fatalf("lost retry information: %v", err)
	}
	if err := RetireAgentService(t.Context(), home, entry, remove); err != nil {
		t.Fatal(err)
	}
	record, err = LoadInstallRecord(home)
	if err != nil || !slices.Equal(record.Entries, []InstallEntry{other}) || calls != 1 {
		t.Fatalf("ledger after retirement: %+v, %v", record, err)
	}
}
