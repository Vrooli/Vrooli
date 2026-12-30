package cliinstall

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestConcurrentInstallRecordWritersPreserveEveryArtifactAndProvider(t *testing.T) {
	_, home := newUninstallTestService(t)
	const writers = 24
	start := make(chan struct{})
	errs := make(chan error, writers)
	var workers sync.WaitGroup
	for i := 0; i < writers; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			<-start
			if i%2 == 0 {
				path := filepath.Join(home, fmt.Sprintf("artifact-%d", i))
				errs <- RecordInstallEntries(home, InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: path, Prefix: home})
			} else {
				errs <- RecordContainerRuntime(home, fmt.Sprintf("provider-%d", i), fmt.Sprintf("endpoint-%d", i), "node", ObservedPresent, ActionAdopted)
			}
		}(i)
	}
	close(start)
	workers.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent install record write: %v", err)
		}
	}
	record, err := LoadInstallRecord(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(record.Entries) != writers/2 || len(record.RuntimeProviders) != writers/2 {
		t.Fatalf("concurrent writers lost installed ownership: artifacts=%d providers=%d; want %d each", len(record.Entries), len(record.RuntimeProviders), writers/2)
	}
}

const installRecordWritersPerProcess = 12

func TestInstallRecordWriterProcessFixture(t *testing.T) {
	home := os.Getenv("VROOLI_INSTALL_RECORD_TEST_HOME")
	if home == "" {
		t.Skip("isolated install-record writer subprocess only")
	}
	writer := os.Getenv("VROOLI_INSTALL_RECORD_TEST_WRITER")
	if err := os.WriteFile(filepath.Join(home, "ready-"+writer), []byte("ready"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The parent starts both writers together, or closes the pipe on failure.
	var start [1]byte
	if n, err := os.Stdin.Read(start[:]); n != 1 || err != nil || start[0] != 1 {
		t.Fatalf("writer %s did not get the start signal: %v", writer, err)
	}
	for i := 0; i < installRecordWritersPerProcess; i++ {
		path := filepath.Join(home, "owned-"+writer+"-"+strconv.Itoa(i))
		if err := RecordInstallEntries(home, InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: path, Prefix: home}); err != nil {
			t.Fatalf("writer %s record entry %d: %v", writer, i, err)
		}
	}
}

func TestInstallRecordMergesAcrossIndependentProcesses(t *testing.T) {
	_, home := newUninstallTestService(t)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The deadline bounds a deadlock. Completing 24 durable writes is not a
	// storage benchmark. Reap both children even on a failed readiness check.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	var writers sync.WaitGroup
	defer func() { cancel(); writers.Wait() }()
	const count = 2
	type result struct {
		id     int
		output []byte
		err    error
	}
	done := make(chan result, count)
	var gates [count]io.WriteCloser
	for i := range count {
		cmd := exec.CommandContext(ctx, executable, "-test.run=^TestInstallRecordWriterProcessFixture$")
		cmd.Env = append(os.Environ(), "VROOLI_INSTALL_RECORD_TEST_HOME="+home, "VROOLI_INSTALL_RECORD_TEST_WRITER="+strconv.Itoa(i), "GOMAXPROCS=2")
		gates[i], err = cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		writers.Go(func() {
			output, err := cmd.CombinedOutput()
			done <- result{i, output, err}
		})
	}
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for i := range count {
		ready := filepath.Join(home, "ready-"+strconv.Itoa(i))
		for {
			if _, err := os.Stat(ready); err == nil {
				break
			} else if !os.IsNotExist(err) {
				t.Fatal(err)
			}
			select {
			case r := <-done:
				t.Fatalf("writer %d exited before start: %v %s", r.id, r.err, r.output)
			case <-ctx.Done():
				t.Fatalf("waiting for writer %d to start: %v", i, ctx.Err())
			case <-tick.C:
			}
		}
	}
	for i, gate := range gates {
		if _, err := gate.Write([]byte{1}); err != nil {
			t.Fatalf("starting writer %d: %v", i, err)
		}
	}
	for range count {
		r := <-done
		if r.err != nil {
			t.Fatalf("writer %d failed: %v (context %v) %s", r.id, r.err, ctx.Err(), r.output)
		}
	}
	record, err := LoadInstallRecord(home)
	if err != nil {
		t.Fatal(err)
	}
	if want := count * installRecordWritersPerProcess; len(record.Entries) != want {
		t.Fatalf("independent processes lost installed ownership: got %d entries, want %d", len(record.Entries), want)
	}
	owned := make(map[string]InstallEntry, len(record.Entries))
	for _, entry := range record.Entries {
		if _, duplicate := owned[entry.Path]; duplicate {
			t.Fatalf("independent processes recorded duplicate ownership for %q", entry.Path)
		}
		owned[entry.Path] = entry
	}
	for writer := range count {
		for i := 0; i < installRecordWritersPerProcess; i++ {
			path := filepath.Join(home, "owned-"+strconv.Itoa(writer)+"-"+strconv.Itoa(i))
			entry, ok := owned[path]
			if !ok {
				t.Fatalf("independent processes lost ownership of %q", path)
			}
			if entry.Scope != ScopeRuntime || entry.Kind != EntryFile || entry.Prefix != home {
				t.Fatalf("independent processes changed ownership facts for %q: %+v", path, entry)
			}
		}
	}
}

// A warm CLI still needs an ownership lease, but an unchanged inventory
// must not trigger a durable file replacement or a new UpdatedAt.
func TestIdenticalInstallEntriesLeaveInventoryIntact(t *testing.T) {
	_, home := newUninstallTestService(t)
	first := InstallEntry{Scope: ScopeRuntime, Kind: EntryBinary, Path: filepath.Join(home, "tool"), Prefix: home}
	second := InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: filepath.Join(home, "tool.meta"), Prefix: home}
	if err := RecordInstallEntries(home, first); err != nil {
		t.Fatal(err)
	}
	path, err := InstallRecordPath(home)
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Unix(946684800, 0)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := RecordInstallEntries(home, first); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(stamp) {
		t.Fatal("unchanged inventory was rewritten")
	}
	if err := RecordInstallEntries(home, first, second); err != nil {
		t.Fatal(err)
	}
	record, err := LoadInstallRecord(home)
	if err != nil || len(record.Entries) != 2 {
		t.Fatalf("partial merge: %v %v", record.Entries, err)
	}
}

func BenchmarkRecordExistingCLI(b *testing.B) {
	home := b.TempDir()
	entries := []InstallEntry{}
	for _, file := range []string{"tool", "tool.meta", "tool.manifest.json"} {
		entries = append(entries, InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: filepath.Join(home, file), Prefix: home})
	}
	if err := RecordInstallEntries(home, entries...); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if err := RecordInstallEntries(home, entries...); err != nil {
			b.Fatal(err)
		}
	}
}
