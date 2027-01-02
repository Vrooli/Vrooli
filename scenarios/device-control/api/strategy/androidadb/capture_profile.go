package androidadb

import (
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// captureProfileMemory remembers the last measured live-capture profile for
// one device identity. It is shared across short-lived adapter scopes bound to
// the same serial, so a measurement in one viewer improves the next viewer.
type captureProfileMemory struct {
	mu     sync.Mutex
	states map[string]captureProfileMemoryState
}

type captureProfileMemoryState struct {
	profileID              string
	failures               int
	observedFPS            float64
	observedBytesPerSecond int64
	observedDropped        int
	measuredAt             time.Time
}

func newCaptureProfileMemory() *captureProfileMemory {
	return &captureProfileMemory{states: map[string]captureProfileMemoryState{}}
}

func (m *captureProfileMemory) plan(identity string, request strategy.CaptureProfileRequest) strategy.CaptureProfilePlan {
	if m != nil && identity != "" {
		m.mu.Lock()
		state, ok := m.states[identity]
		m.mu.Unlock()
		if ok {
			request.LastProfile = state.profileID
			request.RecentFailures = state.failures
			request.ObservedFPS = state.observedFPS
			request.ObservedBytesPerSecond = state.observedBytesPerSecond
			request.ObservedDropped = state.observedDropped
		}
	}
	return strategy.PlanCaptureProfile(request)
}

// status returns the last measured outcome for one device identity. A device
// that has not captured yet reports absent rather than a guessed default.
func (m *captureProfileMemory) status(identity string) (strategy.CaptureProfileMeasurement, bool) {
	if m == nil || identity == "" {
		return strategy.CaptureProfileMeasurement{}, false
	}
	m.mu.Lock()
	state, ok := m.states[identity]
	m.mu.Unlock()
	if !ok || state.profileID == "" {
		return strategy.CaptureProfileMeasurement{}, false
	}
	return strategy.CaptureProfileMeasurement{
		Profile:                state.profileID,
		ObservedFPS:            state.observedFPS,
		ObservedBytesPerSecond: state.observedBytesPerSecond,
		ObservedDropped:        state.observedDropped,
		RecentFailures:         state.failures,
		MeasuredAt:             strategy.TimePtr(state.measuredAt),
	}, true
}

func (m *captureProfileMemory) record(identity, profileID string, frames int, bytes int64, duration time.Duration, dropped int, failed bool) {
	if m == nil || identity == "" {
		return
	}
	state := captureProfileMemoryState{profileID: profileID, observedDropped: dropped, measuredAt: time.Now().UTC()}
	if failed {
		state.failures = 1
	}
	if duration > 0 {
		state.observedFPS = float64(frames) / duration.Seconds()
		state.observedBytesPerSecond = int64(float64(bytes) / duration.Seconds())
	}
	m.mu.Lock()
	if previous, ok := m.states[identity]; ok {
		if failed {
			state.failures = previous.failures + 1
		}
	}
	m.states[identity] = state
	m.mu.Unlock()
}

// CaptureProfileStatus implements strategy.CaptureProfileReporter for the
// scoped device identity, so the capability plane can report what the adaptive
// live-capture planner last chose and measured on this device.
func (a *Adapter) CaptureProfileStatus() (strategy.CaptureProfileMeasurement, bool) {
	return a.captureProfiles.status(a.semanticIdentityKey())
}
