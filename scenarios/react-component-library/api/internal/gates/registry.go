package gates

import (
	"context"
	"database/sql"
	"strings"

	"react-component-library/internal/librarywalk"
)

// Scope identifies the repository and, optionally, the assets a gate must
// inspect. An empty Assets slice means the full corpus.
type Scope struct {
	Context context.Context
	Root    string
	Assets  []string
	Version string
	DB      interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
	Revision func(string, string) (string, error)
	// debt, when set, replaces the debt list the story gates would load, so
	// PruneStoryGateDebt can read which entries every gate matched.
	debt *storyGateDebt
	// StoryMeasurements returns what the version's current component-test report
	// measured of each story's natural-size reading, keyed by story id; empty when
	// no current report measured it. The caller owns what "current" means, so this
	// package reads no browser-runner types.
	StoryMeasurements func(libraryID, version string) (map[string]StoryMeasurement, error)
	Set               librarywalk.Set
}

func (s Scope) IsFullCorpus() bool { return len(s.Assets) == 0 }

// Reads declares the minimum input set a gate needs in order to compute its
// rule. It is metadata for the runner contract, not permission to widen the
// caller's reported asset scope.
type Reads uint8

const (
	ReadsAsset Reads = iota
	ReadsClosure
	ReadsCorpus
)

func (r Reads) String() string {
	switch r {
	case ReadsClosure:
		return "closure"
	case ReadsCorpus:
		return "corpus"
	}
	return "asset"
}

// Runner is the compatibility shape used by direct calibration/unit callers.
// Registry dispatch uses ContextRunner so the production seam is cancellable.
type (
	Runner        func(Scope) (Result, error)
	ContextRunner func(context.Context, Scope) (Result, error)
)

// RuleSource identifies the declaration layer that imposed a rule.
type RuleSource string

const (
	RuleSourceUniversal RuleSource = "universal"
	RuleSourceKind      RuleSource = "kind"
	RuleSourceAsset     RuleSource = "asset"
	RuleSourceCorpus    RuleSource = "corpus"
)

// Definition is the single executable registration record for a gate.
type Definition struct {
	ID                string
	Run               ContextRunner
	Reads             Reads
	DeterminismInputs []string
	// Observational marks a gate whose verdict also depends on the component-test
	// report store, not only on the files in DeterminismInputs; a cache keyed by
	// those files would serve a stale verdict.
	Observational bool
}

var registry = []Definition{
	registeredDefinition("graph-reconciled", ReadsClosure, ValidateGraphReconciled, "catalog/assets/**", "library/**"),
	registeredDefinition("dependency-rank", ReadsClosure, ValidateDependencyRank, "catalog/assets/**", "library/**"),
	registeredDefinition("self-hosting", ReadsCorpus, ValidateSelfHosting, "catalog/assets/**", "library/**"),
	registeredDefinition("bas-genericity", ReadsCorpus, ValidateBASGenericity, "catalog/assets/**", "library/**"),
	registeredDefinition("token-vocabulary", ReadsAsset, ValidateTokenVocabulary, "catalog/config.json", "library/**"),
	registeredDefinition("fallback-parity", ReadsClosure, ValidateFallbackParity, "catalog/config.json", "library/**"),
	registeredDefinition("token-fallback-literal", ReadsCorpus, ValidateTokenFallbackLiteral, "catalog/config.json", "library/**"),
	registeredDefinition("kit-compatibility", ReadsCorpus, ValidateKitCompatibility, "catalog/config.json", "library/**"),
	registeredDefinition("affinity-compatible", ReadsCorpus, ValidateAffinityNotBroaderThanCompatibility, "catalog/config.json", "library/**"),
	registeredDefinition("token-ramp-complete", ReadsClosure, ValidateTokenRampComplete, "catalog/assets/**", "library/**"),
	registeredDefinition("scenario-token-requirements", ReadsCorpus, ValidateScenarioTokenRequirements, "catalog/config.json", "library/**", "ui/src/**"),
	registeredDefinition("scenario-canonical-layer", ReadsCorpus, ValidateScenarioCanonicalLayer, "library/**", "scenarios/*/ui/src/**"),
	observingDefinition("released-version-immutable", ReadsCorpus, ValidateReleasedVersionImmutable, "library/released-version-hashes.json", "library/**"),
	observingDefinition("version-mirror-integrity", ReadsCorpus, ValidateVersionMirrorIntegrity, "library/**"),
	registeredDefinition("specifier-shape", ReadsAsset, ValidateSpecifierShape, "library/**", "catalog/config.json"),
	registeredDefinition("version-shape", ReadsAsset, ValidateVersionShape, "catalog/version-shape.json", "library/**"),
	registeredDefinition("usage-contract", ReadsCorpus, ValidateUsageContracts, "library/**", "ui/scripts/check-catalog-usage-contracts.mjs"),
	registeredDefinition("field-ownership", ReadsCorpus, ValidateFieldOwnership, "catalog/assets/**", "library/**"),
	registeredDefinition("release-provenance", ReadsCorpus, ValidateReleaseProvenance, "library/release-provenance.json", "library/**"),
	registeredDefinition("version-liveness", ReadsClosure, ValidateVersionLiveness, "library/**", "library/tests/**"),
	registeredDefinition("dist-resolution", ReadsClosure, ValidateDistResolution, "package.json", "dist/**"),
	registeredDefinition("types", ReadsAsset, func(scope Scope) (Result, error) {
		return ValidateTypes(scope)
	}, "package.json", "pnpm-lock.yaml", "library/**"),
	registeredDefinition("api", ReadsAsset, ValidateAPI, "catalog/assets/**", "library/**"),
	registeredDefinition("unit", ReadsAsset, ValidateUnit, "catalog/config.json", "ui/src/**"),
	registeredDefinition("interaction", ReadsAsset, ValidateInteraction, "catalog/config.json", "ui/src/**"),
	registeredDefinition("accessibility", ReadsAsset, ValidateAccessibility, "catalog/config.json", "ui/src/**"),
	registeredDefinition("responsive", ReadsAsset, ValidateResponsive, "catalog/config.json", "ui/src/**"),
	registeredDefinition("visual", ReadsAsset, ValidateVisual, "catalog/config.json", "ui/src/**"),
	registeredDefinition("rtl", ReadsAsset, ValidateRTL, "catalog/config.json", "library/**"),
	registeredDefinition("reduced-motion", ReadsAsset, ValidateReducedMotion, "catalog/config.json", "library/**"),
	observingDefinition("performance", ReadsAsset, ValidatePerformance, "catalog/assets/**", "library/**"),
	observingDefinition("console-clean", ReadsAsset, ValidateConsoleClean, "catalog/config.json", "library/**"),
	registeredDefinition("surface-discipline", ReadsAsset, ValidateSurfaceDiscipline, "catalog/config.json", "library/**"),
	registeredDefinition("composition", ReadsAsset, ValidateComposition, "catalog/assets/**", "library/**"),
	registeredDefinition("composition-contract", ReadsAsset, ValidateCompositionContract, "catalog/assets/**", "library/**"),
	registeredDefinition("documentation", ReadsAsset, ValidateDocumentation, "catalog/assets/**", "library/**"),
	registeredDefinition("examples", ReadsAsset, ValidateExamples, "catalog/assets/**", "library/**"),
	registeredDefinition("fixture-adversarial", ReadsCorpus, ValidateFixtures, "catalog/assets/**", "library/**"),
	registeredDefinition("tokens", ReadsAsset, ValidateTokens, "catalog/config.json", "library/**"),
	registeredDefinition("conformance", ReadsCorpus, ValidateConformance, "catalog/assets/**", "library/**"),
	registeredDefinition("lifecycle", ReadsAsset, ValidateLifecycle, "catalog/config.json", "library/**"),
	registeredDefinition("i18n", ReadsAsset, ValidateI18n, "catalog/config.json", "library/**"),
	registeredDefinition("selector-coverage", ReadsAsset, ValidateSelectorCoverage, "catalog/config.json", "library/**"),
	registeredDefinition("restyle-contract", ReadsAsset, ValidateRestyleContract, "catalog/assets/**", "library/**"),
	registeredDefinition("manifest-identity", ReadsAsset, ValidateManifestIdentity, "catalog/assets/**", "library/**"),
	registeredDefinition("manifest-uniqueness", ReadsAsset, ValidateManifestUniqueness, "library/**"),
	registeredDefinition("manifest-metadata", ReadsAsset, ValidateManifestMetadata, "catalog/assets/**", "library/**"),
	registeredDefinition("declaration-coverage", ReadsCorpus, ValidateDeclarationCoverage, "catalog/assets/**", "library/**"),
	registeredDefinition("overlay-surface-composition", ReadsCorpus, ValidateOverlaySurfaceComposition, "catalog/assets/**", "library/**"),
	registeredDefinition("shared-style-ownership", ReadsCorpus, ValidateSharedStyleOwnership, "catalog/assets/**", "library/**"),
	registeredDefinition("style-injection", ReadsAsset, ValidateStyleInjection, "catalog/assets/**", "library/**"),
	registeredDefinition("style-ownership", ReadsAsset, ValidateStyleOwnership, "catalog/assets/**", "library/**"),
	registeredDefinition("stylesheet-key", ReadsAsset, ValidateStylesheetKey, "library/**"),
	registeredDefinition("stylesheet-key-duplicate", ReadsCorpus, ValidateStylesheetKeyUniqueness, "library/**"),
	registeredDefinition("foreign-token-classes", ReadsCorpus, ValidateForeignTokenClasses, "catalog/config.json", "library/**"),
	registeredDefinition("utility-class", ReadsAsset, ValidateNoUtilityClasses, "catalog/config.json", "library/**"),
	registeredDefinition("consumer-pin", ReadsCorpus, ValidateConsumerPins, "catalog/assets/**", "library/**", "ui/src/**"),
	registeredDefinition("deprecated-import", ReadsClosure, ValidateDeprecatedImports, "catalog/assets/**", "library/**"),
	registeredDefinition("provenance-stamp", ReadsAsset, ValidateProvenanceStamp, "catalog/assets/**", "library/**"),
	observingDefinition("story-grammar", ReadsAsset, ValidateStoryGrammar, "catalog/assets/**", "library/**"),
	observingDefinition("story-coverage", ReadsAsset, ValidateStoryCoverage, "catalog/assets/**", "library/**"),
	registeredDefinition("story-args-fields", ReadsAsset, ValidateStoryArgsFields, "catalog/assets/**", "library/**"),
	registeredDefinition("raw-tone-text", ReadsAsset, ValidateRawToneText, "catalog/assets/**", "library/**"),
	observingDefinition("fixture-checks", ReadsAsset, ValidateFixtureChecks, "catalog/assets/**", "library/**"),
	observingDefinition("story-distinctness", ReadsAsset, ValidateStoryDistinctness, "catalog/assets/**", "library/**"),
	registeredDefinition("harness-manifest", ReadsCorpus, ValidateHarnessManifest, "harnesses/manifest.json", "harnesses/**", "library/**"),
	observingDefinition("evidence-freshness", ReadsAsset, ValidateEvidenceFreshness, "catalog/assets/**", "library/**"),
}

// registeredDefinition is the one place a gate declares what it reads. The
// catalog config deliberately carries no `reads` field: it is derived from this
// declaration, so rescoping a gate is a single edit that cannot disagree with
// itself.
func registeredDefinition(id string, reads Reads, run func(Scope) (Result, error), inputs ...string) Definition {
	return Definition{ID: id, Reads: reads, Run: legacyRunner(run), DeterminismInputs: append([]string(nil), inputs...)}
}

// observingDefinition registers a gate that reads the component-test report
// store as well as files (see Definition.Observational).
func observingDefinition(id string, reads Reads, run func(Scope) (Result, error), inputs ...string) Definition {
	definition := registeredDefinition(id, reads, run, inputs...)
	definition.Observational = true
	return definition
}

func legacyRunner(run func(Scope) (Result, error)) ContextRunner {
	return func(ctx context.Context, scope Scope) (Result, error) {
		scope.Context = ctx
		return run(scope)
	}
}

// Definitions returns a copy so callers cannot mutate the executable order.
func Definitions() []Definition {
	return append([]Definition(nil), registry...)
}

// Register adds a gate for tests and controlled extensions.
func Register(definition Definition) {
	registry = append(registry, definition)
}

func Lookup(id string) (Definition, bool) {
	for _, definition := range registry {
		if definition.ID == id {
			return definition, true
		}
	}
	return Definition{}, false
}

// Run executes a registered gate with the caller's scope. Keeping lookup and
// execution together prevents future dispatch code from silently discarding
// the asset set while still allowing declaration-only gates to remain
// explicitly unmeasured.
func Run(id string, scope Scope) (Result, bool, error) {
	definition, ok := Lookup(id)
	if !ok || definition.Run == nil {
		return Result{}, false, nil
	}
	result, err := RunDefinition(definition, scope)
	return result, true, err
}

// RunDefinition is the single dispatch seam for scope semantics. Corpus gates
// receive an explicit full-corpus scope; asset gates receive the caller's
// selection. This prevents a registry declaration from becoming descriptive
// metadata that the execution path silently ignores.
func RunDefinition(definition Definition, scope Scope) (Result, error) {
	if scope.Context == nil {
		scope.Context = context.Background()
	}
	if err := scope.Context.Err(); err != nil {
		return Result{}, err
	}
	if scope.Set.Files == nil && scope.Set.Versions == nil && scope.Root != "" {
		set, err := librarywalk.Files(scope.Context, scope.Root, librarywalk.Scope{Assets: assetSet(scope.Assets)}, librarywalk.Reads(definition.Reads))
		if err != nil {
			return Result{}, err
		}
		scope.Set = set
	}
	runScope := scope
	if definition.Reads == ReadsCorpus {
		// Corpus gates are intentionally invariant under an asset selector. The
		// selector controls which gates are applicable, not the meaning of a
		// corpus measurement.
		runScope.Assets = nil
	}
	result, err := definition.Run(scope.Context, runScope)
	if err != nil {
		return result, err
	}
	return filterToScope(result, scope.Assets), nil
}

func assetSet(assets []string) map[string]struct{} {
	if len(assets) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(assets))
	for _, asset := range assets {
		set[asset] = struct{}{}
	}
	return set
}

func filterToScope(result Result, assets []string) Result {
	if len(assets) == 0 {
		return result
	}
	allowed := make(map[string]struct{}, len(assets))
	for _, asset := range assets {
		allowed[asset] = struct{}{}
	}
	keep := func(f Finding) bool {
		if f.AssetID == "" || len(f.AssetID) > 10 && f.AssetID[:10] == "__corpus__." {
			return false
		}
		if _, ok := allowed[f.AssetID]; ok {
			return true
		}
		for asset := range allowed {
			if f.AssetID == strings.TrimPrefix(asset, "react-component-library:") {
				return true
			}
			findingShort := strings.ToLower(f.AssetID)
			allowedShort := strings.ToLower(strings.TrimPrefix(asset, "react-component-library:"))
			if index := strings.LastIndex(findingShort, "."); index >= 0 {
				findingShort = findingShort[index+1:]
			}
			if index := strings.LastIndex(allowedShort, "."); index >= 0 {
				allowedShort = allowedShort[index+1:]
			}
			if findingShort == allowedShort {
				return true
			}
		}
		return false
	}
	// A scoped run is judged and reported for its assets only: the advisory list
	// of a corpus or closure gate is scoped like its verdict-affecting one.
	result.Findings = keepFindings(result.Findings, keep)
	result.InformationalFindings = keepFindings(result.InformationalFindings, keep)
	return result
}

func keepFindings(findings []Finding, keep func(Finding) bool) []Finding {
	if findings == nil {
		return nil
	}
	filtered := make([]Finding, 0, len(findings))
	for _, finding := range findings {
		if keep(finding) {
			filtered = append(filtered, finding)
		}
	}
	return filtered
}
