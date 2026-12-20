package postgres

import "testing"

func TestArrayValueAndScanRoundTrip(t *testing.T) {
	want := []string{"plain", `comma,value`, `quote"slash\\`, ""}
	value, err := Array(want).Value()
	if err != nil {
		t.Fatal(err)
	}
	var got StringArray
	if err := got.Scan(value); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("round trip length = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("round trip[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}
