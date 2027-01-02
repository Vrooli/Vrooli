package gograph

import (
	"slices"
	"testing"
)

func TestNormalizePackagePatternsRecognizesRecursiveModuleQuery(t *testing.T) {
	want := []string{"./...", ".", "./api/..."}
	got, err := normalizePackagePatterns([]string{" ./... ", ".", "./api/...", "./..."})
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("patterns %q, error %v, want %q", got, err, want)
	}
	for _, invalid := range []string{"", "/...", "../...", "./../other/...", "./a/../../other/...", "example.org/app"} {
		if _, err := normalizePackagePatterns([]string{invalid}); err == nil {
			t.Errorf("accepted invalid package scope %q", invalid)
		}
	}
}
