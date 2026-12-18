package codefacts

import (
	"path/filepath"
	"strings"

	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

// SurfaceProjection is the shared, filesystem-independent projection of the
// Code Facts surface and parse-unit contract. It preserves source evidence;
// consumers still own fallback and framework/package-manager policy.
type SurfaceProjection struct {
	Scenario   string
	RootPath   string
	Surfaces   []SurfaceFact
	ParseUnits []ParseUnitFact
}

type SurfaceFact struct {
	ID, Kind, Path, Status    string
	Language                  string
	ParseUnitRoot, ConfigPath string
	ParseUnitCandidates       []ParseUnitFact
	Confidence                float64
}

type ParseUnitFact struct {
	Language, RootPath, ConfigPath, Status string
	Toolchain                              *factsv1.ToolchainObservation
}

// ProjectSurfaces resolves provider-relative paths once and associates each
// surface with the most-specific containing parse unit. A nil report yields
// an empty projection with the caller's root preserved.
func ProjectSurfaces(report *factsv1.CodeFactsReport, requestedRoot string) SurfaceProjection {
	p := SurfaceProjection{RootPath: filepath.Clean(requestedRoot)}
	if report == nil {
		return p
	}
	p.Scenario = report.GetTarget().GetScenario()
	if root := strings.TrimSpace(report.GetTarget().GetRootPath()); root != "" {
		p.RootPath = filepath.Clean(root)
	}
	if p.RootPath == "." && requestedRoot == "" {
		p.RootPath = ""
	}
	for _, unit := range report.GetParseUnits() {
		p.ParseUnits = append(p.ParseUnits, ParseUnitFact{
			Language: strings.ToLower(unit.GetLanguage()), RootPath: resolveProviderPath(p.RootPath, unit.GetRootPath()),
			ConfigPath: resolveProviderPath(p.RootPath, unit.GetConfigPath()),
			Status:     enumValue(unit.GetStatus().String(), "evidence_status_"),
			Toolchain:  unit.GetToolchain(),
		})
	}
	for _, src := range report.GetSurfaces() {
		path := resolveProviderPath(p.RootPath, src.GetPath())
		candidates := nearestProjectedParseUnits(p.ParseUnits, path)
		fact := SurfaceFact{ID: src.GetId(), Kind: enumValue(src.GetKind().String(), "surface_kind_"), Path: path,
			Status: enumValue(src.GetStatus().String(), "surface_status_"), Confidence: evidenceConfidence(src.GetEvidence()),
			ParseUnitCandidates: candidates}
		if len(candidates) > 0 {
			// Preserve the prior consumers' last-provider-entry default. Consumers
			// with a domain-specific tie policy can inspect the full candidates.
			selected := candidates[len(candidates)-1]
			fact.Language, fact.ParseUnitRoot, fact.ConfigPath = selected.Language, selected.RootPath, selected.ConfigPath
		}
		p.Surfaces = append(p.Surfaces, fact)
	}
	return p
}

func resolveProviderPath(root, path string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	if root == "" {
		return filepath.Clean(filepath.FromSlash(path))
	}
	return filepath.Clean(filepath.Join(root, filepath.FromSlash(path)))
}

func nearestProjectedParseUnits(units []ParseUnitFact, path string) []ParseUnitFact {
	var best []ParseUnitFact
	bestLen := -1
	for _, unit := range units {
		rel, err := filepath.Rel(unit.RootPath, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			continue
		}
		if len(unit.RootPath) > bestLen {
			best, bestLen = []ParseUnitFact{unit}, len(unit.RootPath)
		} else if len(unit.RootPath) == bestLen {
			best = append(best, unit)
		}
	}
	return best
}

func enumValue(value, prefix string) string {
	return strings.TrimPrefix(strings.ToLower(value), prefix)
}

func evidenceConfidence(evidence []*factsv1.Evidence) float64 {
	best := 0.0
	for _, ev := range evidence {
		if ev.GetConfidence() > best {
			best = ev.GetConfidence()
		}
	}
	if best == 0 {
		return 0.8
	}
	return best
}
