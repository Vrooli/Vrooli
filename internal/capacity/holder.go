package capacity

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

// Holder is the OS process that holds a claim's lease. A claim with a holder
// is released when that process is proven gone, and GPU processes in the
// holder's process tree are attributed to the holder's VRAM claims.
//
// Namespace is the PID-namespace identity of the process that recorded the
// holder (Linux: the link text of /proc/self/ns/pid; empty on platforms
// without PID namespaces). A PID only names a process inside its namespace, so
// a holder is probed only by a process in the same namespace: a holder from
// another namespace is never gone and never attributes anything. Start is the
// process start token, so a reused PID is never mistaken for the holder.
//
// The zero Holder means "no holder".
type Holder struct {
	Namespace string
	PID       int
	Start     string
}

// IsZero reports whether the holder is unset.
func (h Holder) IsZero() bool { return h.PID <= 0 }

// ownNamespace is this process's PID namespace. ok is false when it cannot be
// read on a platform that has namespaces; nothing is probed then.
var ownNamespace = sync.OnceValues(pidNamespace)

var currentHolder = sync.OnceValue(func() Holder {
	holder, err := HolderFor(os.Getpid())
	if err != nil {
		return Holder{}
	}
	return holder
})

// CurrentHolder returns this process as a holder, or the zero Holder when this
// platform cannot identify a process for its whole life.
func CurrentHolder() Holder { return currentHolder() }

// HolderFor identifies the process pid, as seen from this process's PID
// namespace. It fails when the process cannot be read, so a claim is never
// bound to a holder that could not be verified at claim time.
func HolderFor(pid int) (Holder, error) {
	if pid <= 0 {
		return Holder{}, fmt.Errorf("holder pid must be positive, got %d", pid)
	}
	namespace, ok := ownNamespace()
	if !ok {
		return Holder{}, fmt.Errorf("cannot identify holder pid %d: this process's PID namespace is unknown", pid)
	}
	start, err := processStartIdentity(pid)
	if err != nil {
		return Holder{}, fmt.Errorf("cannot identify holder pid %d: %w", pid, err)
	}
	if start == "" {
		return Holder{}, fmt.Errorf("cannot identify holder pid %d: no start token", pid)
	}
	return Holder{Namespace: namespace, PID: pid, Start: start}, nil
}

// local reports whether this process may probe the holder: it was recorded in
// this process's own PID namespace with a start token.
func (h Holder) local() bool {
	if h.IsZero() || h.Start == "" {
		return false
	}
	namespace, ok := ownNamespace()
	return ok && h.Namespace == namespace
}

// holderGone reports whether the holder process has definitely exited. An
// unverifiable holder is not gone.
func holderGone(h Holder) bool { return h.local() && processGone(h.PID, h.Start) }

// Lineage reads a process's ancestry for holder attribution. Ancestors returns
// pid itself first and then each parent in turn, each with its start token, as
// seen from this process's PID namespace. It returns nil when the ancestry is
// unknown. An Attributor that also implements Lineage supplies the ancestry;
// otherwise the host's process table is read.
type Lineage interface {
	Ancestors(ctx context.Context, pid int) []Holder
}

// hostLineage reads ancestry from the host process table.
type hostLineage struct{}

func (hostLineage) Ancestors(_ context.Context, pid int) []Holder { return processAncestors(pid) }

func lineageFor(attr Attributor) Lineage {
	if lineage, ok := attr.(Lineage); ok {
		return lineage
	}
	return hostLineage{}
}

// maxLineageDepth bounds an ancestry walk; real process trees are far shallower.
const maxLineageDepth = 64

// ProcessUse is one descendant of a holder and the memory it holds.
type ProcessUse struct {
	PID   int
	Start string
	// StartedAt is when the process started, on the wall clock.
	StartedAt time.Time
	// Branch is the holder's direct child this process descends from; a direct
	// child is its own branch. A branch is one piece of work the holder started.
	Branch int
	// Bytes is resident memory. Known is false when it could not be read.
	Bytes int64
	Known bool
}

// ProcessMemory reads the resident memory of a holder's descendants.
// Descendants returns every descendant, never the holder itself. ok is false
// when the holder is not running as recorded or the process table cannot be
// read; nothing is measured then. An Attributor that also implements
// ProcessMemory supplies it; otherwise the host's process table is read.
type ProcessMemory interface {
	Descendants(ctx context.Context, holder Holder) ([]ProcessUse, bool)
}

func processMemoryFor(attr Attributor) ProcessMemory {
	if memory, ok := attr.(ProcessMemory); ok {
		return memory
	}
	return &hostProcessMemory{}
}

type (
	processEntry struct {
		parent    int
		start     string
		startedAt time.Time
	}
	// processTable is every process in this PID namespace at one moment.
	processTable struct {
		procs    map[int]processEntry
		children map[int][]int
	}
)

// hostProcessMemory reads the host process table once, on first use. Start
// times are placed on the real wall clock, which is the ledger's clock in
// production.
type hostProcessMemory struct {
	loaded bool
	ok     bool
	table  processTable
}

func (m *hostProcessMemory) Descendants(_ context.Context, holder Holder) ([]ProcessUse, bool) {
	if !holder.local() {
		return nil, false
	}
	if !m.loaded {
		m.table, m.ok = loadProcessTable(time.Now())
		m.loaded = true
	}
	if !m.ok {
		return nil, false
	}
	if entry, found := m.table.procs[holder.PID]; !found || entry.start != holder.Start {
		return nil, false
	}
	var out []ProcessUse
	type pending struct{ pid, branch int }
	queue := make([]pending, 0, len(m.table.children[holder.PID]))
	for _, child := range m.table.children[holder.PID] {
		queue = append(queue, pending{pid: child, branch: child})
	}
	// The table is read one process at a time, so a PID reused mid-read could
	// in principle close a loop; each process is visited once.
	visited := map[int]bool{holder.PID: true}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		if visited[next.pid] {
			continue
		}
		visited[next.pid] = true
		entry := m.table.procs[next.pid]
		bytes, known := processResidentBytes(next.pid)
		out = append(out, ProcessUse{PID: next.pid, Start: entry.start, StartedAt: entry.startedAt, Branch: next.branch, Bytes: bytes, Known: known})
		for _, child := range m.table.children[next.pid] {
			queue = append(queue, pending{pid: child, branch: next.branch})
		}
	}
	return out, true
}
