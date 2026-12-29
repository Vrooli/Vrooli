package shops

import (
	"bytes"
	"context"
	"deployment-manager/deployments"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/office"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/shops"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/targetmodel"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"
)

type Website struct {
	DesktopTarget func(context.Context, *profiles.Profile) (releases.DesktopCandidate, error)
	Auth          authn.Config
	Office        *office.Service
	Listings      *listing.Service
	Profiles      profiles.Repository
	Config        profiles.LPBSReleaseConfigRepository
	Reviews       interface {
		Get(context.Context, string) (*readiness.Review, error)
	}
	Releases   *releases.SQLRepository
	Operations *releases.Handler
	Shopper    *shopper.Service
	Ledger     shops.Ledger
	Client     interface {
		deployments.LPBSRecoveryClient
		GetChannelHead(context.Context, *deployments.Promotion) (*deployments.ChannelHead, error)
	}
}

func (a Website) desktopCandidate(ctx context.Context, profile *profiles.Profile) (releases.DesktopCandidate, error) {
	if a.DesktopTarget != nil {
		return a.DesktopTarget(ctx, profile)
	}
	return releases.DesktopCandidateFor(profile.Scenario, profile.ID), nil
}

func (a Website) Gate(ctx context.Context, release *releases.Release, app, platform, digest, previousVersion string) (ramp.ShopRequest, error) {
	q, err := a.Ledger.AuthorizedOpen(ctx, release.IdempotencyKey, release.ProfileID, app, platform, release.ReleaseVersion, digest, release.Channel, release.ReadinessReviewKey)
	if err != nil {
		return q, fmt.Errorf("operator decision for this file is missing: %w", err)
	}
	if a.Office == nil || a.Listings == nil || a.Shopper == nil {
		return q, errors.New("cannot check seller papers")
	}
	draft, err := a.Listings.Get(ctx, app)
	if err != nil {
		return q, errors.New("cannot check the listing")
	}
	needs, err := a.Office.ReleaseParts(ctx, q.Shop, platform, draft)
	if err != nil || len(needs) > 0 {
		return q, errors.New("the seller and listing must meet current shop requirements")
	}
	previous, err := a.Shopper.VerifiedPredecessor(ctx, app, q.Shop, platform, q.Version, digest, draft.Price)
	if err != nil || previous == "" || previous != previousVersion {
		return q, errors.New("the shopper must verify this file and offer from the current website version")
	}
	return q, nil
}

func (a Website) Call(ctx context.Context, q ramp.ShopRequest) (string, string, error) {
	switch q.Action {
	case "report":
		return "unavailable", "Sales, reviews and crashes are not counted for this shop yet.", nil
	case "check":
		return "working", "Listing requirements are complete. Check the actual file before opening.", nil
	case "submit":
		return "working", "The website has no external review.", nil

	case "pack":
		state, message, _, err := a.pack(ctx, q)
		return state, message, err
	}

	return a.connected(ctx, q)
}

func (a Website) connected(ctx context.Context, q ramp.ShopRequest) (string, string, error) {
	profile, err := a.Profiles.Get(ctx, q.Profile)
	if err != nil || profile == nil || profile.Scenario != q.App || profile.ID != q.Profile {
		return "refused", "Choose the deployment profile for this app.", nil
	}
	cfg, err := a.Config.Get(ctx, q.Profile)
	if err != nil || cfg == nil || cfg.LPBSAppKey == "" || cfg.LPBSRemoteProfile == "" {
		return "refused", "Connect the website to this profile.", nil
	}

	return a.dispatch(ctx, q, cfg)
}

func (a Website) dispatch(ctx context.Context, q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig) (string, string, error) {
	if q.Audience == "first_ten" && q.Action == "halt" {
		return a.stopTrial(ctx, q, cfg)
	}
	switch q.Action {
	case "status":
		return a.status(ctx, q, cfg)
	case "observe":
		return observe(ctx, publicClient(), cfg.LPBSDomain, cfg.LPBSAppKey, q)
	case "open", "put":
		return a.publish(ctx, q, cfg)
	case "halt", "withdraw", "restore":
		return a.recover(ctx, q)
	}
	return "refused", "Unknown website action.", nil
}

func (a Website) stopTrial(ctx context.Context, q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig) (string, string, error) {
	owner, ok := a.Client.(deployments.TrialOwner)
	if !ok {
		return "refused", "The website cannot read this trial.", nil
	}
	summary, err := owner.WebsiteTrial(ctx, cfg.LPBSRemoteProfile, deployments.TrialChange{AppKey: cfg.LPBSAppKey, Platform: q.Platform, Variant: "default", Revision: q.Predecessor, Action: "stop", ExpectedID: q.TrialArtifact})
	if err != nil {
		return "", "", err
	}
	return "halted", "Stopped the trial of " + summary.Version + ". The public channel has not changed.", nil
}

func (a Website) status(ctx context.Context, q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig) (string, string, error) {
	head, err := a.Client.GetChannelHead(ctx, &deployments.Promotion{AppKey: cfg.LPBSAppKey, RemoteProfile: cfg.LPBSRemoteProfile, Channel: q.Channel})
	if err != nil {
		return "", "", err
	}
	if head.Withdrawn {
		return "closed", "The website has withdrawn this version.", nil
	}
	if head.Halted {
		return "halted", "The website paused new offers.", nil
	}
	return "working", fmt.Sprintf("Website revision %d. Check the public download to confirm availability.", head.Revision), nil
}

func (a Website) publish(ctx context.Context, q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig) (string, string, error) {
	review, err := a.Reviews.Get(ctx, q.ApprovalID)
	if err != nil || review == nil || review.Key != q.ApprovalID || review.Status != readiness.ReviewApproved && (q.Action != "open" || review.Status != readiness.ReviewPromoted) {
		return "refused", "An approved release review is required.", nil
	}

	i := review.Identity
	file, reason := a.approvedFile(ctx, q, cfg, i)
	if reason != "" {
		return "refused", reason, nil
	}
	if q.Action == "put" {
		return a.upload(ctx, q, cfg, i, file.digest)
	}
	return a.open(ctx, q, cfg, review, file)
}

func websiteReviewMismatch(q ramp.ShopRequest, i readiness.ReviewIdentity) string {
	if i.Scenario != q.App || i.ProfileID != q.Profile || i.Channel != q.Channel || len(i.Targets) != 1 {
		return "The review must cover only this app and platform."
	}
	os, _, err := targetmodel.ProjectDesktopPlatform(i.Targets[0])
	if err != nil || os != q.Platform {
		return "Choose a review for this platform."
	}

	return ""
}

type approvedWebsiteFile struct{ digest, revision string }

// A matching digest locates a possible review. Only the immutable release
// records can confirm that it still covers this source, file and website.
func (a Website) approvedFile(ctx context.Context, q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig, i readiness.ReviewIdentity) (approvedWebsiteFile, string) {
	if reason := websiteReviewMismatch(q, i); reason != "" {
		return approvedWebsiteFile{}, reason
	}
	key, err := i.Key()
	if err != nil || key != q.ApprovalID || i.CandidateID == "" || a.Releases == nil {
		return approvedWebsiteFile{}, "The approval no longer matches this release."
	}
	destination, err := a.Releases.GetDestinationRevision(ctx, i.DestinationRevisionID)
	if err != nil || destination == nil || !siteMatches(q, cfg, destination.Revision) {
		return approvedWebsiteFile{}, "The approved site has changed."
	}
	candidate, err := a.Releases.GetCandidate(ctx, i.CandidateID)
	if err != nil || candidate == nil || candidate.ArtifactManifestDigest != i.ArtifactDigest ||
		candidate.Candidate.SourceRevision != i.CandidateCommit || len(candidate.Candidate.Artifacts) != 1 {
		return approvedWebsiteFile{}, "The approved build has changed."
	}
	file := candidate.Candidate.Artifacts[0]
	if file.Target.ID != i.Targets[0] || strings.TrimPrefix(file.Digest, "sha256:") != strings.TrimPrefix(q.Digest, "sha256:") {
		return approvedWebsiteFile{}, "This file is outside the approved release."
	}

	return approvedWebsiteFile{digest: file.Digest, revision: destination.Revision.ExpectedChannelRevision}, ""
}

func siteMatches(q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig, d releases.DestinationRevision) bool {
	return cfg != nil && cfg.ProfileID == q.Profile && cfg.LPBSAppKey != "" && cfg.LPBSRemoteProfile != "" && d.Kind == "lpbs" && d.DestinationID == cfg.LPBSRemoteProfile && d.Channel == q.Channel && d.ConfigurationDigest == cfg.ConfigurationDigest()
}

// A failed lookup affects this shop alone. Keep the rest of the Street usable.
func (a Website) updateBlocker(ctx context.Context, q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig, file approvedWebsiteFile, previous string) string {
	revision, err := strconv.ParseInt(strings.TrimSpace(file.revision), 10, 64)
	if err != nil || revision <= 0 {
		return "Refresh the release review with the current website revision."
	}
	if q.Predecessor != 0 && q.Predecessor != revision {
		return "Refresh Versions before choosing who gets this update."
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	head, err := deployments.ReadActiveHead(ctx, a.Client, &deployments.Promotion{AppKey: cfg.LPBSAppKey, RemoteProfile: cfg.LPBSRemoteProfile, Channel: q.Channel}, revision)
	switch err {
	case nil:
	case deployments.ErrWebsiteRevisionChanged:
		return "Refresh the release review. The website changed after approval."
	case deployments.ErrWebsiteInactive:
		return "Check why the website stopped offering this version."
	default:
		return "Check the website connection and try again."
	}
	version, err := head.Predecessor(q.Platform, q.Version)
	if err != nil {
		return "The website must confirm which version customers can update from."
	}
	if version != previous {
		return "Run the shopper again from the version currently offered on the website."
	}
	return ""
}

func (a Website) upload(ctx context.Context, q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig, i readiness.ReviewIdentity, digest string) (string, string, error) {
	client, err := deployments.NewDesktopPackagerClient(func(string, map[string]any) {})
	if err != nil {
		return "", "", err
	}
	result, err := client.RunPublishPipelineConnect(ctx, &deployments.PublishPipelineRequest{ScenarioName: q.App, Platforms: i.Targets, Channel: q.Channel, ReleaseVersion: q.Version, ExpectedArtifactDigests: map[string]string{i.Targets[0]: digest}, DeployConfig: &deployments.PublishDeployConfig{ProfileID: q.Profile, ScenarioName: deployments.LPBSScenarioSlug, RemoteProfile: cfg.LPBSRemoteProfile, AppKey: cfg.LPBSAppKey, UpdateURL: cfg.UpdateURL, Channel: q.Channel}})
	if err != nil {
		return "", "", err
	}
	return "working", "Private upload started: " + result.PipelineID, nil
}

func (a Website) verifiedPredecessor(ctx context.Context, app, shop, platform, version, digest string) (string, error) {
	if a.Listings == nil || a.Shopper == nil {
		return "", errors.New("cannot check the listing and shopper evidence")
	}
	draft, err := a.Listings.Get(ctx, app)
	if err != nil {
		return "", err
	}
	return a.Shopper.VerifiedPredecessor(ctx, app, shop, platform, version, digest, draft.Price)
}

func (a Website) open(ctx context.Context, q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig, review *readiness.Review, file approvedWebsiteFile) (string, string, error) {
	i := review.Identity
	previous, err := a.verifiedPredecessor(ctx, q.App, q.Shop, q.Platform, q.Version, q.Digest)
	if err != nil || previous == "" {
		return "refused", "The shopper must verify this file and the current offer first.", nil
	}
	if review.Status == readiness.ReviewPromoted {
		if q.Audience == "first_ten" {
			return "refused", "Choose a new approved build for the first ten.", nil
		}
		return a.reopen(ctx, q, cfg, i)
	}
	if reason := a.updateBlocker(ctx, q, cfg, file, previous); reason != "" {
		return "refused", reason, nil
	}
	if err := a.checkAudience(ctx, q, cfg); err != nil {
		return "refused", err.Error(), nil
	}
	return runOwner(ctx, a.Operations.Start, "id", q.Profile, releases.StartRequest{Channel: q.Channel, GitCommitHash: i.CandidateCommit, ArtifactDigest: i.ArtifactDigest, CandidateID: i.CandidateID, DestinationRevisionID: i.DestinationRevisionID, AuthorizationEpoch: i.AuthorizationEpoch, IdempotencyKey: q.Key, ReadinessReviewKey: q.ApprovalID, ReleaseVersion: q.Version, ReleaseNotes: q.Note, Platforms: i.Targets})
}

func (a Website) recover(ctx context.Context, q ramp.ShopRequest) (string, string, error) {
	release, err := a.Releases.Get(ctx, q.ApprovalID)
	if err != nil || release == nil || release.ReleaseVersion != q.Version || release.ProfileID != q.Profile || release.Channel != q.Channel || q.Note == "" {
		return "refused", "Select the exact release and confirm this change.", nil
	}

	if reason := a.recoveryMismatch(ctx, q, release); reason != "" {
		return "refused", reason, nil
	}
	action := q.Action
	if action == "restore" {
		action = "rollback"
	}
	return runOwner(ctx, a.Operations.Recover, "release_id", release.ID, releases.RecoveryRequest{ReviewKey: release.ReadinessReviewKey, CandidateID: release.CandidateID, DestinationRevisionID: release.DestinationRevisionID, Action: action, Confirmation: q.Note, IdempotencyKey: q.Key, ExpectedPredecessor: q.Predecessor, DataCompatibility: q.Compatibility})
}

func (a Website) recoveryMismatch(ctx context.Context, q ramp.ShopRequest, release *releases.Release) string {
	candidate, err := a.Releases.GetCandidate(ctx, release.CandidateID)
	if err != nil || candidate == nil || len(candidate.Candidate.Artifacts) != 1 {
		return "Recovery requires the exact published file."
	}
	file := candidate.Candidate.Artifacts[0]
	os, _, err := targetmodel.ProjectDesktopPlatform(file.Target.ID)
	if err != nil || os != q.Platform || strings.TrimPrefix(file.Digest, "sha256:") != strings.TrimPrefix(q.Digest, "sha256:") {
		return "This release does not match the platform and file you selected."
	}

	return ""
}

// Both transports delegate to the same release handler, preserving authorization,
// candidate checks, durable operation IDs and recovery receipts.
func runOwner(ctx context.Context, owner http.HandlerFunc, param, id string, body any) (string, string, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "/", bytes.NewReader(payload))
	if err != nil {
		return "", "", err
	}
	response := httptest.NewRecorder()
	owner(response, mux.SetURLVars(req, map[string]string{param: id}))
	if response.Code >= 500 {
		return "", "", errors.New("release owner unavailable")
	}
	if response.Code >= 400 {
		return "refused", "The release owner declined this change. Check the review and destination.", nil
	}
	var receipt struct {
		ReleaseID   string                   `json:"release_id"`
		Receipt     releases.RecoveryReceipt `json:"receipt"`
		OperationID string                   `json:"operation_id"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil {
		return "", "", err
	}
	switch receipt.Receipt.Outcome {
	case "halted":
		return "halted", "Updates stopped. Existing customers keep access.", nil
	case "withdrawn":
		return "waiting", "Withdrawal recorded. Check the public download.", nil
	case "rolled_back":
		return "waiting", "Earlier files restored. Check the public download.", nil
	}
	if receipt.OperationID != "" {
		return "waiting", "Release queued: " + receipt.ReleaseID, nil
	}
	return "", "", errors.New("owner receipt is incomplete")
}

// A closed shop may resume the same head without re-uploading or advancing
// its revision. Refuse if another release took its place.
func (a Website) reopen(ctx context.Context, q ramp.ShopRequest, cfg *profiles.LPBSReleaseConfig, i readiness.ReviewIdentity) (string, string, error) {
	var id string
	err := a.Ledger.DB.QueryRowContext(ctx, `SELECT id FROM releases WHERE profile_id=? AND channel=? AND release_version=? AND readiness_review_key=? AND status='published' ORDER BY created_at DESC LIMIT 1`, q.Profile, q.Channel, q.Version, q.ApprovalID).Scan(&id)
	if err != nil {
		return "refused", "No published version matches this review.", nil
	}

	release, err := a.Releases.Get(ctx, id)
	if err != nil || !publishedFileMatches(release, i) {
		return "refused", "The approved file has changed.", nil
	}

	head, err := a.Client.GetChannelHead(ctx, &deployments.Promotion{AppKey: cfg.LPBSAppKey, RemoteProfile: cfg.LPBSRemoteProfile, Channel: q.Channel})
	if err != nil {
		return "", "", err
	}
	if !head.Halted || len(head.ArtifactIDs) != 1 || head.ArtifactIDs[q.Platform] != release.Platforms[0].LPBSArtifactID {
		return "refused", "The website has moved to another version.", nil
	}
	variant := q.Channel
	if variant == "stable" {
		variant = "default"
	}
	reason := fmt.Sprintf("Resume %s %s on %s", q.App, q.Version, q.Shop)
	_, err = a.Client.HaltChannel(ctx, &deployments.LPBSRecoveryRequest{AppKey: cfg.LPBSAppKey, RemoteProfile: cfg.LPBSRemoteProfile, VariantKey: variant, ExpectedRevision: head.Revision, Confirmation: reason, Reason: reason, Halted: false})
	if err != nil {
		return "", "", err
	}
	return "waiting", "The website resumed offers. Check the public download.", nil
}

func publishedFileMatches(release *releases.Release, i readiness.ReviewIdentity) bool {
	return release != nil && len(i.Targets) == 1 && len(release.Platforms) == 1 &&
		release.Platforms[0].Platform == i.Targets[0] && release.Platforms[0].LPBSArtifactID > 0 &&
		release.GitCommitHash == i.CandidateCommit && release.ArtifactDigest == i.ArtifactDigest &&
		release.CandidateID == i.CandidateID && release.DestinationRevisionID == i.DestinationRevisionID &&
		release.AuthorizationEpoch == i.AuthorizationEpoch
}
