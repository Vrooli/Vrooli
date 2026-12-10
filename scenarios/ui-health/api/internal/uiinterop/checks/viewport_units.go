/*
Rule: Viewport-Relative Sizing
ID: interop_h_screen
Description: Flag viewport-relative full-size utilities (Tailwind h-screen /
  w-screen / min-h-screen / min-w-screen and raw 100vh / 100vw) in UI source.
  Inside the Vrooli host iframe, viewport units resolve against the top-level
  window rather than the frame, so a "full screen" element overflows or
  mis-sizes. Use container-relative sizing (h-full / 100%) instead.
Why: When the scenario UI is embedded, vh/vw refer to the outer viewport, not
  the iframe's content box. An h-screen root makes the app taller than its
  frame, producing double scrollbars or clipped content. h-full (100% of the
  parent) sizes correctly in both standalone and embedded contexts — EXCEPT for
  the full-viewport app-shell ROOT, where even height:100% chains to the large
  iOS viewport on first paint (see standard_shell_measured_height). The shell
  root must instead derive its height from a JS-measured viewport variable; this
  check's "use 100%" advice applies only to inner/non-root elements filling an
  already-measured parent.
Category: interop
Severity: medium
Slot: [D]
SlotFile: ui/src
TechStack: React
Recommendation: For inner elements, replace h-screen with h-full (and
  min-h-screen with min-h-full, w-screen with w-full) and raw 100vh/100vw with
  100%. For the full-viewport app-shell root, do NOT use 100%/h-full — size it
  from a JS-measured viewport variable (height: var(--app-height, 100dvh)) per
  standard_shell_measured_height.
Standard: ui-health-v1

GoodExample:
    <div className="h-full w-full">...</div>

BadExample:
    <div className="h-screen w-screen">...</div>

<test-case id="viewport-units-none" should-fail="false">
  <description>Container-relative sizing</description>
  <input>
    [ui/src/App.tsx]
    export function App() { return <div className="h-full w-full">app</div>; }
  </input>
</test-case>

<test-case id="viewport-units-h-screen" should-fail="true">
  <description>Component uses h-screen</description>
  <input>
    [ui/src/App.tsx]
    export function App() { return <div className="h-screen w-full">app</div>; }
  </input>
  <expected-violations>1</expected-violations>
  <expected-message>h-screen</expected-message>
</test-case>

<test-case id="viewport-units-responsive-image-sizes" should-fail="false">
  <description>A responsive image's sizes hint is not a layout dimension</description>
  <input>
    [ui/src/Media.tsx]
    export function Media() { return <img sizes="(max-width: 767px) 100vw, 50vw" srcSet="small.webp 480w, large.webp 1280w" />; }
  </input>
</test-case>

<test-case id="viewport-units-inline-style" should-fail="true">
  <description>Viewport units in an inline style still affect layout</description>
  <input>
    [ui/src/Media.tsx]
    export function Media() { return <img style={{ width: "100vw" }} />; }
  </input>
  <expected-violations>1</expected-violations>
  <expected-message>100vw</expected-message>
</test-case>
*/

package checks

import (
	"path/filepath"
	"strings"

	"ui-health/internal/uiinterop"
)

func init() {
	uiinterop.Register("interop_h_screen", checkViewportUnits)
}

// viewportTokens are the substrings that indicate viewport-relative full
// sizing. h-screen / w-screen also match the min-h-screen / min-w-screen
// variants (substring), so listing the base tokens avoids double-counting.
var viewportTokens = []string{"h-screen", "w-screen", "100vh", "100vw"}

func checkViewportUnits(ctx uiinterop.CheckContext) uiinterop.RuleResult {
	const ruleID = "interop_h_screen"

	files := sourceFiles(ctx, "ui/src")
	if len(files) == 0 {
		return uiinterop.RuleResult{
			RuleID:     ruleID,
			Skipped:    true,
			SkipReason: "no ui/src directory found",
			Message:    "no ui/src directory found; skipping",
		}
	}

	var violations []uiinterop.Violation
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.RelPath))
		if ext != ".tsx" && ext != ".jsx" && ext != ".css" {
			continue
		}
		for _, tok := range viewportTokens {
			index := firstViewportLayoutUse(f.Content, tok)
			if index < 0 {
				continue
			}
			violations = append(violations, uiinterop.Violation{
				RuleID:         ruleID,
				Severity:       "medium",
				Title:          "Viewport-relative sizing breaks iframe embedding",
				Description:    f.RelPath + " uses " + tok + " viewport units resolve against the outer window inside the host frame; use container-relative sizing",
				FilePath:       f.RelPath,
				Line:           strings.Count(f.Content[:index], "\n") + 1,
				Recommendation: "Replace " + tok + " with the container-relative equivalent (h-screen→h-full, w-screen→w-full, 100vh/100vw→100%)",
			})
		}
	}

	if len(violations) > 0 {
		return uiinterop.RuleResult{
			RuleID:     ruleID,
			Passed:     false,
			Message:    "viewport-relative full-size utilities found",
			Violations: violations,
		}
	}

	return uiinterop.RuleResult{
		RuleID:  ruleID,
		Passed:  true,
		Message: "no viewport-relative full-size utilities found",
	}
}

func firstViewportLayoutUse(content, token string) int {
	for offset := 0; offset < len(content); {
		relative := strings.Index(content[offset:], token)
		if relative < 0 {
			return -1
		}
		index := offset + relative
		if token != "100vw" || !insideResponsiveImageSizes(content, index) {
			return index
		}
		offset = index + len(token)
	}
	return -1
}

func insideResponsiveImageSizes(content string, index int) bool {
	if index <= 0 || index > len(content) {
		return false
	}
	open := strings.LastIndex(content[:index], "<")
	close := strings.LastIndex(content[:index], ">")
	if open < 0 || open < close {
		return false
	}
	tag := content[open:index]
	nameEnd := strings.IndexAny(tag[1:], " \t\r\n/>")
	if nameEnd < 0 {
		return false
	}
	name := tag[1 : nameEnd+1]
	if name != "img" && name != "source" {
		return false
	}
	sizes := strings.LastIndex(tag, "sizes")
	if sizes < 0 {
		return false
	}
	attributeTail := strings.TrimSpace(tag[sizes+len("sizes"):])
	return strings.HasPrefix(attributeTail, "=")
}
