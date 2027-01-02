package preview

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

//go:embed testdata/fixture-checks-cases.js
var fixtureChecksCasesJavaScript string

// The page chrome the harness applies around a specimen. The cases rely on
// the specimen gradient to prove harness layers never decide a contrast.
const fixtureChecksPageCSS = `
:root { --text-body-size: 14px; --text-body-line: 22px; --text-body: 400 var(--text-body-size) / var(--text-body-line) sans-serif; }
html, body { margin: 0; background: #fff; color: #111; font: 14px 'DejaVu Sans', sans-serif; }
.rcl-preview-specimen { padding: 24px; background: radial-gradient(circle at 50% 0%, rgba(0,0,255,.1), transparent 42%), linear-gradient(135deg, rgba(0,0,0,.05), transparent 58%), #fff; }
.rcl-preview-well { padding: 24px; background: rgba(240,240,240,.88); }
.rcl-preview-well__content { display: grid; place-items: center; }
#rcl-layer-root { position: relative; }
`

// headlessChrome finds the browser the headless runners use. CI hosts without
// one skip rather than pass: this is a real-layout test and has no fake.
func headlessChrome(t *testing.T) string {
	t.Helper()
	if explicit := os.Getenv("RCL_CHROME"); explicit != "" {
		return explicit
	}
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	t.Skip("no headless Chrome on PATH (set RCL_CHROME to run the fixture-checks browser cases)")
	return ""
}

// A script error would otherwise surface as an empty result.
const fixtureChecksErrorCapture = `
const out = () => document.getElementById("out");
window.addEventListener("error", (event) => { out().textContent = "SCRIPT ERROR: " + event.message; });
window.addEventListener("unhandledrejection", (event) => { out().textContent = "SCRIPT REJECTION: " + event.reason; });`

var fixtureChecksOutput = regexp.MustCompile(`(?s)<pre id="out"[^>]*>(.*?)</pre>`)

// chromeDOM loads a local page in headless Chrome and returns the serialized
// DOM once its scripts have settled (virtual time, so timers cost nothing).
func chromeDOM(t *testing.T, chrome, dir, page string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(chrome, "--headless=new", "--no-sandbox", "--disable-gpu", "--hide-scrollbars",
		"--user-data-dir="+filepath.Join(dir, "profile-"+filepath.Base(page)),
		"--virtual-time-budget=20000", "--dump-dom", "file://"+page)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	require.NoError(t, cmd.Start())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		require.NoError(t, err, stderr.String())
	case <-time.After(90 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("chrome did not finish: %s", stderr.String())
	}
	return stdout.String()
}

// TestFixtureChecksMeasureARealBrowserLayout runs measureStage and
// buildFixtureChecks against reproduced fixtures in real Chrome. A jsdom test
// cannot see layout, and every false fail here blocks a publish.
func TestFixtureChecksMeasureARealBrowserLayout(t *testing.T) {
	chrome := headlessChrome(t)
	dir := t.TempDir()
	page := filepath.Join(dir, "cases.html")
	frame := "<style>" + fixtureChecksPageCSS + "</style><div id=\"root\"></div>"
	source := "<!doctype html><html><head><meta charset=\"utf-8\"></head><body>" +
		"<iframe id=\"frame\" style=\"width:1280px;height:900px;border:0\" srcdoc=\"" + html.EscapeString(frame) + "\"></iframe>" +
		"<pre id=\"out\"></pre><script>" + fixtureChecksErrorCapture + "</script><script type=\"module\">\n" +
		fixtureChecksJavaScript + "\n" + fixtureChecksCasesJavaScript + "\n</script></body></html>"
	require.NoError(t, os.WriteFile(page, []byte(source), 0o644))

	dom := chromeDOM(t, chrome, dir, page)

	match := fixtureChecksOutput.FindStringSubmatch(dom)
	require.NotNil(t, match, "the cases page produced no result; the module script probably failed to run:\n%s", dom)
	require.True(t, strings.HasPrefix(html.UnescapeString(match[1]), "["), "%s", html.UnescapeString(match[1]))
	var results []struct {
		Name         string                       `json:"name"`
		Failures     []string                     `json:"failures"`
		Payload      int                          `json:"payload"`
		Schema       string                       `json:"schema"`
		Reading      string                       `json:"reading"`
		Calibrations map[string]map[string]string `json:"calibrations"`
	}
	require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(match[1])), &results), match[1])
	require.GreaterOrEqual(t, len(results), 40, "every declared case must report")

	for _, result := range results {
		if result.Schema != "" {
			require.Equal(t, "rcl-fixture-checks/v2", result.Schema, result.Name)
			require.NotEmpty(t, result.Reading, result.Name)
		}
		if len(result.Failures) > 0 {
			t.Errorf("%s:\n  %s", result.Name, strings.Join(result.Failures, "\n  "))
		}
		// The persisted payload stays small enough to store beside every story.
		require.LessOrEqual(t, result.Payload, 1600, result.Name)
	}
	var calibrationSummary *struct {
		Name         string                       `json:"name"`
		Calibrations map[string]map[string]string `json:"calibrations"`
	}
	for index := range results {
		if results[index].Name == "calibration summary" {
			calibrationSummary = &struct {
				Name         string                       `json:"name"`
				Calibrations map[string]map[string]string `json:"calibrations"`
			}{Name: results[index].Name, Calibrations: results[index].Calibrations}
			break
		}
	}
	require.NotNil(t, calibrationSummary, "all registry calibration pairs must execute in the browser")
	expected := readFixtureCalibrationVerdicts(t)
	require.Equal(t, expected, calibrationSummary.Calibrations, "browser outcomes must match the registry calibration records")
}

func readFixtureCalibrationVerdicts(t *testing.T) map[string]map[string]string {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	require.True(t, ok, "locate browser test source")
	calibrationDir := filepath.Join(filepath.Dir(source), "..", "..", "..", "..", "..", "packages", "design-floors", "catalog", "calibration")
	expected := make(map[string]map[string]string, 10)
	for _, rule := range []string{"render", "size", "touch", "contrast", "clip", "contain", "words", "context", "alias", "mono-label-costume"} {
		data, err := os.ReadFile(filepath.Join(calibrationDir, rule+".json"))
		require.NoError(t, err, "load %s calibration", rule)
		var calibration struct {
			Rule   string `json:"rule"`
			Broken struct {
				Expected string `json:"expected"`
			} `json:"broken"`
			Clean struct {
				Expected string `json:"expected"`
			} `json:"clean"`
		}
		require.NoError(t, json.Unmarshal(data, &calibration), rule)
		require.Equal(t, rule, calibration.Rule)
		expected[rule] = map[string]string{"broken": calibration.Broken.Expected, "clean": calibration.Clean.Expected}
	}
	return expected
}
