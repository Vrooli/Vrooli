package runs

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"
)

// telling keeps what running runs say about themselves while they work.
type telling struct {
	mu    sync.Mutex
	doing map[string]string
	notes map[string][]string
}

func (t *telling) says(runID, doing string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.doing == nil {
		t.doing = map[string]string{}
	}
	t.doing[runID] = doing
}

// over forgets a run that has ended.
func (t *telling) over(runID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.doing, runID)
	delete(t.notes, runID)
}

func (t *telling) on(r Run) Run {
	t.mu.Lock()
	defer t.mu.Unlock()
	r.Doing = t.doing[r.ID]
	return r
}

// note adds a note to a run once, however many of its targets find it.
func (s *service) note(ctx context.Context, runID, note string) {
	t := &s.telling
	t.mu.Lock()
	defer t.mu.Unlock()
	if note == "" || slices.Contains(t.notes[runID], note) {
		return
	}
	if t.notes == nil {
		t.notes = map[string][]string{}
	}
	t.notes[runID] = append(t.notes[runID], note)
	if err := s.deps.Repo.SaveNotes(ctx, runID, slices.Clone(t.notes[runID])); err != nil {
		s.logf("run %s: %v", runID, err)
	}
}

// openingTakes ends a sentence about work that opens a store first, which on a
// slow disk is most of it.
func openingTakes(last time.Duration) string {
	switch {
	case last == 0:
		return " Opening it can take many minutes on a slow drive."
	case last < time.Minute:
		return ""
	}
	minutes := int(last.Round(time.Minute) / time.Minute)
	unit := "minutes"
	if minutes == 1 {
		unit = "minute"
	}
	return fmt.Sprintf(" Opening it took %d %s last time.", minutes, unit)
}
