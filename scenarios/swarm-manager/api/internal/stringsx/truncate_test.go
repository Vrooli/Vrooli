package stringsx

import "testing"

func TestTruncateRunes(t *testing.T) {
	tests := []struct {
		name  string
		value string
		max   int
		want  string
	}{
		{name: "unicode rune boundary", value: "a界🙂z", max: 3, want: "a界🙂"},
		{name: "within limit preserves input", value: "a界", max: 3, want: "a界"},
		{name: "zero limit preserves input", value: "a界", max: 0, want: "a界"},
		{name: "negative limit preserves input", value: "a界", max: -1, want: "a界"},
		{name: "empty input", value: "", max: 1, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := TruncateRunes(tt.value, tt.max); got != tt.want {
				t.Fatalf("TruncateRunes(%q, %d) = %q, want %q", tt.value, tt.max, got, tt.want)
			}
		})
	}
}
