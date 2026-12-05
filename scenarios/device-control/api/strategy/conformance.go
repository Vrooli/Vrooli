package strategy

import (
	"context"
)

type ConformanceReport struct {
	StrategyID          string   `json:"strategy_id"`
	Status              string   `json:"status"`
	Passed              []string `json:"passed"`
	Failed              []string `json:"failed"`
	Tiers               []string `json:"tiers"`
	ExecutableStepKinds []string `json:"executable_step_kinds"`
	NextActions         []string `json:"next_actions,omitempty"`
	Promotable          bool     `json:"promotable"`
	EvidenceClass       string   `json:"evidence_class"`
	MinimumUsefulFPS    float64  `json:"minimum_useful_fps"`
}

// ExecutableStepKinds returns only declaration-backed steps whose executor
// interfaces are present on the selected adapter. Unlike StepKinds, it is
// safe for runtime route selection and never calls Describe or an operation.
func ExecutableStepKinds(s Strategy, d Declaration) []string {
	if s == nil || d.Status != StatusAvailable || d.StrategyID != s.ID() || len(verifyDeclaredInterfaces(s, d)) != 0 {
		return []string{}
	}
	available := func(capability string) bool { return d.Capabilities[capability].Status == StatusAvailable }
	if available(CapScreenshot) {
		if _, ok := s.(Observer); !ok {
			return []string{}
		}
	}
	if available(CapInput) || available(CapMultiTouch) || available(CapOrientation) || available(CapNetworkControl) || available(CapClipboard) {
		if _, ok := s.(InputActuator); !ok {
			return []string{}
		}
	}
	if available(CapScreenControl) {
		if _, ok := s.(ScreenController); !ok {
			return []string{}
		}
		if _, ok := s.(StateReader); !ok {
			return []string{}
		}
	}
	if available(CapProperty) {
		if _, ok := s.(PropertyActuator); !ok {
			return []string{}
		}
		if _, ok := s.(StateReader); !ok {
			return []string{}
		}
		if len(d.Properties) == 0 {
			return []string{}
		}
		for _, descriptor := range d.Properties {
			if descriptor.Name == "" || descriptor.ValueType == "" {
				return []string{}
			}
		}
	}
	if available(CapSensor) {
		if _, ok := s.(SensorReader); !ok {
			return []string{}
		}
	}
	if available(CapMedia) {
		if _, ok := s.(MediaController); !ok {
			return []string{}
		}
	}
	if available(CapPairing) {
		if _, ok := s.(Pairer); !ok {
			return []string{}
		}
	}
	observationMode := d.StateObservation.Mode
	if observationMode == "" {
		observationMode = d.ObservationMode
	}
	if observationMode == "push" {
		if _, ok := s.(StateObserver); !ok {
			return []string{}
		}
	}
	return StepKinds(d)
}

// Verify checks declaration and interface conformance. It does not call
// Observe or Actuate; live behavior belongs to a separately authorized,
// lease-scoped task. Describe may still perform adapter-specific probes.
func Verify(ctx context.Context, s Strategy) ConformanceReport {
	conformanceFixture := false
	if fixture, ok := s.(ConformanceTarget); ok {
		conformanceFixture = true
		s = fixture.ConformanceTarget()
	}
	d, err := s.Describe(ctx)
	r := ConformanceReport{StrategyID: s.ID(), Passed: []string{}, Failed: []string{}, NextActions: []string{}}
	if err != nil {
		r.Status = StatusUnavailable
		r.Failed = append(r.Failed, "describe: "+err.Error())
		return r
	}
	if d.StrategyID != s.ID() {
		r.Failed = append(r.Failed, "identity: declaration strategy_id does not match selected strategy")
	}
	r.Status, r.Tiers, r.ExecutableStepKinds, r.NextActions, r.Promotable, r.EvidenceClass, r.MinimumUsefulFPS = d.Status, Tiers(d), StepKinds(d), append([]string{}, d.NextActions...), d.Promotable, d.EvidenceClass, d.MinimumUsefulFPS
	if conformanceFixture {
		// A synthetic or transport-isolated target can prove only structural
		// compatibility. Do not forward a release-grade evidence class or a
		// promotable claim from the live adapter's declaration.
		r.Promotable = false
		r.EvidenceClass = "structural-only"
	}
	if d.Status != StatusAvailable {
		r.Passed = append(r.Passed, "transcript-replay", "unavailable-disposition")
		return r
	}
	r.Failed = append(r.Failed, verifyDeclaredInterfaces(s, d)...)
	if d.Capabilities[CapScreenshot].Status == StatusAvailable {
		if _, ok := s.(Observer); !ok {
			r.Failed = append(r.Failed, "observe: declared screenshot capability without Observer")
		} else {
			// Verification is also exposed by a read-like GET endpoint. Keep it
			// declarative: observing here can capture private content or open a
			// platform permission flow. Runtime capture belongs to a leased task.
			r.Passed = append(r.Passed, "observe-interface")
		}
	}
	if d.Capabilities[CapInput].Status == StatusAvailable {
		if _, ok := s.(InputActuator); !ok {
			r.Failed = append(r.Failed, "actuate: declared input capability without InputActuator")
		} else {
			// Never inject a "neutral" input during verification. Even pointer
			// moves and ENTER can alter the active UI or launch content.
			r.Passed = append(r.Passed, "actuate-interface")
		}
	} else {
		if _, ok := s.(Observer); !ok {
			r.Passed = append(r.Passed, "screenless-floor")
		}
		if _, ok := s.(InputActuator); !ok {
			r.Passed = append(r.Passed, "non-actuating-floor")
		}
	}
	if d.Capabilities[CapProperty].Status == StatusAvailable {
		if _, ok := s.(PropertyActuator); !ok {
			r.Failed = append(r.Failed, "property: declared property capability without PropertyActuator")
		} else if len(d.Properties) == 0 {
			r.Failed = append(r.Failed, "property: available property capability without descriptors")
		} else {
			invalid := false
			for _, descriptor := range d.Properties {
				if descriptor.Name == "" || descriptor.ValueType == "" {
					invalid = true
					break
				}
			}
			if invalid {
				r.Failed = append(r.Failed, "property: descriptor name and value type are required")
			} else {
				r.Passed = append(r.Passed, "property")
			}
		}
	}
	if d.Capabilities[CapScreenControl].Status == StatusAvailable {
		if _, ok := s.(ScreenController); !ok {
			r.Failed = append(r.Failed, "screen-control: declared capability without ScreenController")
		}
		if _, ok := s.(StateReader); !ok {
			r.Failed = append(r.Failed, "screen-control: declared capability without StateReader")
		}
	}
	if len(d.Properties) > 0 {
		if _, ok := s.(StateReader); !ok {
			r.Failed = append(r.Failed, "state-reader: property-bearing strategy without StateReader")
		} else {
			r.Passed = append(r.Passed, "state-reader")
		}
	}
	if d.Capabilities[CapSensor].Status == StatusAvailable {
		if _, ok := s.(SensorReader); !ok {
			r.Failed = append(r.Failed, "sensor: declared sensor capability without SensorReader")
		} else {
			r.Passed = append(r.Passed, "sensor")
		}
	}
	if d.Capabilities[CapMedia].Status == StatusAvailable {
		if _, ok := s.(MediaController); !ok {
			r.Failed = append(r.Failed, "media: declared media capability without MediaController")
		} else {
			r.Passed = append(r.Passed, "media")
		}
	}
	if d.Capabilities[CapPairing].Status == StatusAvailable {
		if _, ok := s.(Pairer); !ok {
			r.Failed = append(r.Failed, "pairing: declared pairing capability without Pairer")
		} else {
			r.Passed = append(r.Passed, "pairing")
		}
	}
	observationMode := d.StateObservation.Mode
	if observationMode == "" {
		observationMode = d.ObservationMode
	}
	if observationMode == "push" {
		if _, ok := s.(StateObserver); !ok {
			r.Failed = append(r.Failed, "state-observation: push mode without StateObserver")
		} else {
			r.Passed = append(r.Passed, "state-observation")
		}
	}
	if len(r.Failed) > 0 {
		r.Status = StatusDegraded
		// ExecutableStepKinds is consumed as a route-selection hint. Once any
		// structural contract check fails, the declaration is not a safe basis
		// for advertising an executable route, even if unrelated steps might
		// happen to work. Keep the failure details, but fail the hint closed.
		r.ExecutableStepKinds = []string{}
	}
	return r
}
