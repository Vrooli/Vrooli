package capacity

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/hostpressure"
	"github.com/vrooli/vrooli/internal/setpoint"
)

// Replay concurrent build windows refused by the previous limits. The
// upper boundary remains owned by Infrastructure Manager's shared setpoint.
func TestConcurrentBuildMemoryPressureWindow(t *testing.T) {
	file, err := filepath.Abs(filepath.Join("..", "..", setpoint.RelativePath))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(setpoint.PathEnv, file)
	bars, err := setpoint.Resolve(os.Environ(), ".")
	if err != nil {
		t.Fatal(err)
	}
	bar, ok := bars.Bar(setpoint.CellMemoryPSI)
	if !ok || bar.Max == nil {
		t.Fatal("missing memory setpoint")
	}
	evaluate := func(value float64) error {
		_, err := MemoryPressurePolicy(Policy{SwapPressureThresholdPct: DefaultSwapPressureThreshold}, func() hostpressure.Reading {
			return hostpressure.NewRead(value, "concurrent builds")
		})
		return err
	}
	for _, reading := range []float64{21.34, 30.87, 41.21, 84.73, 90, 91.42, 93.80, 94.01, *bar.Max - 0.01} {
		if err := evaluate(reading); err != nil {
			t.Errorf("ordinary load %.2f%% refused: %v", reading, err)
		}
	}
	if err := evaluate(*bar.Max); !errors.Is(err, ErrMemoryPressure) {
		t.Fatalf("missing stop at %.2f%%: %v", *bar.Max, err)
	}
	t.Logf("normal window admitted, memory pressure stop remains at %.2f%%", *bar.Max)
}
