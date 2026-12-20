package domains

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/codefacts"
	"github.com/vrooli/api-core/discovery"
	repocontract "github.com/vrooli/repo-contract-go"

	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

type URLResolver interface {
	ResolveScenarioURLDefault(ctx context.Context, scenarioSlug string) (string, error)
}

// CodeFactsSurfaceProvider consumes code-facts' surface and parse-unit
// substrate. If code-facts is unreachable, it returns a local inventory
// plus a warning so downstream audit output can mark the run partial/lower
// confidence instead of silently deriving from heuristics.
type CodeFactsSurfaceProvider struct {
	resolver   URLResolver
	httpClient connect.HTTPClient
	fallback   SurfaceProvider
}

func NewCodeFactsSurfaceProvider(resolver URLResolver, httpClient connect.HTTPClient, fallback SurfaceProvider) *CodeFactsSurfaceProvider {
	if resolver == nil {
		resolver = discovery.NewResolver(discovery.ResolverConfig{})
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if fallback == nil {
		fallback = NewLocalSurfaceProvider()
	}
	return &CodeFactsSurfaceProvider{resolver: resolver, httpClient: httpClient, fallback: fallback}
}

var _ SurfaceProvider = (*CodeFactsSurfaceProvider)(nil)

func (p *CodeFactsSurfaceProvider) Inspect(ctx context.Context, scenarioDir string) (SurfaceInventory, error) {
	// Callers go through inspectSurfaceProvider, which owns the per-run cache.
	// Caching here too re-enters the same context cache while its mutex is held
	// by the caller, deadlocking domain extraction.
	return p.inspectUncached(ctx, scenarioDir)
}

func (p *CodeFactsSurfaceProvider) inspectUncached(ctx context.Context, scenarioDir string) (SurfaceInventory, error) {
	report, err := (codefacts.Client{Resolver: p.resolver, HTTPClient: p.httpClient}).Describe(ctx, codefacts.SurfaceRequest(codeFactsTarget(scenarioDir), true))
	if err != nil {
		var resolutionError *codefacts.ResolutionError
		if errors.As(err, &resolutionError) {
			return p.fallbackWithWarning(ctx, scenarioDir, fmt.Errorf("resolve code-facts: %w", err))
		}
		return p.fallbackWithWarning(ctx, scenarioDir, fmt.Errorf("describe code facts: %w", err))
	}
	return inventoryFromCodeFacts(report), nil
}

func codeFactsTarget(scenarioDir string) *factsv1.CodeTarget {
	repoRoot, err := repocontract.FindRepoRootFromPath(scenarioDir)
	if err != nil {
		return &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: scenarioDir}
	}
	if filepath.Clean(scenarioDir) == filepath.Clean(repoRoot) {
		return &factsv1.CodeTarget{
			Kind:     factsv1.TargetKind_TARGET_KIND_CONTROL_PLANE,
			RepoRoot: repoRoot,
		}
	}
	if rel, err := filepath.Rel(filepath.Join(repoRoot, "scenarios"), scenarioDir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) > 0 && parts[0] != "" {
			return &factsv1.CodeTarget{
				Kind:     factsv1.TargetKind_TARGET_KIND_SCENARIO,
				Scenario: parts[0],
				RepoRoot: repoRoot,
			}
		}
	}
	return &factsv1.CodeTarget{
		Kind:     factsv1.TargetKind_TARGET_KIND_PATH,
		Path:     scenarioDir,
		RepoRoot: repoRoot,
	}
}

func (p *CodeFactsSurfaceProvider) fallbackWithWarning(ctx context.Context, scenarioDir string, cause error) (SurfaceInventory, error) {
	inv, err := p.fallback.Inspect(ctx, scenarioDir)
	if err != nil {
		return SurfaceInventory{}, err
	}
	inv.Warnings = append(inv.Warnings, ExtractionWarning{
		Kind:    "code_facts.unavailable",
		Path:    scenarioDir,
		Summary: fmt.Sprintf("code-facts surface inventory unavailable; using local filesystem fallback: %v", cause),
	})
	return inv, nil
}

func inventoryFromCodeFacts(report *factsv1.CodeFactsReport) SurfaceInventory {
	if report == nil {
		return SurfaceInventory{}
	}
	out := SurfaceInventory{
		Surfaces: make([]Surface, 0, len(report.GetSurfaces())),
	}
	for _, surface := range report.GetSurfaces() {
		out.Surfaces = append(out.Surfaces, Surface{
			ID:     surface.GetId(),
			Kind:   surfaceKind(surface.GetKind()),
			Path:   surface.GetPath(),
			Status: surfaceStatusName(surface.GetStatus()),
		})
	}
	return out
}

func surfaceKind(kind factsv1.SurfaceKind) string {
	switch kind {
	case factsv1.SurfaceKind_SURFACE_KIND_API:
		return "api"
	case factsv1.SurfaceKind_SURFACE_KIND_CLI:
		return "cli"
	case factsv1.SurfaceKind_SURFACE_KIND_UI:
		return "ui"
	case factsv1.SurfaceKind_SURFACE_KIND_SIDECAR:
		return "sidecar"
	case factsv1.SurfaceKind_SURFACE_KIND_WORKER:
		return "worker"
	case factsv1.SurfaceKind_SURFACE_KIND_JOB:
		return "job"
	default:
		return ""
	}
}

func surfaceStatusName(status factsv1.SurfaceStatus) string {
	switch status {
	case factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN:
		return "known"
	case factsv1.SurfaceStatus_SURFACE_STATUS_MISSING:
		return "missing"
	case factsv1.SurfaceStatus_SURFACE_STATUS_UNSUPPORTED:
		return "unsupported"
	default:
		return ""
	}
}
