package validation

import (
	"context"
	"fmt"
	"strings"

	"workflow-health/internal/workflows"

	"github.com/vrooli/api-core/readinessprofile"
)

// ReadinessProfileFetcher reads the single BAS-owned profile boundary.
// Experience Manager owns profile compilation; BAS owns the shared read path,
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
		for _, region := range page.Regions {
			if !region.Required || (strings.TrimSpace(region.Binding.TestID) == "" && strings.TrimSpace(region.Binding.Selector) == "") {
				continue
			}
			anchor := assets[0]
			if !assetsCoverRegion(assets, region) {
				findings = append(findings, finding(CodeExperienceBindingMissing, anchor.Path, anchor.ID, fmt.Sprintf("Workflow route %q does not collectively assert required region %q through its declared runtime binding.", route, region.ID), false))
				continue
			}
			if region.Lifecycle.Kind == "async" && !assetsCoverLifecycle(assets, region) {
				findings = append(findings, finding(CodeExperienceStateMissing, anchor.Path, anchor.ID, fmt.Sprintf("Workflow route %q does not collectively cover loading plus a declared terminal lifecycle state for async region %q.", route, region.ID), false))
			}
		}
	}
	return findings
}

// matchingReadinessPage matches BAS navigation paths against Experience Manager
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

func assetsCoverLifecycle(assets []workflows.WorkflowAsset, region readinessRegion) bool {
	loading, terminal := false, false
	for _, asset := range assets {
		for _, ref := range asset.Selectors {
			raw := ref.Raw
			if strings.Contains(raw, "data-experience-state") && strings.Contains(raw, "loading") || selectorKeyCoversState(ref.Key, region.ID, "loading") {
				loading = true
			}
			for _, state := range region.Lifecycle.States {
				if state != "loading" && state != "static" &&
					(strings.Contains(raw, "data-experience-state") && strings.Contains(raw, state) || selectorKeyCoversState(ref.Key, region.ID, state)) {
					terminal = true
				}
			}
		}
	}
	return loading && terminal
}

func assetCoversRegion(asset workflows.WorkflowAsset, region readinessRegion) bool {
	for _, ref := range asset.Selectors {
		raw := ref.Raw
		// A registered selector is an explicit UI contract reference. Require
		// its semantic key to name this region (or one of its descendants),
		// because the token itself intentionally does not repeat the resolved
		// CSS selector or test ID.
		if selectorKeyCoversRegion(ref.Key, region.ID) {
			return true
		}
		if region.Binding.Selector != "" && strings.Contains(raw, region.Binding.Selector) {
			return true
		}
		if region.Binding.TestID != "" && strings.Contains(raw, region.Binding.TestID) {
			return true
		}
	}
	return false
}

func selectorKeyCoversRegion(key, regionID string) bool {
	key = strings.TrimSpace(key)
	regionID = strings.TrimSpace(regionID)
	return key == regionID || (regionID != "" && strings.HasPrefix(key, regionID+"."))
}

func selectorKeyCoversState(key, regionID, state string) bool {
	return strings.TrimSpace(key) == strings.TrimSpace(regionID)+"."+strings.TrimSpace(state)
}
