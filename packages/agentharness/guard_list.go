package agentharness

import (
	"errors"
	"time"

	"github.com/vrooli/cli-core/guardmodes"
)

// GuardState is how one agent guard is on this machine.
type GuardState struct {
	Check string `json:"check"`
	On    bool   `json:"on"`
	// ByDefault is true when the operator set no switch and the shipped default
	// applies.
	ByDefault bool `json:"by_default"`
	// LogOnlyUntil is set while the guard only writes down what it would stop.
	LogOnlyUntil *time.Time `json:"log_only_until,omitempty"`
}

// Guards lists every guard of the policy, those without a switch too. Unlike a
// guard, which judges by its default when the switches can't be read, it says
// so: whoever asks must not take a guess for the truth.
func (s *GuardModeStore) Guards(now time.Time) ([]GuardState, error) {
	if hardStopsErr != nil {
		return nil, hardStopsErr
	}
	core := s.core()
	switches, errSwitches := core.Switches()
	active, errActive := core.Active(now)
	if err := errors.Join(errSwitches, errActive); err != nil {
		return nil, err
	}
	states := make([]GuardState, 0, len(guardClasses))
	for _, class := range guardClasses {
		state := stateOf(guardFor(class), switches)
		for _, mode := range active { // log_only is the only mode there is
			if mode.Check == state.Check {
				until := mode.ExpiresAt.UTC()
				state.LogOnlyUntil = &until
			}
		}
		states = append(states, state)
	}
	return states, nil
}

var guardClasses = []HardStopClass{HardStopMoney, HardStopSecret, HardStopOutsideMessage, HardStopUnknownEffect}

func stateOf(guard guardInfo, switches map[guardmodes.CheckID]guardmodes.Switch) GuardState {
	if chosen, ok := switches[guard.ID]; ok {
		return GuardState{Check: guard.ID, On: chosen.On}
	}
	return GuardState{Check: guard.ID, On: *guard.OnByDefault, ByDefault: true}
}
