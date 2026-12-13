package scenarioruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/clock"
	"github.com/vrooli/vrooli/internal/tuning"

	apihealth "github.com/vrooli/api-core/health"
	"github.com/vrooli/vrooli/internal/scenario"
)

const (
	healthprobeParameterA = 4096
)

type HealthProbe struct {
	Clock            clock.Clock
	HTTPClient       *http.Client
	MaxResponseBytes int64
	// AllowLegacyHTTP retains lifecycle compatibility with older 2xx health
	// endpoints that do not implement the standard JSON response. Recognized
	// standard responses always retain their actual readiness and status.
	AllowLegacyHTTP bool
}

type HealthProbeInput struct {
	// ArtifactChecks maps selected probe indices to the components whose
	// responses must be retained for promotion.
	ArtifactChecks                    map[int]string
	InstanceID                        string
	Scenario                          string
	HealthConfig                      *scenario.HealthConfig
	Ports                             map[string]int
	ExpectedBuildIdentity             string
	ExpectedRuntimeReleaseID          string
	ExpectedRuntimeReleaseOperationID string
	ExpectedStartOperationID          string
	// AllowUnprovenIdentity keeps availability checks compatible with endpoints
	// that serve health without identity fields. A served identity that differs
	// from the expected one is still a failure; an absent one is not proof of a
	// different incarnation. Startup acceptance leaves this false.
	AllowUnprovenIdentity bool
}

func (p HealthProbe) Probe(ctx context.Context, in HealthProbeInput) HealthSnapshot {
	now := p.now()
	snapshot := HealthSnapshot{
		InstanceID: in.InstanceID,
		Scenario:   in.Scenario,
		Status:     HealthStatusNotConfigured,
		CheckedAt:  &now,
	}
	if in.HealthConfig == nil || len(in.HealthConfig.Checks) == 0 {
		return snapshot
	}

	start := time.Now()
	client := p.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: healthTimeout(in.HealthConfig)}
	}

	var criticalFailure bool
	var nonCriticalFailure bool
	var readiness *bool
	var schemaValid *bool
	var responseJSON string
	var failures []string
	var buildIdentity string
	var runtimeReleaseID string
	var runtimeReleaseOperationID string
	var startOperationID string

	var bundle artifactResponses
	if len(in.ArtifactChecks) > 1 {
		bundle.Responses = make(map[string]json.RawMessage)
	}
	for index, check := range in.HealthConfig.Checks {
		result := p.performCheck(ctx, client, check, in.Ports, in.ExpectedBuildIdentity, in.ExpectedRuntimeReleaseID, in.ExpectedRuntimeReleaseOperationID, in.ExpectedStartOperationID, in.AllowUnprovenIdentity)
		if component, bound := in.ArtifactChecks[index]; bound {
			if len(in.ArtifactChecks) == 1 {
				responseJSON = result.responseJSON
			} else if json.Valid([]byte(result.responseJSON)) {
				bundle.Responses[component] = json.RawMessage(result.responseJSON)
			}
		} else if len(in.ArtifactChecks) == 0 && result.responseJSON != "" && responseJSON == "" {
			responseJSON = result.responseJSON
		}
		if result.schemaValid != nil && schemaValid == nil {
			schemaValid = result.schemaValid
		}
		if result.readiness != nil {
			ready := *result.readiness
			if readiness != nil {
				ready = ready && *readiness
			}
			readiness = &ready
		}
		if result.buildIdentity != "" && buildIdentity == "" {
			buildIdentity = result.buildIdentity
		}
		if runtimeReleaseID == "" {
			runtimeReleaseID = result.runtimeReleaseID
		}
		if runtimeReleaseOperationID == "" {
			runtimeReleaseOperationID = result.runtimeReleaseOperationID
		}
		if startOperationID == "" {
			startOperationID = result.startOperationID
		}
		if result.err == nil {
			if result.status == apihealth.StatusDegraded {
				nonCriticalFailure = true
				if result.degradedDetail != "" {
					failures = append(failures, result.degradedDetail)
				} else {
					failures = append(failures, fmt.Sprintf("health check %q reported degraded without a reason", check.Name))
				}
			}
			if result.status == apihealth.StatusUnhealthy {
				if check.Critical {
					criticalFailure = true
				} else {
					nonCriticalFailure = true
				}
			}
			continue
		}
		failures = append(failures, checkFailureMessage(check, result.err))
		if check.Critical {
			criticalFailure = true
		} else {
			nonCriticalFailure = true
		}
	}
	// Legacy transport responses can participate in availability, but cannot
	// establish served-image identity. At least one recognized standard health
	// endpoint must verify the requested scenario build.
	if expected := strings.TrimSpace(in.ExpectedBuildIdentity); expected != "" && buildIdentity != expected && !(in.AllowUnprovenIdentity && buildIdentity == "") {
		criticalFailure = true
		failures = append(failures, fmt.Sprintf("no standard health endpoint verified expected build identity %q", expected))
	}
	for _, check := range []struct{ name, expected, served string }{
		{"runtime release", in.ExpectedRuntimeReleaseID, runtimeReleaseID},
		{"runtime release selection operation", in.ExpectedRuntimeReleaseOperationID, runtimeReleaseOperationID},
		{"start operation", in.ExpectedStartOperationID, startOperationID},
	} {
		if expected := strings.TrimSpace(check.expected); expected != "" && check.served != expected {
			criticalFailure = true
			failures = append(failures, fmt.Sprintf("%s mismatch: served %q, expected %q", check.name, check.served, expected))
		}
	}

	switch {
	case criticalFailure:
		snapshot.Status = HealthStatusUnhealthy
	case nonCriticalFailure:
		snapshot.Status = HealthStatusDegraded
	default:
		snapshot.Status = HealthStatusHealthy
	}
	if readiness == nil {
		ready := snapshot.Status == HealthStatusHealthy || snapshot.Status == HealthStatusDegraded
		readiness = &ready
	}
	latency := time.Since(start).Milliseconds()
	snapshot.Readiness = readiness
	snapshot.LatencyMillis = &latency
	snapshot.SchemaValid = schemaValid
	if bundle.Responses != nil {
		encoded, err := json.Marshal(bundle)
		if err != nil {
			snapshot.Status = HealthStatusUnhealthy
			failures = append(failures, err.Error())
		}
		responseJSON = string(encoded)
	}
	snapshot.ResponseJSON = responseJSON
	snapshot.Error = boundString(strings.Join(failures, "; "), healthprobeParameterA)
	snapshot.BuildIdentity = buildIdentity
	snapshot.RuntimeReleaseID = runtimeReleaseID
	snapshot.RuntimeReleaseOperationID = runtimeReleaseOperationID
	snapshot.StartOperationID = startOperationID
	if snapshot.Status == HealthStatusDegraded && snapshot.Error == "" {
		snapshot.Error = "health probe reported degraded without a reason"
	}
	return snapshot
}

type checkProbeResult struct {
	status                    string
	readiness                 *bool
	schemaValid               *bool
	responseJSON              string
	err                       error
	degradedDetail            string
	buildIdentity             string
	runtimeReleaseID          string
	runtimeReleaseOperationID string
	startOperationID          string
}

func (p HealthProbe) performCheck(ctx context.Context, client *http.Client, check scenario.HealthCheck, ports map[string]int, expectedBuildIdentity, expectedRuntimeReleaseID, expectedRuntimeReleaseOperationID, expectedStartOperationID string, allowUnprovenIdentity bool) checkProbeResult {
	switch strings.TrimSpace(check.Type) {
	case "", "http":
		return p.performHTTPCheck(ctx, client, check, ports, expectedBuildIdentity, expectedRuntimeReleaseID, expectedRuntimeReleaseOperationID, expectedStartOperationID, allowUnprovenIdentity)
	default:
		if err := scenario.PerformHealthCheck(check, ports); err != nil {
			return checkProbeResult{err: err}
		}
		return checkProbeResult{status: HealthStatusHealthy}
	}
}

func (p HealthProbe) performHTTPCheck(ctx context.Context, client *http.Client, check scenario.HealthCheck, ports map[string]int, expectedBuildIdentity, expectedRuntimeReleaseID, expectedRuntimeReleaseOperationID, expectedStartOperationID string, allowUnprovenIdentity bool) checkProbeResult {
	target, err := scenario.ExpandHealthTarget(check.Target, ports)
	if err != nil {
		return checkProbeResult{err: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return checkProbeResult{err: fmt.Errorf("invalid URL %q: %w", target, err)}
	}
	resp, err := client.Do(req)
	if err != nil {
		return checkProbeResult{err: err}
	}
	defer resp.Body.Close()

	body, truncated, err := readBounded(resp.Body, p.maxResponseBytes())
	if err != nil {
		return checkProbeResult{err: fmt.Errorf("read health response: %w", err)}
	}
	responseJSON := strings.TrimSpace(string(body))
	if truncated {
		responseJSON = boundString(responseJSON, int(p.maxResponseBytes()))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return checkProbeResult{
			responseJSON: responseJSON,
			err:          fmt.Errorf("HTTP %d", resp.StatusCode),
		}
	}
	if responseJSON == "" {
		return checkProbeResult{status: HealthStatusHealthy}
	}

	var decoded apihealth.Response
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&decoded); err != nil {
		valid := false
		if p.AllowLegacyHTTP {
			return checkProbeResult{status: HealthStatusHealthy, schemaValid: &valid, responseJSON: responseJSON}
		}
		return checkProbeResult{
			schemaValid:  &valid,
			responseJSON: responseJSON,
			err:          fmt.Errorf("invalid health response schema: %w", err),
		}
	}
	valid := isRecognizedHealthResponse(decoded)
	if !valid {
		if p.AllowLegacyHTTP {
			// Missing legacy metadata must not erase an explicit negative
			// readiness or status supplied by an otherwise parsed JSON body.
			var partial struct {
				Readiness *bool `json:"readiness"`
			}
			_ = json.Unmarshal(body, &partial)
			status := HealthStatusHealthy
			switch decoded.Status {
			case apihealth.StatusHealthy, apihealth.StatusDegraded, apihealth.StatusUnhealthy:
				status = decoded.Status
			}
			return checkProbeResult{status: status, readiness: partial.Readiness, schemaValid: &valid, responseJSON: responseJSON, degradedDetail: degradedHealthDetail(body)}
		}
		return checkProbeResult{
			schemaValid:  &valid,
			responseJSON: responseJSON,
			err:          fmt.Errorf("invalid health response schema"),
		}
	}
	if expected := strings.TrimSpace(expectedBuildIdentity); expected != "" && decoded.BuildIdentity != expected && !(allowUnprovenIdentity && strings.TrimSpace(decoded.BuildIdentity) == "") {
		return checkProbeResult{
			status:        decoded.Status,
			readiness:     &decoded.Readiness,
			schemaValid:   &valid,
			responseJSON:  responseJSON,
			buildIdentity: decoded.BuildIdentity,
			err:           fmt.Errorf("build identity mismatch: served %q, expected %q", decoded.BuildIdentity, expected),
		}
	}
	for _, identity := range []struct{ name, expected, served string }{
		{"runtime release", expectedRuntimeReleaseID, decoded.RuntimeReleaseID},
		{"runtime release selection operation", expectedRuntimeReleaseOperationID, decoded.RuntimeReleaseOperationID},
		{"start operation", expectedStartOperationID, decoded.StartOperationID},
	} {
		if expected := strings.TrimSpace(identity.expected); expected != "" && identity.served != expected && !(allowUnprovenIdentity && strings.TrimSpace(identity.served) == "") {
			return checkProbeResult{
				status: decoded.Status, readiness: &decoded.Readiness, schemaValid: &valid,
				responseJSON: responseJSON, buildIdentity: decoded.BuildIdentity,
				runtimeReleaseID:          decoded.RuntimeReleaseID,
				runtimeReleaseOperationID: decoded.RuntimeReleaseOperationID,
				startOperationID:          decoded.StartOperationID,
				err:                       fmt.Errorf("%s mismatch: served %q, expected %q", identity.name, identity.served, expected),
			}
		}
	}
	var degradation error
	if decoded.Status == apihealth.StatusDegraded {
		if detail := degradedHealthDetail(body); detail != "" {
			degradation = fmt.Errorf("%s", detail)
		}
	}
	return checkProbeResult{
		status:                    decoded.Status,
		readiness:                 &decoded.Readiness,
		schemaValid:               &valid,
		responseJSON:              responseJSON,
		buildIdentity:             decoded.BuildIdentity,
		runtimeReleaseID:          decoded.RuntimeReleaseID,
		runtimeReleaseOperationID: decoded.RuntimeReleaseOperationID,
		startOperationID:          decoded.StartOperationID,
		degradedDetail: func() string {
			if degradation == nil {
				return ""
			}
			return degradation.Error()
		}(),
	}
}

// degradedHealthDetail preserves the actionable error already supplied by a
// scenario health response. The control plane must not reduce a degraded
// verdict to an empty health_error merely because the response is otherwise
// schema-valid.
func degradedHealthDetail(body []byte) string {
	var payload struct {
		Functional *struct {
			Healthy bool   `json:"healthy"`
			Reason  string `json:"reason"`
		} `json:"functional"`
		Dependencies map[string]struct {
			Error any `json:"error"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	if payload.Functional != nil && !payload.Functional.Healthy {
		if reason := strings.TrimSpace(payload.Functional.Reason); reason != "" {
			return "functional: " + reason
		}
	}
	for name, dependency := range payload.Dependencies {
		if dependency.Error == nil {
			continue
		}
		var detail string
		switch value := dependency.Error.(type) {
		case string:
			detail = strings.TrimSpace(value)
		default:
			detail = strings.TrimSpace(fmt.Sprint(value))
		}
		if detail != "" {
			return name + ": " + detail
		}
	}
	return ""
}

func (p HealthProbe) now() time.Time {
	if p.Clock == nil {
		return clock.Real{}.Now()
	}
	return p.Clock.Now().UTC()
}

func (p HealthProbe) maxResponseBytes() int64 {
	if p.MaxResponseBytes <= 0 {
		return DefaultMaxHealthResponseBytes
	}
	return p.MaxResponseBytes
}

func healthTimeout(health *scenario.HealthConfig) time.Duration {
	if health != nil && health.Timeout > 0 {
		return time.Duration(health.Timeout) * time.Millisecond
	}
	return tuning.ServiceHealthTimeout()
}

func isRecognizedHealthResponse(resp apihealth.Response) bool {
	if strings.TrimSpace(resp.Service) == "" || strings.TrimSpace(resp.Timestamp) == "" {
		return false
	}
	switch resp.Status {
	case apihealth.StatusHealthy, apihealth.StatusDegraded, apihealth.StatusUnhealthy:
		return true
	default:
		return false
	}
}

func readBounded(r io.Reader, max int64) ([]byte, bool, error) {
	if max <= 0 {
		max = DefaultMaxHealthResponseBytes
	}
	limited := io.LimitReader(r, max+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, false, err
	}
	if int64(len(body)) <= max {
		return body, false, nil
	}
	return body[:max], true, nil
}

func checkFailureMessage(check scenario.HealthCheck, err error) string {
	name := strings.TrimSpace(check.Name)
	if name == "" {
		name = strings.TrimSpace(check.Target)
	}
	if name == "" {
		name = strings.TrimSpace(check.Type)
	}
	if name == "" {
		name = "health_check"
	}
	return fmt.Sprintf("%s: %v", name, err)
}

func boundString(value string, max int) string {
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max]
}
