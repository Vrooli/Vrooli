package deliveryramp

import (
	"errors"
	"slices"
	"strings"

	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/proto"
)

// QualificationPackage is the coordinate that the authenticated artifact
// reader must receive from custody before the declared producer sees a file.
func QualificationPackage(b *validationv1.S2DCandidateArtifactBinding) *CustodyPackage {
	return &CustodyPackage{
		ObjectID: b.GetObjectId(), ArtifactDigest: b.GetTargetArtifactDigest(), SourceReleaseDigest: b.GetSourceReleaseDigest(),
		Platform: b.GetPlatform(), Format: b.GetFormat(), Architecture: b.GetArchitecture(), SizeBytes: b.GetSizeBytes(),
		SignerRef: b.GetSignerRef(), SignatureDigest: b.GetSignatureDigest(), InstallationScopes: slices.Clone(b.GetInstallationScopes()),
		PayloadDigest: b.GetPayloadDigest(), InventoryDigest: b.GetInventoryDigest(),
	}
}

// ValidateQualificationArtifact joins the inner custody record to exactly one
// release target. Neither host discovery nor a second target can substitute.
func ValidateQualificationArtifact(binding *validationv1.S2DCandidateArtifactBinding, release *validationv1.ReleaseQualificationIdentity) error {
	if binding == nil || release == nil || binding.GetQualification() == nil {
		return errors.New("S2D candidate artifact, qualification, and release identity are required")
	}
	if err := QualificationPackage(binding).Validate(binding.GetTarget()); err != nil {
		return err
	}
	if len(release.GetTargets()) != 1 || release.GetTargets()[0] != binding.GetTarget() || release.GetPolicyVersion() <= 0 || release.GetAuthorizationEpoch() == 0 {
		return errors.New("S2D qualification requires one exact target, positive policy and authorization epoch")
	}
	for _, value := range []string{release.GetScenario(), release.GetProfileId(), release.GetCandidateCommit(), release.GetArtifactDigest(), release.GetChannel(), release.GetCandidateId(), release.GetDestinationRevisionId()} {
		if !validDeclaration(value) {
			return errors.New("incomplete release qualification identity")
		}
	}
	expected := &validationv1.S2DQualificationIdentity{
		Scenario: release.Scenario, ProfileId: release.ProfileId, CandidateCommit: release.CandidateCommit,
		ArtifactManifestDigest: release.ArtifactDigest, Target: binding.Target, Channel: release.Channel, PolicyVersion: release.PolicyVersion,
		CandidateId: release.CandidateId, DestinationRevisionId: release.DestinationRevisionId, AuthorizationEpoch: release.AuthorizationEpoch}
	if !proto.Equal(binding.GetQualification(), expected) {
		return errors.New("S2D qualification identity differs from the admitted release qualification")
	}
	return nil
}

// CheckQualificationReceipt validates the binding on admission, replay and
// terminal readback. Only success requires a finished producer and catalog.
// Failed observations remain reportable when no child was started.
func CheckQualificationReceipt(receipt *validationv1.ValidationReceipt, expected *validationv1.CreateEvidenceProductionRequest) error {
	if err := ValidateQualificationArtifact(expected.GetS2DCandidateArtifact(), expected.GetReleaseQualification()); err != nil {
		return err
	}
	id := receipt.GetReceiptId()
	if !validDeclaration(id) || receipt.GetState() == validationv1.ReceiptState_RECEIPT_STATE_UNSPECIFIED ||
		receipt.GetCloudTargetVerification() != nil || !proto.Equal(receipt.GetReleaseQualification(), expected.GetReleaseQualification()) || !proto.Equal(receipt.GetS2DCandidateArtifact(), expected.GetS2DCandidateArtifact()) {
		return errors.New("Test Genie returned a receipt for a different release or retained object")
	}
	if receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED {
		return nil
	}
	set := receipt.GetProducedEvidenceSet()
	commit := expected.GetExpectedCandidateIdentity().GetCommit()
	if expected.GetProvider() != expected.GetReleaseQualification().GetScenario() || commit != expected.GetReleaseQualification().GetCandidateCommit() ||
		set.GetProducerReceiptId() != id || set.GetProducer() != expected.GetProducer() || set.GetTarget() != expected.GetProvider() ||
		!validDeclaration(set.GetRunId()) || !strings.HasPrefix(set.GetCatalogDigest(), "ac:") || !validSHA256(strings.TrimPrefix(set.GetCatalogDigest(), "ac:")) || len(set.GetArtifacts()) == 0 || len(set.GetArtifacts()) > 32 ||
		set.GetCandidateIdentity() == "" || set.GetCandidateIdentity() != receipt.GetAdmittedIdentity().GetIdentity() ||
		set.GetCandidateIdentity() != receipt.GetObservedIdentity().GetIdentity() || receipt.GetAdmittedIdentity().GetCommit() != commit || receipt.GetObservedIdentity().GetCommit() != commit ||
		!receipt.GetTerminalAt().IsValid() {
		return errors.New("qualification is missing retained evidence or its exact observed source")
	}
	var childFound bool
	for _, child := range receipt.GetChildren() {
		if child.GetOwner() != "test-genie" || child.GetChildId() != "scenario:"+expected.GetProvider()+":evidence:"+expected.GetProducer() {
			continue
		}
		if childFound || child.GetState() != validationv1.ChildOperationState_CHILD_OPERATION_STATE_SUCCEEDED || child.GetOperationId() != set.GetRunId() {
			return errors.New("producer run differs from the retained qualification")
		}
		childFound = true
	}
	if !childFound {
		return errors.New("qualification has no matching successful child")
	}
	var total int64
	previous := ""
	for _, ref := range set.GetArtifacts() {
		if !validDeclaration(ref.GetArtifactId()) || ref.GetArtifactId() <= previous || ref.GetProducer() != expected.GetProvider() ||
			!validDeclaration(ref.GetKind()) || !validSHA256("sha256:"+ref.GetChecksum()) || ref.GetSizeBytes() <= 0 || ref.GetSizeBytes() > (16<<20)-total ||
			!ref.GetCreatedAt().IsValid() || ref.GetCreatedAt().AsTime().After(receipt.GetTerminalAt().AsTime()) {
			return errors.New("unverified, duplicate or stale retained qualification output")
		}
		total += ref.GetSizeBytes()
		previous = ref.GetArtifactId()
	}
	if b := expected.GetS2DCandidateArtifact(); b.GetPlatform() == "windows" {
		if expected.GetProducer() != "journey-qualification" || len(set.GetArtifacts()) != 1 {
			return errors.New("Windows qualification requires exactly one package inspection report")
		}
		return CheckWindowsPackageReport(QualificationCoordinate(b), total, set.Artifacts[0].GetChecksum())
	}
	return nil
}

const (
	DesktopQualificationCriterion = "desktop-package-qualified"
	DesktopQualificationBinding   = "test-genie.desktop.package-qualification"
	qualificationPrefix           = "test-genie:validation-receipt:"
)

func QualificationReference(id, run string) string {
	ref := qualificationPrefix + id
	if run != "" {
		ref += ":run:" + run
	}
	return ref
}

func ParseQualificationReference(ref string) (id, run string, err error) {
	rest, ok := strings.CutPrefix(ref, qualificationPrefix)
	id, run, found := strings.Cut(rest, ":run:")
	if !ok || !found || !validDeclaration(id) || !validDeclaration(run) || strings.ContainsAny(id+run, "/\\?# \t") || strings.Contains(run, ":run:") {
		return "", "", errors.New("missing exact Test Genie receipt and producer run")
	}
	return id, run, nil
}
