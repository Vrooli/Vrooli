package contrast

import (
	"math"
	"testing"
)

func TestParseHex(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantR   float64
		wantG   float64
		wantB   float64
		wantErr bool
	}{
		{"black 6-digit", "#000000", 0, 0, 0, false},
		{"white 6-digit", "#FFFFFF", 1, 1, 1, false},
		{"red 6-digit", "#FF0000", 1, 0, 0, false},
		{"black 3-digit", "#000", 0, 0, 0, false},
		{"white 3-digit", "#FFF", 1, 1, 1, false},
		{"no hash", "FF0000", 1, 0, 0, false},
		{"invalid length", "#FFFF", 0, 0, 0, true},
		{"invalid chars", "#GGGGGG", 0, 0, 0, true},
		{"empty", "", 0, 0, 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := ParseHex(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseHex(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if math.Abs(c.R-tt.wantR) > 0.001 || math.Abs(c.G-tt.wantG) > 0.001 || math.Abs(c.B-tt.wantB) > 0.001 {
				t.Errorf("ParseHex(%q) = {%.3f, %.3f, %.3f}, want {%.3f, %.3f, %.3f}",
					tt.input, c.R, c.G, c.B, tt.wantR, tt.wantG, tt.wantB)
			}
		})
	}
}

func TestRelativeLuminance(t *testing.T) {
	tests := []struct {
		name string
		rgb  RGB
		want float64
	}{
		{"black", RGB{0, 0, 0}, 0.0},
		{"white", RGB{1, 1, 1}, 1.0},
		{"mid-gray", RGB{0.5, 0.5, 0.5}, 0.2140},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RelativeLuminance(tt.rgb)
			if math.Abs(got-tt.want) > 0.001 {
				t.Errorf("RelativeLuminance(%v) = %.4f, want %.4f", tt.rgb, got, tt.want)
			}
		})
	}
}

func TestRatio(t *testing.T) {
	tests := []struct {
		name string
		fg   RGB
		bg   RGB
		want float64
	}{
		{"black on white", RGB{0, 0, 0}, RGB{1, 1, 1}, 21.0},
		{"white on white", RGB{1, 1, 1}, RGB{1, 1, 1}, 1.0},
		{"same color", RGB{0.5, 0.5, 0.5}, RGB{0.5, 0.5, 0.5}, 1.0},
		// Order shouldn't matter
		{"white on black", RGB{1, 1, 1}, RGB{0, 0, 0}, 21.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Ratio(tt.fg, tt.bg)
			if math.Abs(got-tt.want) > 0.1 {
				t.Errorf("Ratio(%v, %v) = %.2f, want %.2f", tt.fg, tt.bg, got, tt.want)
			}
		})
	}
}

func TestCheckPair(t *testing.T) {
	tests := []struct {
		name      string
		fg        string
		bg        string
		wantPass  bool
		wantLarge bool
		wantErr   bool
		minRatio  float64
	}{
		{"black on white passes", "#000000", "#FFFFFF", true, true, false, 21.0},
		{"white on white fails", "#FFFFFF", "#FFFFFF", false, false, false, 0},
		{"dark gray on white passes", "#595959", "#FFFFFF", true, true, false, 4.5},
		{"light gray on white fails normal", "#999999", "#FFFFFF", false, false, false, 0},
		{"invalid fg", "not-a-color", "#FFFFFF", false, false, true, 0},
		{"invalid bg", "#000000", "xyz", false, false, true, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := CheckPair(tt.fg, tt.bg)
			if (err != nil) != tt.wantErr {
				t.Fatalf("CheckPair(%q, %q) error = %v, wantErr %v", tt.fg, tt.bg, err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if result.AANormal != tt.wantPass {
				t.Errorf("AANormal = %v, want %v (ratio: %.2f)", result.AANormal, tt.wantPass, result.Ratio)
			}
			if result.AALarge != tt.wantLarge {
				t.Errorf("AALarge = %v, want %v (ratio: %.2f)", result.AALarge, tt.wantLarge, result.Ratio)
			}
			if tt.minRatio > 0 && result.Ratio < tt.minRatio {
				t.Errorf("Ratio = %.2f, want >= %.2f", result.Ratio, tt.minRatio)
			}
		})
	}
}
