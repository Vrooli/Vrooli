package preview

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"react-component-library/handlers/preview/assets"
)

// sheetFrame is one specimen iframe as the story sheet reads it: the harness
// surface inside it, in the state and status the harness reports.
func sheetFrame(id, state, status string) string {
	surface := ""
	if state != "" {
		surface = fmt.Sprintf(`<div data-experience-surface="component-harness" data-experience-state="%s" data-rcl-story-status="%s"></div>`, state, status)
	}
	return fmt.Sprintf(`<article data-story-id="%s"><div data-story-viewport><iframe srcdoc="%s"></iframe></div></article>`, id, html.EscapeString(surface))
}

var sheetOutput = regexp.MustCompile(`(?s)<pre id="probe">(.*?)</pre>`)

// TestStorySheetBecomesReadyOnceEverySpecimenHasRunWhateverItsVerdict runs the
// real story-sheet.js over stub specimens: a failing story must flip readiness
// (so BAS captures it with its evidence) and name itself in the result; a
// specimen that has not finished, or never mounted, must not.
func TestStorySheetBecomesReadyOnceEverySpecimenHasRunWhateverItsVerdict(t *testing.T) {
	chrome := headlessChrome(t)
	cases := []struct {
		name       string
		frames     []string
		ready      bool
		status     string
		resultJSON string
	}{
		{name: "all passed", frames: []string{sheetFrame("a", "ready", "passed"), sheetFrame("b", "ready", "passed")}, ready: true, status: "passed", resultJSON: `"passed":true,"failures":[],"stories":2`},
		{name: "one failed story", frames: []string{sheetFrame("a", "ready", "passed"), sheetFrame("b", "ready", "failed")}, ready: true, status: "failed", resultJSON: `"passed":false,"failures":["story b failed"],"stories":2`},
		{name: "one story could not mount", frames: []string{sheetFrame("a", "ready", "passed"), sheetFrame("c", "error", "failed")}, ready: true, status: "failed", resultJSON: `"failures":["story c failed"]`},
		{name: "one specimen still loading", frames: []string{sheetFrame("a", "ready", "failed"), sheetFrame("d", "", "")}, ready: false, status: "pending"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			page := filepath.Join(dir, "sheet.html")
			source := `<!doctype html><html><body><div data-preview-sheet><p data-story-sheet-summary></p><pre id="rcl-story-result" hidden></pre>` +
				strings.Join(tc.frames, "") + `</div><pre id="probe"></pre><script>` + assets.Must("story-sheet.js") + `</script>` +
				`<script>setTimeout(function () { var marker = document.querySelector("[data-preview-readiness-marker]"); document.getElementById("probe").textContent = JSON.stringify({ ready: marker.dataset.previewReady === "true", status: marker.dataset.rclStoryStatus, result: document.getElementById("rcl-story-result").textContent }); }, 1500);</script></body></html>`
			require.NoError(t, os.WriteFile(page, []byte(source), 0o644))
			match := sheetOutput.FindStringSubmatch(chromeDOM(t, chrome, dir, page))
			require.NotNil(t, match)
			probe := html.UnescapeString(match[1])
			require.Contains(t, probe, fmt.Sprintf(`"ready":%t`, tc.ready), probe)
			require.Contains(t, probe, `"status":"`+tc.status+`"`, probe)
			if tc.resultJSON != "" {
				require.Contains(t, strings.ReplaceAll(probe, `\"`, `"`), tc.resultJSON, probe)
			}
		})
	}
}

func TestHarnessMarksACompletedStoryReadyWhateverItsVerdict(t *testing.T) {
	// The harness needs a bundled component to run, so its readiness rule is
	// pinned by source; the sheet above is the executable proof of the same rule.
	require.Contains(t, harnessJavaScript, `status === "passed" || status === "failed"`)
	require.NotContains(t, harnessJavaScript, `state === "ready" && status === "passed"`)
}

// BAS captures a page only once its document has stopped changing, and gives up
// waiting after ten seconds. A sheet that rewrote the same text and attributes
// on every tick never stopped changing, so every review sheet cost its capture
// the full ten seconds, six times what a story costs. The sheet must be quiet
// both while a specimen is still running and once every one has run.
func TestStorySheetDoesNotChangeTheDocumentWhenNothingChanged(t *testing.T) {
	chrome := headlessChrome(t)
	script := assets.Must("story-sheet.js")
	// The same sheet as it was: writing unconditionally and looking forever. The observer must see it.
	unconditional := strings.NewReplacer(
		"if (element.dataset[name] !== value) element.dataset[name] = value;", "element.dataset[name] = value;",
		"if (element.textContent !== text) element.textContent = text;", "element.textContent = text;",
		"clearInterval(timer);\n      timer = 0;", "",
	).Replace(script)
	require.Equal(t, 3, strings.Count(script, "if (element.dataset[name] !== value)")+strings.Count(script, "if (element.textContent !== text)")+strings.Count(script, "clearInterval(timer);\n      timer = 0;"), "the sheet guards its writes and stops looking once every specimen has run")
	cases := []struct {
		name   string
		script string
		frames []string
		quiet  bool
	}{
		{"every specimen has run", script, []string{sheetFrame("a", "ready", "passed"), sheetFrame("b", "ready", "failed")}, true},
		{"a specimen is still running", script, []string{sheetFrame("a", "ready", "passed"), sheetFrame("d", "", "")}, true},
		{"every specimen has run, written unconditionally", unconditional, []string{sheetFrame("a", "ready", "passed")}, false},
		{"a specimen is still running, written unconditionally", unconditional, []string{sheetFrame("d", "", "")}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			page := filepath.Join(dir, "sheet.html")
			source := `<!doctype html><html><body><div data-preview-sheet><p data-story-sheet-summary></p><pre id="rcl-story-result" hidden></pre>` +
				strings.Join(tc.frames, "") + `</div><pre id="probe"></pre><script>` + tc.script + `</script>` +
				`<script>var records = 0; setTimeout(function () {
  new MutationObserver(function (list) { records += list.length; }).observe(document.querySelector("[data-preview-sheet]"), { subtree: true, childList: true, attributes: true, characterData: true });
  setTimeout(function () { document.getElementById("probe").textContent = JSON.stringify({ records: records }); }, 2000);
}, 1000);</script></body></html>`
			require.NoError(t, os.WriteFile(page, []byte(source), 0o644))
			match := sheetOutput.FindStringSubmatch(chromeDOM(t, chrome, dir, page))
			require.NotNil(t, match)
			probe := html.UnescapeString(match[1])
			if tc.quiet {
				require.Contains(t, probe, `"records":0`, "the sheet must not touch the document while nothing changes: %s", probe)
			} else {
				require.NotContains(t, probe, `"records":0`, "the check must see the churn it is there to prevent: %s", probe)
			}
		})
	}
}
