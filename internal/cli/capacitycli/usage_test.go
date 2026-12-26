package capacitycli

import (
	"strings"
	"testing"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cliout"
)

func TestRenderUsageDistinguishesZeroFromMissingMeasurement(t *testing.T) {
	zero := int64(0)
	for _, tc := range []struct {
		measured *int64
		want     string
	}{{nil, "unavailable"}, {&zero, "0.0 cores"}} {
		var out strings.Builder
		usage := capacityapp.UsageOutput{Pools: []capacityapp.PoolUsage{{Pool: "cpu", Total: 8000, Now: &capacityapp.PoolNow{Measured: tc.measured, Used: 2000, Held: 2000, Free: 6000}}}}
		if err := RenderUsage(&out, cliout.FormatHuman, usage); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "measured "+tc.want+", accounted for 2.0 cores") {
			t.Fatal(out.String())
		}
	}
}
