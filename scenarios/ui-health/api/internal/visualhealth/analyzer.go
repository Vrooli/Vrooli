package visualhealth

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"math"
	"sort"
	"strconv"
	"strings"

	"ui-health/internal/visualhealth/pixel"

	visualpb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
)

type Analyzer struct {
	thresholds pixel.Thresholds
}

const chromeColorDistanceThreshold = 18

func NewAnalyzer(thresholds pixel.Thresholds) Analyzer {
	if thresholds.GridSize <= 0 {
		thresholds = pixel.DefaultThresholds()
	}
	return Analyzer{thresholds: thresholds}
}

func DefaultAnalyzer() Analyzer {
	return NewAnalyzer(pixel.ThresholdsFromEnv())
}

func (a Analyzer) Analyze(req *visualpb.AnalyzeArtifactsRequest) *visualpb.AnalyzeArtifactsResponse {
	if req == nil {
		req = &visualpb.AnalyzeArtifactsRequest{}
	}
	resp := &visualpb.AnalyzeArtifactsResponse{
		Scenario: req.GetScenario(),
		RunId:    req.GetRunId(),
		Verdict:  "passed",
	}
	for _, step := range req.GetSteps() {
		verdict := a.analyzeStep(step)
		if hasError(verdict.Findings) {
			verdict.Status = "failed"
			resp.Verdict = "failed"
		} else if verdict.Status == "" {
			verdict.Status = "passed"
		}
		resp.Steps = append(resp.Steps, verdict)
		resp.Findings = append(resp.Findings, verdict.Findings...)
	}
	for _, temporal := range a.temporalFlickerFindings(req.GetSteps()) {
		if temporal.stepIndex >= len(resp.Steps) {
			continue
		}
		stepVerdict := resp.Steps[temporal.stepIndex]
		stepVerdict.Status = "failed"
		stepVerdict.Findings = append(stepVerdict.Findings, temporal.finding)
		resp.Findings = append(resp.Findings, temporal.finding)
		resp.Verdict = "failed"
	}
	if len(req.GetSteps()) == 0 {
		resp.Verdict = "skipped"
	}
	return resp
}

func (a Analyzer) Compare(req *visualpb.CompareArtifactsRequest) *visualpb.CompareArtifactsResponse {
	if req == nil {
		return &visualpb.CompareArtifactsResponse{}
	}
	base := indexCompareArtifacts(req.GetBase())
	cur := indexCompareArtifacts(req.GetCurrent())
	pages := sortedUnion(base, cur)
	out := &visualpb.CompareArtifactsResponse{Deltas: make([]*visualpb.VisualDelta, 0, len(pages))}
	for _, page := range pages {
		baseArt, inBase := base[page]
		curArt, inCur := cur[page]
		label := curArt.GetLabel()
		if !inCur {
			label = baseArt.GetLabel()
		}
		delta := &visualpb.VisualDelta{Page: page, Label: label}
		switch {
		case inBase && inCur:
			status, fraction := a.comparePNG(baseArt.GetScreenshotPng(), curArt.GetScreenshotPng())
			delta.Status = status
			delta.ChangedFraction = fraction
		case inCur:
			delta.Status = "added"
		default:
			delta.Status = "removed"
		}
		out.Deltas = append(out.Deltas, delta)
	}
	return out
}

func Rules() []*visualpb.VisualRule {
	return []*visualpb.VisualRule{
		{
			Id:                "visual_pixel_blank",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_PIXEL,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"screenshot_png"},
			Remediation:       "Verify the UI mounts meaningful content and that styles/assets load.",
		},
		{
			Id:                "visual_dom_blank",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_DOM,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"dom_html"},
			Remediation:       "Verify the page rendered meaningful DOM text, labels, alt text, or accessible names.",
		},
		{
			Id:                "visual_broken_asset",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_ASSET,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"network"},
			Remediation:       "Resolve failed image, media, font, or stylesheet requests emitted by the browser.",
		},
		{
			Id:                "visual_duplicate_request",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_ASSET,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_WARNING,
			RequiredArtifacts: []string{"network"},
			Remediation:       "Review repeated application calls against endpoint intent, request payloads, and idempotency expectations.",
		},
		{
			Id:                "visual_stuck_loading",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_DOM,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"dom_html"},
			Remediation:       "Ensure the page leaves loading state and renders meaningful final content before capture.",
		},
		{
			Id:                "visual_temporal_flicker",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_PIXEL,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"screenshot_png", "steady-state label"},
			Remediation:       "Capture three same-route frames with the same `steady-state:<name>` label and remove unintended transient visual changes.",
		},
		{
			Id:                "visual_viewport_overflow",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"layout_json", "viewport"},
			Remediation:       "Constrain page width to the viewport and move wide content into an intentional scroll container.",
		},
		{
			Id:                "visual_offscreen_interactive",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"layout_json", "viewport"},
			Remediation:       "Keep interactive controls inside the visible viewport or inside reachable scroll containers.",
		},
		{
			Id:                "visual_text_clipped",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_WARNING,
			RequiredArtifacts: []string{"layout_json"},
			Remediation:       "Allow text containers to grow, wrap, or scroll instead of clipping meaningful text.",
		},
		{
			Id:                "visual_focus_zoom_risk",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_FOCUS,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_WARNING,
			RequiredArtifacts: []string{"layout_json", "viewport"},
			Remediation:       "Use at least 16px computed font size for mobile text-entry controls to avoid browser zoom.",
		},
		{
			Id:                "visual_blocking_overlay",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"layout_json", "viewport"},
			Remediation:       "Remove unexpected full-screen overlays or mark intentional modals with dialog semantics.",
		},
		{
			Id:                "visual_status_bar_color_mismatch",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_PIXEL,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"screenshot_png", "layout_json"},
			Remediation:       "Align the declared theme/status-bar color with the actual rendered top chrome strip.",
		},
		{
			Id:                "visual_safe_area_color_mismatch",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_PIXEL,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"screenshot_png", "layout_json"},
			Remediation:       "Color each safe-area edge with the surface that owns it.",
		},
		{Id: "visual_drawable_canvas_unused", Category: visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT, Severity: visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR, RequiredArtifacts: []string{"browser_observation"}, Remediation: "Fill the measured drawable canvas instead of a shortened browser report."},
		{Id: "visual_mobile_toolbar_oversized", Category: visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT, Severity: visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR, RequiredArtifacts: []string{"browser_observation"}, Remediation: "Keep toolbar height within its declared limit while retaining touch targets."},
		{Id: "visual_nav_control_unreachable", Category: visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT, Severity: visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR, RequiredArtifacts: []string{"browser_observation"}, Remediation: "Keep the complete navigation control inside the client hit-testable frame."},
		{Id: "visual_overlay_canvas_color_mismatch", Category: visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT, Severity: visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR, RequiredArtifacts: []string{"browser_observation"}, Remediation: "Use the shared overlay panel and page canvas surface together."},
		{
			Id:                "visual_native_screen_unverified",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_INFO,
			RequiredArtifacts: []string{"layout_json", "screenshot_png"},
			Remediation:       "Native screen requirements fail without physical-screen capture provenance; emulation does not qualify installed app chrome.",
		},
		{
			Id:                "visual_safe_area_not_exercised",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_INFO,
			RequiredArtifacts: []string{"layout_json", "viewport"},
			Remediation:       "Use a qualified nonzero-inset capture for safe-area coverage; installed OS chrome still needs device evidence.",
		},
		{
			Id:                "visual_unsafe_edge_tap_zone",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"layout_json", "viewport"},
			Remediation:       "Move interactive controls out of unsafe edge and notch zones or pad the layout with env(safe-area-inset-*).",
		},
		{
			Id:                "visual_touch_target_too_small",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"layout_json", "viewport"},
			Remediation:       "Give mobile controls at least 44 by 44 CSS pixels of interactive area, including icon-only controls.",
		},
		{Id: "visual_chrome_outside_viewport", Category: visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT, Severity: visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR, RequiredArtifacts: []string{"layout_json", "viewport"}, Remediation: "Keep application navigation and chrome inside the captured viewport."},
		{Id: "visual_multiline_chrome_label", Category: visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT, Severity: visualpb.VisualSeverity_VISUAL_SEVERITY_WARNING, RequiredArtifacts: []string{"layout_json"}, Remediation: "Keep navigation and chrome labels on one line; shorten or restructure controls when labels do not fit."},
		{Id: "visual_surface_does_not_fill_viewport", Category: visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT, Severity: visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR, RequiredArtifacts: []string{"layout_json", "viewport"}, Remediation: "Make the root application surface fill at least 98% of the captured viewport in both dimensions."},
		{Id: "visual_geometry_unmeasured", Category: visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT, Severity: visualpb.VisualSeverity_VISUAL_SEVERITY_INFO, RequiredArtifacts: []string{"layout_json", "viewport"}, Remediation: "Retain viewport dimensions and element bounds in layout_json."},
		{Id: "visual_surface_root_unmeasured", Category: visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT, Severity: visualpb.VisualSeverity_VISUAL_SEVERITY_INFO, RequiredArtifacts: []string{"layout_json", "viewport"}, Remediation: "Identify the root application surface in layout_json to measure viewport fill."},
		{
			Id:                "visual_heading_not_block",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			RequiredArtifacts: []string{"layout_json"},
			Remediation:       "Make the heading a block box before applying block-flow margins.",
		},
		{
			Id:                "visual_token_fallback_used",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_DOM,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_WARNING,
			RequiredArtifacts: []string{"layout_json"},
			Remediation:       "Replace literal visual values with scenario design tokens when the value is not intentional.",
		},
		{
			Id:                "visual_adjacent_text_collision",
			Category:          visualpb.VisualCategory_VISUAL_CATEGORY_LAYOUT,
			Severity:          visualpb.VisualSeverity_VISUAL_SEVERITY_WARNING,
			RequiredArtifacts: []string{"layout_json"},
			Remediation:       "Keep adjacent text inline by intent or place each block on its own line.",
		},
	}
}

func (a Analyzer) analyzeStep(step *visualpb.VisualStepArtifact) *visualpb.StepVerdict {
	if step == nil {
		step = &visualpb.VisualStepArtifact{}
	}
	out := &visualpb.StepVerdict{StepId: step.GetStepId()}
	if pngBytes := step.GetScreenshotPng(); len(pngBytes) > 0 {
		health, err := pixel.RenderHealth(pngBytes, a.thresholds)
		if err != nil {
			out.Findings = append(out.Findings, &visualpb.VisualFinding{
				Code:        "visual_pixel_unreadable",
				Severity:    visualpb.VisualSeverity_VISUAL_SEVERITY_WARNING,
				Category:    visualpb.VisualCategory_VISUAL_CATEGORY_PIXEL,
				Message:     "screenshot could not be decoded for visual health analysis",
				Location:    locationFor(step),
				Evidence:    err.Error(),
				Remediation: "Verify the screenshot artifact is a PNG captured by browser-automation-studio.",
				StepId:      step.GetStepId(),
			})
		} else {
			out.Metrics = append(out.Metrics,
				metric("visual_dominant_fraction", health.DominantFraction),
				metric("visual_luminance_variance", health.Variance),
			)
			out.Findings = append(out.Findings, chromeColorFindings(step, pngBytes)...)
			// A mostly uniform screenshot is evidence of a blank render only when
			// the captured DOM cannot demonstrate meaningful content.  Light,
			// content-dense operator UIs legitimately have a dominant background
			// color, and their visible text/controls are the stronger signal.
			// Keep a solid screenshot fatal when the DOM snapshot is absent so a
			// failed artifact channel cannot turn into a false pass.
			if health.Broken && (strings.TrimSpace(step.GetDomHtml()) == "" || domTextBlank(step.GetDomHtml())) {
				out.Findings = append(out.Findings, &visualpb.VisualFinding{
					Code:        "visual_pixel_blank",
					Severity:    visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
					Category:    visualpb.VisualCategory_VISUAL_CATEGORY_PIXEL,
					Message:     "screenshot appears blank or solid-color",
					Location:    locationFor(step),
					Evidence:    health.Reason,
					Remediation: "Verify the UI mounts meaningful content and that styles/assets load.",
					StepId:      step.GetStepId(),
					Metrics: []*visualpb.VisualMetric{
						metric("dominant_fraction", health.DominantFraction),
						metric("variance", health.Variance),
					},
				})
			}
		}
	}
	if html := step.GetDomHtml(); strings.TrimSpace(html) != "" && domTextBlank(html) {
		out.Findings = append(out.Findings, &visualpb.VisualFinding{
			Code:        "visual_dom_blank",
			Severity:    visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR,
			Category:    visualpb.VisualCategory_VISUAL_CATEGORY_DOM,
			Message:     "DOM snapshot contains no meaningful visible text or accessible labels",
			Location:    locationFor(step),
			Remediation: "Verify the page rendered meaningful DOM text, labels, alt text, or accessible names.",
			StepId:      step.GetStepId(),
		})
	}
	out.Findings = append(out.Findings, domLoadingFindings(step)...)
	out.Findings = append(out.Findings, networkFindings(step)...)
	out.Findings = append(out.Findings, duplicateRequestFindings(step)...)
	layoutFindings, layoutMetrics := analyzeLayout(step)
	out.Findings = append(out.Findings, layoutFindings...)
	out.Metrics = append(out.Metrics, layoutMetrics...)
	return out
}

func (a Analyzer) comparePNG(base, cur []byte) (string, float64) {
	if len(base) == 0 || len(cur) == 0 {
		return "changed", 0
	}
	result, err := pixel.Compare(base, cur, a.thresholds)
	if err != nil {
		return "changed", 0
	}
	if result.Identical {
		return "identical", 0
	}
	return "changed", result.ChangedFraction
}

func chromeColorFindings(step *visualpb.VisualStepArtifact, pngBytes []byte) []*visualpb.VisualFinding {
	if step == nil || strings.TrimSpace(step.GetLayoutJson()) == "" || len(pngBytes) == 0 {
		return nil
	}
	snap, err := parseLayoutSnapshot(step)
	if err != nil || snap.Chrome.empty() {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil
	}
	statusWant, hasStatus := parseHexColor(firstNonEmpty(snap.Chrome.StatusBarColor, snap.Chrome.ThemeColor))
	safeWant, hasSafe := parseHexColor(firstNonEmpty(snap.Chrome.SafeAreaColor, snap.Chrome.StatusBarColor, snap.Chrome.ThemeColor))
	bounds := img.Bounds()
	// Layout insets use CSS pixels; screenshots may use device pixels.
	insets := snap.SafeAreaInsets
	if snap.hasViewport() {
		sx, sy := float64(bounds.Dx())/snap.ViewportWidth, float64(bounds.Dy())/snap.ViewportHeight
		insets.Top *= sy
		insets.Bottom *= sy
		insets.Left *= sx
		insets.Right *= sx
	}
	var findings []*visualpb.VisualFinding
	// A viewport with no top safe area contains page content from y=0.
	// Mobile metadata alone does not make its first 24 pixels a status bar.
	if hasStatus && snap.SafeAreaInsets.Top > 0 {
		topHeight := int(math.Round(insets.Top))
		got := averageColor(img, image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Max.X, bounds.Min.Y+clampInt(topHeight, 1, bounds.Dy())))
		if colorDistance(got, statusWant) > chromeColorDistanceThreshold {
			findings = append(findings, &visualpb.VisualFinding{
				Code:        "visual_status_bar_color_mismatch",
				Severity:    severityError,
				Category:    visualpb.VisualCategory_VISUAL_CATEGORY_PIXEL,
				Message:     "rendered status-bar strip does not match declared chrome color",
				Location:    locationFor(step),
				Evidence:    fmt.Sprintf("declared %s, captured %s", colorHex(statusWant), colorHex(got)),
				Remediation: "Align the declared theme/status-bar color with the actual rendered top chrome strip.",
				StepId:      step.GetStepId(),
				Metrics: []*visualpb.VisualMetric{
					metric("color_distance", colorDistance(got, statusWant)),
				},
			})
		}
	}
	if hasSafe || len(snap.Chrome.SafeAreaColors) > 0 {
		for _, region := range safeAreaRegions(bounds, insets) {
			want, known := safeWant, hasSafe
			if declared := snap.Chrome.SafeAreaColors[region.edge]; declared != "" {
				want, known = parseHexColor(declared)
			}
			if !known {
				continue
			}
			got := averageColor(img, region.rect)
			if colorDistance(got, want) <= chromeColorDistanceThreshold {
				continue
			}
			findings = append(findings, &visualpb.VisualFinding{
				Code:        "visual_safe_area_color_mismatch",
				Severity:    severityError,
				Category:    visualpb.VisualCategory_VISUAL_CATEGORY_PIXEL,
				Message:     "rendered safe-area edge does not match declared chrome color",
				Location:    locationFor(step),
				Evidence:    fmt.Sprintf("%s edge declared %s, captured %s", region.edge, colorHex(want), colorHex(got)),
				Remediation: "Color this safe-area edge with the surface that owns it.",
				StepId:      step.GetStepId(),
				Metrics: []*visualpb.VisualMetric{
					metric("color_distance", colorDistance(got, want)),
				},
			})
		}
	}
	return findings
}

type colorRegion struct {
	edge string
	rect image.Rectangle
}

func safeAreaRegions(bounds image.Rectangle, in safeAreaInsets) []colorRegion {
	var out []colorRegion
	if h := clampInt(int(math.Round(in.Top)), 0, bounds.Dy()); h > 0 {
		out = append(out, colorRegion{"top", image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Max.X, bounds.Min.Y+h)})
	}
	if h := clampInt(int(math.Round(in.Bottom)), 0, bounds.Dy()); h > 0 {
		out = append(out, colorRegion{"bottom", image.Rect(bounds.Min.X, bounds.Max.Y-h, bounds.Max.X, bounds.Max.Y)})
	}
	if w := clampInt(int(math.Round(in.Left)), 0, bounds.Dx()); w > 0 {
		out = append(out, colorRegion{"left", image.Rect(bounds.Min.X, bounds.Min.Y, bounds.Min.X+w, bounds.Max.Y)})
	}
	if w := clampInt(int(math.Round(in.Right)), 0, bounds.Dx()); w > 0 {
		out = append(out, colorRegion{"right", image.Rect(bounds.Max.X-w, bounds.Min.Y, bounds.Max.X, bounds.Max.Y)})
	}
	return out
}

func averageColor(img image.Image, rect image.Rectangle) color.RGBA {
	rect = rect.Intersect(img.Bounds())
	if rect.Empty() {
		return color.RGBA{}
	}
	var r, g, b, count uint64
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			r += uint64(cr >> 8)
			g += uint64(cg >> 8)
			b += uint64(cb >> 8)
			count++
		}
	}
	return color.RGBA{R: uint8(r / count), G: uint8(g / count), B: uint8(b / count), A: 255}
}

func parseHexColor(raw string) (color.RGBA, bool) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "#")
	if len(raw) == 3 {
		raw = strings.Repeat(raw[0:1], 2) + strings.Repeat(raw[1:2], 2) + strings.Repeat(raw[2:3], 2)
	}
	if len(raw) != 6 {
		return color.RGBA{}, false
	}
	v, err := strconv.ParseUint(raw, 16, 32)
	if err != nil {
		return color.RGBA{}, false
	}
	return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}, true
}

func colorDistance(a, b color.RGBA) float64 {
	dr := float64(int(a.R) - int(b.R))
	dg := float64(int(a.G) - int(b.G))
	db := float64(int(a.B) - int(b.B))
	return math.Sqrt(dr*dr + dg*dg + db*db)
}

func colorHex(c color.RGBA) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func indexCompareArtifacts(in []*visualpb.CompareArtifact) map[string]*visualpb.CompareArtifact {
	out := make(map[string]*visualpb.CompareArtifact, len(in))
	for _, art := range in {
		if art == nil {
			continue
		}
		page := strings.TrimSpace(art.GetPage())
		if page == "" {
			page = art.GetScreenshotRef().GetRelPath()
		}
		out[page] = art
	}
	return out
}

func sortedUnion(a, b map[string]*visualpb.CompareArtifact) []string {
	set := make(map[string]struct{}, len(a)+len(b))
	for k := range a {
		set[k] = struct{}{}
	}
	for k := range b {
		set[k] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func hasError(findings []*visualpb.VisualFinding) bool {
	for _, f := range findings {
		if f.GetSeverity() == visualpb.VisualSeverity_VISUAL_SEVERITY_ERROR {
			return true
		}
	}
	return false
}

func metric(name string, value float64) *visualpb.VisualMetric {
	return &visualpb.VisualMetric{Name: name, Value: value}
}

func locationFor(step *visualpb.VisualStepArtifact) string {
	if strings.TrimSpace(step.GetUrl()) != "" {
		return step.GetUrl()
	}
	return step.GetStepId()
}
