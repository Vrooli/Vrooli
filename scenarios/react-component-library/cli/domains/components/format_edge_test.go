package components

import (
	"testing"

	componentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/components"
)

func TestFormattingHelpersCoverUnknownAndEmptyValues(t *testing.T) {
	if formatDesignAffinity(componentsv1.DesignAffinity(99)) != "unspecified" {
		t.Fatal("unknown affinity should remain explicit")
	}
	if formatStyleFitKind(componentsv1.StyleFitVerdictKind(99)) != "unspecified" {
		t.Fatal("unknown fit kind should remain explicit")
	}
	if formatStyleFitVerdict(nil) != "(nil)" || formatStyleFitVerdict(&componentsv1.ValidateStyleFitResponse{}) != "unspecified scenario= style= component= affinity=none" {
		t.Fatal("style fit empty rendering changed")
	}
	if formatStory(nil) != "(nil)" || formatComponent(nil) != "(nil)" {
		t.Fatal("nil records should render explicitly")
	}
}
