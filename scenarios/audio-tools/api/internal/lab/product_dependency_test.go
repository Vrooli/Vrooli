package lab_test

import (
	"strings"
	"testing"
)

// TestProductBuildOmitsLabExecutionPackages checks the compiler-selected
// product graph, not just the source import graph. Lab implementation files
// can exist in the repository without becoming part of the shipped product
// binary.
func TestProductBuildOmitsLabExecutionPackages(t *testing.T) {
	packages := listGoPackages(t, moduleRoot(t), "-deps", ".")
	for pkg := range packages {
		for _, forbidden := range labImportPrefixes {
			if pkg == forbidden || strings.HasPrefix(pkg, forbidden+"/") {
				t.Errorf("product build links lab package %s; lab packages must be behind the audio_lab build tag", pkg)
			}
		}
	}
}
