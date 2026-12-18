package placement

import "testing"

func TestWeakerEvidence(t *testing.T) {
	cases := []struct {
		a, b, want EvidenceClass
	}{
		{ReleaseGrade, Advisory, Advisory},
		{Advisory, ReleaseGrade, Advisory},
		{ReleaseGrade, ReleaseGrade, ReleaseGrade},
		{AdvisoryOCR, ReleaseGrade, AdvisoryOCR},
		// An unrated operand is weaker than every rated one.
		{ReleaseGrade, "", ""},
		{"", ReleaseGrade, ""},
		{"", "", ""},
	}
	for _, c := range cases {
		if got := Weaker(c.a, c.b); got != c.want {
			t.Errorf("Weaker(%q, %q) = %q, want %q", c.a, c.b, got, c.want)
		}
	}
}

// A candidate proves no more than the weaker of its substrate and its adapter,
// so an OCR-only adapter on a release-grade host reports advisory evidence.
func TestResolveCombinesAdapterEvidence(t *testing.T) {
	inv := Inventory{Nodes: []Node{localNode(MacOS, Native, MacOSHost)}}
	requirement := ForSubstrates(MacOSHost)
	requirement.AdapterEvidence = AdvisoryOCR
	verdict := Resolve(requirement, inv)
	if len(verdict.Candidates) != 1 {
		t.Fatalf("candidates = %+v, want one", verdict.Candidates)
	}
	if verdict.Candidates[0].Evidence != AdvisoryOCR {
		t.Fatalf("evidence = %q, want %q", verdict.Candidates[0].Evidence, AdvisoryOCR)
	}
}

// The substrate's rating still applies when the adapter claims none.
func TestResolveUsesSubstrateEvidenceWithoutAdapterClaim(t *testing.T) {
	inv := Inventory{Nodes: []Node{localNode(Linux, Native, WindowsGuest)}}
	verdict := Resolve(ForSubstrates(WindowsGuest), inv)
	if len(verdict.Candidates) != 1 || verdict.Candidates[0].Evidence != Advisory {
		t.Fatalf("candidates = %+v, want advisory evidence", verdict.Candidates)
	}
}

// These ids are produced by the Bridge node agent's SubstrateObservations. Keep
// them in lockstep with the catalogue: an id the agent reports but placement
// does not know is silently dropped when a node's substrates are mapped.
func TestAgentReportedSubstratesAreKnown(t *testing.T) {
	for _, id := range []SubstrateKind{"host-native", "macos-host", "linux-kvm", "android-container", "wine"} {
		if _, ok := Lookup(id); !ok {
			t.Errorf("agent substrate %q is not in the placement catalogue", id)
		}
	}
}
