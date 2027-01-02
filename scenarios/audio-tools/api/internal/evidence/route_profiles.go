package evidence

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// ProfilePhases is the required order for a single measured route.
func ProfilePhases() []string { return []string{"cold", "warm", "peak"} }

func (p RouteProfile) validate() error {
	if strings.TrimSpace(p.RouteID) == "" || strings.TrimSpace(p.Source) == "" {
		return errors.New("route profile needs a route and measurement source")
	}
	if strings.TrimSpace(p.Source) == "measurement" {
		return errors.New("legacy default source cannot identify a measurement run")
	}
	if !slices.Contains(ProfilePhases(), p.Phase) {
		return fmt.Errorf("unknown measurement phase %q", p.Phase)
	}
	if measured, err := time.Parse(time.RFC3339Nano, p.MeasuredAt); err != nil || measured.After(time.Now()) {
		return errors.New("invalid profile measurement time")
	}
	if p.LatencyMs <= 0 || p.CostMicros < 0 {
		return errors.New("expected positive latency and nonnegative cost")
	}
	for _, v := range []float64{p.LatencyMs, p.MemoryMB, p.DiskMB} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return errors.New("expected finite nonnegative profile measurements")
		}
	}
	return nil
}

// ProfileCoverage collects phases for one route and host condition. Source
// identifies one measurement run, including its fixture when available.
type ProfileCoverage struct {
	source string
	phases map[string]bool
}

func (c *ProfileCoverage) Add(p RouteProfile) error {
	if err := p.validate(); err != nil {
		return err
	}
	if c.phases == nil {
		c.phases = make(map[string]bool)
		c.source = p.Source
	}
	if p.Source != c.source {
		return errors.New("phases have different measurement sources")
	}
	if c.phases[p.Phase] {
		return fmt.Errorf("duplicate %s profile", p.Phase)
	}
	c.phases[p.Phase] = true
	return nil
}

func (c ProfileCoverage) Phases() []string {
	var found []string
	for _, phase := range ProfilePhases() {
		if c.phases[phase] {
			found = append(found, phase)
		}
	}
	return found
}
