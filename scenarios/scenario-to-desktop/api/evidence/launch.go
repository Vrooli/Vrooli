package evidence

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"scenario-to-desktop-api/smoketest"
)

// Keep performance phases, visual proof and the durable checksum tied to one
// read. A launch producer atomically replaces its snapshots as marks arrive.
type launchTrace struct {
	data   []byte
	kind   string
	phases []deliveryramp.PhaseDuration
	demo   demoLaunchProof
}

type demoLaunchProof struct {
	observed         bool
	missing          string
	shownNS, readyNS int64
}

func readValidatedLaunchTrace(path string, kind smoketest.LaunchRunKind, input smoketest.EvidenceManifestInput) (launchTrace, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return launchTrace{}, fmt.Errorf("read %s launch trace: %w", kind, err)
	}
	var header struct {
		Schema string `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return launchTrace{}, fmt.Errorf("decode %s launch trace: %w", kind, err)
	}
	result := launchTrace{data: data}
	expectedID := input.RunID + ":" + string(kind)
	switch header.Schema {
	case smoketest.PackagedLaunchSchemaVersion:
		sample, err := smoketest.DecodePackagedLaunch(data)
		if err != nil {
			return launchTrace{}, err
		}
		if sample.SampleID != expectedID {
			return launchTrace{}, fmt.Errorf("%s packaged launch sample belongs to a different run or launch kind", kind)
		}
		if sample.Scenario != "" && sample.Scenario != input.ScenarioName {
			return launchTrace{}, fmt.Errorf("%s packaged launch belongs to a different scenario", kind)
		}
		result.kind = string(kind) + "_packaged_launch"
		result.phases = smoketest.PackagedLaunchPhases(sample)
		if kind == smoketest.LaunchRunDemo {
			// first_window can be just the splash. Neither it nor a renderer
			// timing metric stands in for main-process readiness.
			shown, haveShown := sample.Mark(string(smoketest.EventMainWindowShown))
			ready, haveReady := sample.Mark(string(smoketest.EventAppReady))
			switch {
			case !haveShown || shown.Availability.State != "available":
				result.demo.missing = "demo main_window_shown was not observed"
			case !haveReady || ready.Availability.State != "available":
				result.demo.missing = "demo app_ready was not observed"
			default:
				result.demo = demoLaunchProof{observed: true, shownNS: shown.ElapsedNs, readyNS: ready.ElapsedNs}
			}
		}
	case smoketest.LaunchTraceSchemaVersion:
		var trace smoketest.LaunchTrace
		if err := json.Unmarshal(data, &trace); err != nil {
			return launchTrace{}, fmt.Errorf("decode %s launch events: %w", kind, err)
		}
		if trace.RunKind != kind || (trace.RunID != expectedID && trace.RunID != input.RunID+"-"+string(kind)) {
			return launchTrace{}, fmt.Errorf("%s launch trace belongs to a different run or launch kind", kind)
		}
		if err := trace.Validate(); err != nil {
			return launchTrace{}, fmt.Errorf("validate %s launch events: %w", kind, err)
		}
		result.kind = string(kind) + "_launch_trace"
		result.phases = smoketest.LaunchPhases(trace)
		if kind == smoketest.LaunchRunDemo {
			shown, okShown := trace.Event(smoketest.EventMainWindowShown)
			ready, okReady := trace.Event(smoketest.EventAppReady)
			result.demo = demoLaunchProof{observed: okShown && okReady, shownNS: shown.MonotonicNs, readyNS: ready.MonotonicNs}
		}
	default:
		return launchTrace{}, fmt.Errorf("unsupported %s launch trace schema", kind)
	}
	return result, nil
}

func (proof demoLaunchProof) gate(journey *deliveryramp.JourneyResult, usefulRecording bool, startedAt, completedAt time.Time) deliveryramp.GateResult {
	result := gate(deliveryramp.GateVisual, false, "no usable application window was observed", startedAt, completedAt)
	if !proof.observed {
		result.Disposition = deliveryramp.GateUnavailable
		result.Reason = proof.missing
		if result.Reason == "" {
			result.Reason = "demo launch trace is required"
		}
		return result
	}
	if proof.readyNS < proof.shownNS {
		result.Reason = "demo app_ready precedes main_window_shown"
		return result
	}
	if !usefulRecording {
		result.Reason = "visual launch requires a recording with useful frames"
		return result
	}
	if journey != nil {
		for _, step := range journey.Steps {
			if step.Disposition == deliveryramp.StepPassed && step.Geometry != nil && step.Geometry.Width > 0 && step.Geometry.Height > 0 {
				result.Disposition = deliveryramp.GatePassed
				result.Reason = "main_window_shown and app_ready observed with a usable window and useful recording"
				break
			}
		}
	}
	return result
}
