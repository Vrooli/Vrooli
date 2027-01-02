/*
Rule: Unused Custom Components
ID: standard_unused_custom_component
Description: Exported React components under ui/src/components or ui/src/layout
  should be referenced by the UI, unless they are declared widgets or route-only
  roots. Unused component code makes the surface harder to audit and hides
  obsolete custom UI that should either be adopted, wired, or deleted.
Why: Component provenance only helps when the component inventory reflects real
  UI. Dead custom components create false signals for adoption maturity and
  increase maintenance cost without improving the product.
Category: standards
Severity: medium
Slot: [D]
SlotFile: ui/src/components
TechStack: React
Recommendation: Wire the component into a page, convert it to a governed
  adoption if it is meant to be reused, add @vrooliWidget for externally
  embedded widgets, or remove the unused component.
Standard: vrooli-ui-component-canon-v1

GoodExample:
    export function StatusPanel() { return <section>Status</section>; }
    <StatusPanel />

BadExample:
    export function StalePanel() { return <section>Old</section>; }

<test-case id="unused-component-referenced" should-fail="false">
  <description>Exported component is imported and rendered elsewhere</description>
  <input>
    [ui/src/components/StatusPanel.tsx]
    export function StatusPanel() { return <section>Status</section>; }
    [ui/src/pages/Dashboard.tsx]
    import { StatusPanel } from "../components/StatusPanel";
    export function Dashboard() { return <StatusPanel />; }
  </input>
</test-case>

<test-case id="unused-component-widget-exempt" should-fail="false">
  <description>Externally embedded widget components may have no local JSX reference</description>
  <input>
    [ui/src/components/PublicWidget.tsx]
    // @vrooliWidget public-widget
    export function PublicWidget() { return <section>Widget</section>; }
  </input>
</test-case>

<test-case id="unused-component-export" should-fail="true">
  <description>Exported component has no references outside its own file</description>
  <input>
    [ui/src/components/StalePanel.tsx]
    export function StalePanel() { return <section>Old</section>; }
  </input>
  <expected-violations>1</expected-violations>
  <expected-message>StalePanel</expected-message>
</test-case>
*/

package consumercontract

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var exportedComponentPattern = regexp.MustCompile(`\bexport\s+(function|const)\s+([A-Z][A-Za-z0-9_]*)\b`)

// Exclude literal data, preserving components named with acronyms and wrappers
// such as memo and forwardRef.
var literalInitializer = regexp.MustCompile(`^\s*(?::(?:[^=;\n]+|\s*(?:Readonly)?Array<\{[^{}=]*\}>\s*))?=\s*(?:["'0-9\[{]|(?:React\.)?createContext\s*[<(]|true\b|false\b|null\b)`)
var defaultExport = regexp.MustCompile(`\bexport\s+(?:default\s+([A-Z]\w*)\b|\{\s*([A-Z]\w*)\s+as\s+default\s*\})`)
var relativeDefaultImport = regexp.MustCompile(`\bimport\s+([A-Z]\w*)\s+from\s+["'](\.[^"']+)["']`)
var jsxReference = regexp.MustCompile(`<([A-Z]\w*)(?:[\s/>]|$)`)

func renderedNames(source string) map[string]bool {
	names := map[string]bool{}
	for _, m := range jsxReference.FindAllStringSubmatch(stripTSXComments(source), -1) {
		names[m[1]] = true
	}
	return names
}

func checkUnusedCustomComponent(ctx CheckContext) RuleResult {
	const ruleID = "standard_unused_custom_component"

	files := sourceFiles(ctx, "ui/src")
	if len(files) == 0 {
		return RuleResult{
			RuleID:     ruleID,
			Skipped:    true,
			SkipReason: "no ui/src directory found",
			Message:    "no ui/src directory found; skipping",
		}
	}

	// Resolve a rendered default alias against its module, not just the basename.
	renderedDefaults := map[string]bool{}
	for _, f := range files {
		imports := relativeDefaultImport.FindAllStringSubmatch(f.Content, -1)
		if len(imports) == 0 {
			continue
		}
		rendered := renderedNames(f.Content)
		for _, m := range imports {
			if rendered[m[1]] {
				module := path.Join(path.Dir(f.RelPath), m[2])
				renderedDefaults[module] = true
			}
		}
	}
	var violations []Violation
	for _, f := range files {
		if !isComponentSource(f.RelPath) || isComponentExempt(f) {
			continue
		}
		used := renderedNames(f.Content)
		if renderedDefaults[f.RelPath] || renderedDefaults[strings.TrimSuffix(f.RelPath, path.Ext(f.RelPath))] {
			if m := defaultExport.FindStringSubmatch(f.Content); m != nil {
				used[m[1]+m[2]] = true
			}
		}
		for _, name := range exportedComponents(f.Content) {
			if used[name] || componentReferenced(files, f.RelPath, name) {
				continue
			}
			violations = append(violations, Violation{
				RuleID:         ruleID,
				Severity:       "medium",
				Title:          "Unused exported component",
				Description:    f.RelPath + " exports " + name + " but no production UI file references it",
				FilePath:       f.RelPath,
				Line:           lineOf(f.Content, name),
				Recommendation: "Use the component, remove it, or mark externally embedded surfaces with @vrooliWidget.",
			})
		}
	}

	if len(violations) > 0 {
		return RuleResult{
			RuleID:     ruleID,
			Passed:     false,
			Message:    "unused exported custom components found",
			Violations: violations,
		}
	}
	return RuleResult{
		RuleID:  ruleID,
		Passed:  true,
		Message: "exported custom components are referenced or explicitly exempt",
	}
}

func isComponentSource(relPath string) bool {
	rel := filepath.ToSlash(relPath)
	ext := strings.ToLower(filepath.Ext(rel))
	if ext != ".tsx" && ext != ".jsx" {
		return false
	}
	return strings.Contains(rel, "/components/") || strings.Contains(rel, "/layout/") || isFeatureComponentSource(rel)
}

func isComponentExempt(f SourceFile) bool {
	base := strings.ToLower(filepath.Base(f.RelPath))
	if base == "index.tsx" || base == "index.jsx" || strings.Contains(f.Content, "@vrooliWidget") {
		return true
	}
	return strings.Contains(f.Content, "React.lazy(") || strings.Contains(f.Content, "lazy(()")
}

func exportedComponents(source string) []string {
	source = stripTSXComments(source)
	matches := exportedComponentPattern.FindAllStringSubmatchIndex(source, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if source[m[2]:m[3]] == "const" && literalInitializer.MatchString(source[m[1]:]) {
			continue
		}
		out = append(out, source[m[4]:m[5]])
	}
	return uniqueStrings(out)
}

func componentReferenced(files []SourceFile, ownPath, name string) bool {
	for _, other := range files {
		if other.RelPath == ownPath {
			continue
		}
		if strings.Contains(other.Content, "<"+name) ||
			strings.Contains(other.Content, "{ "+name+" }") ||
			strings.Contains(other.Content, "{"+name+"}") ||
			strings.Contains(other.Content, name+" as ") ||
			strings.Contains(other.Content, " "+name+",") ||
			strings.Contains(other.Content, " "+name+" ") {
			return true
		}
	}
	return false
}
