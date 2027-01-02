package prose

import "testing"

func TestGroundDraftAttributesConcreteSentences(t *testing.T) {
	citations := []ResearchCitation{
		{URL: "https://ex.example/a", Title: "Riemann zeta function", Excerpt: "The Riemann zeta function is defined on the complex plane and its nontrivial zeros lie on the critical line."},
		{URL: "https://ex.example/b", Title: "Prime counting", Excerpt: "The prime counting function grows like x over log x."},
	}
	draft := "The nontrivial zeros are conjectured to lie on the critical line [1]. " +
		"The prime counting function grows like x over log x. " +
		"The hypothesis was proved in 2030 by a robot."
	findings := GroundDraft(draft, citations)
	if len(findings) != 3 {
		t.Fatalf("expected 3 concrete sentences, got %d: %#v", len(findings), findings)
	}
	if !findings[0].Supported || len(findings[0].Citations) != 1 || findings[0].Citations[0] != 1 {
		t.Fatalf("marker sentence not supported by [1]: %#v", findings[0])
	}
	if !findings[1].Supported {
		t.Fatalf("shared-wording sentence not supported: %#v", findings[1])
	}
	if findings[2].Supported {
		t.Fatalf("unsupported concrete claim was accepted: %#v", findings[2])
	}
	if UnsupportedGroundingCount(findings) != 1 {
		t.Fatalf("expected 1 unsupported, got %d", UnsupportedGroundingCount(findings))
	}
}

func TestGroundDraftIgnoresNonConcreteText(t *testing.T) {
	citations := []ResearchCitation{{URL: "https://ex.example/a", Title: "X", Excerpt: "Widgets cost nine dollars each."}}
	if got := GroundDraft("Thanks for reading, and enjoy the rest of the guide.", citations); len(got) != 0 {
		t.Fatalf("non-concrete text should produce no findings, got %#v", got)
	}
}

func TestGroundDraftFlagsACitationThatDoesNotSupportTheSentence(t *testing.T) {
	citations := []ResearchCitation{{URL: "https://ex.example/a", Title: "Zeta", Excerpt: "The zeta function has nontrivial zeros on the critical line."}}
	findings := GroundDraft("The vendor shipped twelve thousand units in its first week [1].", citations)
	if len(findings) != 1 || findings[0].Supported {
		t.Fatalf("a bare marker was accepted as support: %#v", findings)
	}
}

// The verdict must come from the source, never from plausibility or surprise:
// a sourced but surprising claim passes, an unsourced mundane claim is flagged.
// This is the regression for R2 — a false-or-unsupported claim is settled by
// the record, not by a prior.
func TestGroundingJudgesBySourceNotBySurprise(t *testing.T) {
	source := ResearchCitation{URL: "https://ex.example/a", Title: "Foo Prize", Excerpt: "In 2030 the Foo Prize went to a nine year old researcher from Oslo."}
	if got := GroundDraft("In 2030 the Foo Prize went to a nine year old researcher [1].", []ResearchCitation{source}); len(got) != 1 || !got[0].Supported {
		t.Fatalf("a sourced but surprising claim was not supported: %#v", got)
	}
	if got := GroundDraft("The ceremony is held each spring, and the audience is invited [1].", []ResearchCitation{source}); len(got) != 1 || got[0].Supported {
		t.Fatalf("an unsourced mundane claim was accepted: %#v", got)
	}
}

func TestGroundDraftWithoutCitationsIsEmpty(t *testing.T) {
	if got := GroundDraft("Sales grew 40% last year.", nil); got != nil {
		t.Fatalf("no citations should yield no findings, got %#v", got)
	}
}

func TestAttributionDoesNotExcuseChangedQuantitiesOrOutcomes(t *testing.T) {
	sources := []ResearchCitation{
		{Excerpt: "The checkout service recovered 12% of interrupted orders. The billing service recovered 72% of pending charges."},
		{Excerpt: "The controlled comparison did not show a significant correlation between retrieval and support."},
	}
	for _, tt := range []struct {
		sentence string
		valid    bool
	}{
		{"The checkout service recovered 12% of interrupted orders [1].", true},
		{"The checkout service recovered 72% of interrupted orders [1].", false},
		{"The checkout service recovered 12 interrupted orders [1].", false},
		{"The checkout service recovered 12% of interrupted orders [3].", false},
		{"The checkout service recovered 12% of interrupted orders [1] [2].", false},
		{"The controlled comparison showed a significant correlation between retrieval and support [2].", false},
		{"There was no correlation between retrieval and support.", false},
		{"The controlled comparison did not show a significant correlation between retrieval and support [2].", true},
		{"The lack of correlation may reflect the training data.", false},
	} {
		got := GroundDraft(tt.sentence, sources)
		if len(got) != 1 || got[0].Supported != tt.valid {
			t.Errorf("%s got %+v", tt.sentence, got)
		}
	}
}

func TestGroundingRejectsCitationToOnlyATitle(t *testing.T) {
	got := GroundDraft("The checkout service recovered 12% of interrupted orders [1].", []ResearchCitation{{Title: "The checkout service recovered 12% of interrupted orders"}})
	if len(got) != 1 || got[0].Supported {
		t.Fatal(got)
	}
}

func TestProposedStudyCannotSupplyAnObservedResult(t *testing.T) {
	r := Run{Situation: &Situation{ID: "research-essay"}, Drafts: []string{"The lack of correlation between perspective diversity and citation accuracy is due to the underlying training data."}}
	r.Request.Context = "[1] Simulated conversations gather multiple perspectives before drafting. https://example.org/one\n[2] Citation accuracy is assessed separately from fluency. https://example.org/two"
	r.reviewClaims()
	if r.Evidence != nil || len(r.Grounding) != 1 || UnsupportedGroundingCount(r.Grounding[0]) != 1 {
		t.Fatal(r.Grounding)
	}
	r.Request.Context = "[2] Skipped source"
	if r.attributionSources() != nil {
		t.Fatal("misnumbered source accepted")
	}
}
