package presentation

// This file is the single rule/fixer registry. Both the active rule set
// (ScanScenario) and the deterministic fixer set (BuildFixCandidates) derive
// from it, and a finding's AutofixAvailable flag is computed by asking the
// registered fixer (preview) whether it can actually produce a candidate. That
// makes "advertised == implemented" true by construction: a rule cannot claim
// autofix_available=true unless its fixer yields a candidate for that scenario
// right now. The invariant is additionally guarded by a table test.
//
// specs carries only rule identity + surfaces + eval; the fixers live in a
// separate fixerByID map. Keeping them apart matters: a fixer's body reaches
// back into specs (via ruleFiresIsolated), so storing the fixer values inside
// the specs literal would form a package-level initialization cycle.

// fixerFunc is a deterministic remediation for one rule. It reads the scenario
// tree fresh from disk (never the scan cache, so a chain of applies sees prior
// writes) and, when apply is true, performs the edit and returns Applied=true.
// It returns ok=false when there is nothing it can deterministically fix for
// this scenario (e.g. the self-contained inputs are absent).
type fixerFunc func(root string, apply bool) (Candidate, bool, error)

// ruleSpec is one registry entry: rule identity, the surfaces it requires, and
// its evaluation function.
type ruleSpec struct {
	id       string
	surfaces []surface
	eval     func(c *scanContext) (Finding, bool)
}

// specs is the ordered rule registry. Order is the finding emission order.
var specs = []ruleSpec{
	{id: "has-color-system", surfaces: []surface{surfaceUI}, eval: ruleHasColorSystem},
	{id: "has-typography", surfaces: []surface{surfaceUI}, eval: ruleHasTypography},
	{id: "wcag-aa-contrast", surfaces: []surface{surfaceUI}, eval: ruleWCAGContrast},

	{id: "dark-mode-contrast", surfaces: []surface{surfaceUI}, eval: ruleDarkModeContrast},
	{id: "color-scheme-declared", surfaces: []surface{surfaceUI}, eval: ruleColorSchemeDeclared},
	{id: "reduced-motion-support", surfaces: []surface{surfaceUI}, eval: ruleReducedMotionSupport},

	{id: "theme-color-consistency", surfaces: []surface{surfaceUI}, eval: ruleThemeColorConsistency},
	{id: "theme-color-design-token", surfaces: []surface{surfaceUI}, eval: ruleThemeColorDesignToken},

	{id: "custom-font-loaded", surfaces: []surface{surfaceUI}, eval: ruleCustomFontLoaded},

	{id: "theme-color-present", surfaces: []surface{surfaceUI}, eval: ruleThemeColorPresent},
	{id: "standalone-capable", surfaces: []surface{surfaceUI}, eval: ruleStandaloneCapable},
	{id: "ios-statusbar-safe-area", surfaces: []surface{surfaceUI}, eval: ruleIOSStatusBarSafeArea},
	{id: "manifest-completeness", surfaces: []surface{surfaceUI}, eval: ruleManifestCompleteness},
	{id: "manifest-identity", surfaces: []surface{surfaceUI}, eval: ruleManifestIdentity},

	{id: "public-asset-convention", surfaces: []surface{surfaceUI}, eval: rulePublicAssetConvention},
}

// fixerByID maps a rule id to its deterministic fixer. Only rules listed here
// can ever advertise autofix_available=true. Every key MUST also exist in specs
// (asserted by the invariant test).
var fixerByID = map[string]fixerFunc{
	"has-color-system":        fixColorSystem,
	"color-scheme-declared":   fixColorScheme,
	"theme-color-consistency": fixThemeColorConsistency,
	"theme-color-present":     fixThemeColorPresent,
	"standalone-capable":      fixStandaloneCapable,
	"ios-statusbar-safe-area": fixSafeArea,
	"manifest-completeness":   fixManifestCompleteness,
	"manifest-identity":       fixManifestIdentity,
	"reduced-motion-support":  fixReducedMotion,
	"public-asset-convention": fixPublicAssetConvention,
}

// fixableRuleIDs is the registry-ordered list of rules that have a deterministic
// fixer (drives BuildFixCandidates' "fix everything" path).
var fixableRuleIDs = func() []string {
	var out []string
	for _, s := range specs {
		if _, ok := fixerByID[s.id]; ok {
			out = append(out, s.id)
		}
	}
	return out
}()

// autofixAvailable reports whether the registered fixer for ruleID can produce a
// candidate for the scenario at root right now. Rules with no fixer are always
// false. This is the SSOT for the finding's AutofixAvailable flag.
func autofixAvailable(ruleID, root string) bool {
	fixer, ok := fixerByID[ruleID]
	if !ok {
		return false
	}
	_, produced, err := fixer(root, false)
	return err == nil && produced
}

// FixableRules identifies the rules with a deterministic preview/apply path.
func FixableRules() []string      { return append([]string(nil), fixableRuleIDs...) }
func CanFix(id, root string) bool { return autofixAvailable(id, root) }
