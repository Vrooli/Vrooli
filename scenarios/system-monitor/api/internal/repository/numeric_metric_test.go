package repository

import (
	"math"
	"testing"
)

func TestNumericMetricValueReadsNestedByteValuesAcrossStorageTypes(t *testing.T) {
	values := map[string]interface{}{"total": int64(100), "swap": map[string]interface{}{"used": float64(35)}}
	if got, ok := NumericMetricValue(values, "total"); !ok || got != 100 {
		t.Fatalf("total=(%v,%v), want 100", got, ok)
	}
	if got, ok := NumericMetricValue(values, "swap.used"); !ok || got != 35 {
		t.Fatalf("swap.used=(%v,%v), want 35", got, ok)
	}
	if _, ok := NumericMetricValue(values, "swap.total"); ok {
		t.Fatal("missing nested value was treated as measured")
	}
	for _, invalid := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, ok := NumericMetricValue(map[string]interface{}{"value": invalid}, "value"); ok {
			t.Fatalf("non-finite value %v was treated as measured", invalid)
		}
	}
}

func TestHistoricalMetricValueRequiresHealthyGPUEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  map[string]interface{}
		want bool
	}{
		{"measured zero", map[string]interface{}{"total_usage_percent": 0.0, "total_usage_percent_status": "measured"}, true},
		{"unsupported zero", map[string]interface{}{"total_usage_percent": 0.0, "total_usage_percent_status": "unsupported"}, false},
		{"stale memory", map[string]interface{}{"used_memory_mb": 0.0, "used_memory_mb_status": "stale"}, false},
		{"legacy untyped GPU value", map[string]interface{}{"total_memory_mb": 8192.0}, false},
		{"ordinary legacy value", map[string]interface{}{"usage_percent": 5.0}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := "usage_percent"
			for _, candidate := range []string{"total_usage_percent", "used_memory_mb", "total_memory_mb"} {
				if _, exists := tc.row[candidate]; exists {
					key = candidate
					break
				}
			}
			_, got := HistoricalMetricValue(tc.row, key)
			if got != tc.want {
				t.Fatalf("historical measurement accepted=%v, want %v", got, tc.want)
			}
		})
	}
}
