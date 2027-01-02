package visualhealth

import "testing"

func TestTokenComparisonUsesVisibleComputedPaint(t *testing.T) {
	for _, tc := range []struct {
		color string
		want  int
	}{
		{"rgb(21, 36, 65)", 0},
		{"rgba(0, 0, 0, 0)", 0},
		{"color(srgb 0.0823529 0.141176 0.254902)", 0},
		{"color(srgb 0.0823529 0.141176 0.254902 / 0.8)", 1},
		{"color(srgb 0.082 0.141176 0.254902)", 1},
		{"rgb(22, 36, 65)", 1},
	} {
		snap := layoutSnapshot{Tokens: []string{"#152441"}, Elements: []layoutElement{{Opacity: 1, Width: 120, Height: 44, Display: "block", Color: tc.color}}}
		if got := len(tokenFallbackFindings(nil, snap)); got != tc.want {
			t.Errorf("%s: got %d findings, want %d", tc.color, got, tc.want)
		}
	}
}

func TestTokenComparisonAcceptsScopedTokenAndScenarioFontStack(t *testing.T) {
	snap := layoutSnapshot{
		Tokens: []string{"#f9efdb", "Arc"},
		Elements: []layoutElement{{
			Opacity: 1, Width: 120, Height: 44, Display: "block",
			Color: "rgb(249, 239, 219)", FontFamily: "Arc, sans-serif",
		}},
	}
	if got := len(tokenFallbackFindings(nil, snap)); got != 0 {
		t.Fatalf("scoped token and scenario font stack should be silent: got %d findings", got)
	}
	snap.Elements[0].FontFamily = "Arial, sans-serif"
	if got := len(tokenFallbackFindings(nil, snap)); got != 1 {
		t.Fatalf("undeclared font family should still warn: got %d findings", got)
	}
}
