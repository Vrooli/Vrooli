package library

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	measureEvery   = 20 * time.Second
	measureTimeout = 15 * time.Second
	// tooOld is when a measurement says nothing about now.
	tooOld = 5 * time.Minute
)

// SharedMeter keeps the last measurement and takes the next one in the
// background, so that no answer waits for it. Nothing is measured while nobody
// looks.
type SharedMeter struct {
	Measure func(context.Context) (Reading, error)
	Now     func() time.Time

	mu        sync.Mutex
	last      Reading
	measuring bool
}

// Latest returns the last measurement, unless it is too old to be true.
func (m *SharedMeter) Latest() (Reading, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	age := m.Now().Sub(m.last.At)
	if age > measureEvery && !m.measuring {
		m.measuring = true
		go m.measure()
	}
	return m.last, age < tooOld
}

func (m *SharedMeter) measure() {
	ctx, cancel := context.WithTimeout(context.Background(), measureTimeout)
	defer cancel()
	reading, err := m.Measure(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.measuring = false
	if err != nil {
		slog.Default().Warn("memory was not measured", "error", err)
		return
	}
	m.last = reading
}
