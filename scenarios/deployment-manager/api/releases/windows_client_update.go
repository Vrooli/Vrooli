package releases

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/desktopupdate"
	"github.com/vrooli/api-core/targetmodel"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

// WindowsClientReadback contains no local paths or saved user data.
type WindowsClientReadback struct {
	desktopupdate.WindowsInventory
	FromVersion  string `json:"from_version"`
	SavedTask    string `json:"saved_task"`
	ReopenedTask string `json:"reopened_task"`
}

func (w *WindowsClientReadback) Proto() *releasesv1.WindowsClientReadback {
	if w == nil {
		return nil
	}
	return &releasesv1.WindowsClientReadback{
		Installer: w.Installer, InstallerBytes: w.InstallerBytes, Download: w.Download, Executable: w.Executable,
		Uninstaller: w.Uninstaller, Payload: w.Payload, Files: w.Files, Bytes: w.Bytes, FromVersion: w.FromVersion,
		SavedTask: w.SavedTask, ReopenedTask: w.ReopenedTask,
	}
}

func windowsReadbackFromProto(w *releasesv1.WindowsClientReadback) *WindowsClientReadback {
	if w == nil {
		return nil
	}
	return &WindowsClientReadback{
		WindowsInventory: desktopupdate.WindowsInventory{Installer: w.Installer, InstallerBytes: w.InstallerBytes, Download: w.Download,
			Executable: w.Executable, Uninstaller: w.Uninstaller, Payload: w.Payload, Files: w.Files, Bytes: w.Bytes},
		FromVersion: w.FromVersion, SavedTask: w.SavedTask, ReopenedTask: w.ReopenedTask,
	}
}

func windowsTarget(id string) bool {
	platform, _, err := targetmodel.ProjectDesktopPlatform(id)
	return err == nil && platform == "windows"
}

func windowsRelease(rel *Release) bool {
	if rel.CandidateID == "" {
		return false
	}
	for _, p := range rel.Platforms {
		if windowsTarget(p.Platform) {
			return true
		}
	}
	return false
}

// The approval selects the deployed predecessor. Looking up the most recent
// release on the channel instead could silently authorize a different update
// by the time a client reconnects.
func (r *SQLRepository) reviewedPredecessor(ctx context.Context, rel *Release, reviewStatus string) (string, error) {
	var previous string
	err := r.db.QueryRowContext(ctx, `
		SELECT p.id FROM readiness_reviews v
		JOIN readiness_review_release_bindings b ON b.review_key = v.review_key
		JOIN releases p ON p.id = v.predecessor_release_id
		WHERE v.review_key = $1 AND v.profile_id = $2 AND v.channel = $3
		  AND v.candidate_commit = $4 AND v.artifact_digest = $5
		  AND b.candidate_id = $6 AND b.destination_revision_id = $7 AND b.authorization_epoch = $8
		  AND v.status = $9 AND v.comparison_mode = 'comparable'
		  AND v.approved_at IS NOT NULL AND v.approved_by <> ''
		  AND p.profile_id = v.profile_id AND p.channel = v.channel
		  AND p.git_commit_hash = v.predecessor_commit AND p.artifact_digest = v.predecessor_artifact_digest
	`, rel.ReadinessReviewKey, rel.ProfileID, rel.Channel, rel.GitCommitHash, rel.ArtifactDigest,
		rel.CandidateID, rel.DestinationRevisionID, rel.AuthorizationEpoch, reviewStatus).Scan(&previous)
	if err != nil || previous == rel.ID {
		return "", errors.New("no matching reviewed predecessor for this Windows release")
	}
	return previous, nil
}

// WindowsPromotionPredecessor pins the reviewed update source before staging.
// Its package identity is also checked by the channel owner under the head lock.
func (r *SQLRepository) WindowsPromotionPredecessor(ctx context.Context, releaseID, target string) (string, error) {
	rel, err := r.Get(ctx, releaseID)
	if err != nil || (rel.Status != StatusPending && rel.Status != StatusPublishing) ||
		!windowsTarget(target) || len(rel.Platforms) != 1 || rel.Platforms[0].Platform != target {
		return "", errors.New("missing exact target for a Windows update")
	}
	review, err := r.GetReview(ctx, rel.ReadinessReviewKey)
	request := StartRequest{CandidateID: rel.CandidateID, DestinationRevisionID: rel.DestinationRevisionID,
		ReadinessReviewKey: rel.ReadinessReviewKey, AuthorizationEpoch: rel.AuthorizationEpoch}
	if err != nil || review.checkStart(request, rel.Channel, []string{target}, rel.CandidateID, rel.DestinationRevisionID) != nil {
		return "", errors.New("Windows update review is missing, revoked or stale")
	}
	id, err := r.reviewedPredecessor(ctx, rel, "approved")
	if err != nil {
		return "", err
	}
	previous, _, err := r.windowsPublication(ctx, id, target, time.Now().UTC(), false)
	if err != nil {
		return "", fmt.Errorf("verify serving Windows predecessor: %w", err)
	}
	if !desktopupdate.NewerVersion(rel.ReleaseVersion, previous.ReleaseVersion) {
		return "", errors.New("Windows updates require a newer installer version")
	}
	record, err := r.GetCandidate(ctx, previous.CandidateID)
	if err != nil {
		return "", err
	}
	return record.Candidate.WindowsPackageDigest(target, previous.ReleaseVersion)
}

// An authenticated, measured successor must agree with both the SHA-512
// publication receipt and the signed candidate. The installed executable and
// the outer installer are different artifacts.
func (r *SQLRepository) windowsPublication(ctx context.Context, releaseID, target string, at time.Time, predecessor bool) (*Release, desktopupdate.WindowsInventory, error) {
	var empty desktopupdate.WindowsInventory
	rel, err := r.Get(ctx, releaseID)
	if err != nil || (rel.Status != StatusPublished && !(predecessor && rel.Status == StatusSuperseded)) || rel.PublishedAt == nil || at.Before(*rel.PublishedAt) ||
		len(rel.Platforms) != 1 || rel.Platforms[0].Platform != target || rel.Platforms[0].Status != PlatformStatusPublished {
		return nil, empty, errors.New("Windows package is not published for the observed release and target")
	}
	review, err := r.GetReview(ctx, rel.ReadinessReviewKey)
	request := StartRequest{CandidateID: rel.CandidateID, DestinationRevisionID: rel.DestinationRevisionID,
		ReadinessReviewKey: rel.ReadinessReviewKey, AuthorizationEpoch: rel.AuthorizationEpoch}
	if err != nil || review.checkStart(request, rel.Channel, []string{target}, rel.CandidateID, rel.DestinationRevisionID) != nil ||
		review.ApprovedAt.After(*rel.PublishedAt) {
		return nil, empty, errors.New("Windows publication review is missing, revoked or does not cover this target")
	}
	pub, err := r.ListPublicationReceipts(ctx, rel.ID)
	if err != nil || len(pub) != 1 || !pub[0].TrustedPublication() || !matchesReleasePublication(rel, pub[0]) ||
		pub[0].Producer != "deployment-manager/website" || pub[0].TargetID != target || at.Before(pub[0].ObservedAt) {
		return nil, empty, errors.New("missing Windows website publication receipt")
	}
	record, err := r.GetCandidate(ctx, rel.CandidateID)
	if err != nil || record.ArtifactManifestDigest != rel.ArtifactDigest || record.Candidate.SourceRevision != rel.GitCommitHash {
		return nil, empty, errors.New("the Windows candidate differs from the published release")
	}
	pkg, err := record.Candidate.windowsPackage(target, rel.ReleaseVersion)
	if err != nil {
		return nil, empty, err
	}
	inventory, err := pkg.Inventory(pub[0].ArtifactDigest)
	return rel, inventory, err
}

func (r *SQLRepository) verifyWindowsReceipt(ctx context.Context, releaseID string, update ClientUpdateReceipt) error {
	w := update.Windows
	if !windowsTarget(update.TargetID) || w == nil || update.Producer != "scenario-to-desktop" ||
		update.ObservedAt.After(time.Now().UTC()) || !update.TrustedUpdate() {
		return errors.New("Windows client update requires an observed desktop owner readback")
	}
	witness, ok := strings.CutPrefix(w.SavedTask, "sha256:")
	if !ok || len(witness) != 64 || strings.Trim(witness, "0123456789abcdef") != "" || w.SavedTask != w.ReopenedTask {
		return errors.New("Windows client did not reopen the saved task")
	}
	rel, next, err := r.windowsPublication(ctx, releaseID, update.TargetID, update.ObservedAt, false)
	if err != nil {
		return err
	}
	if update.CandidateID != rel.CandidateID || update.VerifiedVersion != rel.ReleaseVersion || update.SuccessorDigest != next.Installer ||
		w.WindowsInventory != next || !desktopupdate.NewerVersion(rel.ReleaseVersion, w.FromVersion) {
		return errors.New("Windows client readback differs from the published successor")
	}
	id, err := r.reviewedPredecessor(ctx, rel, "promoted")
	if err != nil {
		return err
	}
	previous, before, err := r.windowsPublication(ctx, id, update.TargetID, *rel.PublishedAt, true)
	if err != nil {
		return fmt.Errorf("check reviewed predecessor: %w", err)
	}
	if previous.ReleaseVersion != w.FromVersion || before.Executable != update.PredecessorRef {
		return errors.New("Windows client's executable differs from the reviewed predecessor")
	}
	return nil
}

// This projection is never serialized or accepted from a caller. Reload the
// two owners on every ledger read so stale and historical rows remain visible
// without certifying an installation from stale data.
type verifiedWindowsUpdate struct {
	releaseID string
	receipt   ClientUpdateReceipt
}

func matchesWindowsUpdate(rel *Release, receipt ClientUpdateReceipt, publication PublicationReceipt) bool {
	verified := receipt.windowsVerified
	if verified == nil || verified.releaseID != rel.ID || receipt.Windows == nil ||
		!sameClientUpdateReceipt(verified.receipt, receipt) || receipt.VerifiedVersion != rel.ReleaseVersion ||
		receipt.ObservedAt.Before(publication.ObservedAt) {
		return false
	}
	digest, err := desktopupdate.ElectronSHA512(publication.ArtifactDigest)
	return err == nil && receipt.Windows.Download == "sha512:"+digest
}
