package smoketest

import (
	"context"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// Vega's plot center can be empty during warmup. Open a real, read-only
// control and dismiss it. Both steps retain the baseline capture-diff gate.
type vegaFixture struct{}

func init() {
	if err := RegisterJourneyFixture(vegaFixture{}); err != nil {
		panic(err)
	}
}

func (vegaFixture) Capability() string { return "system-monitor" }
func (vegaFixture) Plan(input JourneyInput) deliveryramp.JourneyPlan {
	plan := baselineFixture{}.Plan(input)
	if input.Platform != "linux" {
		return plan
	}
	plan.ID = "system-monitor.tools.v1"
	plan.Capability = "system-monitor"
	for i := range plan.Steps {
		step := &plan.Steps[i]
		switch step.Action {
		case "pointer_click":
			step.Action = "vega.open-tools"
			step.Purpose = "Open the Vega tools menu in the maximized window."
		case "key_press":
			step.Action = "vega.dismiss-tools"
			step.Purpose = "Dismiss the tools menu with Escape."
		}
	}
	return plan
}

func (vegaFixture) Actions() map[string]JourneyAction {
	return map[string]JourneyAction{
		"vega.open-tools": func(ctx context.Context, driver DesktopDriver, _ JourneyAPIProbe, input JourneyInput) (JourneyObservation, error) {
			// The desktop header is centered at 86rem, with a capped 4.5vw gutter.
			// Openbox and the Electron menu occupy 58px above the 68px header.
			width := input.DisplayWidth
			x := (width+min(width, 1376))/2 - min(64, width*45/1000) - 18
			return JourneyObservation{Observed: "tools click"}, driver.Click(ctx, input.Display, x, 92, 1)
		},
		"vega.dismiss-tools": func(ctx context.Context, driver DesktopDriver, _ JourneyAPIProbe, input JourneyInput) (JourneyObservation, error) {
			return JourneyObservation{Observed: "Escape"}, driver.KeyPress(ctx, input.Display, "Escape")
		},
	}
}
