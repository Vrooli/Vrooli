package components

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The capture boundary renders a story in a viewport of the size its geometry
// declares. These are the only bounds: BAS accepts exactly this range, so a
// story whose width falls outside it is rejected when the contract is read, not
// when a component test fails to capture it.
const (
	MinStoryViewportWidthPx  = 320
	MaxStoryViewportWidthPx  = 2560
	MinStoryViewportHeightPx = 240
	MaxStoryViewportHeightPx = 1600
)

var storyPixelDimension = regexp.MustCompile(`^([1-9][0-9]{0,4})px$`)

// storyPixels reads a whole-pixel dimension ("390px"). Relative values such as
// "min(100vw, 390px)" or "auto" are not viewport sizes and report ok=false.
func storyPixels(value string) (int, bool) {
	match := storyPixelDimension.FindStringSubmatch(strings.TrimSpace(value))
	if len(match) != 2 {
		return 0, false
	}
	pixels, err := strconv.Atoi(match[1])
	return pixels, err == nil
}

// StoryViewportPixels is the viewport a story's geometry asks for; a zero
// dimension means the story declares none and the default applies. Callers must
// have validated the geometry: an out-of-range size is reported as 0, never
// clamped into a size the author did not choose.
func StoryViewportPixels(geometry *StoryGeometry) (width, height int) {
	if geometry == nil {
		return 0, 0
	}
	if pixels, ok := storyPixels(geometry.Width); ok && pixels >= MinStoryViewportWidthPx && pixels <= MaxStoryViewportWidthPx {
		width = pixels
	}
	if pixels, ok := storyPixels(geometry.Height); ok && pixels >= MinStoryViewportHeightPx && pixels <= MaxStoryViewportHeightPx {
		height = pixels
	}
	return width, height
}

// validateStoryViewport rejects a pixel width the capture cannot use as its
// viewport, with the supported range in the message. Height is not rejected:
// a short stage is a legitimate fixture and a height outside the capture range
// simply leaves the capture at its default height.
func validateStoryViewport(pointer string, geometry *StoryGeometry) []StoryDiagnostic {
	if geometry == nil {
		return nil
	}
	var diagnostics []StoryDiagnostic
	if pixels, ok := storyPixels(geometry.Width); ok && (pixels < MinStoryViewportWidthPx || pixels > MaxStoryViewportWidthPx) {
		diagnostics = append(diagnostics, storyDiagnostic(pointer+"/width", "geometry_width_range",
			fmt.Sprintf("geometry width %dpx is outside the %d to %dpx the capture can render; a narrower component is shown in a wider story, not a narrower viewport", pixels, MinStoryViewportWidthPx, MaxStoryViewportWidthPx)))
	}
	return diagnostics
}
