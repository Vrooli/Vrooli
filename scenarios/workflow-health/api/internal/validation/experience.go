package validation

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/vrooli/api-core/workflows"

	"github.com/vrooli/api-core/readinessprofile"
)

// ReadinessProfileFetcher reads the single Device Control-owned profile boundary.
// Experience Manager owns profile compilation; Device Control owns the shared read path,
// and Workflow Health never reads authored experience files or maintains a
// parallel readiness registry.
type ReadinessProfileFetcher func(ctx context.Context, scenario, scenarioPath string) (*readinessProfile, error)

type readinessProfile = readinessprofile.Profile
type readinessPage = readinessprofile.Page
type readinessRegion = readinessprofile.Region

func newExperienceManagerFetcher() ReadinessProfileFetcher {
	return readinessprofile.NewClient().GetReadinessProfile
}

func experienceCoverageFindings(catalog *workflows.ScenarioWorkflowCatalog, profile *readinessProfile) []Finding {
	if catalog == nil || profile == nil || len(profile.Pages) == 0 {
		return nil
	}
	pages := map[string]readinessPage{}
	for _, page := range profile.Pages {
		for _, route := range page.Routes {
			pages[route] = page
		}
	}
	assetsByRoute := map[string][]workflows.WorkflowAsset{}
	var findings []Finding
	for _, asset := range catalog.Assets {
		if asset.ParseError != "" {
			continue
		}
		for _, ref := range asset.Routes {
			if ref.Scenario != "" && ref.Scenario != catalog.Scenario {
				continue
			}
			route, _, ok := matchingReadinessPage(ref.Path, pages)
			if !ok {
				findings = append(findings, finding(CodeExperienceRouteMissing, asset.Path, asset.ID, fmt.Sprintf("Workflow route %q is not declared by the adopted experience profile.", ref.Path), false))
				continue
			}
			assetsByRoute[route] = append(assetsByRoute[route], asset)
		}
	}
	for route, assets := range assetsByRoute {
		page := pages[route]
		asyncCount := 0
		for _, region := range page.Regions {
			if region.Lifecycle.Kind == "async" {
				asyncCount++
			}
		}
		for _, region := range page.Regions {
			if !region.Required || (strings.TrimSpace(region.Binding.TestID) == "" && strings.TrimSpace(region.Binding.Selector) == "") {
				continue
			}
			anchor := assets[0]
			if !assetsCoverRegion(assets, region) {
				findings = append(findings, finding(CodeExperienceBindingMissing, anchor.Path, anchor.ID, fmt.Sprintf("Workflow route %q does not collectively assert required region %q through its declared runtime binding.", route, region.ID), false))
				continue
			}
			if region.Lifecycle.Kind == "async" && !assetsCoverLifecycle(assets, region, asyncCount == 1) {
				findings = append(findings, finding(CodeExperienceStateMissing, anchor.Path, anchor.ID, fmt.Sprintf("Workflow route %q does not collectively cover loading plus a declared terminal lifecycle state for async region %q.", route, region.ID), false))
			}
		}
	}
	return findings
}

// matchingReadinessPage matches Device Control navigation paths against Experience Manager
// route declarations. Experience contracts permit :params, while workflow URLs
// commonly include query-only state such as an example or active tab.
func matchingReadinessPage(rawPath string, pages map[string]readinessPage) (string, readinessPage, bool) {
	path := readinessprofile.RoutePath(rawPath)
	if page, ok := pages[path]; ok {
		return path, page, true
	}
	for route, page := range pages {
		if readinessprofile.RouteTemplateMatches(route, rawPath) {
			return route, page, true
		}
	}
	return "", readinessPage{}, false
}

func assetsCoverRegion(assets []workflows.WorkflowAsset, region readinessRegion) bool {
	for _, asset := range assets {
		if assetCoversRegion(asset, region) {
			return true
		}
	}
	return false
}

// A bare state is unambiguous only on a single-async-region page and in
// a workflow that references its binding. Otherwise require a scoped
// selector or registered region.state key. Never infer a state from prose,
// a negative predicate, a selector list, or a substring of another state.
var lifecycleSuffix = regexp.MustCompile(`\[\s*data-experience-state\s*=\s*("[^"]+"|'[^']+'|[a-zA-Z0-9_-]+)\s*\]$`)
var testIDBinding = regexp.MustCompile(`^\[\s*data-testid\s*=\s*("[^"]+"|'[^']+'|[a-zA-Z0-9_-]+)\s*\]$`)

func matchesBinding(raw string, region readinessRegion) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if raw == region.Binding.Selector {
		return true
	}
	match := testIDBinding.FindStringSubmatch(raw)
	return match != nil && strings.Trim(match[1], `"'`) == region.Binding.TestID
}

func lifecycleState(ref workflows.SelectorRef, region readinessRegion, single bool) string {
	if ref.Key != "" {
		state, ok := strings.CutPrefix(strings.TrimSpace(ref.Key), region.ID+".")
		if !ok {
			return ""
		}
		return state
	}
	raw := strings.TrimSpace(ref.Raw)
	match := lifecycleSuffix.FindStringSubmatch(raw)
	if match == nil {
		return ""
	}
	scope := strings.TrimSpace(strings.TrimSuffix(raw, match[0]))
	if scope == "" && !single || scope != "" && !matchesBinding(scope, region) {
		return ""
	}
	return strings.Trim(match[1], `"'`)
}

func assetsCoverLifecycle(assets []workflows.WorkflowAsset, region readinessRegion, single bool) bool {
	loading, terminal := false, false
	for _, asset := range assets {
		if single && !assetCoversRegion(asset, region) {
			continue
		}
		for _, ref := range asset.Selectors {
			switch state := lifecycleState(ref, region, single); state {
			case "", "static":
				continue
			case "loading":
				loading = true
			default:
				terminal = terminal || slices.Contains(region.Lifecycle.States, state)
			}
			if loading && terminal {
				return true
			}
		}
	}
	return false
}

func assetCoversRegion(asset workflows.WorkflowAsset, region readinessRegion) bool {
	for _, ref := range asset.Selectors {
		if selectorKeyCoversRegion(ref.Key, region.ID) {
			return true
		}
		raw := strings.TrimSpace(ref.Raw)
		if matchesBinding(raw, region) || matchesBinding(lifecycleSuffix.ReplaceAllString(raw, ""), region) {
			return true
		}
	}
	return false
}

func selectorKeyCoversRegion(key, regionID string) bool {
	key = strings.TrimSpace(key)
	regionID = strings.TrimSpace(regionID)
	return regionID != "" && (key == regionID || strings.HasPrefix(key, regionID+"."))
}
