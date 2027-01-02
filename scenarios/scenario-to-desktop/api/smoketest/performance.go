package smoketest

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

type phasePair struct {
	name       string
	start, end LaunchEventName
}

var launchPhasePairs = []phasePair{
	{name: "process_to_splash_first_paint", start: EventDemoSpawn, end: EventSplashFirstPaint},
	{name: "splash_to_app_ready", start: EventSplashFirstPaint, end: EventAppReady},
	{name: "runtime_spawn_to_ready", start: EventRuntimeSpawned, end: EventRuntimeReady},
	{name: "server_to_app_ready", start: EventServerReady, end: EventAppReady},
}

func launchPhaseDurations(path string, kind LaunchRunKind) ([]deliveryramp.PhaseDuration, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s launch trace: %w", kind, err)
	}
	var header struct {
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return nil, fmt.Errorf("decode %s launch evidence: %w", kind, err)
	}
	if header.SchemaVersion == PackagedLaunchSchemaVersion {
		sample, err := DecodePackagedLaunch(data)
		if err != nil {
			return nil, fmt.Errorf("%s launch: %w", kind, err)
		}
		return PackagedLaunchPhases(sample), nil
	}
	var trace LaunchTrace
	if err := json.Unmarshal(data, &trace); err != nil {
		return nil, fmt.Errorf("decode %s legacy launch trace: %w", kind, err)
	}
	if err := trace.Validate(); err != nil {
		return nil, fmt.Errorf("validate %s legacy launch trace: %w", kind, err)
	}
	if trace.RunKind != kind {
		return nil, fmt.Errorf("expected %s launch, received %s", kind, trace.RunKind)
	}
	return LaunchPhases(trace), nil
}

// Both the smoke status and retained evidence use these exact segments.
// A shown window or an interactive renderer is a separate observation.
func LaunchPhases(trace LaunchTrace) []deliveryramp.PhaseDuration {
	return measuredPhases(trace.Segment)
}

func PackagedLaunchPhases(sample PackagedLaunchSample) []deliveryramp.PhaseDuration {
	return measuredPhases(sample.segment)
}

func measuredPhases(segment func(LaunchEventName, LaunchEventName) (time.Duration, error)) []deliveryramp.PhaseDuration {
	phases := make([]deliveryramp.PhaseDuration, len(launchPhasePairs))
	for index, pair := range launchPhasePairs {
		phase := &phases[index]
		phase.Name = pair.name
		duration, err := segment(pair.start, pair.end)
		if err != nil {
			phase.Reason = err.Error()
			continue
		}
		phase.Available = true
		phase.DurationMs = duration.Milliseconds()
	}
	return phases
}

func packagedMarkName(event LaunchEventName) string {
	switch event {
	case EventDemoSpawn:
		return "process_spawn"
	case EventRuntimeSpawned:
		return "runtime_spawn"
	case EventServerReady:
		return "ui_server_ready"
	default:
		return string(event)
	}
}

func (sample PackagedLaunchSample) segment(start, end LaunchEventName) (time.Duration, error) {
	elapsed := func(event LaunchEventName) (int64, error) {
		name := packagedMarkName(event)
		mark, ok := sample.Mark(name)
		if !ok {
			return 0, fmt.Errorf("packaged launch mark %q is missing", name)
		}
		if mark.Availability.State != "available" {
			return 0, fmt.Errorf("%s: %s", name, mark.Availability.Reason)
		}
		return mark.ElapsedNs, nil
	}
	a, err := elapsed(start)
	if err != nil {
		return 0, err
	}
	b, err := elapsed(end)
	if err != nil {
		return 0, err
	}
	if b < a {
		return 0, fmt.Errorf("packaged launch segment %q to %q is reversed", start, end)
	}
	return time.Duration(b - a), nil
}

func performanceStatus(protocol, demo []deliveryramp.PhaseDuration, protocolErr, demoErr error) (string, string) {
	if protocolErr != nil || demoErr != nil {
		reason := ""
		if protocolErr != nil {
			reason = protocolErr.Error()
		}
		if demoErr != nil {
			if reason != "" {
				reason += "; "
			}
			reason += demoErr.Error()
		}
		return "degraded", reason
	}
	if len(protocol) == 0 && len(demo) == 0 {
		return "unmeasured", "launch traces were not persisted"
	}
	return "measured", ""
}

func refreshPerformanceStatus(status *Status) {
	protocol, protocolErr := launchPhaseDurations(packagedLaunchPath(status.SmokeTestID, "protocol"), LaunchRunProtocol)
	demo, demoErr := launchPhaseDurations(packagedLaunchPath(status.SmokeTestID, "demo"), LaunchRunDemo)
	status.ProtocolPhases, status.DemoPhases = protocol, demo
	status.PerformanceStatus, status.PerformanceReason = performanceStatus(protocol, demo, protocolErr, demoErr)
}
