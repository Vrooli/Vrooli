package uiruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	urlpkg "net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/browsercapture"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/readinessprofile"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	visualpb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"

	"ui-health/internal/evidence"
	"ui-health/internal/services/manifestvalidation"
	"ui-health/internal/visualhealth"
)

const deviceControlScenarioID = "device-control"

const defaultRuntimeGroupTimeout = 120 * time.Second

type viewportProfile struct {
	id     string
	width  int
	height int
}

var runtimeViewportProfiles = []viewportProfile{
	{id: "desktop", width: defaultViewportWidth, height: defaultViewportHeight},
	{id: "mobile", width: 360, height: 800},
}

// Runner is the production runtime/render Checker. It resolves the target UI,
// drives the iframe-bridge handshake workflow on Device Control, and maps the verdict to
// findings. Missing infrastructure degrades to skipped findings.
type Runner struct {
	browser browserRunner
	vision  visionJudge
	// resolveUI returns the target scenario's running UI base URL (or an error /
	// empty when it is not up).
	resolveUI        func(ctx context.Context, scenario string) (string, error)
	log              *log.Logger
	runtimeTimeout   time.Duration
	readinessProfile func(context.Context, string) (*readinessProfile, error)
}

// New constructs the production runtime checker over Device Control + discovery.
func New(logger *log.Logger) *Runner {
	if logger == nil {
		logger = log.Default()
	}
	resolver := discovery.NewResolver(discovery.ResolverConfig{})
	vision := newGatewayVisionJudge(func(ctx context.Context) (visionRunClient, error) {
		base, err := resolver.ResolveScenarioURLDefault(ctx, "ai-gateway")
		if err != nil {
			return nil, err
		}
		return inferenceconnect.NewInferenceServiceClient(&http.Client{Timeout: 90 * time.Second}, base), nil
	})
	owner := browsercapture.Owner(120 * time.Second).HTTP
	runner := &Runner{
		vision: vision,
		browser: &connectRunner{
			resolveBrowser: func(ctx context.Context) (string, error) {
				return browserOrigin(ctx, owner)
			},
			startBrowser: startBrowserScenario,
			httpClient:   owner,
		},
		resolveUI: func(ctx context.Context, scenario string) (string, error) {
			return resolver.ResolveScenarioURL(ctx, scenario, "UI_PORT")
		},
		log:            logger,
		runtimeTimeout: defaultRuntimeGroupTimeout,
	}
	profileReader := readinessprofile.NewClient()
	runner.readinessProfile = func(ctx context.Context, scenario string) (*readinessProfile, error) {
		profile, err := profileReader.GetReadinessProfile(ctx, scenario, "")
		if err != nil || profile == nil {
			return nil, err
		}
		return (*readinessProfile)(profile), nil
	}
	return runner
}

// Check runs the runtime/render group. It never returns an error; infra absence
// becomes a skipped finding so the single report still carries the static groups.
func (r *Runner) Check(ctx context.Context, in Input) []manifestvalidation.Finding {
	ctx = withVisionRunCircuit(ctx)
	ctx = withBrowserStartAttempt(ctx)
	url, err := r.resolveUI(ctx, in.Scenario)
	if err != nil || strings.TrimSpace(url) == "" {
		return []manifestvalidation.Finding{skip(
			"runtime_skipped_ui_unavailable",
			in.ScenarioDir,
			fmt.Sprintf("runtime render skipped: target UI for %q is not running/resolvable (%s)", in.Scenario, errText(err)),
		)}
	}

	var profile *readinessProfile
	if r.readinessProfile != nil {
		if resolved, profileErr := r.readinessProfile(ctx, in.Scenario); profileErr == nil {
			profile = resolved
		}
	}
	routes := []string{"/"}
	if declared := profile.routes(); len(declared) > 0 {
		routes = declared
	}
	var findings []manifestvalidation.Finding
	for _, route := range profile.unresolvedRouteTemplates() {
		findings = append(findings, manifestvalidation.Finding{
			Severity:   manifestvalidation.SeverityInfo,
			Code:       "runtime_route_template_skipped",
			Location:   runtimeURLForRoute(url, route),
			Message:    fmt.Sprintf("route template %q has no concrete runtimeRoutes example, so it was not visited", route),
			Suggestion: "Declare a concrete runtimeRoutes URL for this page so served UX validation can capture it without testing a placeholder identity.",
		})
	}
	var census []PagePatternCensus
	for _, route := range routes {
		targetURL := runtimeURLForRoute(url, route)
		routeFindings, routeCensus := r.checkProfiles(ctx, in.Scenario, route, targetURL, profile.requiredSurfacesForRoute(route))
		if profile != nil {
			routeFindings = filterGeometryOptOutFindings(routeFindings, readinessprofile.GeometryOptOutCodesForRoute(profile.Pages, route))
		}
		findings = append(findings, routeFindings...)
		census = append(census, routeCensus...)
	}
	outliers := CompareScenarioCensus(census, 0.5)
	outlierPages := make(map[string]bool, len(outliers))
	for _, outlier := range outliers {
		outlierPages[pageCensusKey(outlier.Route, outlier.Viewport)] = true
		location := runtimeURLForRoute(url, outlier.Route)
		if strings.TrimSpace(outlier.ScreenshotRef) != "" {
			location = outlier.ScreenshotRef
		}
		code := "scenario_pattern_outlier"
		severity := manifestvalidation.SeverityWarning
		message := fmt.Sprintf("%s differs from the declared scenario design tokens on %s (%s viewport, rank score %.2f)", outlier.Pattern, outlier.Route, outlier.Viewport, outlier.Score)
		if outlier.Property != "" {
			// A flat token inventory and matching selector candidates do not prove
			// which declaration won the CSS cascade. Keep this measurement visible,
			// but do not present a token-list mismatch as a confirmed UX warning.
			code = "scenario_token_candidate"
			severity = manifestvalidation.SeverityInfo
			sourceSelectors := "none captured"
			if len(outlier.SourceSelectors) > 0 {
				sourceSelectors = strings.Join(outlier.SourceSelectors, ", ")
			}
			message = fmt.Sprintf("possible token mismatch: %s %s value %q has no exact match in the captured scenario token values on %s (%s viewport, observed %d times; captured pattern: %s; source selector candidates: %s; winning declaration not verified)", outlier.ElementFamily, outlier.Property, outlier.Pattern, outlier.Route, outlier.Viewport, outlier.ObservedCount, outlier.ElementPattern, sourceSelectors)
		} else if outlier.Family != "" {
			message = fmt.Sprintf("%s style %q differs from dominant style %q on %s (%s viewport, rank score %.2f)", outlier.Family, outlier.Pattern, outlier.DominantPattern, outlier.Route, outlier.Viewport, outlier.Score)
		}
		findings = append(findings, manifestvalidation.Finding{
			Severity:   severity,
			Code:       code,
			Location:   location,
			Message:    message,
			Suggestion: "Open the served screenshot at the finding location, then compare this page with the scenario's other routes and current React Component Library tokens.",
		})
	}
	for _, page := range census {
		if outlierPages[pageCensusKey(page.Route, page.Viewport)] {
			continue
		}
		if finding, ok := pageScreenshotEvidence(page); ok {
			findings = append(findings, finding)
		}
	}
	return rankUXFindings(findings)
}

// rankUXFindings gives screenshot-backed critic results one stable rank across
// every route and viewport examined by this phase. Other findings retain their
// source order and never receive a fabricated UX identity.
func rankUXFindings(findings []manifestvalidation.Finding) []manifestvalidation.Finding {
	type rankedEvidence struct {
		evidence   *commonv1.AssessmentEvidence
		confidence float64
	}
	var ranked []rankedEvidence
	for i := range findings {
		for _, evidence := range findings[i].Evidence {
			if evidence == nil || evidence.Kind != "ui_health_result.v1" || len(evidence.Payload) == 0 {
				continue
			}
			var payload map[string]any
			if json.Unmarshal(evidence.Payload, &payload) != nil || payload == nil {
				continue
			}
			confidence, ok := payload["confidence"].(float64)
			if !ok || confidence < 0 || confidence > 1 {
				delete(payload, "rank")
				if encoded, err := json.Marshal(payload); err == nil {
					evidence.Payload = encoded
				}
				continue
			}
			ranked = append(ranked, rankedEvidence{evidence: evidence, confidence: confidence})
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].confidence > ranked[j].confidence })
	for index, item := range ranked {
		var payload map[string]any
		if json.Unmarshal(item.evidence.Payload, &payload) != nil {
			continue
		}
		payload["rank"] = index + 1
		if encoded, err := json.Marshal(payload); err == nil {
			item.evidence.Payload = encoded
		}
	}
	return findings
}

func pageCensusKey(route, viewport string) string {
	return route + "\x00" + viewport
}

func pageScreenshotEvidence(page PagePatternCensus) (manifestvalidation.Finding, bool) {
	ref := strings.TrimSpace(page.ScreenshotRef)
	parsed, err := urlpkg.Parse(ref)
	if err != nil || parsed == nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return manifestvalidation.Finding{}, false
	}
	route := page.Route
	if strings.TrimSpace(route) == "" {
		route = "/"
	}
	viewport := page.Viewport
	if strings.TrimSpace(viewport) == "" {
		viewport = "unknown"
	}
	return manifestvalidation.Finding{
		Severity:   manifestvalidation.SeverityInfo,
		Code:       "runtime_page_capture",
		Location:   ref,
		Message:    fmt.Sprintf("Served screenshot captured for %s at the %s viewport; no scenario pattern outlier was reported for this page.", route, viewport),
		Suggestion: "Use this image as page evidence; a capture with no pattern outlier is not a complete UX verdict.",
	}, true
}

func runtimeURLForRoute(base, route string) string {
	u, err := urlpkg.Parse(base)
	if err != nil || strings.TrimSpace(route) == "" {
		return base
	}
	routeURL, err := urlpkg.Parse(route)
	if err != nil {
		return base
	}
	if !strings.HasPrefix(routeURL.Path, "/") {
		routeURL.Path = "/" + routeURL.Path
		if routeURL.RawPath != "" {
			routeURL.RawPath = "/" + routeURL.RawPath
		}
	}
	u.Path, u.RawPath, u.RawQuery, u.Fragment = routeURL.Path, routeURL.RawPath, routeURL.RawQuery, ""
	return u.String()
}

type profileResult struct {
	index    int
	findings []manifestvalidation.Finding
	census   PagePatternCensus
	err      error
}

func (r *Runner) checkProfiles(ctx context.Context, scenario, route, url string, expected []requiredSurface) ([]manifestvalidation.Finding, []PagePatternCensus) {
	runCtx, cancel := r.runtimeContext(ctx)
	defer cancel()

	results := make([]profileResult, len(runtimeViewportProfiles))
	resultCh := make(chan profileResult, len(runtimeViewportProfiles))
	sem := make(chan struct{}, 2)
	var wg sync.WaitGroup
	for i, profile := range runtimeViewportProfiles {
		wg.Add(1)
		go func(index int, p viewportProfile) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-runCtx.Done():
				resultCh <- profileResult{index: index, err: runCtx.Err()}
				return
			}
			resultCh <- r.checkProfile(runCtx, url, index, p, expected)
		}(i, profile)
	}
	go func() {
		wg.Wait()
		close(resultCh)
	}()

	completed := 0
	for completed < len(runtimeViewportProfiles) {
		select {
		case res, ok := <-resultCh:
			if !ok {
				completed = len(runtimeViewportProfiles)
				break
			}
			results[res.index] = res
			completed++
		case <-runCtx.Done():
			var all []manifestvalidation.Finding
			for _, res := range results {
				all = append(all, res.findings...)
			}
			return appendRuntimeSkip(all, url, runCtx.Err()), nil
		}
	}

	var all []manifestvalidation.Finding
	var census []PagePatternCensus
	var browserErr error
	for _, res := range results {
		all = append(all, res.findings...)
		if res.census.Patterns != nil {
			res.census.Scenario, res.census.Route = scenario, route
			census = append(census, res.census)
		}
		if res.err != nil {
			browserErr = res.err
		}
	}
	if browserErr != nil {
		return appendRuntimeSkip(all, url, browserErr), census
	}
	return all, census
}

func (r *Runner) runtimeContext(ctx context.Context) (context.Context, context.CancelFunc) {
	timeout := r.runtimeTimeout
	if timeout <= 0 {
		timeout = defaultRuntimeGroupTimeout
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= timeout {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, timeout)
}

func (r *Runner) checkProfile(ctx context.Context, url string, index int, profile viewportProfile, expected []requiredSurface) profileResult {
	def := buildHandshakeWorkflow(url, nil, expected, 0, profile.width, profile.height)
	res, err := r.browser.Run(ctx, def)
	if err != nil {
		return profileResult{index: index, err: err}
	}
	if res == nil {
		return profileResult{index: index, findings: []manifestvalidation.Finding{
			evidenceIncompleteFinding(safePageRoute(url), profile.id, []string{"runtime result"}),
		}}
	}
	ev := res.evidenceFor(url)
	proof := captureEvidence(res, profile)
	if res.executionError != "" && !res.handshakeSignaled {
		return profileResult{index: index, findings: []manifestvalidation.Finding{{
			Severity:   manifestvalidation.SeverityError,
			Code:       "runtime_bas_execution_failed",
			Location:   safePageRoute(url),
			Message:    fmt.Sprintf("Device Control execution failed before the iframe handshake [%s]", profile.id),
			Suggestion: "Use the execution locator to inspect the Device Control timeline and repair the executor or browser-session failure.",
			Evidence:   []*commonv1.AssessmentEvidence{proof},
		}}}
	}
	visualFinds := applyVisualHealth(&ev, res.visualStep(url, profile.id))
	if r.vision != nil {
		visualFinds = append(visualFinds, r.vision.Check(ctx, res.screenshotPNG, profile.width, profile.height, url, profile.id, res.screenshotRef, res.layoutJSON)...)
	}
	finds := findingsFromEvidence(ev, profile.id)
	finds = append(finds, readinessSurfaceFindings(res.layoutJSON, expected, url, profile.id)...)
	if missing := missingEvidenceArtifacts(res, profile); len(missing) > 0 {
		finds = append([]manifestvalidation.Finding{evidenceIncompleteFinding(url, profile.id, missing)}, finds...)
	}
	finds = append(finds, visualFinds...)
	for i := range finds {
		if finds[i].Code != "runtime_render_ok" {
			finds[i].Evidence = append(finds[i].Evidence, proof)
		}
	}
	screenshotRef := res.screenshotRef
	if len(res.screenshotPNG) == 0 {
		screenshotRef = ""
	}
	return profileResult{index: index, findings: finds, census: pageCensus(res.layoutJSON, url, profile.id, screenshotRef)}
}

// missingEvidenceArtifacts defines the evidence floor for a runtime render
// claim. A successful handshake proves only that the iframe booted; it cannot
// prove a rendered mobile or desktop surface was actually inspected.
func missingEvidenceArtifacts(res *runResult, profile viewportProfile) []string {
	if res == nil {
		return []string{"runtime result"}
	}
	missing := make([]string, 0, 5)
	if len(res.screenshotPNG) == 0 {
		missing = append(missing, "downloadable screenshot")
	}
	if strings.TrimSpace(res.domHTML) == "" {
		missing = append(missing, "DOM snapshot")
	}
	if strings.TrimSpace(res.layoutJSON) == "" {
		missing = append(missing, "layout snapshot")
	}
	if res.viewportWidth != int32(profile.width) || res.viewportHeight != int32(profile.height) {
		missing = append(missing, "viewport provenance")
	}
	if !res.handshakeSignaled {
		missing = append(missing, "interaction/handshake evidence")
	}
	return missing
}

func evidenceIncompleteFinding(url, profileID string, missing []string) manifestvalidation.Finding {
	profileSuffix := ""
	if profileID != "" {
		profileSuffix = " [" + profileID + "]"
	}
	return manifestvalidation.Finding{
		Severity:   manifestvalidation.SeverityInfo,
		Code:       "runtime_evidence_incomplete",
		Location:   url,
		Message:    fmt.Sprintf("runtime render evidence is incomplete%s: missing %s", profileSuffix, strings.Join(missing, ", ")),
		Suggestion: "Repair the Device Control artifact channel and rerun execution-enabled validation; incomplete runtime evidence is not a visual pass.",
	}
}

func appendRuntimeSkip(findings []manifestvalidation.Finding, location string, err error) []manifestvalidation.Finding {
	var unavailable *runtimeUnavailableError
	if errors.As(err, &unavailable) && unavailable.stage == runtimeUnavailableStart {
		diagnostic := runtimeUnavailableDiagnostic{
			SchemaVersion: 1,
			Stage:         unavailable.stage,
			CorrelationID: unavailable.attemptID,
			TransportKind: unavailable.transportKind,
			ConnectCode:   unavailable.connectCode,
		}
		finding := manifestvalidation.Finding{
			Severity:   manifestvalidation.SeverityError,
			Code:       "runtime_bas_start_failed",
			Location:   location,
			Message:    fmt.Sprintf("runtime render could not start device-control (correlation=%s)", diagnostic.CorrelationID),
			Suggestion: "Inspect the Device Control scenario start operation and restore its API health before rerunning execution-enabled validation.",
		}
		if encoded, marshalErr := json.Marshal(diagnostic); marshalErr == nil {
			finding.Evidence = []*commonv1.AssessmentEvidence{{
				Kind:    "ui_health_runtime_unavailable.v1",
				Summary: "Device Control lifecycle start failed",
				Payload: encoded,
			}}
		}
		return append(findings, finding)
	}
	message := "runtime render skipped: device-control is unavailable; static checks still ran"
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		message = "runtime render skipped: runtime deadline reached before all viewport profiles completed; static checks still ran"
	}
	finding := skip("runtime_skipped_bas_unavailable", location, message)
	if errors.As(err, &unavailable) {
		diagnostic := runtimeUnavailableDiagnostic{
			SchemaVersion: 1,
			Stage:         unavailable.stage,
			CorrelationID: unavailable.attemptID,
			ExecutionID:   unavailable.executionID,
			TransportKind: unavailable.transportKind,
			ConnectCode:   unavailable.connectCode,
		}
		finding.Message = fmt.Sprintf("runtime render could not collect Device Control evidence (stage=%s, correlation=%s); static checks still ran", diagnostic.Stage, diagnostic.CorrelationID)
		finding.Suggestion = "Inspect Device Control request logs using the correlation ID and resolve the reported request stage before rerunning execution-enabled validation."
		if encoded, err := json.Marshal(diagnostic); err == nil {
			finding.Evidence = []*commonv1.AssessmentEvidence{{
				Kind:    "ui_health_runtime_unavailable.v1",
				Summary: "Device Control runtime collection stopped at " + string(diagnostic.Stage),
				Payload: encoded,
			}}
		}
	}
	return append(findings, finding)
}

type runtimeUnavailableDiagnostic struct {
	SchemaVersion int                     `json:"schemaVersion"`
	Stage         runtimeUnavailableStage `json:"stage"`
	CorrelationID string                  `json:"correlationId"`
	ExecutionID   string                  `json:"executionId,omitempty"`
	TransportKind string                  `json:"transportKind,omitempty"`
	ConnectCode   string                  `json:"connectCode,omitempty"`
}

func (r *runResult) visualStep(url, profileID string) *visualpb.VisualStepArtifact {
	stepID := "runtime-render"
	if profileID != "" {
		stepID += "-" + profileID
	}
	if r == nil {
		return &visualpb.VisualStepArtifact{StepId: stepID, Url: url}
	}
	step := &visualpb.VisualStepArtifact{
		StepId:        stepID,
		Url:           url,
		ScreenshotPng: r.screenshotPNG,
		DomHtml:       r.domHTML,
		LayoutJson:    r.layoutJSON,
		ScreenshotRef: &visualpb.ArtifactRef{Uri: r.screenshotRef},
	}
	if r.viewportWidth > 0 || r.viewportHeight > 0 {
		step.Viewport = &visualpb.Viewport{Width: r.viewportWidth, Height: r.viewportHeight}
	}
	for _, entry := range r.network {
		status := int32(0)
		if entry.Status != nil {
			status = int32(*entry.Status)
		}
		step.Network = append(step.Network, &visualpb.NetworkEntry{
			Url:          entry.URL,
			Method:       entry.Method,
			ResourceType: entry.ResourceType,
			Status:       status,
			ErrorText:    entry.ErrorText,
		})
	}
	return step
}

func applyVisualHealth(ev *evidence.Evidence, step *visualpb.VisualStepArtifact) []manifestvalidation.Finding {
	if ev == nil || step == nil {
		return nil
	}
	resp := visualhealth.DefaultAnalyzer().Analyze(&visualpb.AnalyzeArtifactsRequest{
		Steps: []*visualpb.VisualStepArtifact{step},
	})
	var details []manifestvalidation.Finding
	for _, finding := range resp.GetFindings() {
		if isRenderBreakingVisualFinding(finding) && !ev.RenderBroken {
			ev.RenderBroken = true
			ev.RenderBrokenReason = firstNonEmpty(finding.GetEvidence(), finding.GetMessage())
		}
		details = append(details, visualFindingToManifest(finding))
	}
	return details
}

// isRenderBreakingVisualFinding distinguishes a failed render from a visual
// quality failure. Layout and safe-area findings remain error findings, but
// they must not be summarized as a blank or solid-color render.
func isRenderBreakingVisualFinding(finding *visualpb.VisualFinding) bool {
	if finding == nil || finding.GetSeverity() != visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR {
		return false
	}
	switch finding.GetCode() {
	case "visual_pixel_blank", "visual_dom_blank", "visual_broken_asset", "visual_stuck_loading":
		return true
	default:
		return false
	}
}

func visualFindingToManifest(finding *visualpb.VisualFinding) manifestvalidation.Finding {
	if finding == nil {
		return manifestvalidation.Finding{}
	}
	return manifestvalidation.Finding{
		Severity:   manifestvalidation.SeverityFromLabel(visualSeverityLabel(finding.GetSeverity())),
		Code:       finding.GetCode(),
		Location:   finding.GetLocation(),
		Message:    strings.TrimSpace(finding.GetMessage() + " " + finding.GetEvidence()),
		Suggestion: finding.GetRemediation(),
	}
}

func visualSeverityLabel(severity visualpb.VisualSeverity) string {
	switch severity {
	case visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR:
		return "error"
	case visualpb.VisualSeverity_VISUAL_SEVERITY_WARNING:
		return "warning"
	default:
		return "info"
	}
}

// findingsFromEvidence runs the shared verdict and maps it to ui-health findings.
func findingsFromEvidence(ev evidence.Evidence, profileID string) []manifestvalidation.Finding {
	v := evidence.Analyze(ev)
	profileSuffix := ""
	if profileID != "" {
		profileSuffix = " [" + profileID + "]"
	}
	var finds []manifestvalidation.Finding
	if v.Passed() {
		finds = append(finds, manifestvalidation.Finding{
			Severity: manifestvalidation.SeverityInfo,
			Code:     "runtime_render_ok",
			Location: ev.URL,
			Message:  fmt.Sprintf("UI rendered and the iframe-bridge handshake succeeded%s (%s)", profileSuffix, ev.URL),
		})
	} else {
		finds = append(finds, manifestvalidation.Finding{
			Severity:   manifestvalidation.SeverityError,
			Code:       codeForFailure(ev),
			Location:   ev.URL,
			Message:    strings.TrimSpace(v.Message + profileSuffix),
			Suggestion: remediationFor(ev),
		})
	}
	if v.ConsoleErrorCount > 0 {
		message := fmt.Sprintf("%d console error(s) logged during render (non-fatal)", v.ConsoleErrorCount)
		if source := firstConsoleErrorSource(ev.Console); source != "" {
			message += "; first source " + source
		} else {
			message += "; source location unavailable"
		}
		finds = append(finds, manifestvalidation.Finding{
			Severity: manifestvalidation.SeverityWarning,
			Code:     "runtime_console_errors",
			Location: ev.URL,
			Message:  message,
		})
	}
	// RCL usage-contract checks deliberately use console.warn in development so
	// served pages remain usable while UI Health can still report the concrete
	// component and contract violation from the same browser evidence.
	for _, entry := range ev.Console {
		if strings.Contains(entry.Message, "[RCL usage contract]") {
			location := rclUsageContractCallSite(ev.URL, entry.Message)
			finds = append(finds, manifestvalidation.Finding{
				Severity:   manifestvalidation.SeverityError,
				Code:       "runtime_rcl_usage_contract",
				Location:   location,
				Message:    fmt.Sprintf("%s (served page: %s)", strings.TrimSpace(entry.Message), ev.URL),
				Suggestion: "Use the declared RCL component contract: supply stable ids and labels, shorten labels, keep action counts within budget, and mark exactly one primary action.",
			})
		}
	}
	return finds
}

// firstConsoleErrorSource extracts only the source path from a browser stack
// URL. Console messages can contain user data, so the diagnostic preserves
// attribution without copying the message body into the validation report.
func firstConsoleErrorSource(entries []evidence.ConsoleEntry) string {
	for _, entry := range entries {
		level := strings.ToLower(strings.TrimSpace(entry.Level))
		if level != "error" && level != "assert" {
			continue
		}
		for _, scheme := range []string{"http://", "https://"} {
			start := strings.Index(entry.Message, scheme)
			if start < 0 {
				continue
			}
			candidate := entry.Message[start:]
			if end := strings.IndexAny(candidate, " \t\r\n)"); end >= 0 {
				candidate = candidate[:end]
			}
			parsed, err := urlpkg.Parse(candidate)
			if err != nil || parsed.Path == "" {
				continue
			}
			return parsed.EscapedPath()
		}
	}
	return ""
}

func rclUsageContractCallSite(pageURL, message string) string {
	marker := "call site:"
	index := strings.Index(message, marker)
	if index < 0 {
		return pageURL
	}
	frame := strings.TrimSpace(message[index+len(marker):])
	for _, scheme := range []string{"http://", "https://"} {
		start := strings.Index(frame, scheme)
		if start < 0 {
			continue
		}
		candidate := frame[start:]
		if end := strings.IndexByte(candidate, ')'); end >= 0 {
			candidate = candidate[:end]
		}
		candidate = strings.TrimSpace(candidate)
		if parsed, err := urlpkg.Parse(candidate); err == nil && parsed != nil && parsed.Host != "" {
			return candidate
		}
	}
	return pageURL
}

// codeForFailure picks the finding code matching the verdict's failure cause,
// following the same precedence as evidence.Analyze.
func codeForFailure(ev evidence.Evidence) string {
	switch {
	case !ev.Loaded:
		return "runtime_load_failed"
	case !ev.Handshake.Signaled:
		return "runtime_handshake_failed"
	case len(ev.Network) > 0:
		return "runtime_network_failure"
	case ev.RenderBroken:
		return "runtime_render_broken"
	case len(ev.PageErrors) > 0:
		return "runtime_page_error"
	default:
		return "runtime_render_failed"
	}
}

func remediationFor(ev evidence.Evidence) string {
	switch {
	case !ev.Loaded:
		return "The browser session failed to load the UI. Check that the scenario UI starts and serves its index."
	case !ev.Handshake.Signaled:
		return "The UI must call @vrooli/iframe-bridge initIframeBridgeChild() on boot so it signals READY when embedded. Verify the bridge dependency and init call."
	case len(ev.Network) > 0:
		return "Resolve the failing network requests (assets/APIs) the embedded UI issued on load."
	case ev.RenderBroken:
		return "The frame rendered blank/solid — verify the UI mounts content and styles load."
	case len(ev.PageErrors) > 0:
		return "Fix the uncaught exception thrown while rendering the UI."
	default:
		return ""
	}
}

func skip(code, location, message string) manifestvalidation.Finding {
	return manifestvalidation.Finding{
		Severity: manifestvalidation.SeverityInfo,
		Code:     code,
		Location: location,
		Message:  message,
	}
}

func errText(err error) string {
	if err == nil {
		return "not resolvable"
	}
	return err.Error()
}
