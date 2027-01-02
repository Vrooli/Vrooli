package visualhealth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"

	"ui-health/internal/visualhealth/pixel"

	visualpb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
)

func testPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func testSolidPNG(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 80, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 80; x++ {
			img.Set(x, y, color.White)
		}
	}
	return testPNG(t, img)
}

func testGradientPNG(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 80, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 80; x++ {
			v := uint8(x * 255 / 80)
			img.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	return testPNG(t, img)
}

func testTransientFramePNG(t *testing.T) []byte {
	t.Helper()
	base, _, err := image.Decode(bytes.NewReader(testGradientPNG(t)))
	if err != nil {
		t.Fatalf("decode base frame: %v", err)
	}
	bounds := base.Bounds()
	changed := image.NewRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			changed.Set(x, y, base.At(x, y))
		}
	}
	for y := bounds.Min.Y + bounds.Dy()/2; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X + bounds.Dx()/2; x < bounds.Max.X; x++ {
			changed.Set(x, y, color.Black)
		}
	}
	return testPNG(t, changed)
}

func testChromePNG(t *testing.T, top, bottom, left, right color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			v := uint8(60 + (x+y)%120)
			img.Set(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	for y := 0; y < 12; y++ {
		for x := 0; x < 100; x++ {
			img.Set(x, y, top)
		}
	}
	for y := 90; y < 100; y++ {
		for x := 0; x < 100; x++ {
			img.Set(x, y, bottom)
		}
	}
	for y := 0; y < 100; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, left)
		}
		for x := 94; x < 100; x++ {
			img.Set(x, y, right)
		}
	}
	return testPNG(t, img)
}

func TestAnalyzeReportsPixelBlank(t *testing.T) {
	a := NewAnalyzer(pixel.DefaultThresholds())
	resp := a.Analyze(&visualpb.AnalyzeArtifactsRequest{Scenario: "demo", Steps: []*visualpb.VisualStepArtifact{{
		StepId:        "load",
		Url:           "http://demo.local/",
		ScreenshotPng: testSolidPNG(t),
	}}})
	if resp.GetVerdict() != "failed" {
		t.Fatalf("verdict = %q, want failed", resp.GetVerdict())
	}
	if len(resp.GetFindings()) != 1 || resp.GetFindings()[0].GetCode() != "visual_pixel_blank" {
		t.Fatalf("findings = %+v, want visual_pixel_blank", resp.GetFindings())
	}
}

func TestAnalyzeDoesNotTreatMeaningfulLightDOMAsBlank(t *testing.T) {
	a := NewAnalyzer(pixel.DefaultThresholds())
	resp := a.Analyze(&visualpb.AnalyzeArtifactsRequest{Scenario: "demo", Steps: []*visualpb.VisualStepArtifact{{
		StepId:        "light-ui",
		ScreenshotPng: testSolidPNG(t),
		DomHtml:       "<main><h1>Audio Tools</h1><button>Open diagnostics</button></main>",
	}}})
	if resp.GetVerdict() != "passed" {
		t.Fatalf("verdict = %q, want passed; findings=%+v", resp.GetVerdict(), resp.GetFindings())
	}
}

func TestAnalyzeHealthyScreenshotPasses(t *testing.T) {
	a := NewAnalyzer(pixel.DefaultThresholds())
	resp := a.Analyze(&visualpb.AnalyzeArtifactsRequest{Scenario: "demo", Steps: []*visualpb.VisualStepArtifact{{
		StepId:        "load",
		ScreenshotPng: testGradientPNG(t),
		DomHtml:       "<main><h1>Ready</h1></main>",
	}}})
	if resp.GetVerdict() != "passed" {
		t.Fatalf("verdict = %q, want passed; findings=%+v", resp.GetVerdict(), resp.GetFindings())
	}
}

func TestAnalyzeReportsDOMBlank(t *testing.T) {
	a := NewAnalyzer(pixel.DefaultThresholds())
	resp := a.Analyze(&visualpb.AnalyzeArtifactsRequest{Scenario: "demo", Steps: []*visualpb.VisualStepArtifact{{
		StepId:  "step-1",
		DomHtml: "<main><script>hello()</script><style>.x{}</style><div> &nbsp; </div></main>",
	}}})
	if resp.GetVerdict() != "failed" {
		t.Fatalf("verdict = %q, want failed", resp.GetVerdict())
	}
	if len(resp.GetFindings()) != 1 || resp.GetFindings()[0].GetCode() != "visual_dom_blank" {
		t.Fatalf("findings = %+v, want visual_dom_blank", resp.GetFindings())
	}
}

func TestDOMAccessibleTextIsMeaningful(t *testing.T) {
	a := NewAnalyzer(pixel.DefaultThresholds())
	resp := a.Analyze(&visualpb.AnalyzeArtifactsRequest{Scenario: "demo", Steps: []*visualpb.VisualStepArtifact{{
		StepId:  "step-1",
		DomHtml: `<main><button aria-label="Save"></button><img alt="Logo"></main>`,
	}}})
	if resp.GetVerdict() != "passed" {
		t.Fatalf("verdict = %q, want passed; findings=%+v", resp.GetVerdict(), resp.GetFindings())
	}
}

func TestCompareArtifacts(t *testing.T) {
	a := NewAnalyzer(pixel.DefaultThresholds())
	resp := a.Compare(&visualpb.CompareArtifactsRequest{
		Base: []*visualpb.CompareArtifact{
			{Page: "/", Label: "Home", ScreenshotPng: testGradientPNG(t)},
			{Page: "/removed", ScreenshotPng: testGradientPNG(t)},
			{Page: "/missing-pixels", ScreenshotPng: testGradientPNG(t)},
			{Page: "/invalid-pixels", ScreenshotPng: testGradientPNG(t)},
		},
		Current: []*visualpb.CompareArtifact{
			{Page: "/", Label: "Home", ScreenshotPng: testGradientPNG(t)},
			{Page: "/added", ScreenshotPng: testGradientPNG(t)},
			{Page: "/missing-pixels", ScreenshotRef: &visualpb.ArtifactRef{RelPath: "candidate.png"}},
			{Page: "/invalid-pixels", ScreenshotPng: []byte("not an image")},
		},
	})
	byPage := map[string]string{}
	for _, d := range resp.GetDeltas() {
		byPage[d.GetPage()] = d.GetStatus()
	}
	if byPage["/"] != "identical" || byPage["/added"] != "added" || byPage["/removed"] != "removed" {
		t.Fatalf("statuses = %#v", byPage)
	}
	for _, page := range []string{"/missing-pixels", "/invalid-pixels"} {
		if got := byPage[page]; got != "pixels-unavailable" {
			t.Errorf("status for %s = %q, want pixels-unavailable", page, got)
		}
	}
}

func TestAnalyzeReportsBrokenVisualAsset(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId: "assets",
		Network: []*visualpb.NetworkEntry{{
			Url:          "https://example.test/logo.png",
			ResourceType: "image",
			Status:       404,
		}},
	}}})
	assertFindingCodes(t, resp, "visual_broken_asset")
}

func TestAnalyzeReportsStuckLoading(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:  "loading",
		DomHtml: `<main aria-busy="true"><div class="spinner">Loading...</div></main>`,
	}}})
	assertFindingCodes(t, resp, "visual_stuck_loading")
}

func TestAnalyzeReportsBusySurfaceEvenWhenPartialContentExists(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:  "busy-with-content",
		DomHtml: `<main aria-busy="true"><h1>Today</h1><p>Your next task is ready.</p><div role="progressbar">Loading schedule</div></main>`,
	}}})
	assertFindingCodes(t, resp, "visual_stuck_loading")
}

func TestAnalyzeDoesNotTreatLoadedContentMentioningLoadingAsStuck(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:  "loaded-content",
		DomHtml: `<main><h1>Loading dock calendar</h1><p>Ready to review today's confirmed deliveries and assigned staff.</p><script>const message = 'Loading spinner aria-busy="true"'</script></main>`,
	}}})
	if resp.GetVerdict() != "passed" || len(resp.GetFindings()) != 0 {
		t.Fatalf("healthy content verdict=%q findings=%+v", resp.GetVerdict(), resp.GetFindings())
	}
}

func TestAnalyzeDetectsDuplicateApplicationRequestsWithoutAssumingIntent(t *testing.T) {
	cases := []struct {
		name, method, resource string
	}{
		{name: "duplicate read", method: "GET", resource: "fetch"},
		{name: "duplicate write", method: "POST", resource: "xhr"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
				StepId: "requests", Network: []*visualpb.NetworkEntry{
					{Url: "https://planner.test/api/items#first", Method: tc.method, ResourceType: tc.resource},
					{Url: "https://planner.test/api/items#second", Method: tc.method, ResourceType: tc.resource},
				},
			}}})
			if resp.GetVerdict() != "passed" {
				t.Fatalf("duplicate telemetry alone should not fail without request intent; verdict=%q findings=%+v", resp.GetVerdict(), resp.GetFindings())
			}
			if len(resp.GetFindings()) != 1 || resp.GetFindings()[0].GetCode() != "visual_duplicate_request" || resp.GetFindings()[0].GetSeverity() != visualpb.VisualSeverity_VISUAL_SEVERITY_WARNING {
				t.Fatalf("findings = %+v, want surfaced duplicate request warning", resp.GetFindings())
			}
		})
	}
}

func TestAnalyzeDoesNotReportDuplicateStaticAssetsOrDistinctRequests(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId: "healthy", Network: []*visualpb.NetworkEntry{
			{Url: "https://planner.test/assets/logo.svg", Method: "GET", ResourceType: "image"},
			{Url: "https://planner.test/assets/logo.svg", Method: "GET", ResourceType: "image"},
			{Url: "https://planner.test/api/items?cursor=one", Method: "GET", ResourceType: "fetch"},
			{Url: "https://planner.test/api/items?cursor=two", Method: "GET", ResourceType: "fetch"},
		},
	}}})
	if resp.GetVerdict() != "passed" || len(resp.GetFindings()) != 0 {
		t.Fatalf("healthy control verdict=%q findings=%+v", resp.GetVerdict(), resp.GetFindings())
	}
}

func TestAnalyzeDetectsTransientChangeInRepeatedSteadyStateCaptures(t *testing.T) {
	base, transient := testGradientPNG(t), testTransientFramePNG(t)
	label := "steady-state:today-ready"
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{
		{StepId: "stable-before", Label: label, Url: "https://planner.test/today", ScreenshotPng: base},
		{StepId: "transient", Label: label, Url: "https://planner.test/today", ScreenshotPng: transient},
		{StepId: "stable-after", Label: label, Url: "https://planner.test/today", ScreenshotPng: base},
	}})
	if resp.GetVerdict() != "failed" {
		t.Fatalf("verdict = %q, want failed; findings=%+v", resp.GetVerdict(), resp.GetFindings())
	}
	if len(resp.GetFindings()) != 1 || resp.GetFindings()[0].GetCode() != "visual_temporal_flicker" || resp.GetFindings()[0].GetStepId() != "transient" {
		t.Fatalf("findings = %+v, want temporal flicker attributed to middle frame", resp.GetFindings())
	}
}

func TestAnalyzeTemporalFlickerHealthyControls(t *testing.T) {
	base, transient := testGradientPNG(t), testTransientFramePNG(t)
	for _, tc := range []struct {
		name  string
		steps []*visualpb.VisualStepArtifact
	}{
		{
			name: "stable captures",
			steps: []*visualpb.VisualStepArtifact{
				{StepId: "one", Label: "steady-state:today-ready", Url: "https://planner.test/today", ScreenshotPng: base},
				{StepId: "two", Label: "steady-state:today-ready", Url: "https://planner.test/today", ScreenshotPng: base},
				{StepId: "three", Label: "steady-state:today-ready", Url: "https://planner.test/today", ScreenshotPng: base},
			},
		},
		{
			name: "ordinary transitions are not a steady-state assertion",
			steps: []*visualpb.VisualStepArtifact{
				{StepId: "one", Label: "Today ready", Url: "https://planner.test/today", ScreenshotPng: base},
				{StepId: "two", Label: "Today ready", Url: "https://planner.test/today", ScreenshotPng: transient},
				{StepId: "three", Label: "Today ready", Url: "https://planner.test/today", ScreenshotPng: base},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: tc.steps})
			if resp.GetVerdict() != "passed" {
				t.Fatalf("verdict=%q findings=%+v", resp.GetVerdict(), resp.GetFindings())
			}
			if len(resp.GetFindings()) != 0 {
				t.Fatalf("healthy control findings=%+v", resp.GetFindings())
			}
		})
	}
}

func TestAnalyzeReportsViewportOverflow(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId: "layout",
		Viewport: &visualpb.Viewport{
			Width:  360,
			Height: 640,
		},
		LayoutJson: `{"document":{"scrollWidth":460,"scrollHeight":640},"elements":[]}`,
	}}})
	assertFindingCodes(t, resp, "visual_viewport_overflow")
}

func TestAnalyzeReportsOffscreenInteractive(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId: "layout",
		Viewport: &visualpb.Viewport{
			Width:  360,
			Height: 640,
		},
		LayoutJson: `{"document":{"scrollWidth":360,"scrollHeight":640},"elements":[{"selector":"#save","tag":"button","rect":{"x":390,"y":40,"width":80,"height":32}}]}`,
	}}})
	assertFindingCodes(t, resp, "visual_offscreen_interactive")
}

func TestAnalyzeRequiresSameNodeVisibleKeyboardFocusBeforeClearingOffscreenFinding(t *testing.T) {
	const base = `{"viewport":{"width":390,"height":844},"elements":[{"nodeKey":"html > body > a:nth-of-type(1)","nodeIdentity":"doc-1:1","selector":"a.skip-link","tag":"a","rect":{"x":8,"y":-56,"width":117,"height":32}}],"keyboardFocus":%s}`
	cases := []struct {
		name        string
		focus       string
		wantFinding bool
	}{
		{
			name:        "same initially hidden node becomes keyboard visible in viewport",
			focus:       `{"focused":true,"focusVisible":true,"visible":true,"nodeKey":"html > body > a:nth-of-type(1)","nodeIdentity":"doc-1:1","rect":{"x":8,"y":0,"width":117,"height":32}}`,
			wantFinding: false,
		},
		{
			name:        "permanently offscreen control remains an error while another node receives focus",
			focus:       `{"focused":true,"focusVisible":true,"visible":true,"nodeKey":"#different-control","nodeIdentity":"doc-1:2","rect":{"x":8,"y":0,"width":117,"height":32}}`,
			wantFinding: true,
		},
		{
			name:        "no focus evidence",
			focus:       `{}`,
			wantFinding: true,
		},
		{
			name:        "focus is not keyboard visible",
			focus:       `{"focused":true,"focusVisible":false,"visible":true,"nodeKey":"html > body > a:nth-of-type(1)","nodeIdentity":"doc-1:1","rect":{"x":8,"y":0,"width":117,"height":32}}`,
			wantFinding: true,
		},
		{
			name:        "same node remains outside viewport after focus",
			focus:       `{"focused":true,"focusVisible":true,"visible":true,"nodeKey":"html > body > a:nth-of-type(1)","nodeIdentity":"doc-1:1","rect":{"x":8,"y":-56,"width":117,"height":32}}`,
			wantFinding: true,
		},
		{
			name:        "matching selector but replaced DOM node",
			focus:       `{"focused":true,"focusVisible":true,"visible":true,"nodeKey":"html > body > a:nth-of-type(1)","nodeIdentity":"new-document:1","rect":{"x":8,"y":0,"width":117,"height":32}}`,
			wantFinding: true,
		},
		{
			name:        "same node is partially clipped by viewport",
			focus:       `{"focused":true,"focusVisible":true,"visible":true,"nodeKey":"html > body > a:nth-of-type(1)","nodeIdentity":"doc-1:1","rect":{"x":-1,"y":0,"width":117,"height":32}}`,
			wantFinding: true,
		},
		{
			name:        "zero-sized focused element",
			focus:       `{"focused":true,"focusVisible":true,"visible":true,"nodeKey":"html > body > a:nth-of-type(1)","nodeIdentity":"doc-1:1","rect":{"x":8,"y":0,"width":0,"height":0}}`,
			wantFinding: true,
		},
		{
			name:        "invisible focused element",
			focus:       `{"focused":true,"focusVisible":true,"visible":false,"nodeKey":"html > body > a:nth-of-type(1)","nodeIdentity":"doc-1:1","rect":{"x":8,"y":0,"width":117,"height":32}}`,
			wantFinding: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			layout := fmt.Sprintf(base, tc.focus)
			resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
				StepId:     "layout",
				Viewport:   &visualpb.Viewport{Width: 390, Height: 844},
				LayoutJson: layout,
			}}})
			found := false
			for _, finding := range resp.GetFindings() {
				if finding.GetCode() == "visual_offscreen_interactive" {
					found = true
					break
				}
			}
			if found != tc.wantFinding {
				t.Fatalf("offscreen finding = %v, want %v (%+v)", found, tc.wantFinding, resp.GetFindings())
			}
		})
	}
}

func TestAnalyzeRejectsAmbiguousDuplicateFocusIdentity(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:   "layout",
		Viewport: &visualpb.Viewport{Width: 390, Height: 844},
		LayoutJson: `{"viewport":{"width":390,"height":844},"elements":[` +
			`{"nodeKey":"html > body > a:nth-of-type(1)","nodeIdentity":"duplicate","tag":"a","rect":{"x":8,"y":-56,"width":117,"height":32}},` +
			`{"nodeKey":"html > body > a:nth-of-type(2)","nodeIdentity":"duplicate","tag":"a","rect":{"x":8,"y":-56,"width":117,"height":32}}],` +
			`"keyboardFocus":{"focused":true,"focusVisible":true,"visible":true,"nodeKey":"html > body > a:nth-of-type(1)","nodeIdentity":"duplicate","rect":{"x":8,"y":0,"width":117,"height":32}}}`,
	}}})
	count := 0
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_offscreen_interactive" {
			count++
			if finding.GetLocation() != "html > body > a:nth-of-type(1)" && finding.GetLocation() != "html > body > a:nth-of-type(2)" {
				t.Fatalf("offscreen location is not exact enough: %q", finding.GetLocation())
			}
		}
	}
	if count != 2 {
		t.Fatalf("ambiguous focus identity must retain both offscreen findings, got %d: %+v", count, resp.GetFindings())
	}
}

func TestAnalyzeAllowsInteractiveControlsInsideOwnedScrollContainers(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "layout",
		Viewport:   &visualpb.Viewport{Width: 360, Height: 640},
		LayoutJson: `{"document":{"scrollWidth":360,"scrollHeight":640},"elements":[{"selector":"#later","tag":"button","inScrollContainer":true,"rect":{"x":20,"y":800,"width":80,"height":32}}]}`,
	}}})
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_offscreen_interactive" {
			t.Fatalf("owned scroll content must not be reported as unreachable: %+v", resp.GetFindings())
		}
	}
}

func TestAnalyzeReportsClippedText(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "layout",
		LayoutJson: `{"elements":[{"selector":".title","text":"Important visible label","clientWidth":80,"scrollWidth":160,"clientHeight":24,"scrollHeight":24,"overflowX":"hidden","rect":{"x":0,"y":0,"width":80,"height":24}}]}`,
	}}})
	assertFindingCodes(t, resp, "visual_text_clipped")
}

func TestAnalyzeClippedPlaceholder(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{GeometryOnly: true, Steps: []*visualpb.VisualStepArtifact{{
		StepId: "toolbar",
		LayoutJson: `{"viewportWidth":320,"viewportHeight":800,"elements":[
			{"tag":"input","selector":"#long","placeholderOverflowPx":35,"rect":{"width":100,"height":36}},
			{"tag":"input","selector":"#short","placeholderOverflowPx":0.5,"rect":{"width":100,"height":36}},
			{"tag":"input","selector":"#hidden","placeholderOverflowPx":35,"rect":{"width":1,"height":1}}
		]}`,
	}}})
	assertFindingCodes(t, resp, "visual_text_clipped")
	for _, f := range resp.GetFindings() {
		if f.GetCode() == "visual_text_clipped" && f.GetLocation() != "#long" {
			t.Fatalf("unexpected hint clipping: %v", f)
		}
	}
}

func TestAnalyzeIgnoresScreenReaderOnlyClippedText(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "layout",
		LayoutJson: `{"elements":[{"selector":"#preview-label","text":"Preview frame","clientWidth":1,"scrollWidth":80,"clientHeight":1,"scrollHeight":16,"overflowX":"hidden","overflowY":"hidden","whiteSpace":"nowrap","position":"absolute","rect":{"x":30,"y":21,"width":1,"height":1}}]}`,
	}}})
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_text_clipped" {
			t.Fatalf("screen-reader-only text must not be reported as visible clipping: %+v", resp.GetFindings())
		}
	}
}

func TestAnalyzeReadsComputedStylesForScreenReaderOnlyText(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "layout",
		LayoutJson: `{"elements":[{"selector":"#preview-label","text":"Preview frame","clientWidth":1,"scrollWidth":80,"clientHeight":1,"scrollHeight":16,"computed":{"overflow":"hidden","position":"absolute","whiteSpace":"nowrap"},"rect":{"x":30,"y":21,"width":1,"height":1}}]}`,
	}}})
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_text_clipped" {
			t.Fatalf("computed screen-reader-only text must not be reported as visible clipping: %+v", resp.GetFindings())
		}
	}
}

func TestAnalyzeReportsFocusZoomRisk(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId: "layout",
		Viewport: &visualpb.Viewport{
			Width:  390,
			Height: 844,
		},
		LayoutJson: `{"elements":[{"selector":"input[name=q]","tag":"input","type":"search","fontSize":14,"rect":{"x":20,"y":30,"width":240,"height":36}}]}`,
	}}})
	assertFindingCodes(t, resp, "visual_focus_zoom_risk")
}

func TestAnalyzeFocusZoomRiskRequiresEnabledMobileTextEntry(t *testing.T) {
	tests := []struct {
		name        string
		width       int32
		elementJSON string
		wantFinding bool
	}{
		{
			name:        "enabled mobile text below threshold",
			width:       390,
			elementJSON: `{"selector":"#enabled-14","tag":"input","type":"text","fontSize":14,"rect":{"x":16,"y":24,"width":240,"height":40}}`,
			wantFinding: true,
		},
		{
			name:        "enabled mobile text at threshold",
			width:       390,
			elementJSON: `{"selector":"#enabled-16","tag":"input","type":"text","fontSize":16,"rect":{"x":16,"y":24,"width":240,"height":40}}`,
		},
		{
			name:        "desktop text below mobile threshold",
			width:       1440,
			elementJSON: `{"selector":"#desktop-14","tag":"input","type":"text","fontSize":14,"rect":{"x":16,"y":24,"width":240,"height":40}}`,
		},
		{
			name:        "disabled mobile text below threshold",
			width:       390,
			elementJSON: `{"selector":"#disabled-14","tag":"input","type":"text","fontSize":14,"disabled":true,"rect":{"x":16,"y":24,"width":240,"height":40}}`,
		},
		{
			name:        "mobile button input below text threshold",
			width:       390,
			elementJSON: `{"selector":"#button-14","tag":"input","type":"button","fontSize":14,"rect":{"x":16,"y":24,"width":240,"height":40}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
				StepId:     tt.name,
				Viewport:   &visualpb.Viewport{Width: tt.width, Height: 844},
				LayoutJson: `{"elements":[` + tt.elementJSON + `]}`,
			}}})
			found := false
			for _, finding := range resp.GetFindings() {
				if finding.GetCode() == "visual_focus_zoom_risk" {
					found = true
				}
			}
			if found != tt.wantFinding {
				t.Fatalf("visual_focus_zoom_risk = %v, want %v; findings: %+v", found, tt.wantFinding, resp.GetFindings())
			}
		})
	}
}

func TestAnalyzeReportsBlockingOverlay(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId: "layout",
		Viewport: &visualpb.Viewport{
			Width:  400,
			Height: 700,
		},
		LayoutJson: `{"elements":[{"selector":".blocker","position":"fixed","pointerEvents":"auto","rect":{"x":0,"y":0,"width":400,"height":650}}]}`,
	}}})
	assertFindingCodes(t, resp, "visual_blocking_overlay")
}

func TestAnalyzeChromeColorsPassWhenDeclaredMatchesRendered(t *testing.T) {
	chrome := color.RGBA{R: 2, G: 6, B: 23, A: 255}
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:        "chrome",
		ScreenshotPng: testChromePNG(t, chrome, chrome, chrome, chrome),
		LayoutJson: `{
			"chrome":{"themeColor":"#020617","statusBarColor":"#020617","safeAreaColor":"#020617"},
			"safeArea":{"top":12,"right":6,"bottom":10,"left":8},
			"document":{"scrollWidth":100,"scrollHeight":100},
			"elements":[]
		}`,
	}}})
	if resp.GetVerdict() != "passed" {
		t.Fatalf("verdict = %q, want passed; findings=%+v", resp.GetVerdict(), resp.GetFindings())
	}
}

func TestAnalyzeReportsChromeColorMismatches(t *testing.T) {
	declared := color.RGBA{R: 2, G: 6, B: 23, A: 255}
	wrong := color.RGBA{R: 239, G: 68, B: 68, A: 255}
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:        "chrome",
		ScreenshotPng: testChromePNG(t, wrong, declared, declared, declared),
		LayoutJson: `{
			"chrome":{"themeColor":"#020617","statusBarColor":"#020617","safeAreaColor":"#020617"},
			"safeArea":{"top":12,"right":6,"bottom":10,"left":8},
			"document":{"scrollWidth":100,"scrollHeight":100},
			"elements":[]
		}`,
	}}})
	assertFindingCodes(t, resp, "visual_status_bar_color_mismatch", "visual_safe_area_color_mismatch")
}

func TestAnalyzeReportsUnsafeEdgeTapZone(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId: "layout",
		Viewport: &visualpb.Viewport{
			Width:  390,
			Height: 844,
		},
		LayoutJson: `{
			"safeArea":{"top":44,"right":0,"bottom":34,"left":0},
			"document":{"scrollWidth":390,"scrollHeight":844},
			"elements":[{"selector":"#menu","tag":"button","rect":{"x":16,"y":8,"width":44,"height":36}}]
		}`,
	}}})
	assertFindingCodes(t, resp, "visual_unsafe_edge_tap_zone")
}

func TestGeometryAdapterPoliciesPreserveScopedSafeAreaAndChromeBounds(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:   "adapter-policy",
		Viewport: &visualpb.Viewport{Width: 390, Height: 844, DeviceProfile: "mobile"},
		LayoutJson: `{"safeArea":{"bottom":24},"geometryPolicy":{"unsafeEdgeScope":"app-chrome-controls"},"elements":[
			{"selector":"button.global","tag":"button","role":"button","rect":{"x":10,"y":830,"width":44,"height":44}},
			{"selector":"[data-testid=mobile-nav-save]","testId":"mobile-nav-save","tag":"button","role":"button","rect":{"x":10,"y":830,"width":44,"height":44}},
			{"selector":"[data-testid=mobile-header]","testId":"mobile-header","tag":"header","role":"banner","rect":{"x":0,"y":0,"width":390,"height":60}},
			{"selector":"[data-testid=mobile-nav]","testId":"mobile-nav","tag":"nav","role":"navigation","interactive":true,"rect":{"x":0,"y":800,"width":390,"height":64}}
		]}`,
	}}})
	assertFindingCodes(t, resp, "visual_unsafe_edge_tap_zone", "visual_chrome_outside_viewport")
	var unsafeLocations []string
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_unsafe_edge_tap_zone" {
			unsafeLocations = append(unsafeLocations, finding.GetLocation())
		}
	}
	if len(unsafeLocations) != 1 || unsafeLocations[0] != "[data-testid=mobile-nav-save]" {
		t.Fatalf("scoped unsafe-area findings = %v, want only the app chrome control", unsafeLocations)
	}
}

func TestApplicationChromePolicyMatchesSemanticChromeAndSingleLineScope(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:   "application-chrome-policy",
		Viewport: &visualpb.Viewport{Width: 390, Height: 844, DeviceProfile: "mobile"},
		LayoutJson: `{"geometryPolicy":{"chromeScope":"application-chrome"},"elements":[
			{"selector":"header.generic","tag":"header","rect":{"x":0,"y":-2,"width":390,"height":60}},
			{"selector":"header.app","tag":"header","role":"banner","rect":{"x":0,"y":-2,"width":390,"height":60}},
			{"selector":"main","tag":"main","rect":{"x":0,"y":60,"width":390,"height":784}},
			{"selector":"main .card","tag":"button","role":"button","text":"Saved preset\nDescription of the saved preset","parentSelector":"main","rect":{"x":16,"y":107,"width":358,"height":94}},
			{"selector":"nav","tag":"nav","role":"navigation","rect":{"x":0,"y":760,"width":390,"height":60}},
			{"selector":"nav button","tag":"button","role":"button","text":"Wrapped\naction","parentSelector":"nav","rect":{"x":16,"y":770,"width":120,"height":64}}
		]}`,
	}}})
	assertFindingCodes(t, resp, "visual_chrome_outside_viewport", "visual_multiline_chrome_label")
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_chrome_outside_viewport" && finding.GetLocation() == "header.generic" {
			t.Fatalf("generic header must not acquire the EXM application-chrome floor: %+v", finding)
		}
		if finding.GetCode() == "visual_multiline_chrome_label" && finding.GetLocation() != "nav button" {
			t.Fatalf("only wrapped navigation control should fail: %+v", finding)
		}
	}
}

func TestGeometryPolicyScopesTapTargetFloorToViewportIntersection(t *testing.T) {
	step := &visualpb.VisualStepArtifact{
		StepId:   "offscreen-target",
		Viewport: &visualpb.Viewport{Width: 390, Height: 844, DeviceProfile: "mobile"},
		LayoutJson: `{"geometryPolicy":{"touchTargetsViewportOnly":true},"elements":[
			{"selector":"button.offscreen","tag":"button","role":"button","rect":{"x":400,"y":850,"width":30,"height":30}}
		]}`,
	}
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{step}})
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_touch_target_too_small" {
			t.Fatalf("offscreen controls must not fail the EXM viewport-intersection floor: %+v", finding)
		}
	}
	step.LayoutJson = `{"elements":[{"selector":"button.offscreen","tag":"button","role":"button","rect":{"x":400,"y":850,"width":30,"height":30}}]}`
	resp = NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{step}})
	assertFindingCodes(t, resp, "visual_touch_target_too_small")
}

func TestGeometryArtifactHonorsConvertedClippingEvidence(t *testing.T) {
	cases := []struct {
		name           string
		x              int
		containerWidth int
		inScroll       bool
		wantOverflow   bool
	}{
		{name: "inside horizontal scroll strip", x: 324, containerWidth: 390, inScroll: true},
		{name: "clip shorthand evidence", x: 324, containerWidth: 390, inScroll: true},
		{name: "nested descendant in clipped region", x: 324, containerWidth: 390, inScroll: true},
		{name: "ancestor outside viewport cannot hide overflow", x: 324, containerWidth: 700, inScroll: false, wantOverflow: true},
		{name: "visible overflow remains a failure", x: 324, containerWidth: 390, inScroll: false, wantOverflow: true},
		{name: "left-side overflow remains a failure", x: -120, containerWidth: 390, inScroll: false, wantOverflow: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			layout, err := json.Marshal(map[string]any{
				"document": map[string]any{"scrollWidth": 390},
				"elements": []any{
					map[string]any{"selector": "body", "tag": "body", "surfaceRoot": true, "rect": map[string]int{"x": 0, "y": 0, "width": 390, "height": 844}},
					map[string]any{"selector": "strip", "tag": "div", "rect": map[string]int{"x": 0, "y": 200, "width": tc.containerWidth, "height": 56}},
					map[string]any{"selector": "chip", "tag": "button", "role": "button", "inScrollContainer": tc.inScroll, "rect": map[string]int{"x": tc.x, "y": 212, "width": 99, "height": 44}},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
				StepId: "clipping-evidence", Viewport: &visualpb.Viewport{Width: 390, Height: 844}, LayoutJson: string(layout),
			}}})
			got := slices.ContainsFunc(resp.GetFindings(), func(finding *visualpb.VisualFinding) bool { return finding.GetCode() == "visual_viewport_overflow" })
			if got != tc.wantOverflow {
				t.Fatalf("overflow finding = %v, want %v: %+v", got, tc.wantOverflow, resp.GetFindings())
			}
		})
	}
}

func TestAnalyzeReportsSmallMobileTouchTarget(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:   "touch-target",
		Viewport: &visualpb.Viewport{Width: 390, Height: 844},
		LayoutJson: `{"elements":[
			{"selector":"[data-testid=small-action]","tag":"button","rect":{"x":16,"y":20,"width":43,"height":44}},
			{"selector":"[data-testid=good-action]","tag":"button","rect":{"x":70,"y":20,"width":44,"height":44}},
			{"selector":"[data-testid=label]","tag":"span","rect":{"x":130,"y":20,"width":12,"height":12}}
		]}`,
	}}})

	assertFindingCodes(t, resp, "visual_touch_target_too_small")
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_touch_target_too_small" {
			if finding.GetLocation() != "[data-testid=small-action]" {
				t.Fatalf("finding location = %q, want the undersized button", finding.GetLocation())
			}
			if !strings.Contains(finding.GetEvidence(), "43.0x44.0px") {
				t.Fatalf("finding evidence = %q, want measured dimensions", finding.GetEvidence())
			}
		}
	}
}

func TestAnalyzeReportsSharedGeometryPackFloors(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:   "chrome-geometry",
		Viewport: &visualpb.Viewport{Width: 390, Height: 844},
		LayoutJson: `{"elements":[
			{"selector":"body","tag":"body","surfaceRoot":true,"rect":{"x":0,"y":0,"width":380,"height":800}},
			{"selector":"[data-testid=layout-top-bar]","testId":"layout-top-bar","tag":"header","rect":{"x":-2,"y":0,"width":390,"height":52}},
			{"selector":"[data-testid=layout-bottom-nav-link-account]","testId":"layout-bottom-nav-link-account","role":"link","text":"Account settings","parentSelector":"[data-testid=layout-bottom-nav]","rect":{"x":20,"y":730,"width":80,"height":80}}
		]}`,
	}}})
	assertFindingCodes(t, resp, "visual_chrome_outside_viewport", "visual_multiline_chrome_label", "visual_surface_does_not_fill_viewport")
}

func TestAnalyzeMarksMissingGeometryEvidenceAsUnmeasured(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "layout-empty",
		Viewport:   &visualpb.Viewport{Width: 390, Height: 844},
		LayoutJson: `{"elements":[]}`,
	}}})
	assertFindingCodes(t, resp, "visual_geometry_unmeasured")

	rootMissing := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "root-missing",
		Viewport:   &visualpb.Viewport{Width: 390, Height: 844},
		LayoutJson: `{"elements":[{"selector":"button","tag":"button","rect":{"x":4,"y":4,"width":44,"height":44}}]}`,
	}}})
	assertFindingCodes(t, rootMissing, "visual_surface_root_unmeasured")
}

func TestAnalyzeUsesArtifactOverflowPolicyWhenProvided(t *testing.T) {
	step := &visualpb.VisualStepArtifact{
		StepId:     "overflow-policy",
		Viewport:   &visualpb.Viewport{Width: 390, Height: 844},
		LayoutJson: `{"geometryPolicy":{"overflowSlackPx":2},"document":{"scrollWidth":393},"elements":[]}`,
	}
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{step}})
	assertFindingCodes(t, resp, "visual_viewport_overflow")

	step.LayoutJson = `{"document":{"scrollWidth":393},"elements":[]}`
	defaultPolicy := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{step}})
	if slices.ContainsFunc(defaultPolicy.GetFindings(), func(finding *visualpb.VisualFinding) bool { return finding.GetCode() == "visual_viewport_overflow" }) {
		t.Fatal("ui-health's default 8px overflow slack should remain unchanged without an artifact policy")
	}
}

func TestIntentionalDialogDoesNotReportBlockingOverlay(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId: "layout",
		Viewport: &visualpb.Viewport{
			Width:  400,
			Height: 700,
		},
		LayoutJson: `{"elements":[{"selector":"[role=dialog]","role":"dialog","position":"fixed","pointerEvents":"auto","rect":{"x":0,"y":0,"width":400,"height":650}}]}`,
	}}})
	if resp.GetVerdict() != "passed" {
		t.Fatalf("verdict = %q, want passed; findings=%+v", resp.GetVerdict(), resp.GetFindings())
	}
}

func TestRulesIncludesPhaseThreeCodes(t *testing.T) {
	var ids []string
	for _, rule := range Rules() {
		ids = append(ids, rule.GetId())
	}
	for _, want := range []string{
		"visual_pixel_blank",
		"visual_dom_blank",
		"visual_broken_asset",
		"visual_duplicate_request",
		"visual_stuck_loading",
		"visual_temporal_flicker",
		"visual_viewport_overflow",
		"visual_offscreen_interactive",
		"visual_text_clipped",
		"visual_focus_zoom_risk",
		"visual_blocking_overlay",
		"visual_status_bar_color_mismatch",
		"visual_safe_area_color_mismatch",
		"visual_unsafe_edge_tap_zone",
		"visual_touch_target_too_small",
		"visual_chrome_outside_viewport",
		"visual_multiline_chrome_label",
		"visual_surface_does_not_fill_viewport",
		"visual_geometry_unmeasured",
		"visual_surface_root_unmeasured",
		"visual_heading_not_block",
		"visual_token_fallback_used",
		"visual_adjacent_text_collision",
	} {
		if !slices.Contains(ids, want) {
			t.Fatalf("Rules() ids = %#v, missing %s", ids, want)
		}
	}
}

func TestAnalyzeReportsHeadingThatIsNotBlock(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "heading",
		LayoutJson: `{"elements":[{"selector":"#adopted-asset-showcase-title","role":"heading","display":"inline-block","text":"Adopted foundation reference","rect":{"x":10,"y":10,"width":200,"height":30}}]}`,
	}}})
	assertFindingCodes(t, resp, "visual_heading_not_block")
}

func TestAnalyzeKeepsBlockHeadingSilent(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "heading",
		LayoutJson: `{"elements":[{"selector":"h1","role":"heading","display":"block","text":"Ready","rect":{"x":10,"y":10,"width":200,"height":30}}]}`,
	}}})
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_heading_not_block" {
			t.Fatalf("block heading must be silent: %+v", finding)
		}
	}
}

func TestAnalyzeReportsTokenFallback(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "tokens",
		LayoutJson: `{"tokens":["#0f172a","Inter"],"elements":[{"selector":".title","color":"#ff0000","fontFamily":"Arial","display":"block","text":"Literal","rect":{"x":0,"y":0,"width":100,"height":20}}]}`,
	}}})
	assertFindingCodes(t, resp, "visual_token_fallback_used")
}

func TestAnalyzeAllowsTokenBackedVisualValues(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "tokens",
		LayoutJson: `{"tokens":["#0f172a","Inter"],"elements":[{"selector":".title","color":"#0f172a","fontFamily":"Inter","display":"block","text":"Tokenized","rect":{"x":0,"y":0,"width":100,"height":20}}]}`,
	}}})
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_token_fallback_used" {
			t.Fatalf("token-backed values must be silent: %+v", finding)
		}
	}
}

func TestAnalyzeReportsAdjacentTextCollision(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId: "text",
		LayoutJson: `{"elements":[
			{"nodeType":"text","parentSelector":".label","text":"First","display":"block","rect":{"x":0,"y":10,"width":50,"height":20}},
			{"nodeType":"text","parentSelector":".label","text":"Second","display":"block","rect":{"x":50,"y":10,"width":60,"height":20}}
		]}`,
	}}})
	assertFindingCodes(t, resp, "visual_adjacent_text_collision")
}

func TestAnalyzeKeepsInlineTextSilent(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId: "text",
		LayoutJson: `{"elements":[
			{"nodeType":"text","parentSelector":".label","text":"First","display":"inline","rect":{"x":0,"y":10,"width":50,"height":20}},
			{"nodeType":"text","parentSelector":".label","text":"Second","display":"inline","rect":{"x":50,"y":10,"width":60,"height":20}}
		]}`,
	}}})
	for _, finding := range resp.GetFindings() {
		if finding.GetCode() == "visual_adjacent_text_collision" {
			t.Fatalf("inline text must be silent: %+v", finding)
		}
	}
}

func TestAnalyzeReportsElementViewportOverflow(t *testing.T) {
	resp := NewAnalyzer(pixel.DefaultThresholds()).Analyze(&visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{{
		StepId:     "overflow",
		Viewport:   &visualpb.Viewport{Width: 360, Height: 640},
		LayoutJson: `{"document":{"scrollWidth":360,"scrollHeight":640},"elements":[{"selector":".wide","display":"block","rect":{"x":350,"y":20,"width":40,"height":20}}]}`,
	}}})
	assertFindingCodes(t, resp, "visual_viewport_overflow")
}

func assertFindingCodes(t *testing.T, resp *visualpb.AnalyzeArtifactsResponse, want ...string) {
	t.Helper()
	got := map[string]bool{}
	for _, finding := range resp.GetFindings() {
		got[finding.GetCode()] = true
	}
	for _, code := range want {
		if !got[code] {
			t.Fatalf("findings = %+v, want code %s", resp.GetFindings(), code)
		}
	}
}

func TestChromeMetadataDoesNotTurnPageContentIntoAStatusBar(t *testing.T) {
	content := color.RGBA{R: 239, G: 68, B: 68, A: 255}
	chrome := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	step := &visualpb.VisualStepArtifact{
		ScreenshotPng: testChromePNG(t, content, chrome, chrome, chrome),
		LayoutJson:    `{"chrome":{"themeColor":"#ffffff","statusBarStyle":"black-translucent"},"safeArea":{"top":0,"right":0,"bottom":0,"left":0}}`,
	}
	if got := chromeColorFindings(step, step.ScreenshotPng); len(got) != 0 {
		t.Fatalf("ordinary page content was treated as browser chrome: %+v", got)
	}
	step.LayoutJson = `{"chrome":{"themeColor":"#ffffff","statusBarStyle":"black-translucent"},"safeArea":{"top":12,"right":0,"bottom":0,"left":0}}`
	if got := chromeColorFindings(step, step.ScreenshotPng); len(got) == 0 {
		t.Fatal("a real mismatched safe area must remain a failure")
	}
}

func TestChromeColorsAllowDifferentTopAndBottomOwners(t *testing.T) {
	top := color.RGBA{R: 15, G: 23, B: 42, A: 255}
	bottom := color.RGBA{R: 2, G: 6, B: 23, A: 255}
	step := &visualpb.VisualStepArtifact{
		ScreenshotPng: testChromePNG(t, top, bottom, top, top),
		LayoutJson:    `{"chrome":{"themeColor":"#0f172a","safeAreaColor":"#0f172a","safeAreaColors":{"bottom":"#020617"}},"safeArea":{"top":12,"bottom":10}}`,
	}
	if got := chromeColorFindings(step, step.ScreenshotPng); len(got) != 0 {
		t.Fatalf("independent top/bottom owners must pass: %+v", got)
	}
	step.LayoutJson = `{"chrome":{"themeColor":"#0f172a","safeAreaColor":"#0f172a","safeAreaColors":{"bottom":"#ff0000"}},"safeArea":{"top":12,"bottom":10}}`
	if got := chromeColorFindings(step, step.ScreenshotPng); len(got) == 0 {
		t.Fatal("incorrect bottom owner color must fail")
	}
}

func TestChromeColorSamplingScalesCSSInsetsToScreenshotPixels(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			shade := color.RGBA{A: 255}
			if y >= 180 && y < 190 {
				shade = color.RGBA{R: 255, A: 255}
			}
			img.SetRGBA(x, y, shade)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	step := &visualpb.VisualStepArtifact{ScreenshotPng: buf.Bytes(), LayoutJson: `{"viewport":{"width":100,"height":100},"chrome":{"safeAreaColor":"#000000"},"safeArea":{"bottom":10}}`}
	if got := chromeColorFindings(step, step.ScreenshotPng); len(got) == 0 {
		t.Fatal("must examine the whole 20-device-pixel bottom inset, not only its last 10 pixels")
	}
}

func TestMobileZeroInsetsReportSafeAreaUnexercised(t *testing.T) {
	step := &visualpb.VisualStepArtifact{LayoutJson: `{"viewport":{"width":390,"height":844},"chrome":{"themeColor":"#020617"},"safeArea":{"top":0,"bottom":0}}`}
	findings, _ := analyzeLayout(step)
	found := false
	for _, f := range findings {
		if f.Code == "visual_safe_area_not_exercised" {
			found = true
		}
	}
	if !found {
		t.Fatal("zero-inset mobile evidence must identify safe-area coverage as unexercised")
	}
	if hasError(findings) {
		t.Fatal("a zero-inset browser is valid; missing notch coverage alone is not a layout failure")
	}
}

func TestInstalledChromeRequirementRejectsEmulatedAndUnknownCapture(t *testing.T) {
	for _, capture := range []string{`{"kind":"browser_viewport"}`, `{"kind":"unknown"}`, `{"kind":"browser_geometry","standalone":true}`} {
		step := &visualpb.VisualStepArtifact{StepId: "installed", LayoutJson: `{"viewport":{"width":393,"height":852},"safeArea":{"top":59,"bottom":34},"chrome":{"themeColor":"#020617","requireNativeScreen":true},"capture":` + capture + `,"elements":[]}`}
		findings, _ := analyzeLayout(step)
		matched := false
		for _, f := range findings {
			if f.Code == "visual_native_screen_unverified" && f.Severity == severityError {
				matched = true
			}
		}
		if !matched {
			t.Fatalf("installed app qualification accepted %s without physical screen evidence: %+v", capture, findings)
		}
	}
}

func TestGeometryScopeUsesSharedRulesAndExcludesOtherEvidence(t *testing.T) {
	step := &visualpb.VisualStepArtifact{StepId: "reader", ScreenshotPng: []byte("invalid"), LayoutJson: `{
 "viewport":{"width":1200,"height":820},
 "elements":[
 {"tag":"main","surfaceRoot":true,"width":1200,"height":820},
 {"tag":"iframe","width":752,"height":150,"inspectorFrameHeight":679},
 {"tag":"span","text":"Approve release","width":60,"height":20,"clientWidth":60,"scrollWidth":120,"overflowX":"hidden"}
 ]}`}
	req := &visualpb.AnalyzeArtifactsRequest{Steps: []*visualpb.VisualStepArtifact{step}}
	analyzer := DefaultAnalyzer()
	full := analyzer.Analyze(req)
	assertFindingCodes(t, full, "visual_pixel_unreadable", "visual_text_clipped", "visual_inspector_frame_underfill")
	req.GeometryOnly = true
	geometry := analyzer.Analyze(req)
	assertFindingCodes(t, geometry, "visual_text_clipped", "visual_inspector_frame_underfill")
	if !geometry.GeometryOnly || full.GeometryOnly || len(geometry.Findings) != 2 {
		t.Fatalf("scope mismatch %v", geometry)
	}
	for _, layout := range []string{"", "{", "{}"} {
		step.LayoutJson = layout
		incomplete := analyzer.Analyze(req)
		assertFindingCodes(t, incomplete, "visual_geometry_unmeasured")
		if incomplete.Verdict != "skipped" {
			t.Fatalf("invalid evidence passed: %v", incomplete)
		}
	}
}
