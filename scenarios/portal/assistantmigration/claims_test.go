package assistantmigration

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestSelfHashedNativeReceiptCannotUnlockSupportClaim(t *testing.T) { // [REQ:MIG-03]
	artifact := []byte("native package bytes")
	artifactDigest := sha256.Sum256(artifact)
	receipt := AcceptanceReceipt{
		Version:        1,
		RequirementID:  "PORTAL-PLATFORM-SUPPORT-linux-x64-x11",
		EvidenceKind:   "native-acceptance",
		Producer:       "portal-desktop-release",
		RunID:          "release-run-019",
		Accepted:       true,
		ArtifactPath:   "portal.AppImage",
		ArtifactSHA256: hex.EncodeToString(artifactDigest[:]),
	}
	receipt = testSelfHashReceipt(t, receipt)

	decision := CheckSupportClaim(receipt.RequirementID, receipt, artifact)
	if decision.ClaimAllowed || !strings.Contains(decision.Reason, "no trusted native producer verifier") {
		t.Fatalf("self-hashed receipt must remain blocked without producer authentication: %+v", decision)
	}
	if decision := CheckSupportClaim("PORTAL-PLATFORM-SUPPORT-windows-x64", receipt, artifact); decision.ClaimAllowed {
		t.Fatalf("receipt for a different platform unlocked claim: %+v", decision)
	}
	if decision := CheckSupportClaim(receipt.RequirementID, receipt, []byte("different artifact")); decision.ClaimAllowed {
		t.Fatalf("different artifact unlocked claim: %+v", decision)
	}

	fixture := receipt
	fixture.EvidenceKind = "fixture"
	if err := validateAcceptanceReceiptFields(fixture); err == nil {
		t.Fatal("fixture evidence unexpectedly passed native receipt field validation")
	}

	tampered := receipt
	tampered.Producer = "unattributed-producer"
	if decision := CheckSupportClaim(tampered.RequirementID, tampered, artifact); decision.ClaimAllowed {
		t.Fatalf("tampered receipt unlocked claim: %+v", decision)
	}
}

func testSelfHashReceipt(t *testing.T, receipt AcceptanceReceipt) AcceptanceReceipt {
	t.Helper()
	digest, err := receiptDigest(receipt)
	if err != nil {
		t.Fatal(err)
	}
	receipt.ReceiptSHA256 = digest
	return receipt
}
