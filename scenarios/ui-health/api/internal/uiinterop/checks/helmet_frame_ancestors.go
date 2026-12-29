/*
Rule: Helmet Frame Ancestors
ID: interop_helmet_frame_ancestors
Description: Ensure a UI server's Helmet configuration leaves the frame rule to
  the shared page server, or names exact framers, and never admits pages by
  wildcard port, wildcard host or scheme.
Why: A page of another origin that frames a scenario can lay its own content
  over the scenario's buttons. Every localhost port is another origin, so a
  loopback wildcard admits any page on this computer. The shared page server
  (@vrooli/api-base/server) admits the scenario itself, Portal at its exact
  address, and the framers declared in framedBy. A frame rule from Helmet
  replaces that one.
Category: interop
Severity: high
Slot: [B]
SlotFile: ui/server.js
TechStack: React
Recommendation: Set `frameguard: false` and `frameAncestors: null` in Helmet and
  declare other framers by scenario name in startScenarioServer's framedBy.
Standard: vrooli-ui-security-v1

GoodExample:
    app.use(helmet({
      frameguard: false,
      contentSecurityPolicy: { useDefaults: true, directives: { frameAncestors: null } }
    }));
    startScenarioServer({ uiPort, apiPort, framedBy: ['device-control'] });

BadExample:
    app.use(helmet({
      frameguard: false,
      contentSecurityPolicy: { directives: { frameAncestors: ["'self'", 'http://localhost:*'] } }
    }));

<test-case id="helmet-leaves-frames-to-the-page-server" should-fail="false">
  <description>Helmet states no frame rule, so the shared page server adds its own</description>
  <input>
    [ui/server.js]
    import { startScenarioServer } from '@vrooli/api-base/server';
    import helmet from 'helmet';
    const security = helmet({
      frameguard: false,
      contentSecurityPolicy: { useDefaults: true, directives: {
        defaultSrc: ["'self'"],
        frameAncestors: null,
      } }
    });
  </input>
</test-case>

<test-case id="helmet-refuses-every-frame" should-fail="false">
  <description>A page may refuse every frame</description>
  <input>
    [ui/server.js]
    import { startScenarioServer } from '@vrooli/api-base/server';
    import helmet from 'helmet';
    const security = helmet({
      frameguard: false,
      contentSecurityPolicy: { useDefaults: true, directives: {
        defaultSrc: ["'self'"],
        frameAncestors: ["'none'"],
      } }
    });
  </input>
</test-case>

<test-case id="helmet-exact-framer-on-another-server" should-fail="false">
  <description>A server without the shared frame rule names its framers exactly</description>
  <input>
    [ui/server.js]
    import express from 'express';
    import helmet from 'helmet';
    const security = helmet({
      frameguard: false,
      contentSecurityPolicy: { useDefaults: true, directives: {
        defaultSrc: ["'self'"],
        frameAncestors: ["'self'", 'https://portal.example.com'],
      } }
    });
  </input>
</test-case>

<test-case id="helmet-frameguard-left-on" should-fail="true">
  <description>Helmet's X-Frame-Options stops the page server from adding its rule</description>
  <input>
    [ui/server.js]
    import { startScenarioServer } from '@vrooli/api-base/server';
    import helmet from 'helmet';
    const security = helmet({
      contentSecurityPolicy: { useDefaults: true, directives: {
        defaultSrc: ["'self'"],
        frameAncestors: null,
      } }
    });
  </input>
  <expected-violations>1</expected-violations>
  <expected-message>frameguard</expected-message>
</test-case>

<test-case id="helmet-default-frame-rule" should-fail="true">
  <description>Helmet's default policy admits only the page itself, which shuts Portal out</description>
  <input>
    [ui/server.js]
    import { startScenarioServer } from '@vrooli/api-base/server';
    import helmet from 'helmet';
    const security = helmet({
      frameguard: false,
      contentSecurityPolicy: { useDefaults: true, directives: {
        defaultSrc: ["'self'"],
      } }
    });
  </input>
  <expected-violations>1</expected-violations>
  <expected-message>frameAncestors: null</expected-message>
</test-case>

<test-case id="helmet-any-local-port" should-fail="true">
  <description>Any page on this computer may frame the scenario</description>
  <input>
    [ui/server.js]
    import { startScenarioServer } from '@vrooli/api-base/server';
    import helmet from 'helmet';
    const security = helmet({
      frameguard: false,
      contentSecurityPolicy: { useDefaults: true, directives: {
        defaultSrc: ["'self'"],
        frameAncestors: ["'self'", 'http://localhost:*', 'http://[::1]:*'],
      } }
    });
  </input>
  <expected-violations>1</expected-violations>
  <expected-message>http://localhost:*</expected-message>
</test-case>

<test-case id="helmet-any-page-through-a-variable" should-fail="true">
  <description>A whole scheme admits every page</description>
  <input>
    [ui/server.js]
    import { startScenarioServer } from '@vrooli/api-base/server';
    import helmet from 'helmet';
    const framers = ["'self'", 'http:'];
    const directives = {};
    directives.frameAncestors = framers;
    const security = helmet({ frameguard: false, contentSecurityPolicy: { directives } });
  </input>
  <expected-violations>1</expected-violations>
  <expected-message>http:</expected-message>
</test-case>

<test-case id="helmet-own-list-on-the-page-server" should-fail="true">
  <description>A list beside the shared page server replaces its rule and shuts Portal out</description>
  <input>
    [ui/server.js]
    import { startScenarioServer } from '@vrooli/api-base/server';
    import helmet from 'helmet';
    const security = helmet({
      frameguard: false,
      contentSecurityPolicy: { useDefaults: true, directives: {
        defaultSrc: ["'self'"],
        frameAncestors: ["'self'", 'https://partner.example'],
      } }
    });
  </input>
  <expected-violations>1</expected-violations>
  <expected-message>framedBy</expected-message>
</test-case>

<test-case id="helmet-no-rule-on-another-server" should-fail="true">
  <description>Without the shared page server, switching the rule off leaves none</description>
  <input>
    [ui/server.js]
    import express from 'express';
    import helmet from 'helmet';
    const security = helmet({
      frameguard: false,
      contentSecurityPolicy: { useDefaults: true, directives: {
        defaultSrc: ["'self'"],
        frameAncestors: null,
      } }
    });
  </input>
  <expected-violations>1</expected-violations>
  <expected-message>exact</expected-message>
</test-case>
*/

package checks

import (
	"path/filepath"
	"regexp"
	"strings"

	"ui-health/internal/uiinterop"
)

func init() {
	uiinterop.Register("interop_helmet_frame_ancestors", checkHelmetFrameAncestors)
}

const (
	sharedPageServer = "@vrooli/api-base/server"
	jsArray          = `\[(?:"[^"]*"|'[^']*'|[^\]"'])*\]`
)

var (
	frameAncestorsValue = regexp.MustCompile(`\bframeAncestors["']?\s*[:=]\s*(` + jsArray + `|[^\s,;}]+)`)
	jsArrayDeclaration  = regexp.MustCompile(`\b(?:const|let|var)\s+([\w$]+)\s*=\s*(` + jsArray + `)`)
	jsString            = regexp.MustCompile(`"([^"]*)"|'([^']*)'`)
)

func checkHelmetFrameAncestors(ctx uiinterop.CheckContext) uiinterop.RuleResult {
	const ruleID = "interop_helmet_frame_ancestors"

	var violations []uiinterop.Violation
	evaluated := false

	for _, f := range sourceFiles(ctx, "ui") {
		if !isHelmetServerFile(f.RelPath) {
			continue
		}
		if !strings.Contains(f.Content, "helmet") {
			continue
		}
		evaluated = true
		violations = append(violations, evaluateHelmetFile(ruleID, f)...)
	}

	if !evaluated {
		return uiinterop.RuleResult{
			RuleID:     ruleID,
			Skipped:    true,
			SkipReason: "no UI server file using helmet found",
			Message:    "no UI server file using helmet found; skipping",
		}
	}

	if len(violations) > 0 {
		return uiinterop.RuleResult{
			RuleID:     ruleID,
			Passed:     false,
			Message:    "Helmet iframe protection misconfigured",
			Violations: violations,
		}
	}

	return uiinterop.RuleResult{
		RuleID:  ruleID,
		Passed:  true,
		Message: "Helmet admits no undeclared page as a framer",
	}
}

func evaluateHelmetFile(ruleID string, f uiinterop.SourceFile) []uiinterop.Violation {
	code := withoutJSComments(f.Content)
	var violations []uiinterop.Violation
	report := func(needle, msg string) {
		violations = append(violations, helmetViolation(ruleID, f.RelPath, lineOf(code, needle), msg))
	}

	if !strings.Contains(code, "frameguard: false") {
		report("helmet", "Helmet must disable frameguard (frameguard: false): its X-Frame-Options header keeps the page server from adding the frame rule")
	}

	shared := strings.Contains(code, sharedPageServer)
	values := frameAncestorValues(code)
	var broad []string
	switchedOff, refusesAll := false, len(values) > 0
	for _, value := range values {
		sources := jsStrings(value)
		switchedOff = switchedOff || value == "null"
		refusesAll = refusesAll && len(sources) == 1 && sources[0] == "'none'"
		for _, source := range sources {
			if strings.Contains(source, "*") || strings.HasSuffix(source, ":") {
				broad = append(broad, source)
			}
		}
	}

	switch {
	case len(broad) > 0:
		report("frameAncestors", "frameAncestors lets pages nobody declared frame this scenario: "+strings.Join(broad, ", "))
	case refusesAll:
	case shared && (len(values) != 1 || !switchedOff):
		report("frameAncestors", "Set frameAncestors: null, so the page server admits this scenario, Portal and the framers named in framedBy; a rule from Helmet replaces that and shuts Portal out")
	case !shared && (len(values) == 0 || switchedOff):
		report("contentSecurityPolicy", "Without "+sharedPageServer+" nothing else states who may frame this page: list exact origins in frameAncestors")
	}
	return violations
}

// frameAncestorValues returns what the code assigns to frameAncestors, with a
// variable replaced by the array it was declared as.
func frameAncestorValues(code string) []string {
	arrays := make(map[string]string)
	for _, m := range jsArrayDeclaration.FindAllStringSubmatch(code, -1) {
		arrays[m[1]] = m[2]
	}
	var values []string
	for _, m := range frameAncestorsValue.FindAllStringSubmatch(code, -1) {
		if array, ok := arrays[m[1]]; ok {
			values = append(values, array)
			continue
		}
		values = append(values, m[1])
	}
	return values
}

func jsStrings(value string) []string {
	var out []string
	for _, m := range jsString.FindAllStringSubmatch(value, -1) {
		out = append(out, m[1]+m[2])
	}
	return out
}

// withoutJSComments blanks comments and keeps the line numbers.
func withoutJSComments(content string) string {
	lines := strings.Split(content, "\n")
	inBlock := false
	for i, line := range lines {
		if inBlock {
			_, rest, closed := strings.Cut(line, "*/")
			if !closed {
				lines[i] = ""
				continue
			}
			line, inBlock = rest, false
		}
		code := stripInlineJSComments(line)
		if after, ok := strings.CutPrefix(line[len(code):], "/*"); ok && !strings.Contains(after, "*/") {
			inBlock = true
		}
		lines[i] = code
	}
	return strings.Join(lines, "\n")
}

func helmetViolation(ruleID, filePath string, line int, msg string) uiinterop.Violation {
	if line <= 0 {
		line = 1
	}
	return uiinterop.Violation{
		RuleID:         ruleID,
		Severity:       "high",
		Title:          "Helmet iframe protection misconfigured",
		Description:    msg,
		FilePath:       filePath,
		Line:           line,
		Recommendation: "Set frameguard: false and frameAncestors: null in Helmet, and declare framers by scenario name in startScenarioServer's framedBy (packages/api-base/SECURITY.md#framing)",
	}
}

// isHelmetServerFile reports whether a relative path is a UI server-style file
// worth evaluating for Helmet configuration.
func isHelmetServerFile(relPath string) bool {
	base := strings.ToLower(filepath.Base(relPath))
	switch filepath.Ext(base) {
	case ".js", ".ts", ".mjs", ".cjs", ".jsx", ".tsx":
	default:
		return false
	}
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if strings.Contains(name, "server") || strings.Contains(name, "proxy") {
		return true
	}
	switch name {
	case "app", "index", "main", "dev":
		return true
	}
	return false
}
