package prose

import (
	"fmt"
	"prose-studio/internal/attribution"
)

type GroundingFinding = attribution.Finding

func GroundDraft(text string, citations []ResearchCitation) []GroundingFinding {
	excerpts := make([]string, len(citations))
	for i, c := range citations {
		excerpts[i] = c.Excerpt
	}
	return attribution.GroundDraft(text, excerpts)
}

// artifactCitations turns supplied source literals into citations the grounding
// review can check against. A document does not run web research, but when the
// caller supplies the facts as artifacts the assembled text can still be
// grounded: a concrete sentence is supported only when it shares wording with a
// supplied source, exactly as for a research run.
func artifactCitations(artifacts []string) []ResearchCitation {
	out := make([]ResearchCitation, 0, len(artifacts))
	for i, artifact := range artifacts {
		out = append(out, ResearchCitation{URL: fmt.Sprintf("artifact:%d", i+1), Title: "Supplied source", Excerpt: artifact})
	}
	return out
}

// UnsupportedGroundingCount counts the flagged sentences across a draft's
// findings, so a caller can summarise without walking every finding.
func UnsupportedGroundingCount(findings []GroundingFinding) int {
	count := 0
	for _, finding := range findings {
		if !finding.Supported {
			count++
		}
	}
	return count
}

func (r *Run) attributionSources() []ResearchCitation {
	if r.Evidence != nil && len(r.Evidence.Citations) > 0 {
		return r.Evidence.Citations
	}
	if r.Request.Passage != nil || r.fictionChapter() {
		return nil
	}
	var refs []ResearchCitation
	for _, excerpt := range attribution.Numbered(r.Request.Context) {
		refs = append(refs, ResearchCitation{Excerpt: excerpt})
	}
	return refs
}
