package deliveryramp

import (
	"errors"
	"slices"
	"strings"
)

// ArtifactQualification identifies the exact release an artifact may be used
// to qualify. The custodian supplies Package on the read response, never from
// a caller's requested approval or arbitrary download metadata.
type ArtifactQualification struct {
	Scenario               string          `json:"scenario"`
	ProfileID              string          `json:"profile_id"`
	CandidateCommit        string          `json:"candidate_commit"`
	ArtifactManifestDigest string          `json:"artifact_manifest_digest"`
	Target                 string          `json:"target"`
	Channel                string          `json:"channel"`
	PolicyVersion          int32           `json:"policy_version"`
	CandidateID            string          `json:"candidate_id"`
	DestinationRevisionID  string          `json:"destination_revision_id"`
	AuthorizationEpoch     uint64          `json:"authorization_epoch"`
	Package                *CustodyPackage `json:"package,omitempty"`
}

// CustodyPackage is the signed package projection for the read-only artifact
// stream. It contains neither host paths nor signing credentials.
type CustodyPackage struct {
	ObjectID            string   `json:"object_id"`
	SourceReleaseDigest string   `json:"source_release_digest"`
	ArtifactDigest      string   `json:"artifact_digest"`
	Platform            string   `json:"platform"`
	Architecture        string   `json:"architecture"`
	Format              string   `json:"format"`
	InstallationScopes  []string `json:"installation_scopes,omitempty"`
	SizeBytes           int64    `json:"size_bytes"`
	SignerRef           string   `json:"signer_ref"`
	SignatureDigest     string   `json:"signature_digest"`
	PayloadDigest       string   `json:"payload_digest,omitempty"`
	InventoryDigest     string   `json:"inventory_digest,omitempty"`
}

func (p *CustodyPackage) Validate(target string) error {
	if p == nil || p.ObjectID == "" || strings.ContainsAny(p.ObjectID, "/\\?# \n\r\t") || p.SizeBytes <= 0 || !validSHA256(p.ArtifactDigest) || !validSHA256("sha256:"+p.SourceReleaseDigest) {
		return errors.New("retained artifact requires complete source and content identity")
	}
	signature, ok := strings.CutPrefix(p.SignatureDigest, "sha512:")
	if !ok || len(signature) != 128 || strings.Trim(signature, "0123456789abcdef") != "" {
		return errors.New("invalid retained signature digest")
	}
	selected, err := signedTarget(target, p.Format)
	if err != nil || selected.OS != p.Platform || p.Architecture != selected.Architecture {
		return errors.New("incorrect package target, platform, architecture or format")
	}
	if err := validatePackageSigner(selected, p.SignerRef); err != nil {
		return err
	}
	scopes, err := CanonicalInstallationScopes(p.Platform, p.InstallationScopes)
	if err != nil || !slices.Equal(scopes, p.InstallationScopes) {
		return errors.New("invalid retained installation scopes")
	}
	if p.Platform == "windows" {
		if !validSHA256(p.PayloadDigest) || !validSHA256(p.InventoryDigest) {
			return errors.New("missing verified Windows payload or publisher inventory")
		}
	} else if p.PayloadDigest != "" || p.InventoryDigest != "" {
		return errors.New("unexpected Windows inventory on a different platform")
	}
	return nil
}
