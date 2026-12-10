package preview

import (
	_ "embed"
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

//go:embed testdata/environment-bridge-frame.js
var environmentBridgeFrameJavaScript string

//go:embed testdata/environment-bridge-parent.js
var environmentBridgeParentJavaScript string

// TestEnvironmentMessageReachesARealFrameAndRemeasures posts
// rcl-preview-environment to a frame running the embedded bridge in real
// Chrome. The bench changes dir, motion and text size this way instead of
// reloading frames, so the reply and the fresh reading must both state the
// environment now in effect, and the enlarged text must change a verdict.
func TestEnvironmentMessageReachesARealFrameAndRemeasures(t *testing.T) {
	chrome := headlessChrome(t)
	dir := t.TempDir()
	page := filepath.Join(dir, "environment.html")
	label := `<div data-preview-stage="stage"><div style="width:150px;overflow:hidden;white-space:nowrap;background:#fff;color:#000;font-size:1rem">Adoption health</div></div>`
	frame := "<!doctype html><html><head><meta charset=\"utf-8\"><style>" + fixtureChecksPageCSS + "</style></head><body><div id=\"root\">" + label +
		"</div><script type=\"module\">\n" + fixtureChecksJavaScript + "\n" + environmentBridgeFrameJavaScript + "\n</script></body></html>"
	source := "<!doctype html><html><head><meta charset=\"utf-8\"></head><body>" +
		"<iframe id=\"frame\" style=\"width:1280px;height:900px;border:0\" srcdoc=\"" + html.EscapeString(frame) + "\"></iframe>" +
		"<iframe id=\"stranger\" style=\"width:10px;height:10px;border:0\" srcdoc=\"\"></iframe>" +
		"<pre id=\"out\"></pre><script>" + fixtureChecksErrorCapture + "</script><script type=\"module\">\n" +
		environmentBridgeParentJavaScript + "\n</script></body></html>"
	require.NoError(t, os.WriteFile(page, []byte(source), 0o644))

	match := fixtureChecksOutput.FindStringSubmatch(chromeDOM(t, chrome, dir, page))
	require.NotNil(t, match, "the page produced no result; a script probably failed to run")
	var results []struct {
		Name     string            `json:"name"`
		Applied  *FixtureEnv       `json:"applied"`
		Identity map[string]string `json:"identity"`
		Measured *FixtureEnv       `json:"measured"`
		Schema   string            `json:"schema"`
		Reading  string            `json:"reading"`
		Clip     string            `json:"clip"`
		Replies  *int              `json:"replies"`

		ScaledStylesheet string `json:"scaledStylesheet"`
		ThemedToken      string `json:"themedToken"`
		ThemeRemoved     string `json:"themeRemoved"`
		Unscaled         string `json:"unscaled"`
	}
	require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(match[1])), &results), match[1])
	require.Len(t, results, 8, match[1])

	enlarged := &FixtureEnv{Theme: "system", Dir: "rtl", Motion: "reduce", TextScale: 2}
	back := &FixtureEnv{Theme: "system", Dir: "rtl", Motion: "reduce", TextScale: 1}
	for index, want := range []struct {
		env  *FixtureEnv
		clip string
	}{{enlarged, "fail"}, {back, "pass"}, {back, "pass"}} {
		got := results[index]
		require.Equal(t, want.env, got.Applied, got.Name)
		require.Equal(t, want.env, got.Measured, "the fresh reading states the environment it was taken under: %s", got.Name)
		require.Equal(t, "rcl-fixture-checks/v2", got.Schema, got.Name)
		require.Equal(t, "natural", got.Reading, got.Name)
		require.Equal(t, want.clip, got.Clip, got.Name)
		require.Equal(t, map[string]string{"id": "card", "story": "empty", "version": "1.0.0"}, got.Identity, got.Name)
	}
	// Theme tokens and the text scale write the same inline properties, and
	// neither may clobber the other (the scale is 1.5 here).
	theme := results[3]
	require.Equal(t, "21px", theme.ScaledStylesheet, "a stylesheet token is scaled")
	require.Equal(t, "30px", theme.ThemedToken, "a theme's token is scaled in turn, not overwritten by the old base")
	require.Equal(t, "21px", theme.ThemeRemoved, "removing the theme restores the scaled stylesheet value, not nothing")
	require.Equal(t, "14px", results[4].Unscaled, "scale 1 leaves the stylesheet value")
	for _, ignored := range results[5:] {
		require.NotNil(t, ignored.Replies, ignored.Name)
		require.Zero(t, *ignored.Replies, ignored.Name)
	}
}

// FixtureEnv is the environment as the browser reports it.
type FixtureEnv struct {
	Theme     string  `json:"theme"`
	Dir       string  `json:"dir"`
	Motion    string  `json:"motion"`
	TextScale float64 `json:"textScale"`
	Width     int     `json:"width,omitempty"`
}
