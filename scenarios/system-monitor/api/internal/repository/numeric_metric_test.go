package repository

import "testing"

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
}
