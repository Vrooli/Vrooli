package prose

import (
	"os"
	"testing"
)

// TestManualGroundBlog is a manual harness: set GROUND_TEXT and GROUND_CITE to
// files and run it to see which concrete sentences of a draft a supplied source
// supports. It is skipped in normal runs. (One-off evaluation aid.)
func TestManualGroundBlog(t *testing.T) {
	textPath := os.Getenv("GROUND_TEXT")
	citePath := os.Getenv("GROUND_CITE")
	if textPath == "" || citePath == "" {
		t.Skip("set GROUND_TEXT and GROUND_CITE to run the manual grounding harness")
	}
	text, err := os.ReadFile(textPath)
	if err != nil {
		t.Fatal(err)
	}
	cite, err := os.ReadFile(citePath)
	if err != nil {
		t.Fatal(err)
	}
	findings := GroundDraft(string(text), []ResearchCitation{{
		URL: "https://en.wikipedia.org/wiki/Riemann_hypothesis", Title: "Riemann hypothesis", Excerpt: string(cite),
	}})
	unsupported := 0
	for _, f := range findings {
		mark := "OK  "
		if !f.Supported {
			mark = "FLAG"
			unsupported++
		}
		t.Logf("%s | %s", mark, f.Text)
	}
	t.Logf("total %d concrete, %d unsupported", len(findings), unsupported)
}
