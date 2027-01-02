package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const screenTransitionPollInterval = 200 * time.Millisecond

func screenTransitionTimeout(wanted string) time.Duration {
	if wanted == "off" {
		return 5 * time.Second
	}
	return 3 * time.Second
}

func screenConditionTarget(kind string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "screen-on":
		return "on", true
	case "screen-off":
		return "off", true
	default:
		return "", false
	}
}

// waitForScreenState is shared by direct screen operations and flow screen
// postconditions. It retries observation only; callers dispatch the effect at
// most once and retain its original outcome separately.
func waitForScreenState(ctx context.Context, read func(context.Context) (strategy.DeviceState, error), wanted string) (strategy.DeviceState, error, error) {
	deadline := time.Now().Add(screenTransitionTimeout(wanted))
	var observed strategy.DeviceState
	var readErr error
	var lastGood strategy.DeviceState
	hasLastGood := false
	for {
		observed, readErr = read(ctx)
		if readErr == nil && observed.ScreenState == wanted {
			return observed, nil, nil
		}
		if readErr == nil {
			lastGood = observed
			hasLastGood = true
		}
		if ctx.Err() != nil {
			if hasLastGood {
				return lastGood, nil, fmt.Errorf("screen %s was not verified", wanted)
			}
			return observed, ctx.Err(), ctx.Err()
		}
		if !time.Now().Before(deadline) {
			if readErr != nil {
				if hasLastGood {
					return lastGood, nil, fmt.Errorf("screen %s was not verified", wanted)
				}
				return observed, readErr, readErr
			}
			return observed, nil, fmt.Errorf("screen %s was not verified", wanted)
		}
		timer := time.NewTimer(screenTransitionPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			if hasLastGood {
				return lastGood, nil, fmt.Errorf("screen %s was not verified", wanted)
			}
			return observed, ctx.Err(), ctx.Err()
		case <-timer.C:
		}
	}
}

func recordScreenObservation(outcome *OperationOutcome, observed strategy.DeviceState, wanted string, readErr error, source string) {
	if outcome == nil {
		return
	}
	outcome.ObservationSource = source
	outcome.ObservedState = observed.ScreenState
	outcome.ObservationStatus = screenReadbackOutcome(observed.ScreenState, wanted, readErr)
	switch outcome.ObservationStatus {
	case "matching":
		outcome.PostconditionStatus = "verified"
	case "mismatching":
		outcome.PostconditionStatus = "failed"
	default:
		outcome.PostconditionStatus = "unavailable"
	}
}
