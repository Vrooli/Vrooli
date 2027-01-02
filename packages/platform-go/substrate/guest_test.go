package substrate

import (
	"runtime"
	"testing"
)

func TestGuestKindMatchesHost(t *testing.T) {
	want := map[string]SubstrateKind{"linux": LinuxKVM, "windows": WindowsWHPX, "darwin": MacOSHVF}[runtime.GOOS]
	if got := GuestKind(); got != want {
		t.Fatalf("GuestKind() = %q, want %q on %s", got, want, runtime.GOOS)
	}
}

func TestGuestRequirementNamesEveryGuestSubstrate(t *testing.T) {
	requirement := GuestRequirement()
	if len(requirement.Substrates) != len(GuestSubstrates()) {
		t.Fatalf("requirement substrates = %+v", requirement.Substrates)
	}
	for _, kind := range GuestSubstrates() {
		if _, known := Lookup(kind); !known {
			t.Fatalf("guest substrate %q is not in the catalogue", kind)
		}
		found := false
		for _, declared := range requirement.Substrates {
			if declared == kind {
				found = true
			}
		}
		if !found {
			t.Fatalf("guest requirement omits %q", kind)
		}
	}
}

func TestGuestOnHostAgreesWithProbe(t *testing.T) {
	kind := GuestKind()
	if kind == "" {
		return
	}
	gotKind, present := GuestOnHost()
	if gotKind != kind {
		t.Fatalf("GuestOnHost kind = %q, want %q", gotKind, kind)
	}
	if present != CurrentMachine().HasHypervisor(kind) {
		t.Fatalf("GuestOnHost presence disagrees with the machine profile")
	}
}
