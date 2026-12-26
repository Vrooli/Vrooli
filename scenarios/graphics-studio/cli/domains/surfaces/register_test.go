package surfaces

import (
	"strings"
	"testing"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/graphics-studio/v1/surfaces"
)

func TestSurfaceRowShowsDeliveryContractAndProvenance(t *testing.T) {
	row := surfaceRow(&v1.Surface{
		Id: "social.tiktok-in-feed", Width: 1080, Height: 1920, Kind: "social",
		Formats: []string{"image/jpeg", "image/png"}, Dpi: 72,
		ConfirmedOn: "2026-12-11", Authority: "TikTok for Business safe-zone template",
		SafeZones: []*v1.SafeZone{{Id: "tiktok-text-upper", X: 0.111111, Y: 0.125, Width: 0.777778, Height: 0.3125}},
	})
	for _, part := range []string{"social.tiktok-in-feed", "1080x1920", "image/jpeg", "alpha_allowed=false", "dpi=72", "confirmed_on=2026-12-11", "TikTok for Business", "tiktok-text-upper"} {
		if !strings.Contains(row, part) {
			t.Fatalf("surface row %q does not show %q", row, part)
		}
	}
}
