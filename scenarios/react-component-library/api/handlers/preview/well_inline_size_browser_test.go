package preview

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The specimen well and the stage it sits in must give what a story mounts a
// definite inline size, so `max-inline-size: 100%` resolves against the width
// the subject really has. When they were sized by their content, a row (or a
// control with `overflow-wrap: break-word`, whose least width is its whole
// longest word) grew its own container, 100% grew with it and bounded nothing,
// and workers reached for `overflow-wrap: anywhere` to make labels fit.

const wellStressWord = "WWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWW" // the stress token

const wellRow = `<div id="subject" style="max-inline-size:100%;display:flex">` +
	`<span style="flex:none;inline-size:150px">one</span><span style="flex:none;inline-size:150px">two</span><span style="flex:none;inline-size:150px">three</span></div>`

const wellButton = `<button id="subject" style="overflow-wrap:break-word;max-inline-size:100%;padding:0 12px">` + wellStressWord + `</button>`

var wellPages = map[string]string{
	"specimen row":    `<div class="rcl-preview-specimen" data-preview-stage="specimen"><section class="rcl-preview-well"><p class="rcl-preview-well__meta">Interactive specimen</p><div class="rcl-preview-well__content" id="content">` + wellRow + `</div></section></div>`,
	"stage row":       `<div class="rcl-preview-stage rcl-preview-stage--pattern" data-preview-stage="stage" id="content">` + wellRow + `</div>`,
	"specimen button": `<div class="rcl-preview-specimen" data-preview-stage="specimen"><section class="rcl-preview-well"><p class="rcl-preview-well__meta">Interactive specimen</p><div class="rcl-preview-well__content" id="content">` + wellButton + `</div></section></div>`,
	"stage button":    `<div class="rcl-preview-stage rcl-preview-stage--pattern" data-preview-stage="stage" id="content">` + wellButton + `</div>`,
}

// wellWidths lays one page out in a 320px screen with the given harness CSS and
// returns the widths of the container and of the subject.
func wellWidths(t *testing.T, chrome, dir, name, css, markup string) (content, subject float64) {
	t.Helper()
	frame := "<style>html,body{margin:0}" + css + "</style>" + markup
	page := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".html")
	source := "<!doctype html><html><body><iframe id=\"frame\" style=\"width:320px;height:600px;border:0\" srcdoc=\"" + html.EscapeString(frame) + "\"></iframe><pre id=\"out\"></pre>" +
		`<script>document.getElementById("frame").addEventListener("load", () => {
  const doc = document.getElementById("frame").contentDocument;
  const width = (selector) => doc.querySelector(selector).getBoundingClientRect().width;
  document.getElementById("out").textContent = JSON.stringify({ content: width("#content"), subject: width("#subject") });
});</script></body></html>`
	require.NoError(t, os.WriteFile(page, []byte(source), 0o644))
	match := fixtureChecksOutput.FindStringSubmatch(chromeDOM(t, chrome, dir, page))
	require.NotNil(t, match, "the page reported nothing")
	var width struct{ Content, Subject float64 }
	require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(match[1])), &width))
	return width.Content, width.Subject
}

func TestSpecimenAndStageGiveTheirContentADefiniteInlineSize(t *testing.T) {
	chrome := headlessChrome(t)
	dir := t.TempDir()
	for name, markup := range wellPages {
		t.Run(name, func(t *testing.T) {
			content, subject := wellWidths(t, chrome, dir, name, harnessCSS, markup)
			require.LessOrEqual(t, content, 320.0, "the container is no wider than the screen, whatever its content asks for")
			require.LessOrEqual(t, subject, content+0.5, "100 percent resolves against the width the subject has, not the width its least content asks for")
		})
	}
}

// The mutation: with the column left to size itself (auto) the same pages grow
// past the screen and 100% bounds nothing, so the pages above are what prove
// the fix, not an accident of the fixtures.
func TestWithoutADefiniteColumnTheContentGrowsItsContainer(t *testing.T) {
	chrome := headlessChrome(t)
	dir := t.TempDir()
	autoColumn := strings.ReplaceAll(harnessCSS, "grid-template-columns: minmax(0, 1fr);", "")
	require.NotEqual(t, autoColumn, harnessCSS, "the harness CSS declares the definite column")
	for name, markup := range wellPages {
		t.Run(name, func(t *testing.T) {
			content, subject := wellWidths(t, chrome, dir, name, autoColumn, markup)
			require.True(t, content > 320.0 || subject > content+0.5, "content %.0f, subject %.0f: the pages must overflow without the fix", content, subject)
		})
	}
}
