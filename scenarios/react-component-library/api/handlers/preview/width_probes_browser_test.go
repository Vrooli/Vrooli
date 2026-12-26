package preview

import (
	_ "embed"
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

//go:embed testdata/width-probes-frame.js
var widthProbesFrameJavaScript string

//go:embed testdata/width-probes-host.js
var widthProbesHostJavaScript string

type widthProbeReading struct {
	Reading      string            `json:"reading"`
	Width        int               `json:"width"`
	Environment  FixtureEnv        `json:"environment"`
	SubjectWidth int               `json:"subjectWidth"`
	Checks       map[string]string `json:"checks"`
	CheckIDs     []string          `json:"checkIds"`
}

type widthProbeCase struct {
	Name       string              `json:"name"`
	ProbeCalls int                 `json:"probeCalls"`
	FramesLeft int                 `json:"framesLeft"`
	Readings   []widthProbeReading `json:"readings"`
}

type widthProbeRun struct {
	Viewport int              `json:"viewport"`
	Results  []widthProbeCase `json:"results"`
	Early    struct {
		FramesAfterStart  int      `json:"framesAfterStart"`
		FramesAfterCancel int      `json:"framesAfterCancel"`
		FramesLeft        int      `json:"framesLeft"`
		AfterCancel       []string `json:"afterCancel"`
		Collected         []struct {
			Width   int    `json:"width"`
			Contain string `json:"contain"`
		} `json:"collected"`
	} `json:"early"`
}

// TestWidthReadingsAreTakenInRealViewportsOfTheRequestedWidths runs
// readAtWidths against probe frames in real Chrome: the host asks for each
// width, the hidden frame is a real viewport of that width (so a component's
// own media query decides), and the frames are gone when the readings return.
func TestWidthReadingsAreTakenInRealViewportsOfTheRequestedWidths(t *testing.T) {
	chrome := headlessChrome(t)
	dir := t.TempDir()
	module := func(body string) string {
		return "<!doctype html><html><head><meta charset=\"utf-8\"><style>" + fixtureChecksPageCSS + "</style></head><body><div id=\"root\"></div>" +
			"<script type=\"module\">\n" + fixtureChecksJavaScript + "\n" + body + "\n</script></body></html>"
	}
	frameSource, err := json.Marshal(module(widthProbesFrameJavaScript))
	require.NoError(t, err)
	hostSource := "<!doctype html><html><head><meta charset=\"utf-8\"></head><body><div id=\"root\"></div><script>window.FRAME_SOURCE = " +
		strings.ReplaceAll(string(frameSource), "</", "<\\/") + ";</script><script type=\"module\">\n" + fixtureChecksJavaScript + "\n" + widthProbesHostJavaScript + "\n</script></body></html>"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "host.html"), []byte(hostSource), 0o644))
	// Two hosts: a desktop-wide one, and one narrower than the widths asked for.
	page := filepath.Join(dir, "page.html")
	source := "<!doctype html><html><head><meta charset=\"utf-8\"></head><body>" +
		"<iframe src=\"host.html\" style=\"width:1280px;height:900px;border:0\"></iframe>" +
		"<iframe src=\"host.html\" style=\"width:300px;height:900px;border:0\"></iframe>" +
		"<pre id=\"out\"></pre><script>" + fixtureChecksErrorCapture + "\n" +
		"const runs = []; window.addEventListener('message', (event) => { if (event.data && event.data.type === 'width-probes-done') { runs.push(event.data); if (runs.length === 2) out().textContent = JSON.stringify(runs); } });" +
		"</script></body></html>"
	require.NoError(t, os.WriteFile(page, []byte(source), 0o644))

	match := fixtureChecksOutput.FindStringSubmatch(chromeDOM(t, chrome, dir, page))
	require.NotNil(t, match, "the page produced no result; a script probably failed to run")
	var runs []widthProbeRun
	require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(match[1])), &runs), match[1])
	require.Len(t, runs, 2)
	byViewport := map[int]map[string]widthProbeCase{}
	for _, run := range runs {
		byViewport[run.Viewport] = map[string]widthProbeCase{}
		for _, result := range run.Results {
			byViewport[run.Viewport][result.Name] = result
			require.Zero(t, result.FramesLeft, "probe frames are removed before the readings return: %s", result.Name)
			require.Len(t, result.Readings, 2, "only 320 and 390 are valid asked widths, once each: %s", result.Name)
			for _, reading := range result.Readings {
				require.Equal(t, "width", reading.Reading, "a viewport reading states its kind")
				require.Equal(t, []string{"clip", "contain"}, reading.CheckIDs, "a width reading answers only the width-dependent checks")
				require.Equal(t, reading.Width, reading.Environment.Width, "the reading states the width it was taken at")
			}
		}
	}
	for _, run := range runs {
		// Frames opened first and collected last exist at once, read as the frames of readAtWidths do,
		// and a visit that never mounts takes them back (its readings are unmeasured, never passed).
		require.Equal(t, 2, run.Early.FramesAfterStart, "the frames open when the visit starts")
		require.Zero(t, run.Early.FramesAfterCancel, "a cancelled visit closes its frames")
		require.Zero(t, run.Early.FramesLeft)
		require.Len(t, run.Early.Collected, 2)
		require.Equal(t, 320, run.Early.Collected[0].Width)
		require.Equal(t, "fail", run.Early.Collected[0].Contain)
		require.Equal(t, "pass", run.Early.Collected[1].Contain)
		require.Equal(t, []string{"unmeasured:width-probe-timeout,unmeasured:width-probe-timeout", "unmeasured:width-probe-timeout,unmeasured:width-probe-timeout"}, run.Early.AfterCancel)
	}
	wide := byViewport[1280]

	// A fixed 360px component is wider than a 320px screen, not than a 390px one.
	spills := wide["spills"]
	require.Equal(t, 2, spills.ProbeCalls)
	require.Equal(t, []int{320, 390}, []int{spills.Readings[0].Width, spills.Readings[1].Width})
	require.Equal(t, "fail", spills.Readings[0].Checks["contain"])
	require.Equal(t, "pass", spills.Readings[1].Checks["contain"])

	// A full-width component whose content does not fit inside it spills at 320 only.
	squeezes := wide["squeezes"]
	require.Equal(t, "fail", squeezes.Readings[0].Checks["contain"])
	require.Equal(t, "pass", squeezes.Readings[1].Checks["contain"])

	// The component's own media query is what answers at the real viewport.
	adapts := wide["adapts"]
	require.Equal(t, "pass", adapts.Readings[0].Checks["contain"])
	require.Equal(t, "pass", adapts.Readings[1].Checks["contain"])
	require.Equal(t, 320, adapts.Readings[0].SubjectWidth, "the subject was laid out at the 320px viewport")

	// Out of flow does not mean unmeasured: a fixed 620px panel is cut off on
	// both phones.
	fixed := wide["fixedPanel"]
	require.Equal(t, "fail", fixed.Readings[0].Checks["contain"])
	require.Equal(t, "fail", fixed.Readings[1].Checks["contain"])

	// Narrower than the width in the natural reading is not assumed to fit: a
	// media query that widens it on a phone is only seen in a frame of that width.
	narrow := wide["narrow"]
	require.Equal(t, 2, narrow.ProbeCalls, "every width is measured, however narrow the natural subject")
	require.Equal(t, "fail", narrow.Readings[0].Checks["contain"])
	require.Equal(t, "pass", narrow.Readings[1].Checks["contain"])

	// A story that never answers is unmeasured, never passed, and cannot stall.
	silent := wide["silent"]
	require.Equal(t, 2, silent.ProbeCalls)
	for _, reading := range silent.Readings {
		require.Equal(t, map[string]string{"clip": "unmeasured:width-probe-timeout", "contain": "unmeasured:width-probe-timeout"}, reading.Checks)
	}

	// The default whole-story deadline must allow valid work longer than the old
	// 8-second bound while retaining real clip and contain measurements.
	slow := wide["slow"]
	require.Equal(t, 2, slow.ProbeCalls)
	for _, reading := range slow.Readings {
		require.Equal(t, map[string]string{"clip": "pass", "contain": "pass"}, reading.Checks)
	}

	// A host narrower than the width is measured the same way.
	require.Equal(t, 2, byViewport[300]["narrow"].ProbeCalls)
}
