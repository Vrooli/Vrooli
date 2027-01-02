package inspection

import (
	"reflect"
	"strings"
	"testing"
)

func TestResumeMatchUsesRecognizedSkillsAndEvidence(t *testing.T) {
	got := MatchResume("Profile\nBuilt services with NodeJS and Postgres.\nUsed node.js again.",
		"Join our exciting company! Node.js, PostgreSQL and Python are required. NodeJS is preferred.")
	if got.Score != 66 || !reflect.DeepEqual(got.Matched, []string{"node.js", "postgresql"}) || !reflect.DeepEqual(got.Missing, []string{"python"}) {
		t.Fatalf("unexpected skill overlap: %+v", got)
	}
	if len(got.Evidence) != 1 || got.Evidence[0].Line != 2 || got.Evidence[0].Text != "Built services with NodeJS and Postgres." || !reflect.DeepEqual(got.Evidence[0].Terms, []string{"node.js", "postgresql"}) {
		t.Fatalf("unexpected evidence: %+v", got.Evidence)
	}
}

func TestResumeMatchNoRecognizedSkillsAndAmbiguousGo(t *testing.T) {
	got := MatchResume("Ready to go above and beyond", "Come go above and beyond with us")
	if got.Score != 0 || len(got.Matched) != 0 || len(got.Missing) != 0 || len(got.Evidence) != 0 {
		t.Fatalf("ordinary prose produced a match: %+v", got)
	}
	if !strings.Contains(strings.Join(got.Limitations, " "), "zero score does not indicate a lack of fit") {
		t.Fatalf("missing empty comparison explanation: %+v", got.Limitations)
	}
	got = MatchResume("Golang developer", "Go developer")
	if got.Score != 100 || !reflect.DeepEqual(got.Matched, []string{"go"}) {
		t.Fatalf("Go alias did not match: %+v", got)
	}
}

func TestResumeMatchDisclosesMentionLimitations(t *testing.T) {
	got := MatchResume("No Python experience", "Python required; also expertise in unlisted technology")
	if got.Score != 100 || len(got.Evidence) != 1 || got.Evidence[0].Text != "No Python experience" {
		t.Fatalf("unexpected mention evidence: %+v", got)
	}
	limits := strings.Join(got.Limitations, " ")
	if !strings.Contains(limits, "negated") || !strings.Contains(limits, "vocabulary") || !strings.Contains(limits, "not an ATS score") {
		t.Fatalf("missing matching limitations: %s", limits)
	}
}
