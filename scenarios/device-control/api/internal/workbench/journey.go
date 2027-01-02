package workbench

import (
	"math"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
)

// journeyMetrics separates observed automated inputs, straight-line estimates,
// and predicted target difficulty. Presentation cursor trails are never inputs.
type journeyMetrics struct {
	MaxOvershoot *float64          `json:"max_overshoot,omitempty"`
	Clicks       int               `json:"clicks"`
	Touches      int               `json:"touches"`
	Pens         int               `json:"pens"`
	FocusMoves   int               `json:"focus_moves"`
	FocusReturns int               `json:"focus_returns"`
	Backtracks   int               `json:"backtracks"`
	MeasuredLegs int               `json:"measured_legs"`
	Travel       float64           `json:"travel"`
	Excess       float64           `json:"excess"`
	Legs         int               `json:"legs"`
	Distance     float64           `json:"distance"`
	Peak         *pointingEstimate `json:"peak,omitempty"`
	Path         []pointerEndpoint `json:"path,omitempty"`
}

type pointerEndpoint struct {
	NodeID     string  `json:"node_id"`
	Segment    int     `json:"segment"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	ViewWidth  int     `json:"view_width"`
	ViewHeight int     `json:"view_height"`
}

type pointingEstimate struct {
	NodeID   string  `json:"node_id"`
	Distance float64 `json:"distance"`
	Width    float64 `json:"width"`
	Bits     float64 `json:"bits"`
}

func validClick(c contracts.JourneyClick) bool {
	if c.Overshoot != nil && (math.IsNaN(*c.Overshoot) || *c.Overshoot < 0 || *c.Overshoot > c.Travel) {
		return false
	}
	if c.Segment < 1 || c.Target < 1 || c.ViewWidth <= 0 || c.ViewHeight <= 0 || c.ViewWidth > 32768 || c.ViewHeight > 32768 || c.Samples < 0 {
		return false
	}
	return c.X >= 0 && c.X <= float64(c.ViewWidth) && c.Y >= 0 && c.Y <= float64(c.ViewHeight) && c.Travel >= 0 && c.Travel <= 1e9 && c.Width >= 0 && c.Height >= 0 && c.Width <= 1e7 && c.Height <= 1e7
}

// analyzeJourney compares consecutive mouse activations in one coordinate
// space. A scroll, resize, navigation or different pointer breaks the chain.
// A repeated target after an intervening target is a return, not a failure.
func analyzeJourney(observation *contracts.JourneyObservation) *journeyMetrics {
	if observation == nil || observation.PointerMissing || len(observation.Clicks) > 256 {
		return nil
	}
	m := &journeyMetrics{Clicks: len(observation.Clicks)}
	for _, s := range observation.Steps {
		if s.FocusMoves < 0 || s.FocusReturns < 0 || s.FocusReturns > s.FocusMoves || s.FocusMoves > 1e6 {
			return nil
		}
		m.FocusMoves += s.FocusMoves
		m.FocusReturns += s.FocusReturns
	}
	var last, prior *contracts.JourneyClick
	for i := range observation.Clicks {
		c := &observation.Clicks[i]
		if !validClick(*c) {
			return nil
		}
		switch c.Pointer {
		case "mouse":
		case "touch":
			m.Touches++
		case "pen":
			m.Pens++
		default:
			return nil
		}
		if c.Pointer != "mouse" {
			prior, last = nil, nil
			continue
		}
		m.Path = append(m.Path, pointerEndpoint{c.NodeID, c.Segment, c.X, c.Y, c.ViewWidth, c.ViewHeight})
		if last == nil || c.Segment != last.Segment || c.ViewWidth != last.ViewWidth || c.ViewHeight != last.ViewHeight {
			prior, last = nil, c
			continue
		}
		if prior != nil && c.Target == prior.Target && c.Target != last.Target {
			m.Backtracks++
		}
		dx, dy := math.Abs(c.X-last.X), math.Abs(c.Y-last.Y)
		prior, last = last, c
		distance := math.Hypot(dx, dy)
		m.Legs++
		m.Distance += distance
		if c.Samples > 0 && c.Travel >= distance-0.01 {
			m.MeasuredLegs++
			if c.Overshoot != nil && (m.MaxOvershoot == nil || *c.Overshoot > *m.MaxOvershoot) {
				m.MaxOvershoot = c.Overshoot
			}
			m.Travel += c.Travel
			m.Excess += math.Max(0, c.Travel-distance)
		}
		if distance == 0 || c.Width <= 0 || c.Height <= 0 {
			continue
		}
		// Central chord of the target rectangle along the approach direction.
		// Zero dx or dy yields +Inf, selecting the other finite side.
		width := math.Min(c.Width*distance/dx, c.Height*distance/dy)
		if width < 0.01 || math.IsInf(width, 0) {
			continue
		}
		bits := math.Log2(1 + distance/width)
		if m.Peak == nil || bits > m.Peak.Bits {
			m.Peak = &pointingEstimate{NodeID: c.NodeID, Distance: distance, Width: width, Bits: bits}
		}
	}
	return m
}
