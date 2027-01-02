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

// SharedMeter reads the native host counters before the first plan. Process
// accounting can be slow or unavailable, so it runs separately in the background.
type SharedMeter struct {
	Measure func(context.Context) (Reading, error)
	Units   func(context.Context) ([]Unit, error)
	Now     func() time.Time

	mu        sync.Mutex
	last      Reading
	measuring bool
}

// Latest never waits for the process list. A fresh host reading is enough to
// check whether a required part fits on this computer.
func (m *SharedMeter) Latest() (Reading, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	age := m.Now().Sub(m.last.At)
	current := !m.last.At.IsZero() && age < tooOld
	if m.measuring || current && age <= measureEvery {
		return m.last, current
	}
	reading, err := m.Measure(context.Background())
	if err != nil {
		slog.Warn("memory was not measured", "error", err)
		return m.last, current
	}
	if !current || m.Units == nil || m.last.TotalBytes != reading.TotalBytes {
		m.last = reading
	}
	if m.Units != nil {
		m.measuring = true
		go m.measureUnits(reading)
	}
	return m.last, true
}

func (m *SharedMeter) measureUnits(reading Reading) {
	ctx, cancel := context.WithTimeout(context.Background(), measureTimeout)
	defer cancel()
	units, err := m.Units(ctx)
	if err != nil {
		slog.Debug("process memory was not measured", "error", err)
	} else {
		reading.Units = units
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.measuring = false
	m.last = reading
}
