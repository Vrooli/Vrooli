package consumercontract

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	rawTailwindPaletteClassPattern = regexp.MustCompile(`(?:^|[^A-Za-z0-9_/-])(?:[a-z0-9-]+:)*(?:bg|text|border|ring|outline|divide|placeholder|accent|decoration|from|via|to)-(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)-(?:50|100|200|300|400|500|600|700|800|900|950)(?:/[0-9]+)?\b|(?:^|[^A-Za-z0-9_/-])(?:[a-z0-9-]+:)*(?:bg|text|border|ring|outline|divide|placeholder|accent|decoration|from|via|to)-(?:white|black)(?:/[0-9]+)?\b`)
	arbitraryColorUtilityPattern   = regexp.MustCompile(`(?:^|[^A-Za-z0-9_/-])(?:[a-z0-9-]+:)*(?:bg|text|border|ring|outline|shadow|divide|placeholder|accent|decoration|from|via|to)-\[(?:#[0-9a-fA-F]{3,8}|rgb[a]?\(|hsl[a]?\()`)
	inlineLiteralColorPattern      = regexp.MustCompile(`(?i)(?:color|backgroundColor|background|borderColor|outlineColor|fill|stroke)\s*:\s*["'](?:#[0-9a-f]{3,8}|rgb[a]?\([^"']+\)|hsl[a]?\([^"']+\)|(?:slate|gray|grey|sky|blue|black|white|red|green|yellow|orange|purple|pink|cyan|teal|indigo|violet|amber|emerald|rose|zinc|neutral|stone))["']`)
	tokenStylingPattern            = regexp.MustCompile(`(?:^|[^A-Za-z0-9_/-])(?:[a-z0-9-]+:)*(?:bg|text|border|ring|outline|divide|placeholder|accent|decoration|from|via|to)-app-[A-Za-z0-9/-]+|(?:^|[^A-Za-z0-9_/-])(?:[a-z0-9-]+:)*rounded-(?:control|panel|sheet|pill)\b|var\(--(?:color|surface|text|radius|font|touch|sidebar|scrollbar)-[A-Za-z0-9-]+\)`)
	rawHexPattern                  = regexp.MustCompile(`#([0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{4}|[0-9a-fA-F]{3})\b`)
	nativeColorInputPattern        = regexp.MustCompile(`(?is)<input\b[^>]*\btype\s*=\s*(?:"color"|'color'|\{\s*["']color["']\s*\})[^>]*>`)
	cssCustomPropertyPattern       = regexp.MustCompile(`--[A-Za-z0-9_-]+\s*:\s*[^;{}]*`)
)

var tokenDefinitionFiles = map[string]struct{}{
	"tokens.css": {}, "design-tokens.css": {}, "theme-tokens.css": {}, "palette.css": {},
}

func designSource(f SourceFile) bool {
	switch strings.ToLower(filepath.Ext(f.RelPath)) {
	case ".tsx", ".jsx", ".css", ".scss", ".less":
		return true
	default:
		return false
	}
}

func checkNoRawHex(ctx CheckContext) RuleResult {
	const ruleID = "standard_no_raw_hex"
	files := sourceFiles(ctx, "ui/src")
	if len(files) == 0 {
		return RuleResult{RuleID: ruleID, Skipped: true, SkipReason: "no ui/src directory found", Message: "no ui/src directory found; skipping"}
	}
	var violations []Violation
	for _, f := range files {
		if !designSource(f) {
			continue
		}
		if _, exempt := tokenDefinitionFiles[strings.ToLower(filepath.Base(f.RelPath))]; exempt {
			continue
		}
		matches := rawHexMatchesOutsideNativeColorInputs(f.Content)
		if len(matches) == 0 {
			continue
		}
		violations = append(violations, Violation{RuleID: ruleID, Severity: "low", Title: "Raw hex color in component source", Description: f.RelPath + " hardcodes raw hex color(s): " + strings.Join(matches, ", "), FilePath: f.RelPath, Line: lineOf(f.Content, matches[0]), Recommendation: "Replace the hex literal with a semantic token (var(--…)) or a Tailwind token class; define new colors in the token layer"})
	}
	if len(violations) > 0 {
		return RuleResult{RuleID: ruleID, Passed: false, Message: "raw hex colors found in component source", Violations: violations}
	}
	return RuleResult{RuleID: ruleID, Passed: true, Message: "no raw hex colors outside the token layer"}
}

func rawHexMatchesOutsideNativeColorInputs(content string) []string {
	colorInputs := nativeColorInputPattern.FindAllStringIndex(content, -1)
	customProperties := cssCustomPropertyPattern.FindAllStringIndex(content, -1)
	if len(colorInputs) == 0 && len(customProperties) == 0 {
		return uniqueStrings(rawHexPattern.FindAllString(content, -1))
	}
	var matches []string
	for _, hex := range rawHexPattern.FindAllStringIndex(content, -1) {
		inside := false
		for _, input := range colorInputs {
			if hex[0] >= input[0] && hex[1] <= input[1] {
				inside = true
				break
			}
		}
		for _, property := range customProperties {
			if hex[0] >= property[0] && hex[1] <= property[1] {
				inside = true
				break
			}
		}
		if !inside {
			matches = append(matches, content[hex[0]:hex[1]])
		}
	}
	return uniqueStrings(matches)
}

func checkDesignTokenBypass(ctx CheckContext) RuleResult {
	const ruleID = "standard_design_token_bypass"
	files := sourceFiles(ctx, "ui/src")
	if len(files) == 0 {
		return RuleResult{RuleID: ruleID, Skipped: true, SkipReason: "no ui/src directory found", Message: "no ui/src directory found; skipping design-token bypass check"}
	}
	violations, hasTokenNativeVendor := missingVendoredTokenViolations(ctx, files, ruleID)
	if !serviceDeclaresDesignStyle(ctx.ScenarioRoot) && !hasTokenNativeVendor {
		return RuleResult{RuleID: ruleID, Skipped: true, SkipReason: "no declared design style", Message: "no declared design style; skipping design-token bypass check"}
	}
	for _, f := range files {
		if !designSource(f) {
			continue
		}
		if _, exempt := tokenDefinitionFiles[strings.ToLower(filepath.Base(f.RelPath))]; exempt {
			continue
		}
		raw := append(rawTailwindPaletteClassPattern.FindAllString(f.Content, -1), arbitraryColorUtilityPattern.FindAllString(f.Content, -1)...)
		raw = append(raw, inlineLiteralColorPattern.FindAllString(f.Content, -1)...)
		tokens := tokenStylingPattern.FindAllString(f.Content, -1)
		if len(raw) < 3 || len(raw)+len(tokens) == 0 || len(raw)*100/(len(raw)+len(tokens)) < 60 {
			continue
		}
		examples := uniqueStrings(trimRegexMatches(raw))
		if len(examples) > 5 {
			examples = examples[:5]
		}
		violations = append(violations, Violation{RuleID: ruleID, Severity: "low", Title: "Component styling bypasses design tokens", Description: fmt.Sprintf("%s systematically bypasses design tokens: %d raw styling signal(s), %d token styling signal(s); examples: %s", f.RelPath, len(raw), len(tokens), strings.Join(examples, ", ")), FilePath: f.RelPath, Line: lineOf(f.Content, strings.TrimSpace(raw[0])), Recommendation: "Replace raw palette utilities and inline literal colors with app-* token classes, rounded-control/panel/sheet/pill tokens, or CSS variables from the design-token layer."})
	}
	if len(violations) > 0 {
		return RuleResult{RuleID: ruleID, Passed: false, Message: "component styling systematically bypasses design tokens", Violations: violations}
	}
	return RuleResult{RuleID: ruleID, Passed: true, Message: "component styling primarily uses design tokens"}
}

func missingVendoredTokenViolations(ctx CheckContext, files []SourceFile, ruleID string) ([]Violation, bool) {
	repoRoot := findRepoRoot(ctx.ScenarioRoot)
	if repoRoot == "" {
		return nil, false
	}
	componentDir := filepath.Join(repoRoot, "scenarios", "react-component-library", "library", "components")
	entries, err := os.ReadDir(componentDir)
	if err != nil {
		return nil, false
	}
	required := map[string][]string{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(componentDir, entry.Name(), "component.json"))
		if err != nil { continue }
		var meta struct { LibraryID string `json:"libraryId"`; RequiredTokens []string `json:"requiredTokens"` }
		if json.Unmarshal(data, &meta) == nil && len(meta.RequiredTokens) > 0 { required[meta.LibraryID] = meta.RequiredTokens }
	}
	allCSS := ""
	for _, f := range files { if strings.HasSuffix(strings.ToLower(f.RelPath), ".css") { allCSS += "\n" + f.Content } }
	var violations []Violation
	hasVendor := false
	for _, f := range files {
		libraryID := provenanceField(f.Content, "@vrooliComponentSource")
		tokens := required[libraryID]
		if len(tokens) == 0 { continue }
		hasVendor = true
		var missing []string
		for _, token := range tokens { if !strings.Contains(allCSS, token+":") { missing = append(missing, token) } }
		if len(missing) > 0 {
			violations = append(violations, Violation{RuleID: ruleID, Severity: "high", Title: "Vendored component requires missing design tokens", Description: fmt.Sprintf("%s vendors %s but host CSS does not define: %s", f.RelPath, libraryID, strings.Join(missing, ", ")), FilePath: f.RelPath, Line: lineOf(f.Content, "@vrooliComponentSource"), Recommendation: "Adopt the governed design-token layer or define the required tokens in host CSS."})
		}
	}
	return violations, hasVendor
}

