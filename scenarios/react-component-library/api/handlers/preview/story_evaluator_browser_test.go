package preview

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"react-component-library/handlers/preview/assets"
)

// runStory waits for the story's mount before it reads anything. A subject that
// renders into the host's layer root (a dialog, a bottom sheet, a popover)
// leaves the sheet itself childless, and the wait for "a first child" used to
// run its whole two seconds for every such story, in the page and in each frame
// that reads it at a width. These cases run the real evaluator in Chrome and
// time the wait.
func TestRunStoryDoesNotWaitOutAMountThatRendersIntoTheLayerRoot(t *testing.T) {
	chrome := headlessChrome(t)
	cases := []struct {
		name     string
		body     string
		fastest  bool // the mount is seen at once
		settles  int
		minimumS int // seconds the wait must have lasted when the mount is never seen
	}{
		{name: "subject in the sheet", body: `<div data-preview-sheet><button>Go</button></div><div id="rcl-layer-root"></div>`, fastest: true, settles: 0},
		{name: "subject in the layer root", body: `<div data-preview-sheet></div><div id="rcl-layer-root"><div role="dialog">Hi</div></div>`, fastest: true, settles: 1},
		{name: "layer root holds only its own marker", body: `<div data-preview-sheet></div><div id="rcl-layer-root"><span data-preview-readiness-marker></span></div>`, minimumS: 2},
		{name: "nothing rendered at all", body: `<div data-preview-sheet></div><div id="rcl-layer-root"></div>`, minimumS: 2},
		{name: "no sheet yet", body: `<div id="rcl-layer-root"><div role="dialog">Hi</div></div>`, minimumS: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			page := filepath.Join(dir, "story.html")
			source := `<!doctype html><html><body>` + tc.body + `<pre id="out"></pre><script type="module">` + assets.Must("story-evaluator.js") + `
let settles = 0;
const started = Date.now();
await runStory({ name: "s", expect: [], interactions: [], role: "boundary" }, { document, window }, { browser: true, queries: {}, measure: () => ({ paintedNodes: 1 }), settle: async () => { settles += 1; } });
document.getElementById("out").textContent = JSON.stringify({ ms: Date.now() - started, settles });
</script></body></html>`
			require.NoError(t, os.WriteFile(page, []byte(source), 0o644))
			match := fixtureChecksOutput.FindStringSubmatch(chromeDOM(t, chrome, dir, page))
			require.NotNil(t, match, "the page reported nothing")
			var read struct{ MS, Settles int }
			require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(match[1])), &read))
			if tc.fastest {
				require.Less(t, read.MS, 500, "a mount that is there is not waited for")
				require.Equal(t, tc.settles, read.Settles, "the entrance is waited out only for a subject in the layer root")
			} else {
				require.GreaterOrEqual(t, read.MS, tc.minimumS*1000, "a mount that never appears is still bounded by the old wait, not skipped")
				require.Zero(t, read.Settles)
			}
		})
	}
}
