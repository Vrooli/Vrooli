package retention

import (
	"sync"
	"sync/atomic"
	"time"
)

// Progress is scoped to one scheduler run. Never export partial measurements,
// filesystem paths or the mutable results map to concurrent status readers.
type Progress struct {
	mu       sync.Mutex
	snapshot ProgressSnapshot
}
type ProgressSnapshot struct {
	StartedAt      time.Time  `json:"started_at"`
	Completed      int        `json:"completed_entries"`
	Incomplete     int        `json:"incomplete_entries"`
	CurrentOwner   string     `json:"current_owner,omitempty"`
	CurrentEntry   string     `json:"current_entry,omitempty"`
	EntryStartedAt *time.Time `json:"entry_started_at,omitempty"`
	SlowestOwner   string     `json:"slowest_owner,omitempty"`
	SlowestEntry   string     `json:"slowest_entry,omitempty"`
	SlowestMS      int64      `json:"slowest_duration_ms,omitempty"`
}

var running atomic.Pointer[Progress]

func StartProgress() *Progress {
	p := &Progress{snapshot: ProgressSnapshot{StartedAt: time.Now().UTC()}}
	running.Store(p)
	return p
}
func (p *Progress) Close() { running.CompareAndSwap(p, nil) }
func LiveProgress() *ProgressSnapshot {
	p := running.Load()
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.snapshot
	return &out
}
func (p *Progress) begin(owner, entry string, started time.Time) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	at := started.UTC()
	p.snapshot.CurrentOwner, p.snapshot.CurrentEntry, p.snapshot.EntryStartedAt = owner, entry, &at
}
func (p *Progress) finish(r Result) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s := &p.snapshot
	if r.Error != "" || r.Incomplete {
		s.Incomplete++
	} else {
		s.Completed++
	}
	if r.DurationMS > s.SlowestMS {
		s.SlowestOwner, s.SlowestEntry, s.SlowestMS = s.CurrentOwner, s.CurrentEntry, r.DurationMS
	}
	s.CurrentOwner, s.CurrentEntry, s.EntryStartedAt = "", "", nil
}
