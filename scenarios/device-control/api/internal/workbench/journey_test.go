package workbench

import (
	"math"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
)

func TestScriptedJourneyMeasurements(t *testing.T) {
	click := func(target, segment int, x, y float64) contracts.JourneyClick {
		return contracts.JourneyClick{Pointer: "mouse", Target: target, Segment: segment, X: x, Y: y, ViewWidth: 800, ViewHeight: 600, Width: 20, Height: 40}
	}
	a, b, c := click(1, 1, 20, 20), click(2, 1, 320, 20), click(1, 1, 20, 20)
	b.Samples = 3
	b.Travel = 345
	over := 13.0
	b.Overshoot = &over
	b.NodeID = "save"
	c.Travel = 800 // No samples means presentation or no measured movement.
	scroll, touch := click(1, 2, 600, 40), click(3, 3, 100, 100)
	touch.Pointer = "touch"
	o := &contracts.JourneyObservation{Clicks: []contracts.JourneyClick{a, b, c, scroll, touch}, Steps: []contracts.JourneyStep{{FocusMoves: 3, FocusReturns: 1}}}
	m := analyzeJourney(o)
	if m == nil || m.Peak == nil || m.Peak.Bits != 4 || m.Peak.NodeID != "save" || m.Backtracks != 1 || m.MeasuredLegs != 1 || m.Legs != 2 || m.Travel != 345 || m.MaxOvershoot == nil || *m.MaxOvershoot != 13 || m.Excess != 45 || m.Distance != 600 || m.FocusMoves != 3 || m.FocusReturns != 1 || m.Touches != 1 || len(m.Path) != 4 {
		t.Fatalf("signal mix-up %#v", m)
	}
	b.X = 20
	b.Y = 320
	o.Clicks = []contracts.JourneyClick{a, b}
	vertical := analyzeJourney(o)
	if vertical.Peak.Width != 40 || vertical.Peak.Bits >= m.Peak.Bits {
		t.Fatal("vertical approach must use height")
	}
	for i := range o.Clicks {
		p := &o.Clicks[i]
		p.Width *= 0.5
		p.Height *= 0.5
		p.X *= 0.5
		p.Y *= 0.5
	}
	if analyzeJourney(o).Peak.Bits != vertical.Peak.Bits {
		t.Fatal("scaling biased pointing estimate")
	}
	o.Clicks[1].X = math.NaN()
	if analyzeJourney(o) != nil {
		t.Fatal("accepted invalid position")
	}
	o.Clicks = []contracts.JourneyClick{touch}
	if m := analyzeJourney(o); m.Peak != nil || m.Legs != 0 {
		t.Fatal("predicted mouse effort from touch")
	}
	o.PointerMissing = true
	if analyzeJourney(o) != nil {
		t.Fatal("measured missing inputs")
	}
}
