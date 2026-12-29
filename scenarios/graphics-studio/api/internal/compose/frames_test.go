package compose

import (
	"github.com/stretchr/testify/require"
	"image"
	"testing"
)

func TestFrameUsesRealGlyphsAndNaturalProportions(t *testing.T) {
	bg := pngBytes(t, image.NewRGBA(image.Rect(0, 0, 500, 900)))
	screen := pngBytes(t, image.NewRGBA(image.Rect(0, 0, 120, 210)))
	first, region, err := ComposeDeviceFrame(bg, screen, CaptionAbove, "Heute Abend")
	require.NoError(t, err)
	second, _, err := ComposeDeviceFrame(bg, screen, CaptionAbove, "Mañana aquí")
	require.NoError(t, err)
	require.False(t, string(first) == string(second), "equal-length captions must have distinct glyph shapes")
	require.InDelta(t, 120.0/210, region.Width*500/(region.Height*900), .002)
	_, _, err = ComposeDeviceFrame(bg, screen, CaptionAbove, "\U0010FFFF")
	require.ErrorContains(t, err, "unsupported caption glyph")
}
