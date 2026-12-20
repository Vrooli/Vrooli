package surfaceactivity

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// Feed belongs to one surface. Subscribe under the same authority check as
// observation. Reset it before changing control or retiring the surface.
// No history survives a turn or becomes visible to a late subscriber.
type Feed struct {
	mu      sync.Mutex
	viewers map[*Subscription]struct{}
}

type Subscription struct {
	feed   *Feed
	events chan Event
	done   chan struct{}
}

func (s *Subscription) Events() <-chan Event  { return s.events }
func (s *Subscription) Done() <-chan struct{} { return s.done }

const maxViewers = 8

func (f *Feed) Subscribe() *Subscription {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.viewers) >= maxViewers {
		return nil
	}
	if f.viewers == nil {
		f.viewers = make(map[*Subscription]struct{})
	}
	s := &Subscription{feed: f, events: make(chan Event, 4), done: make(chan struct{})}
	f.viewers[s] = struct{}{}
	return s
}

func (f *Feed) Watching() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.viewers) > 0
}

// Capture values before they cross goroutines. Input adapters may reuse
// their coordinate storage after Emit returns.
func snapshot[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// Do not let a slow viewer delay input. Keep a small number of recent
// contacts per viewer. A subscriber can always miss a transient cue.
func (f *Feed) Emit(e Event) bool {
	if !e.Valid() {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.viewers {
		event := Event{Kind: e.Kind, At: snapshot(e.At), To: snapshot(e.To), Size: snapshot(e.Size)}
		select {
		case s.events <- event:
		default:
			select {
			case <-s.events:
			default:
			}
			s.events <- event // only this lock can add to the queue
		}
	}
	return len(f.viewers) > 0
}

func (s *Subscription) Close() {
	s.feed.mu.Lock()
	defer s.feed.mu.Unlock()
	if _, ok := s.feed.viewers[s]; ok {
		s.remove()
	}
}

func (s *Subscription) remove() {
	delete(s.feed.viewers, s)
	close(s.done)
	for {
		select {
		case <-s.events:
		default:
			return
		}
	}
}

func (f *Feed) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.viewers {
		s.remove()
	}
}

// ServeHTTP runs after the surface lock is released. All network waits
// belong to the viewer, on a separate path from frames and input.
func (s *Subscription) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer s.Close()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "private, no-store, no-transform")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	encoder := json.NewEncoder(w)
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	defer controller.SetWriteDeadline(time.Time{})
	var event Event
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.done:
			return
		default:
		}
		_ = controller.SetWriteDeadline(time.Now().Add(2 * time.Second))
		var err error
		if event.Kind == "" {
			_, err = w.Write([]byte{'\n'})
		} else {
			err = encoder.Encode(event)
		}
		if err != nil || controller.Flush() != nil {
			return
		}
		_ = controller.SetWriteDeadline(time.Time{})
		select {
		case <-r.Context().Done():
			return
		case <-s.done:
			return
		case <-tick.C:
			event = Event{}
		case event = <-s.events:
		}
	}
}
