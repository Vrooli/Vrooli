package visualhealth

import (
	"fmt"
	"strings"

	visualpb "github.com/vrooli/vrooli/packages/proto/gen/go/ui-health/v1/visualhealth"
)

// The catalog and the evaluator share one definition per geometry rule.
type geometryRule struct {
	id            string
	severity      visualpb.VisualSeverity
	needsViewport bool
	remediation   string
}

func (r geometryRule) descriptor() *visualpb.VisualRule {
	artifacts := []string{"layout_json"}
	if r.needsViewport {
		artifacts = append(artifacts, "viewport")
	}
	return &visualpb.VisualRule{Id: r.id, Category: categoryLayout, Severity: r.severity, RequiredArtifacts: artifacts, Remediation: r.remediation}
}

var (
	ruleTextClipped = geometryRule{"visual_text_clipped", severityWarning, false,
		"Allow text containers to grow, wrap, or scroll instead of clipping meaningful text."}
	ruleViewportOverflow = geometryRule{"visual_viewport_overflow", severityError, true,
		"Constrain page width to the viewport and move wide content into an intentional scroll container."}
	ruleInspectorFrameUnderfill = geometryRule{"visual_inspector_frame_underfill", severityWarning, false,
		"Let the sole embedded document fill its inspector. Give the inspector a bounded height and allow the frame to grow beyond the browser default."}
	ruleDialogFrameOverflow = geometryRule{"visual_dialog_frame_overflow", severityWarning, true,
		"Size the embedded document to the space remaining below the dialog header and keep scrolling inside the document."}
	ruleControlIntercepted = geometryRule{"visual_control_intercepted", severityError, false,
		"Separate the competing hit areas so tapping the center activates the intended control."}
	ruleOffscreenAlert = geometryRule{"visual_offscreen_alert", severityError, true,
		"Show the alert near the action that triggered it or scroll it into view when it appears."}
	ruleOffscreenInteractive = geometryRule{"visual_offscreen_interactive", severityError, true,
		"Keep interactive controls inside the visible viewport or inside reachable scroll containers."}
	ruleUnsafeEdgeTapZone = geometryRule{"visual_unsafe_edge_tap_zone", severityError, true,
		"Move interactive controls out of unsafe edge and notch zones or pad the layout with env(safe-area-inset-*)."}
	ruleTouchTargetTooSmall = geometryRule{"visual_touch_target_too_small", severityError, true,
		"Give mobile controls at least 44 by 44 CSS pixels of interactive area, including icon-only controls."}
	ruleChromeOutsideViewport = geometryRule{"visual_chrome_outside_viewport", severityError, true,
		"Keep application navigation and chrome inside the captured viewport."}
	ruleMultilineChromeLabel = geometryRule{"visual_multiline_chrome_label", severityWarning, false,
		"Keep navigation and chrome labels on one line; shorten or restructure controls when labels do not fit."}
	ruleSurfaceDoesNotFillViewport = geometryRule{"visual_surface_does_not_fill_viewport", severityError, true,
		"Make the root application surface fill at least 98% of the captured viewport in both dimensions."}
	ruleGeometryUnmeasured = geometryRule{"visual_geometry_unmeasured", visualpb.VisualSeverity_VISUAL_SEVERITY_INFO, true,
		"Retain viewport dimensions and element bounds in layout_json."}
	ruleSurfaceRootUnmeasured = geometryRule{"visual_surface_root_unmeasured", visualpb.VisualSeverity_VISUAL_SEVERITY_INFO, true,
		"Identify the root application surface in layout_json to measure viewport fill."}
)

// Analyze the same geometry pack as a full run without inspecting other
// artifacts. Unreadable evidence must never satisfy a geometry claim.
func analyzeGeometryStep(step *visualpb.VisualStepArtifact) *visualpb.StepVerdict {
	snap, err := parseLayoutSnapshot(step)
	if err != nil {
		snap = layoutSnapshot{}
	}
	out := &visualpb.StepVerdict{StepId: step.GetStepId(), Findings: geometryFindings(step, snap)}
	for _, finding := range out.Findings {
		if finding.Code == ruleGeometryUnmeasured.id {
			out.Status = "skipped"
		}
	}
	return out
}

// geometryFindings is the sole owner of browser-layout geometry rules. It
// accepts the versioned VisualStepArtifact layout shape, which other
// evaluators can produce from a captured accessibility snapshot without
// reimplementing these thresholds.
func geometryFindings(step *visualpb.VisualStepArtifact, snap layoutSnapshot) []*visualpb.VisualFinding {
	var findings []*visualpb.VisualFinding
	report := func(rule geometryRule, message, location, evidence string, metrics ...*visualpb.VisualMetric) {
		findings = append(findings, &visualpb.VisualFinding{
			Code: rule.id, Severity: rule.severity, Category: categoryLayout,
			Remediation: rule.remediation, StepId: step.GetStepId(),
			Message: message, Location: location, Evidence: evidence, Metrics: metrics,
		})
	}
	for _, el := range snap.Elements {
		if !el.visible() {
			continue
		}
		if el.Tag == "input" && el.Width > 1 && el.Height > 1 && el.PlaceholderOverflowPx > 1 {
			report(ruleTextClipped, "search or input hint exceeds the available field width",
				firstNonEmpty(el.Selector, locationFor(step)), fmt.Sprintf("placeholder overflow %.1fpx", el.PlaceholderOverflowPx))
		} else if el.hasClippedText() {
			report(ruleTextClipped, "text element appears clipped by its box",
				firstNonEmpty(el.Selector, locationFor(step)), el.describeOverflow())
		}
	}
	if !snap.hasViewport() {
		report(ruleGeometryUnmeasured, "browser layout geometry is incomplete",
			locationFor(step), "a positive viewport is required")
		return findings
	}
	if snap.ViewportWidth > 0 && snap.DocumentWidth > 0 {
		overflow := max(0, snap.DocumentWidth-snap.ViewportWidth)
		if overflow > snap.OverflowSlackPx {
			report(ruleViewportOverflow, "layout width exceeds the visible viewport",
				locationFor(step), fmt.Sprintf("document width %.0fpx exceeds viewport width %.0fpx", snap.DocumentWidth, snap.ViewportWidth), metric("overflow_px", overflow))
		}
	}
	if len(snap.Elements) == 0 {
		if snap.DocumentWidth == 0 {
			report(ruleGeometryUnmeasured, "browser layout geometry is incomplete",
				locationFor(step), "element bounds and document width are absent")
		}
		return findings
	}

	chromeDescendants := chromeDescendantIndexes(snap.Elements, snap.ChromeScope)
	for index, el := range snap.Elements {
		if !el.visible() {
			continue
		}
		if el.Tag == "iframe" && el.DialogFrameHeight > 0 && el.Height > el.DialogFrameHeight+snap.OverflowSlackPx {
			report(ruleDialogFrameOverflow, "embedded document is taller than its dialog scroll area",
				firstNonEmpty(el.NodeKey, el.Selector, locationFor(step)),
				fmt.Sprintf("frame height %.0fpx exceeds available height %.0fpx", el.Height, el.DialogFrameHeight),
				metric("overflow_px", el.Height-el.DialogFrameHeight))
		}
		// A dialog limit alone says nothing about intended frame size. Only
		// evaluate a document that owns the entire measured inspector.
		if el.Tag == "iframe" && el.InspectorFrameHeight > 0 {
			available := el.InspectorFrameHeight
			if el.DialogFrameHeight > 0 {
				available = min(available, el.DialogFrameHeight)
			}
			if el.Height+snap.OverflowSlackPx < available*0.98 {
				report(ruleInspectorFrameUnderfill, "embedded document leaves its inspector partly empty",
					firstNonEmpty(el.NodeKey, el.Selector, locationFor(step)),
					fmt.Sprintf("frame height %.0fpx in %.0fpx of available inspector space", el.Height, available),
					metric("unused_height_px", available-el.Height))
			}
		}
		if el.isInteractive() && !el.Disabled && el.InterceptedBy != "" {
			report(ruleControlIntercepted, "another control receives taps at the center of this control",
				firstNonEmpty(el.NodeKey, el.Selector, locationFor(step)), fmt.Sprintf("%s intercepted by %s", el.describeRect(), el.InterceptedBy))
		}
		// A scroll container makes a control reachable, but does not tell
		// someone that an alert has appeared outside their view.
		outside := !layoutIntersectsViewport(el, snap)
		if outside && el.Role == "alert" && el.Text != "" && el.Width > 1 && el.Height > 1 {
			report(ruleOffscreenAlert, "alert is outside the visible viewport",
				firstNonEmpty(el.NodeKey, el.Selector, locationFor(step)), el.describeRect())
		}
		if outside && el.isInteractive() && !el.InScrollContainer && !snap.sameNodeReachedByKeyboard(el) {
			report(ruleOffscreenInteractive, "interactive element is outside the visible viewport",
				firstNonEmpty(el.NodeKey, el.Selector, locationFor(step)), el.describeRect())
		}
		if snap.hasViewport() && !el.InScrollContainer && el.overflowsViewport(snap) {
			report(ruleViewportOverflow, "visible element extends beyond the captured viewport",
				firstNonEmpty(el.Selector, locationFor(step)), el.describeRect())
		}
		if snap.hasViewport() && isChromeElement(el, snap.ChromeScope) && !boundsInsideLayoutViewport(el, snap) && layoutIntersectsViewport(el, snap) {
			report(ruleChromeOutsideViewport, "application chrome extends beyond the captured viewport",
				firstNonEmpty(el.NodeKey, el.Selector, locationFor(step)), el.describeRect())
		}
		if snap.mobileLike() && el.isInteractive() && !el.Disabled &&
			(!snap.TouchTargetsViewportOnly || layoutIntersectsViewport(el, snap)) &&
			(el.Width < minMobileTapTargetPx || el.Height < minMobileTapTargetPx) {
			report(ruleTouchTargetTooSmall, "interactive control is smaller than the mobile touch target floor",
				firstNonEmpty(el.NodeKey, el.Selector, locationFor(step)), fmt.Sprintf("target %.1fx%.1fpx; minimum %dpx in both dimensions", el.Width, el.Height, minMobileTapTargetPx))
		}
		scope := snap.UnsafeEdgeScope
		if edge := el.unsafeSafeAreaEdge(snap); edge != "" && (scope != "app-chrome-controls" || isAppChromeControlTestID(el.TestID)) {
			report(ruleUnsafeEdgeTapZone, "interactive element overlaps an unsafe edge or notch zone",
				firstNonEmpty(el.Selector, locationFor(step)), fmt.Sprintf("%s overlaps %s safe area", el.describeRect(), edge))
		}
		if isChromeLabel(el, chromeDescendants[index]) && (strings.Contains(el.Text, "\n") || el.Height > 72) {
			report(ruleMultilineChromeLabel, "navigation or chrome label appears wrapped or too tall for a single-line control",
				firstNonEmpty(el.NodeKey, el.Selector, locationFor(step)), el.describeRect())
		}
	}

	root := layoutSurfaceRoot(snap.Elements)
	if root == nil {
		report(ruleSurfaceRootUnmeasured, "root application surface geometry was not identified",
			locationFor(step), "no surfaceRoot, document, html, or body element has measured bounds")
	} else if root.Width < snap.ViewportWidth*0.98 || root.Height < snap.ViewportHeight*0.98 {
		report(ruleSurfaceDoesNotFillViewport, "root application surface does not fill the captured viewport",
			firstNonEmpty(root.NodeKey, root.Selector, locationFor(step)), root.describeRect())
	}
	return findings
}

func isAppChromeControlTestID(testID string) bool {
	return strings.HasPrefix(testID, "layout-sidebar-link-") ||
		strings.HasPrefix(testID, "layout-bottom-nav-link-") ||
		strings.HasPrefix(testID, "mobile-nav-")
}

func layoutSurfaceRoot(elements []layoutElement) *layoutElement {
	for index := range elements {
		if elements[index].SurfaceRoot {
			return &elements[index]
		}
	}
	for index := range elements {
		if elements[index].Role == "document" || elements[index].Tag == "html" || elements[index].Tag == "body" {
			return &elements[index]
		}
	}
	return nil
}

func isChromeElement(el layoutElement, scope string) bool {
	if isAppChromeTestID(el.TestID) {
		return true
	}
	switch el.Role {
	case "banner", "navigation", "menubar", "toolbar", "tablist", "contentinfo":
		return true
	}
	switch el.Tag {
	case "nav", "footer":
		return true
	case "header":
		return scope != "application-chrome"
	}
	return false
}

func isChromeLabel(el layoutElement, insideChrome bool) bool {
	if strings.TrimSpace(el.Text) == "" || el.Width <= 0 || el.Height <= 0 {
		return false
	}
	if isAppChromeTestID(el.TestID) {
		return true
	}
	if !insideChrome {
		return false
	}
	switch el.Role {
	case "button", "link", "tab", "menuitem":
		return true
	default:
		return false
	}
}

func isAppChromeTestID(testID string) bool {
	switch testID {
	case "layout-top-bar", "layout-sidebar", "layout-bottom-nav", "status-header", "mobile-header", "mobile-nav", "workspace-header":
		return true
	}
	return strings.HasPrefix(testID, "layout-sidebar-link-") ||
		strings.HasPrefix(testID, "layout-bottom-nav-link-") ||
		strings.HasPrefix(testID, "mobile-nav-")
}

func chromeDescendantIndexes(elements []layoutElement, scope string) map[int]bool {
	bySelector := make(map[string]int, len(elements))
	for index, el := range elements {
		if el.Selector != "" {
			bySelector[el.Selector] = index
		}
	}
	chrome := make(map[int]bool)
	for index, el := range elements {
		if isChromeElement(el, scope) {
			chrome[index] = true
		}
	}
	for index, el := range elements {
		parent := el.ParentSelector
		for steps := 0; parent != "" && steps < len(elements); steps++ {
			ancestorIndex, ok := bySelector[parent]
			if !ok {
				break
			}
			if chrome[ancestorIndex] {
				chrome[index] = true
				break
			}
			parent = elements[ancestorIndex].ParentSelector
		}
	}
	return chrome
}

func boundsInsideLayoutViewport(el layoutElement, snap layoutSnapshot) bool {
	return el.X >= -1 && el.Y >= -1 && el.X+el.Width <= snap.ViewportWidth+1 && el.Y+el.Height <= snap.ViewportHeight+1
}

func layoutIntersectsViewport(el layoutElement, snap layoutSnapshot) bool {
	return el.X+el.Width > 0 && el.Y+el.Height > 0 && el.X < snap.ViewportWidth && el.Y < snap.ViewportHeight
}
