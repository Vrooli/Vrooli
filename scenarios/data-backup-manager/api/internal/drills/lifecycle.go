package drills

import "fmt"

type Event string

const (
	EventStart  Event = "start"
	EventVerify Event = "verify"
	EventFail   Event = "fail"
	// EventCutOff ends a drill whose restore was stopped without a result.
	EventCutOff Event = "cut_off"
	// EventSkip ends a drill that has no result for a reason nobody has to act
	// on: its copy is too big, or the server stopped.
	EventSkip Event = "skip"
)

func Transition(from Status, event Event) (Status, bool) {
	switch from {
	case StatusRequested, StatusRunning, StatusVerified, StatusFailed, StatusNotTested:
	default:
		return from, false
	}
	switch event {
	case EventStart:
		if from == StatusRequested {
			return StatusRunning, true
		}
	case EventVerify:
		if from == StatusRunning {
			return StatusVerified, true
		}
	case EventFail:
		if from == StatusRequested || from == StatusRunning {
			return StatusFailed, true
		}
	case EventCutOff:
		if from == StatusRunning {
			return StatusNotTested, true
		}
	case EventSkip:
		if from == StatusRequested || from == StatusRunning {
			return StatusNotTested, true
		}
	}
	return from, false
}

// TransitionStatus is the sole in-memory owner for recovery-drill lifecycle state.
func (d *Drill) TransitionStatus(event Event) error {
	if d == nil {
		return fmt.Errorf("cannot transition a nil recovery drill")
	}
	next, ok := Transition(d.Status, event)
	if !ok {
		return fmt.Errorf("invalid recovery-drill transition %q + %q", d.Status, event)
	}
	d.Status = next
	return nil
}

func IsActive(status Status) bool {
	return status == StatusRequested || status == StatusRunning
}

func IsTerminal(status Status) bool {
	return status == StatusVerified || status == StatusFailed || status == StatusNotTested
}

func ValidStatus(status Status) bool {
	switch status {
	case StatusRequested, StatusRunning, StatusVerified, StatusFailed, StatusNotTested:
		return true
	default:
		return false
	}
}
