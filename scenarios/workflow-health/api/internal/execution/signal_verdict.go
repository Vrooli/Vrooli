package execution

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
)

// consoleCaptureFinding turns requested console observation into a verdict.
// The timeline receipt is required on every step so a quiet result cannot be
// confused with an omitted capture. Error messages are kept in the artifact;
// this summary reports only step identities to avoid copying page data into
// the top-level validation error.
func consoleCaptureFinding(timeline *bastimeline.ExecutionTimeline) string {
	if timeline == nil || len(timeline.GetEntries()) == 0 {
		return "console observation returned no timeline steps"
	}
	var missing []string
	var errorSteps []string
	for _, entry := range timeline.GetEntries() {
		if entry == nil {
			missing = append(missing, "unknown step")
			continue
		}
		if entry.GetTelemetry().GetConsoleLogArtifact() == nil {
			missing = append(missing, consoleStepIdentity(entry))
		}
		for _, artifact := range entry.GetAggregates().GetArtifacts() {
			if artifact == nil || artifact.GetType() != basbase.ArtifactType_ARTIFACT_TYPE_CONSOLE_LOG {
				continue
			}
			level := artifact.GetPayload()["level"]
			if level != nil && strings.EqualFold(strings.TrimSpace(level.GetStringValue()), "error") {
				errorSteps = append(errorSteps, consoleStepIdentity(entry))
			}
		}
	}

	var findings []string
	if len(errorSteps) > 0 {
		findings = append(findings, fmt.Sprintf("captured %d browser console error(s) at %s", len(errorSteps), strings.Join(errorSteps, ", ")))
	}
	if len(missing) > 0 {
		findings = append(findings, fmt.Sprintf("console capture receipt missing on %d step(s): %s", len(missing), strings.Join(missing, ", ")))
	}
	return strings.Join(findings, "; ")
}

func consoleStepIdentity(entry *bastimeline.TimelineEntry) string {
	if node := strings.TrimSpace(entry.GetNodeId()); node != "" {
		return fmt.Sprintf("step %q", node)
	}
	if entry.StepIndex != nil {
		return fmt.Sprintf("step %d", entry.GetStepIndex())
	}
	return "unknown step"
}

// networkCaptureFinding fails a captured journey when a request fails or a
// response is unsuccessful. The request URL is reduced to its path so query
// values and other page data do not escape into the top-level run summary.
func networkCaptureFinding(timeline *bastimeline.ExecutionTimeline) string {
	if timeline == nil || len(timeline.GetEntries()) == 0 {
		return "network observation returned no timeline steps"
	}
	var missing []string
	var failures []string
	for _, entry := range timeline.GetEntries() {
		if entry == nil {
			missing = append(missing, "unknown step")
			continue
		}
		if entry.GetTelemetry().GetNetworkEventArtifact() == nil {
			missing = append(missing, consoleStepIdentity(entry))
		}
		for _, artifact := range entry.GetAggregates().GetArtifacts() {
			if artifact == nil || artifact.GetType() != basbase.ArtifactType_ARTIFACT_TYPE_NETWORK_EVENT {
				continue
			}
			payload := artifact.GetPayload()
			eventType := strings.ToLower(strings.TrimSpace(payload["type"].GetStringValue()))
			status := int(payload["status"].GetIntValue())
			okValue := payload["ok"].GetBoolValue()
			failure := strings.TrimSpace(payload["failure"].GetStringValue())
			failed := eventType == "failure" || failure != "" ||
				(eventType == "response" && (status >= 400 || !okValue))
			if !failed {
				continue
			}
			method := strings.ToUpper(strings.TrimSpace(payload["method"].GetStringValue()))
			path := safeNetworkPath(payload["url"].GetStringValue())
			detail := strings.TrimSpace(strings.Join([]string{method, path}, " "))
			if status > 0 {
				detail += " (HTTP " + strconv.Itoa(status) + ")"
			} else if eventType == "failure" {
				detail += " (request failed)"
			}
			failures = append(failures, consoleStepIdentity(entry)+": "+detail)
		}
	}

	var findings []string
	if len(failures) > 0 {
		findings = append(findings, fmt.Sprintf("captured %d unsuccessful network event(s) at %s", len(failures), strings.Join(failures, ", ")))
	}
	if len(missing) > 0 {
		findings = append(findings, fmt.Sprintf("network capture receipt missing on %d step(s): %s", len(missing), strings.Join(missing, ", ")))
	}
	return strings.Join(findings, "; ")
}

func safeNetworkPath(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err == nil {
		if path := u.EscapedPath(); path != "" {
			return path
		}
	}
	path := strings.TrimSpace(strings.SplitN(raw, "?", 2)[0])
	if path == "" {
		return "[unknown path]"
	}
	return path
}

func appendRunError(existing, finding string) string {
	existing = strings.TrimSpace(existing)
	finding = strings.TrimSpace(finding)
	if existing == "" {
		return finding
	}
	if finding == "" {
		return existing
	}
	return existing + "; " + finding
}
