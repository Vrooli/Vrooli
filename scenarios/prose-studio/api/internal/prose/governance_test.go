package prose

import (
	"os"
	"strings"
	"testing"
)

func TestSelectionCodeCannotReadVerbalizedHint(t *testing.T) {
	raw, err := os.ReadFile("selection.go")
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	if !strings.Contains(source, "func choose(") {
		t.Fatal("selection function missing from selection.go")
	}
	if strings.Contains(source, "VerbalizedHint") || strings.Contains(source, "HintOrdinal") || strings.Contains(source, "verbalized_hint") {
		t.Fatal("selection policy reads the uncalibrated verbalized hint")
	}
}
