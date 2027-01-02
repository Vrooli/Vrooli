package substrate

import "testing"

func TestDoctorNamesEveryCatalogueKind(t *testing.T) {
	report := Doctor(t.Context())
	if len(report.Findings) != len(Catalogue()) {
		t.Fatalf("findings = %d, catalogue = %d", len(report.Findings), len(Catalogue()))
	}
	for _, finding := range report.Findings {
		if finding.Kind == "" || finding.Label == "" {
			t.Fatalf("finding missing identity: %+v", finding)
		}
	}
}

func TestDoctorFailsClosedWhenAProviderIsUnready(t *testing.T) {
	// A linked provider that cannot realize a substrate this host offers is the
	// one actionable failure; it must flip Ready and carry a remedy.
	RegisterProvider(fakeProvider{kind: LinuxKVM, unready: true})
	report := Doctor(t.Context())
	var kvm *Finding
	for i := range report.Findings {
		if report.Findings[i].Kind == LinuxKVM {
			kvm = &report.Findings[i]
		}
	}
	if kvm == nil {
		t.Fatal("doctor omitted linux-kvm")
	}
	if !kvm.Local {
		t.Skip("this host does not offer linux-kvm; cannot assert the failure path")
	}
	if report.Ready {
		t.Fatal("Ready must be false when a linked provider is unready for an offered substrate")
	}
	if kvm.NextAction == "" {
		t.Fatal("an actionable gap must carry a next action")
	}
}

func TestVerifyProviderChecksCatalogueMembership(t *testing.T) {
	if check := VerifyProvider(t.Context(), fakeProvider{kind: LinuxKVM}); !check.OK {
		t.Fatalf("a valid provider failed conformance: %+v", check.Problems)
	}
	check := VerifyProvider(t.Context(), fakeProvider{kind: SubstrateKind("not-a-substrate")})
	if check.OK {
		t.Fatal("a provider naming an unknown substrate must fail closed")
	}
}
