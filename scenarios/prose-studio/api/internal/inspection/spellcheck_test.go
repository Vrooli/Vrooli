package inspection

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestLocalSpellingReportsMisspelledWordWithLine(t *testing.T) {
	if _, err := exec.LookPath("aspell"); err != nil {
		t.Skip("aspell is not installed")
	}
	findings := spellingFindings(context.Background(), "First line.\nThis sentense needs review.")
	for _, f := range findings {
		if f.Label == "Check spelling" && f.Evidence == "sentense" && f.Line == 2 {
			return
		}
	}
	t.Fatalf("misspelling not located: %+v", findings)
}

func TestLocalSpellingMakesUnavailableExplicit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	findings := spellingFindings(context.Background(), "A sentence.")
	if len(findings) != 1 || findings[0].ID != "spelling-unavailable" || !strings.Contains(findings[0].Detail, "grammar check") {
		t.Fatalf("expected explicit unavailable status: %+v", findings)
	}
}
