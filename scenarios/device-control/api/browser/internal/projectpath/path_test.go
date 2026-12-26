package projectpath

import "testing"

func TestNormalize(t *testing.T) {
	tests := []struct {
		input, want string
		valid       bool
	}{
		{"", "", false}, {".", "", false}, {"/", "", false},
		{"workflows/test.json", "workflows/test.json", true},
		{" /workflows/test/ ", "workflows/test", true},
		{"workflows\\test.json", "workflows/test.json", true},
		{"a/../b", "b", true},
		{"../outside", "", false}, {"../../outside", "", false},
		{"..hidden/file", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, valid := Normalize(tt.input)
			if valid != tt.valid || got != tt.want {
				t.Fatalf("Normalize(%q) = (%q, %v), want (%q, %v)", tt.input, got, valid, tt.want, tt.valid)
			}
		})
	}
}
