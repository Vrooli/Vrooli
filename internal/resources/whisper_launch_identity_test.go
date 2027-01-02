package resources

import (
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	"strings"
	"testing"
)

func TestWhisperLaunchDataBindsOwnershipAssertionToOneGeneration(t *testing.T) {
	first := ManagedServiceState{
		InstanceID: "existing-instance", ArtifactSHA256: strings.Repeat("a", 64),
		Incarnation: "one-worker", OwnershipTokenHash: "first-owner-token-hash",
		SelectedData: &ManagedLaunchData{Name: "small-model", SHA256: strings.Repeat("b", 64)},
	}
	const endpoint = "http://127.0.0.1:8090"
	const control = "test-owner"
	pinned := OwnershipAttestation{Generation: managedLaunchDataGeneration(first), SelectedData: first.SelectedData,
		Proof: managedServiceAttestationProof(first, endpoint, control)}
	if pinned.Generation == "" || !matchesManagedSelectedData(first, pinned) {
		t.Fatal("complete current selected-data assertion was refused")
	}
	second := first
	second.Incarnation = "replacement-worker"
	second.OwnershipTokenHash = "second-owner-token-hash"
	if matchesManagedSelectedData(second, pinned) || managedServiceAttestationProof(second, endpoint, control) == pinned.Proof {
		t.Fatal("same bytes allowed stale owner generation")
	}
	wrong := pinned
	wrong.SelectedData = &ManagedLaunchData{Name: "small-model", SHA256: strings.Repeat("c", 64)}
	if matchesManagedSelectedData(first, wrong) {
		t.Fatal("changed model bytes accepted under current generation")
	}
	legacy := first
	legacy.SelectedData = nil
	expectedLegacy := resourceenv.ManagedServiceTokenHash(strings.Join([]string{
		legacy.InstanceID, legacy.ArtifactSHA256, endpoint, control, legacy.OwnershipTokenHash,
	}, "\x00"))
	if !matchesManagedSelectedData(legacy, OwnershipAttestation{}) ||
		managedServiceAttestationProof(legacy, endpoint, control) != expectedLegacy {
		t.Fatal("legacy ownership evidence changed")
	}
}
