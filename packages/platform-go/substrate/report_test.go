package substrate

import "testing"

func TestCheckCatalogueIntegrity(t *testing.T) {
	report := Check()
	if !report.OK {
		t.Fatalf("catalogue integrity failed: %v", report.Problems)
	}
	if report.Kinds != len(Catalogue()) {
		t.Fatalf("checked %d kinds, catalogue has %d", report.Kinds, len(Catalogue()))
	}
}

func TestCataloguePreferenceOrderIsStable(t *testing.T) {
	for i, sub := range Catalogue() {
		if got := Preference(sub.Kind); got != i {
			t.Fatalf("Preference(%q) = %d, want %d", sub.Kind, got, i)
		}
		if _, known := Lookup(sub.Kind); !known {
			t.Fatalf("catalogue kind %q is not found by Lookup", sub.Kind)
		}
	}
}

func TestBuildReportCarriesCatalogueAndMachine(t *testing.T) {
	report := BuildReport(t.Context())
	if len(report.Catalogue) != len(Catalogue()) {
		t.Fatalf("report catalogue length = %d", len(report.Catalogue))
	}
	if report.Observations[0].ID != string(Native) {
		t.Fatalf("first observation = %q, want native", report.Observations[0].ID)
	}
	if report.Machine.Arch == "" {
		t.Fatal("machine profile has no architecture")
	}
}
