package shared

import "testing"

func TestFirstNonEmptyTrimmed(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		want   string
	}{
		{name: "first non-empty", values: []string{" first ", "second"}, want: "first"},
		{name: "skip whitespace", values: []string{" \t", " second "}, want: "second"},
		{name: "all empty", values: []string{"", "  "}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FirstNonEmptyTrimmed(tt.values...); got != tt.want {
				t.Fatalf("FirstNonEmptyTrimmed(%q) = %q, want %q", tt.values, got, tt.want)
			}
		})
	}
}
