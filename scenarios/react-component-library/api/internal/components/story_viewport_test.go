package components

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStoryViewportBoundsAreOneSetForValidationAndCapture(t *testing.T) {
	for _, tc := range []struct {
		geometry      StoryGeometry
		width, height int
		diagnostic    string
	}{
		{geometry: StoryGeometry{Width: "320px", Height: "240px"}, width: 320, height: 240},
		{geometry: StoryGeometry{Width: "2560px", Height: "1600px"}, width: 2560, height: 1600},
		{geometry: StoryGeometry{Width: "280px"}, diagnostic: "geometry width 280px is outside the 320 to 2560px"},
		{geometry: StoryGeometry{Width: "2561px"}, diagnostic: "outside the 320 to 2560px"},
		{geometry: StoryGeometry{Height: "180px"}},
		{geometry: StoryGeometry{Width: "min(100vw, 390px)", Height: "auto"}},
		{geometry: StoryGeometry{Archetype: "overlay", Width: "390px"}, width: 390},
	} {
		diagnostics := validateStoryGeometry("/stories/0/geometry", &tc.geometry)
		width, height := StoryViewportPixels(&tc.geometry)
		if tc.diagnostic == "" {
			require.Empty(t, diagnostics, "%+v", tc.geometry)
			require.Equal(t, [2]int{tc.width, tc.height}, [2]int{width, height}, "%+v", tc.geometry)
			continue
		}
		require.Len(t, diagnostics, 1, "%+v", tc.geometry)
		require.True(t, strings.Contains(diagnostics[0].Detail, tc.diagnostic), diagnostics[0].Detail)
		require.Zero(t, width+height, "an out-of-range size is never clamped into a size the author did not choose")
	}
}
