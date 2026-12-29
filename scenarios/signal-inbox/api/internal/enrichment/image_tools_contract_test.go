//go:build image_tools_contract

// Run via TestOutsideCallers in scenarios/image-tools/api. The production
// client talks to an isolated Image Tools binary with invented images.
package enrichment

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestImageToolsContract(t *testing.T) {
	base := os.Getenv("IMAGE_TOOLS_CONTRACT_API")
	if base == "" {
		t.Fatal("run through the Image Tools caller test")
	}

	raw, err := (OSCommandRunner{}).RunOCR(t.Context(), os.Getenv("IMAGE_TOOLS_CONTRACT_FILE"))
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			t.Fatalf("%v: %s", e, e.Stderr)
		}
		t.Fatal(err)
	}
	text, err := parseOCRText(raw)
	if err != nil || !strings.Contains(strings.ToUpper(text), "SAMPLE") {
		t.Fatalf("OCR: %q %v, returned %s", text, err, raw)
	}

}
