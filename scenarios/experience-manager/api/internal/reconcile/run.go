package reconcile

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"experience-manager/internal/spec"
)

func (c Check) Name() string { return "reconcile.structure" }

// Run implements checks.Check.
func (c Check) Run(ctx context.Context, report spec.Report) []spec.Finding {
	// A component-only check without a scenario path has no application route to
	// discover. Normal scenario validation always supplies its target path.
	withoutSpec := report.Spec == nil || (len(report.Spec.Pages) == 0 && (len(report.Spec.Components) == 0 || report.TargetPath != ""))
	if withoutSpec {
		// A scenario without an experience index still has a running home page.
		// The synthetic page is used only for capture, never persisted as a spec.
		var temporary spec.ScenarioSpec
		if report.Spec != nil {
			temporary = *report.Spec
		}
		temporary.Index.Pages = append(append([]spec.DocumentRef(nil), temporary.Index.Pages...), spec.DocumentRef{ID: "runtime-home", Status: "draft"})
		temporary.Pages = map[string]spec.PageDocument{"runtime-home": {
			Kind: "experience-page", Page: spec.PageIdentity{ID: "runtime-home", Routes: []string{"/"}},
		}}
		report.Spec = &temporary
	}
	var findings []spec.Finding
	repoRoot := strings.TrimSpace(c.RepoRoot)
	if repoRoot == "" && report.TargetPath != "" {
		repoRoot = filepath.Dir(filepath.Dir(filepath.Clean(report.TargetPath)))
	}
	if repoRoot != "" {
		contracts, err := loadCollectionExperienceContracts(repoRoot)
		if err != nil {
			c.collectionContractError = err.Error()
		} else {
			c.collectionContracts = contracts
		}
	}
	discovered := map[string]bool{}
	declared := map[string]bool{}
	navigationUnavailable := false
	navigationTruncated := false
	navigationObserved := false
	capturer := c.Capturer
	if capturer == nil {
		capturer = BASCapturer{}
	}
	profiles := c.captureProfiles(report.TargetPath)
	statusByPage := spec.IndexPageStatuses(report.Spec.Index.Pages)
	pageIDs := make([]string, 0, len(report.Spec.Pages))
	for pageID := range report.Spec.Pages {
		pageIDs = append(pageIDs, pageID)
	}
	sort.Strings(pageIDs)
	for _, pageID := range pageIDs {
		page := report.Spec.Pages[pageID]
		if statusByPage[pageID] != "active" && statusByPage[pageID] != "draft" {
			continue
		}
		for _, route := range page.Page.Routes {
			if parsed, err := url.Parse(route); err == nil {
				declared[parsed.Path] = true
			}
		}
	}
	for _, pageID := range pageIDs {
		page := report.Spec.Pages[pageID]
		status := statusByPage[pageID]
		loc := "experience/pages/" + pageID + ".json"
		if withoutSpec {
			loc = "runtime navigation /"
		}
		if status == "draft" {
			findings = append(findings, expectedDraftFindings(loc, page)...)
			// Draft page claims remain advisory, but shared collection checks
			// still need an actual capture of the running page.
			page.Claims = nil
		}
		if status != "active" && status != "draft" {
			continue
		}
		if status == "active" {
			findings = append(findings, floorWaiverFindings(loc, page.FloorOptOuts)...)
		}
		targetsByProfile := make(map[string][]CaptureTarget, len(profiles))
		var matrixTargets []CaptureTarget
		for _, profile := range profiles {
			targets := captureTargetsForProfile(report.Scenario, page, profile)
			if len(targets) == 0 && !hasMachineClaim(page) {
				targets = append(targets, defaultPageTarget(report.Scenario, page, profile))
			}
			targetsByProfile[profileKey(profile)] = targets
			matrixTargets = append(matrixTargets, targets...)
		}
		captures := c.captureMatrix(ctx, capturer, matrixTargets)
		for _, captured := range captures {
			if captured.err != nil {
				continue
			}
			if captured.snapshot.NavigationDiscovery == nil {
				navigationUnavailable = true
				continue
			}
			navigationObserved = true
			navigationTruncated = navigationTruncated || captured.snapshot.NavigationDiscovery.Truncated
			for _, route := range captured.snapshot.NavigationDiscovery.Paths {
				if safeDiscoveredRoute(route) && !declared[route] {
					discovered[route] = true
				}
			}
		}
		findings = append(findings, c.reconcileCaptures(ctx, report.Scenario, loc, page, profiles, targetsByProfile, captures, func(target CaptureTarget) spec.Finding {
			return spec.Finding{
				Code:       spec.CodeCaptureUnavailable,
				Severity:   spec.SeverityInfo,
				Message:    fmt.Sprintf("accessibility capture unavailable for %s page %q state %q at viewport %q", status, page.Page.ID, target.StateID, target.ViewportID),
				Locations:  []string{loc},
				Suggestion: "Start browser-automation-studio and the target UI, then rerun the experience phase.",
			}
		})...)
		findings = append(findings, unverifiableOutOfMatrixFindings(loc, page, profiles)...)
		findings = append(findings, unverifiableStateSetupFindings(loc, page)...)
	}
	var extraRoutes []string
	for route := range discovered {
		extraRoutes = append(extraRoutes, route)
	}
	sort.Strings(extraRoutes)
	if len(extraRoutes) > 24 {
		extraRoutes = extraRoutes[:24]
		navigationTruncated = true
	}
	for _, route := range extraRoutes {
		page := spec.PageDocument{Kind: "experience-page", Page: spec.PageIdentity{ID: "runtime:" + route, Routes: []string{route}}}
		loc := "runtime navigation " + route
		targetsByProfile := make(map[string][]CaptureTarget, len(profiles))
		var targets []CaptureTarget
		for _, profile := range profiles {
			target := defaultPageTarget(report.Scenario, page, profile)
			targetsByProfile[profileKey(profile)] = []CaptureTarget{target}
			targets = append(targets, target)
		}
		captures := c.captureMatrix(ctx, capturer, targets)
		findings = append(findings, c.reconcileCaptures(ctx, report.Scenario, loc, page, profiles, targetsByProfile, captures, func(target CaptureTarget) spec.Finding {
			return spec.Finding{Code: spec.CodeCaptureUnavailable, Severity: spec.SeverityInfo,
				Message:   fmt.Sprintf("navigation-discovered route %q could not be captured at viewport %q", route, target.ViewportID),
				Locations: []string{loc}, Suggestion: "Start the target UI and Browser Automation Studio, then rerun validation."}
		})...)
	}
	if navigationUnavailable || navigationTruncated {
		findings = append(findings, spec.Finding{Code: spec.CodeClaimUnverifiable, Severity: spec.SeverityInfo,
			Message:   "navigation discovery was unavailable or reached its route limit; additional routes may be unreviewed",
			Locations: []string{"runtime navigation"}, Suggestion: "Use a current BAS driver and review additional routes through the scenario experience index."})
	}
	if navigationObserved && (withoutSpec || len(extraRoutes) > 0) {
		findings = append(findings, spec.Finding{Code: spec.CodeClaimUnverifiable, Severity: spec.SeverityInfo,
			Message:   "runtime discovery covers visible navigation links from captured pages; hidden, parameterized, and unlinked routes may be unreviewed",
			Locations: []string{"runtime navigation"}, Suggestion: "Declare additional routes and state setups in the scenario experience index for repeatable coverage."})
	}
	statusByComponent := spec.IndexPageStatuses(report.Spec.Index.Components)
	componentIDs := make([]string, 0, len(report.Spec.Components))
	for componentID := range report.Spec.Components {
		componentIDs = append(componentIDs, componentID)
	}
	sort.Strings(componentIDs)
	for _, componentID := range componentIDs {
		component := report.Spec.Components[componentID]
		status := statusByComponent[componentID]
		loc := "experience/components/" + componentID + ".json"
		if status != "active" {
			continue
		}
		findings = append(findings, floorWaiverFindings(loc, component.FloorOptOuts)...)
		findings = append(findings, componentSourceFindings(report, loc, component)...)
		page := componentAsPage(componentWithBaselineClaims(component))
		if !hasMachineClaim(page) {
			continue
		}
		targetsByProfile := make(map[string][]CaptureTarget, len(profiles))
		var matrixTargets []CaptureTarget
		for _, profile := range profiles {
			targets := captureTargetsForComponentProfile(report.Scenario, component, profile)
			targetsByProfile[profileKey(profile)] = targets
			matrixTargets = append(matrixTargets, targets...)
		}
		captures := c.captureMatrix(ctx, capturer, matrixTargets)
		findings = append(findings, c.reconcileCaptures(ctx, report.Scenario, loc, page, profiles, targetsByProfile, captures, func(target CaptureTarget) spec.Finding {
			return spec.Finding{
				Code:       spec.CodeCaptureUnavailable,
				Severity:   spec.SeverityInfo,
				Message:    fmt.Sprintf("accessibility capture unavailable for active component %q example %q at viewport %q", component.Component.ID, target.ExampleName, target.ViewportID),
				Locations:  []string{loc},
				Suggestion: "Start browser-automation-studio and the RCL UI, then rerun the experience phase.",
			}
		})...)
		findings = append(findings, unverifiableOutOfMatrixFindings(loc, page, profiles)...)
	}
	sortFindings(findings)
	return findings
}

func safeDiscoveredRoute(route string) bool {
	if route == "" || !strings.HasPrefix(route, "/") || strings.HasPrefix(route, "//") ||
		len(route) > 512 || strings.ContainsAny(route, "?#%\\\r\n") || path.Clean(route) != route {
		return false
	}
	for _, segment := range strings.Split(strings.ToLower(route), "/") {
		switch segment {
		case "api", "logout", "log-out", "signout", "sign-out", "delete", "remove", "destroy", "reset":
			return false
		}
	}
	return true
}

func defaultPageTarget(scenario string, page spec.PageDocument, profile CaptureProfile) CaptureTarget {
	state := pageState(page, "default")
	return CaptureTarget{
		Scenario: scenario, Route: routeForState(page, state), DocumentKind: "page", PageID: page.Page.ID,
		StateID: "default", ViewportID: profile.ID, ViewportAliases: append([]string(nil), profile.Aliases...),
		ViewportWidth: profile.Width, ViewportHeight: profile.Height, ColorScheme: profile.ColorScheme,
		Locale: profile.Locale, Direction: profile.Direction, Orientation: profile.Orientation, Pointer: profile.Pointer,
		MotionPreference: profile.MotionPreference, InteractionState: profile.InteractionState, SettleMs: state.Setup.SettleMs,
	}
}

func (c Check) reconcileCaptures(ctx context.Context, scenario, loc string, page spec.PageDocument, profiles []CaptureProfile, targetsByProfile map[string][]CaptureTarget, captures map[string]captureResult, captureUnavailable func(CaptureTarget) spec.Finding) []spec.Finding {
	var findings []spec.Finding
	for _, profile := range profiles {
		targets := targetsByProfile[profileKey(profile)]
		snapshots := map[string]Snapshot{}
		fingerprints := map[string]string{}
		for _, target := range targets {
			captured := captures[captureTargetKey(target)]
			snapshot, err := captured.snapshot, captured.err
			if err != nil || snapshot.Contract != snapshotContract || len(snapshot.Flatten()) == 0 {
				finding := captureUnavailable(target)
				finding.Message += ": " + captureFailureReason(err)
				findings = append(findings, finding)
				persistFindings, _ := c.persistEvidence(ctx, scenario, loc, page, target, Snapshot{}, skippedEvidence(page, target, "capture unavailable"))
				findings = append(findings, persistFindings...)
				if page.Kind == "experience-page" {
					persistFindings, _ := c.persistEvidence(ctx, scenario, loc, page, target, Snapshot{}, collectionCoverageEvidence(target, Snapshot{}, c.collectionContracts))
					findings = append(findings, persistFindings...)
				}
				continue
			}
			snapshots[target.StateID] = snapshot
			if target.ExampleName != "" {
				snapshots[target.ExampleName] = snapshot
			}
			fingerprints[target.StateID] = snapshotFingerprint(snapshot)
		}
		for _, target := range targets {
			snapshot, ok := snapshots[target.StateID]
			if !ok {
				continue
			}
			target.StateFingerprints = fingerprints
			var sharedGeometry []spec.Finding
			if page.Kind == "experience-component" && c.GeometryEvaluator != nil {
				var geometryErr error
				sharedGeometry, geometryErr = c.GeometryEvaluator.EvaluateGeometry(ctx, scenario, target, snapshot)
				if geometryErr != nil {
					sharedGeometry = []spec.Finding{{
						Code: spec.CodeClaimUnverifiable, Severity: spec.SeverityInfo,
						Message: fmt.Sprintf("shared geometry evaluation was not completed: %v", geometryErr), Locations: []string{loc},
						Suggestion: "Run ui-health's experience evaluator to measure the captured layout geometry.",
					}}
				}
				sharedGeometry = filterOptedOutGeometry(sharedGeometry, page.FloorOptOuts)
			} else if page.Kind == "experience-component" {
				sharedGeometry = []spec.Finding{{
					Code: "visual_geometry_unmeasured", Severity: spec.SeverityInfo,
					Message: "canonical ui-health geometry evaluator is not configured", Locations: []string{loc},
					Suggestion: "Configure ui-health as the shared geometry evaluator.",
				}}
			}
			result := reconcileActivePageWithGeometry(loc, page, target, snapshot, sharedGeometry, snapshots)
			if page.Kind == "experience-page" || (page.Kind == "experience-component" && snapshot.CollectionLayouts != nil && len(*snapshot.CollectionLayouts) > 0) {
				findings = append(findings, collectionLayoutFindingsWithContracts(loc, target, snapshot, c.collectionContracts, c.collectionContractError)...)
				persistFindings, _ := c.persistEvidence(ctx, scenario, loc, page, target, snapshot, collectionCoverageEvidence(target, snapshot, c.collectionContracts))
				findings = append(findings, persistFindings...)
			}
			persistFindings, evidenceID := c.persistEvidence(ctx, scenario, loc, page, target, snapshot, result.Evidence)
			for _, finding := range result.Findings {
				if finding.Code == spec.CodeBindingsUnjoined && evidenceID != "" {
					finding.Message += fmt.Sprintf(". Evidence %s", evidenceID)
					finding.Suggestion += " Read the stored observation with experience-manager spec evidence and --id."
				}
				findings = append(findings, finding)
			}
			if page.Kind == "experience-component" && c.GeometryEvaluator != nil {
				findings = append(findings, sharedGeometry...)
			}
			findings = append(findings, persistFindings...)
		}
	}
	return findings
}

func captureFailureReason(err error) string {
	if err == nil {
		return "capture returned no usable accessibility snapshot"
	}
	message := err.Error()
	switch {
	case strings.Contains(message, "service identity"):
		return "BAS capture service identity is unavailable"
	case strings.Contains(message, "resolve BAS endpoint"):
		return "BAS endpoint could not be resolved"
	case strings.Contains(message, "BAS CaptureService returned HTTP 429"):
		return "BAS capture capacity remained limited after retries"
	case strings.Contains(message, "BAS CaptureService response exceeds"):
		return "BAS capture evidence exceeded the response size limit"
	case strings.Contains(message, "BAS did not acknowledge the requested post-readiness delay"):
		return "BAS did not confirm the requested post-readiness delay; update the capture service"
	case strings.Contains(message, "BAS CaptureService returned HTTP 401"), strings.Contains(message, "BAS CaptureService returned HTTP 403"):
		return "BAS rejected the capture service's authorization"
	case strings.Contains(message, "BAS CaptureService returned HTTP 500"), strings.Contains(message, "BAS CaptureService returned HTTP 502"), strings.Contains(message, "BAS CaptureService returned HTTP 503"), strings.Contains(message, "BAS CaptureService returned HTTP 504"):
		return "BAS could not complete the capture; inspect its logs for browser readiness, route, or authentication errors"
	case strings.Contains(message, "BAS CaptureService returned HTTP"):
		return "BAS rejected the capture request"
	case strings.Contains(message, "call BAS CaptureService"):
		return "BAS capture service could not be reached"
	default:
		return "BAS did not provide capture evidence"
	}
}

func filterOptedOutGeometry(findings []spec.Finding, optOuts []spec.FloorOptOut) []spec.Finding {
	if len(findings) == 0 || len(optOuts) == 0 {
		return findings
	}
	ignored := make(map[string]bool, len(optOuts))
	for _, optOut := range optOuts {
		if code := geometryRuleForFloor(strings.TrimSpace(optOut.Floor)); code != "" {
			ignored[code] = true
		}
	}
	if len(ignored) == 0 {
		return findings
	}
	filtered := findings[:0]
	for _, finding := range findings {
		if !ignored[finding.Code] {
			filtered = append(filtered, finding)
		}
	}
	return filtered
}

// A waiver is intentionally a required warning, not a silent opt-out. The
// maturity mapping for CodeClaimUnproven therefore keeps a waived asset out
// of production-ready while preserving the authored reason in coverage.
func floorWaiverFindings(location string, waivers []spec.FloorOptOut) []spec.Finding {
	findings := make([]spec.Finding, 0, len(waivers))
	for _, waiver := range waivers {
		findings = append(findings, spec.Finding{
			Code:       spec.CodeClaimUnproven,
			Severity:   spec.SeverityWarning,
			Message:    fmt.Sprintf("floor %q is waived: %s", waiver.Floor, waiver.Reason),
			Locations:  []string{location},
			Suggestion: "Remove the waiver after the asset satisfies the archetype floor.",
		})
	}
	return findings
}

func (c Check) captureProfiles(scenarioDir string) []CaptureProfile {
	if len(c.CaptureProfiles) > 0 {
		return c.CaptureProfiles
	}
	if strings.TrimSpace(scenarioDir) != "" {
		if profiles, err := CaptureProfilesFromAxes(filepath.Join(scenarioDir, "capabilities", "axes.json"), defaultCaptureBudget); err == nil && len(profiles) > 0 {
			return profiles
		}
	}
	return DefaultCaptureProfiles
}

func profileKey(profile CaptureProfile) string {
	return fmt.Sprintf("%s|%s|%s|%dx%d|%s|%s|%s|%s|%s|%s|%s", profile.MatrixID, profile.ID, strings.Join(profile.Aliases, "\x1f"), profile.Width, profile.Height, profile.ColorScheme, profile.Locale, profile.Direction, profile.Orientation, profile.Pointer, profile.MotionPreference, profile.InteractionState)
}

func captureTargetsForProfile(scenario string, page spec.PageDocument, profile CaptureProfile) []CaptureTarget {
	var targets []CaptureTarget
	for _, stateID := range capturableStateIDs(page) {
		state := pageState(page, stateID)
		target := CaptureTarget{
			Scenario:        scenario,
			Route:           routeForState(page, state),
			DocumentKind:    "page",
			PageID:          page.Page.ID,
			StateID:         stateID,
			ViewportID:      profile.ID,
			ViewportAliases: append([]string(nil), profile.Aliases...),
			ViewportWidth:   profile.Width,
			ViewportHeight:  profile.Height,
			ColorScheme:     profile.ColorScheme, Locale: profile.Locale, Direction: profile.Direction, Orientation: profile.Orientation, Pointer: profile.Pointer, MotionPreference: profile.MotionPreference, InteractionState: profile.InteractionState,
			SettleMs: state.Setup.SettleMs,
		}
		if !pageHasMachineClaimForTarget(page, target) {
			continue
		}
		targets = append(targets, target)
	}
	return targets
}

func captureTargetsForComponentProfile(scenario string, component spec.ComponentDocument, profile CaptureProfile) []CaptureTarget {
	var targets []CaptureTarget
	page := componentAsPage(componentWithBaselineClaims(component))
	version := componentVersion(componentCatalogRef(component))
	for _, state := range component.States {
		if strings.TrimSpace(state.ID) == "" || strings.TrimSpace(state.Example) == "" || !hasMachineClaimForState(page, state.ID) {
			continue
		}
		target := CaptureTarget{
			Scenario:        "react-component-library",
			Route:           componentHarnessRoute(scenario, component, version, state.Example),
			DocumentKind:    "component",
			PageID:          component.Component.ID,
			ComponentID:     component.Component.ID,
			ComponentTitle:  component.Component.Title,
			ExampleName:     state.Example,
			StateID:         state.ID,
			ViewportID:      profile.ID,
			ViewportAliases: append([]string(nil), profile.Aliases...),
			ViewportWidth:   profile.Width,
			ViewportHeight:  profile.Height,
			ColorScheme:     profile.ColorScheme, Locale: profile.Locale, Direction: profile.Direction, Orientation: profile.Orientation, Pointer: profile.Pointer, MotionPreference: profile.MotionPreference, InteractionState: profile.InteractionState,
		}
		if !pageHasMachineClaimForTarget(page, target) {
			continue
		}
		targets = append(targets, target)
	}
	return targets
}

func componentAsPage(component spec.ComponentDocument) spec.PageDocument {
	return spec.PageDocument{
		SourceHash: component.SourceHash,
		Kind:       "experience-component",
		Page: spec.PageIdentity{
			ID:      component.Component.ID,
			Title:   component.Component.Title,
			Routes:  []string{"/"},
			Purpose: component.Component.Purpose,
		},
		States:       componentStatesAsPageStates(component.States),
		Elements:     component.Elements,
		Claims:       component.Claims,
		Bindings:     component.Bindings,
		FloorOptOuts: component.FloorOptOuts,
	}
}

func componentStatesAsPageStates(states []spec.ComponentState) []spec.State {
	out := make([]spec.State, 0, len(states))
	for _, state := range states {
		out = append(out, spec.State{ID: state.ID, Description: state.Description})
	}
	return out
}

func capturableStateIDs(page spec.PageDocument) []string {
	ids := []string{"default"}
	seen := map[string]bool{"default": true}
	for _, state := range page.States {
		id := strings.TrimSpace(state.ID)
		if id == "" || id == "default" || seen[id] || !hasStateSetup(state) {
			continue
		}
		if !hasMachineClaimForState(page, id) {
			continue
		}
		ids = append(ids, id)
		seen[id] = true
	}
	return ids
}

func hasMachineClaimForState(page spec.PageDocument, stateID string) bool {
	for _, claim := range page.Claims {
		if claim.Tier == "machine" && claimTargetsState(claim, stateID) {
			return true
		}
	}
	return false
}

func pageState(page spec.PageDocument, stateID string) spec.State {
	for _, state := range page.States {
		if state.ID == stateID {
			return state
		}
	}
	return spec.State{ID: "default"}
}

func hasStateSetup(state spec.State) bool {
	return strings.TrimSpace(state.Setup.Route) != "" ||
		len(state.Setup.Query) > 0 ||
		strings.TrimSpace(state.Setup.Hash) != ""
}

func routeForState(page spec.PageDocument, state spec.State) string {
	route := firstRoute(page.Page.Routes)
	if strings.TrimSpace(state.Setup.Route) != "" {
		route = state.Setup.Route
	}
	if len(state.Setup.Query) == 0 && strings.TrimSpace(state.Setup.Hash) == "" {
		return route
	}
	parsed, err := url.Parse(route)
	if err != nil {
		return route
	}
	query := parsed.Query()
	keys := make([]string, 0, len(state.Setup.Query))
	for key := range state.Setup.Query {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		query.Set(key, state.Setup.Query[key])
	}
	parsed.RawQuery = query.Encode()
	if hash := strings.TrimSpace(state.Setup.Hash); hash != "" {
		parsed.Fragment = strings.TrimPrefix(hash, "#")
	}
	return parsed.String()
}

func expectedDraftFindings(loc string, page spec.PageDocument) []spec.Finding {
	expected := expectedFailures(page)
	var findings []spec.Finding
	for _, claim := range page.Claims {
		if !expected[claim.ID] {
			continue
		}
		code := claimFailureCode(claim.Type)
		severity := spec.SeverityWarning
		if claim.Tier == "manual" {
			code = spec.CodeClaimUnproven
			severity = spec.SeverityInfo
		}
		findings = append(findings, spec.Finding{
			Code:       code,
			Severity:   severity,
			Message:    fmt.Sprintf("draft calibration expects claim %q to remain unproven", claim.ID),
			Locations:  []string{loc},
			Suggestion: "Use this draft finding as reconciliation calibration until the page becomes active.",
		})
	}
	return findings
}

func expectedFailures(page spec.PageDocument) map[string]bool {
	raw := page.Extensions["x-spike"]
	if len(raw) == 0 {
		return nil
	}
	var spike struct {
		Expected struct {
			Machine []string `json:"machine"`
			Manual  []string `json:"manual"`
		} `json:"expected-reconciliation-failures"`
	}
	if err := json.Unmarshal(raw, &spike); err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, id := range spike.Expected.Machine {
		out[id] = true
	}
	for _, id := range spike.Expected.Manual {
		out[id] = true
	}
	return out
}
