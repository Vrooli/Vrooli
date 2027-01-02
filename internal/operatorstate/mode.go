package operatorstate

import (
	"errors"
	"fmt"
)

// Mode is how one app runs on this computer. It is the only stored setting for
// that: an app with no mode was never set up here.
type Mode string

const (
	// ModeAlwaysOn is started at boot and brought back when it stops.
	ModeAlwaysOn Mode = "always_on"
	// ModeWhenNeeded runs while something needs it and sleeps after a quiet spell.
	ModeWhenNeeded Mode = "when_needed"
	// ModePutAway stays off. Every start is refused until a person brings it back.
	ModePutAway Mode = "put_away"
)

// Modes lists the modes a person can choose, in the order they are shown.
func Modes() []Mode { return []Mode{ModeAlwaysOn, ModeWhenNeeded, ModePutAway} }

// ParseMode reads a mode from outside. The empty string is not a mode.
func ParseMode(value string) (Mode, error) {
	for _, mode := range Modes() {
		if string(mode) == value {
			return mode, nil
		}
	}
	return "", fmt.Errorf("%q is not a way to run an app; use %s, %s or %s", value, ModeAlwaysOn, ModeWhenNeeded, ModePutAway)
}

// ErrPutAway is why a start is refused. Its text is written for a person.
var ErrPutAway = errors.New("this app is put away")

// RefusePutAway is the refusal for one app, with the way back.
func RefusePutAway(app string) error {
	return fmt.Errorf("%s was put away, so it stays off: %w. To bring it back, choose how it runs in Vrooli Onboarding, or run: vrooli scenario mode %s %s", app, ErrPutAway, app, ModeAlwaysOn)
}

// AppMode is the stored mode of one app, or "" when it was never set up here.
// Whoever acts on a mode wants EffectiveMode.
func (d Document) AppMode(app string) Mode { return d.Scenarios[app].Mode }

// EffectiveMode is the mode that counts. A locked app is always on, whatever is
// stored: see scenario.Scenario.Locked.
func (d Document) EffectiveMode(app string, locked bool) Mode {
	if locked {
		return ModeAlwaysOn
	}
	return d.AppMode(app)
}
