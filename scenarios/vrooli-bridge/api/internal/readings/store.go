// Package readings keeps the last hour of every machine's four basics in
// memory. System Monitor keeps history. Bridge only answers "how is it now,
// and how was it just now".
package readings

import (
	"sync"
	"time"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// IdlePace and LookingPace are the intervals asked of an agent.
	IdlePace    = time.Minute
	LookingPace = 10 * time.Second
	// lookingFor is how long one look keeps the quick pace. A screen that stays
	// open asks again well within it.
	lookingFor = 45 * time.Second
	// retain is how far back readings are kept, one for each minute.
	retain = time.Hour
	// currentIntervals is how many intervals may pass before a reading no
	// longer describes now.
	currentIntervals = 3
)

// Machine is what is known about one machine.
type Machine struct {
	NodeID     string
	LastSeenAt time.Time
	Current    bool
	// Readings are oldest first: one for each minute of the last hour, ending
	// with the newest.
	Readings []*sharedv1.BasicReading
}

type series struct {
	points []*sharedv1.BasicReading
	newest *sharedv1.BasicReading
	// takenAt is the newest reading's time on the machine's clock, which tells
	// a repeat from a new reading.
	takenAt time.Time
	at      time.Time
	// interval is the pace the machine was following when it took the newest.
	interval time.Duration
	asked    time.Duration
	// agentAt is when the machine's own agent last sent a reading.
	agentAt time.Time
}

// Store is the in-memory record. It is safe for concurrent use.
type Store struct {
	now func() time.Time

	mu      sync.Mutex
	series  map[string]*series
	looking map[string]time.Time
	// lookingAll covers machines that were not named, including ones that join
	// while someone looks.
	lookingAll time.Time
}

// NewStore returns an empty Store reading time from now.
func NewStore(now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{now: now, series: map[string]*series{}, looking: map[string]time.Time{}}
}

// Record keeps a machine's reading. sentAt is the machine's clock when it sent
// it; the reading's age on that clock places it on ours, so a skewed clock
// cannot make a reading look old or from the future. Repeats are ignored.
func (s *Store) Record(nodeID string, reading *sharedv1.BasicReading, sentAt time.Time) {
	s.record(nodeID, reading, sentAt, true)
}

func (s *Store) record(nodeID string, reading *sharedv1.BasicReading, sentAt time.Time, fromAgent bool) {
	if nodeID == "" || reading == nil || reading.GetTakenAt() == nil {
		return
	}
	takenAt := reading.GetTakenAt().AsTime()
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entry(nodeID)
	if fromAgent {
		entry.agentAt = s.now()
	}
	if takenAt.Equal(entry.takenAt) {
		return
	}
	at := s.now().UTC()
	if !sentAt.IsZero() && sentAt.After(takenAt) {
		at = at.Add(-sentAt.Sub(takenAt))
	}
	kept, _ := proto.Clone(reading).(*sharedv1.BasicReading)
	kept.TakenAt = timestamppb.New(at)
	// The newest joins the history once its minute is over.
	if entry.newest != nil && !entry.at.Truncate(time.Minute).Equal(at.Truncate(time.Minute)) {
		entry.points = append(entry.points, entry.newest)
	}
	entry.newest, entry.takenAt, entry.at, entry.interval = kept, takenAt, at, entry.asked
	entry.prune(at.Add(-retain))
}

// NextPace is the interval to ask of a machine in reply to its heartbeat.
func (s *Store) NextPace(nodeID string) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	pace := IdlePace
	if now.Before(s.lookingAll) || now.Before(s.looking[nodeID]) {
		pace = LookingPace
	}
	s.entry(nodeID).asked = pace
	return pace
}

// Look records that someone is looking at the named machines, or at all of
// them when none are named.
func (s *Store) Look(nodeIDs []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	until := s.now().Add(lookingFor)
	if len(nodeIDs) == 0 {
		s.lookingAll = until
		return
	}
	for _, id := range nodeIDs {
		s.looking[id] = until
	}
}

// Read returns what is known about one machine. latestOnly drops the history.
func (s *Store) Read(nodeID string, latestOnly bool) Machine {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Machine{NodeID: nodeID}
	entry, ok := s.series[nodeID]
	if !ok || entry.newest == nil {
		return out
	}
	now := s.now()
	out.LastSeenAt = entry.at
	out.Current = now.Sub(entry.at) <= currentIntervals*max(entry.interval, entry.asked, LookingPace)
	entry.prune(now.Add(-retain))
	if !latestOnly {
		out.Readings = append(out.Readings, entry.points...)
	}
	if now.Sub(entry.at) <= retain {
		out.Readings = append(out.Readings, entry.newest)
	}
	return out
}

// Forget drops machines that are no longer listed.
func (s *Store) Forget(listed map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.series {
		if !listed[id] {
			delete(s.series, id)
			delete(s.looking, id)
		}
	}
}

func (s *Store) entry(nodeID string) *series {
	entry, ok := s.series[nodeID]
	if !ok {
		entry = &series{asked: IdlePace}
		s.series[nodeID] = entry
	}
	return entry
}

func (e *series) prune(before time.Time) {
	drop := 0
	for drop < len(e.points) && e.points[drop].GetTakenAt().AsTime().Before(before) {
		drop++
	}
	if drop > 0 {
		e.points = append(e.points[:0:0], e.points[drop:]...)
	}
}
