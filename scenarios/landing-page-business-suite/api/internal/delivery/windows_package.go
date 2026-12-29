package delivery

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/api-core/desktopupdate"
)

var errWindowsTransition = errors.New("Windows promotion requires the approved successor and predecessor identities")

func includesWindows(artifacts map[string]int64) bool {
	for target := range artifacts {
		if platform, _, err := NormalizeCatalogPlatform(target); err == nil && platform == "windows" {
			return true
		}
	}
	return false
}

// WindowsPackage validates the stored NSIS identity against the catalog's
// authoritative row. A caller-supplied digest alone cannot make an offer.
func (a Artifact) WindowsPackage() (desktopupdate.WindowsPackage, error) {
	var p desktopupdate.WindowsPackage
	if a.Platform != "windows" || a.ReleaseID == "" || a.AppKey == "" || a.BundleKey == "" || a.OriginalFilename == "" ||
		!strings.HasSuffix(strings.ToLower(a.OriginalFilename), ".exe") || strings.ContainsAny(a.OriginalFilename, "/\\?#\r\n") {
		return p, errors.New("expected one release-bound Windows installer")
	}
	encoded, err := json.Marshal(a.Metadata[desktopupdate.WindowsMetadata])
	if err != nil {
		return p, err
	}
	reader := json.NewDecoder(bytes.NewReader(encoded))
	reader.DisallowUnknownFields()
	if err := reader.Decode(&p); err != nil {
		return p, fmt.Errorf("decode Windows package: %w", err)
	}
	digest, err := p.Digest()
	if err != nil {
		return p, err
	}
	if p.SourceCommit != a.GitCommitHash || p.Version != a.ReleaseVersion || p.Installer != "sha256:"+a.SHA256 || p.InstallerBytes != a.SizeBytes {
		return p, errors.New("Windows installer bytes, source or version differ from the signed package")
	}
	if _, err := desktopupdate.ElectronSHA512(a.SHA512); err != nil {
		return p, err
	}
	for k, expected := range map[string]string{
		desktopupdate.WindowsDigest: digest, "target_id": p.TargetID, "architecture": "amd64", "platform": a.Platform,
		"release_id": a.ReleaseID, "release_version": a.ReleaseVersion, "sha256": a.SHA256, "sha512": a.SHA512,
		"app_key": a.AppKey, "bundle_key": a.BundleKey,
	} {
		if actual, _ := a.Metadata[k].(string); actual != expected {
			return p, fmt.Errorf("Windows package differs from catalog field %q", k)
		}
	}
	for _, key := range []string{"candidate_id", "artifact_manifest_digest", "destination_revision_id", "readiness_review_key", "channel"} {
		if v, _ := a.Metadata[key].(string); strings.TrimSpace(v) == "" {
			return p, fmt.Errorf("missing Windows release identity %q", key)
		}
	}
	requires, ok := a.Metadata["requires_entitlement"].(bool)
	if !ok || requires != p.Distribution.RequiresEntitlement {
		return p, errors.New("Windows entitlement differs from the reviewed package")
	}
	if p.Distribution.Version != 0 && (p.Distribution.AppKey != a.AppKey || p.Distribution.BundleKey != a.BundleKey) {
		return p, errors.New("Windows package belongs to another application or bundle")
	}
	epoch, err := json.Marshal(a.Metadata["authorization_epoch"])
	var n uint64
	if err != nil || json.Unmarshal(epoch, &n) != nil || n == 0 {
		return p, errors.New("invalid Windows release authority epoch")
	}
	return p, nil
}

// WindowsOffer compares the promoted asset snapshot with the immutable
// artifact again on manifest, download and verification reads.
func (a Artifact) WindowsOffer(asset *Asset, bundle, app, channel, target string) (desktopupdate.WindowsPackage, error) {
	p, err := a.WindowsPackage()
	if err != nil {
		return p, err
	}
	variant := channel
	if channel == "stable" {
		variant = "default"
	}
	if a.BundleKey != bundle || a.AppKey != app || a.Metadata["channel"] != channel || (target != "windows" && target != p.TargetID) ||
		asset == nil || asset.ArtifactID == nil || *asset.ArtifactID != a.ID || a.ID <= 0 || asset.AppKey != app || asset.BundleKey != bundle ||
		p.Distribution.RequiresEntitlement && !asset.RequiresEntitlement || asset.Platform != "windows" || asset.ReleaseVersion != a.ReleaseVersion || asset.VariantKey != variant || asset.Checksum != a.SHA256 {
		return p, errors.New("Windows offer differs from the current app, target or channel")
	}
	promoted := a
	promoted.Metadata = asset.Metadata
	verified, err := promoted.WindowsPackage()
	if err != nil || verified != p || !sameReleaseMetadata(a.Metadata, asset.Metadata) {
		return p, errors.New("Windows offer differs from the promoted release snapshot")
	}
	return p, nil
}

func sameReleaseMetadata(a, b map[string]any) bool {
	for _, key := range []string{"channel", "candidate_id", "artifact_manifest_digest", "destination_revision_id", "authorization_epoch", "readiness_review_key", "release_id", "requires_entitlement", desktopupdate.WindowsDigest} {
		left, err := json.Marshal(a[key])
		if err != nil {
			return false
		}
		right, err := json.Marshal(b[key])
		if err != nil || !bytes.Equal(left, right) {
			return false
		}
	}
	return true
}

func (r CommitArtifactRequest) validateWindowsCommit(bundle string, size int64) error {
	if r.Platform != "windows" || r.ReleaseID == "" {
		if r.Metadata[desktopupdate.WindowsMetadata] != nil || r.Metadata[desktopupdate.WindowsDigest] != nil {
			return errors.New("Windows release metadata requires a release-bound Windows installer")
		}
		return nil
	}
	a := Artifact{BundleKey: bundle, AppKey: r.AppKey, Platform: r.Platform, ReleaseID: r.ReleaseID, ReleaseVersion: r.ReleaseVersion, GitCommitHash: r.GitCommitHash,
		SHA256: r.SHA256, SHA512: r.SHA512, SizeBytes: size, OriginalFilename: r.OriginalFilename, Metadata: r.Metadata}
	_, err := a.WindowsPackage()
	return err
}

func checkWindowsPromotion(a Artifact, req ChannelPromotionRequest) error {
	if a.Platform != "windows" {
		if a.Metadata[desktopupdate.WindowsMetadata] != nil || a.Metadata[desktopupdate.WindowsDigest] != nil {
			return errors.New("Windows package cannot be promoted as another platform")
		}
		return nil
	}
	if req.ReleaseID == "" || req.WindowsPackageDigest == "" || a.Metadata[desktopupdate.WindowsDigest] != req.WindowsPackageDigest {
		return errors.New("Windows promotion requires the release owner's exact signed package digest")
	}
	channel := req.VariantKey
	if channel == "default" {
		channel = "stable"
	}
	if a.Metadata["channel"] != channel {
		return errors.New("Windows package channel differs from the approved destination")
	}
	p, err := a.WindowsPackage()
	if err != nil {
		return err
	}
	for id, n := range req.ArtifactIDs {
		if n == a.ID && id != "windows" && id != p.TargetID {
			return errors.New("the Windows promotion requested a different target")
		}
	}
	return nil
}

// The transaction already holds the channel-head lock. Reopen its exact
// managed offer while it is still current, including the immutable package.
// Equal version labels on two different installer builds are ambiguous.
func verifyWindowsPredecessor(ctx context.Context, tx *sql.Tx, req ChannelPromotionRequest, currentSet []byte, next Artifact) error {
	var ids map[string]int64
	if req.ExpectedRevision <= 0 || req.WindowsPredecessorDigest == "" || json.Unmarshal(currentSet, &ids) != nil || ids["windows"] <= 0 {
		return errors.New("Windows update requires the serving predecessor")
	}
	prior := Artifact{ID: ids["windows"], BundleKey: req.BundleKey, AppKey: req.AppKey, Platform: "windows"}
	offer := Asset{ArtifactID: &prior.ID, BundleKey: req.BundleKey, AppKey: req.AppKey, Platform: "windows", VariantKey: req.VariantKey}
	var metadata, snapshot []byte
	err := tx.QueryRowContext(ctx, `
		SELECT a.release_id, a.release_version, a.sha256, a.sha512, a.metadata, a.size_bytes,
		       a.git_commit_hash, a.original_filename, d.release_version, d.checksum, d.requires_entitlement, d.metadata
		FROM download_artifacts a JOIN download_assets d
		  ON d.bundle_key=a.bundle_key AND d.app_key=a.app_key AND d.platform=a.platform AND d.artifact_id=a.id
		WHERE a.bundle_key=$1 AND a.app_key=$2 AND a.platform='windows' AND a.id=$3
		  AND d.variant_key=$4 AND d.artifact_source='managed' AND NOT EXISTS (
		    SELECT 1 FROM download_channel_halts h WHERE h.bundle_key=a.bundle_key AND h.app_key=a.app_key
		      AND h.variant_key=d.variant_key AND (h.halted OR h.withdrawn_at IS NOT NULL)
		  )
		FOR UPDATE OF d
	`, req.BundleKey, req.AppKey, prior.ID, req.VariantKey).Scan(
		&prior.ReleaseID, &prior.ReleaseVersion, &prior.SHA256, &prior.SHA512, &metadata, &prior.SizeBytes,
		&prior.GitCommitHash, &prior.OriginalFilename, &offer.ReleaseVersion, &offer.Checksum, &offer.RequiresEntitlement, &snapshot)
	if err != nil {
		return fmt.Errorf("read active Windows predecessor: %w", err)
	}
	if json.Unmarshal(metadata, &prior.Metadata) != nil || json.Unmarshal(snapshot, &offer.Metadata) != nil {
		return errors.New("invalid Windows predecessor snapshot")
	}
	channel, _ := next.Metadata["channel"].(string)
	target, _ := next.Metadata["target_id"].(string)
	if _, err := prior.WindowsOffer(&offer, req.BundleKey, req.AppKey, channel, target); err != nil {
		return fmt.Errorf("check serving Windows package: %w", err)
	}
	if prior.Metadata[desktopupdate.WindowsDigest] != req.WindowsPredecessorDigest || prior.ReleaseID == next.ReleaseID ||
		!desktopupdate.NewerVersion(next.ReleaseVersion, prior.ReleaseVersion) {
		return errors.New("Windows update differs from the reviewed predecessor or does not advance its version")
	}
	return nil
}
