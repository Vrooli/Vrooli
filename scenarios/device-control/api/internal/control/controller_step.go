package control

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// ValidateControllerStep checks the shape of a single bounded hold. The
// selected transport's exact profile is checked at review and at dispatch.
func ValidateControllerStep(step Step) error {
	_, _, err := parseControllerStep(step)
	return err
}

func parseControllerStep(step Step) (strategy.ControllerState, time.Duration, error) {
	var state strategy.ControllerState
	if step.Kind != "controller" || step.Target != "" || step.RetryBudget != 0 {
		return state, 0, errors.New("a controller step cannot specify a target or retries")
	}
	var input struct {
		Buttons []string `json:"buttons"`
		Axes    []struct {
			Name  string   `json:"name"`
			Value *float64 `json:"value"`
		} `json:"axes"`
		DurationMS int64 `json:"duration_ms"`
	}
	data, err := json.Marshal(step.Arguments)
	if err != nil {
		return state, 0, errors.New("invalid controller arguments")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.DurationMS < 1 || input.DurationMS > maxControllerHold.Milliseconds() {
		return state, 0, errors.New("use buttons or axes and a duration_ms of 1 to 10000")
	}
	if step.TimeoutMS > 0 && step.TimeoutMS <= input.DurationMS {
		return state, 0, errors.New("the controller timeout must allow time for neutral release")
	}
	state.Buttons = input.Buttons
	for _, axis := range input.Axes {
		if axis.Value == nil {
			return state, 0, errors.New("each controller axis needs a value")
		}
		state.Axes = append(state.Axes, strategy.ControllerAxis{Name: axis.Name, Value: *axis.Value})
	}
	return state, time.Duration(input.DurationMS) * time.Millisecond, validateControllerState(state, false)
}
