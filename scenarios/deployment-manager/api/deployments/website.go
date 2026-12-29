package deployments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"deployment-manager/profiles"
	"deployment-manager/releases"

	"github.com/vrooli/api-core/desktopupdate"
	"github.com/vrooli/api-core/targetmodel"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

type Promotion struct {
	WindowsPredecessorDigest                                                                                                                string
	WindowsPackageDigest                                                                                                                    string
	ExpectedRevision                                                                                                                        *int64
	RemoteProfile, AppKey, Channel, ReleaseID, ArtifactManifestDigest, CandidateID, DestinationRevisionID, ReadinessReviewKey, ReleaseNotes string
	AuthorizationEpoch                                                                                                                      uint64
}

func (c *lazyLPBSReleaseClient) PromoteChannel(ctx context.Context, req *Promotion, artifacts []PipelineDeployArtifact) error {
	client, err := c.resolve()
	if err != nil {
		return err
	}
	return client.PromoteChannel(ctx, req, artifacts)
}
func (c *HTTPLPBSReleaseClient) adminRequest(ctx context.Context, method, path string, payload any) ([]byte, error) {
	status, data, err := c.websiteRequest(ctx, method, path, payload, true)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("website request returned status %d", status)
	}
	return data, nil
}

type ChannelHead struct {
	ArtifactVersions map[string]string `json:"artifact_versions,omitempty"`
	Halted           bool              `json:"halted"`
	Withdrawn        bool              `json:"withdrawn"`
	AppKey           string            `json:"app_key"`
	VariantKey       string            `json:"variant_key"`
	ArtifactIDs      map[string]int64  `json:"artifact_ids"`
	Revision         int64             `json:"revision"`
}

// ChannelPromotionReceipt is the destination-owned proof that the complete
// artifact set advanced from the revision Deployment Manager observed. Release-bound
// promotion also echoes the exact identity that authorized the effect.
type ChannelPromotionReceipt struct {
	WindowsPredecessorDigest string           `json:"windows_predecessor_digest,omitempty"`
	WindowsPackageDigest     string           `json:"windows_package_digest,omitempty"`
	AppKey                   string           `json:"app_key"`
	VariantKey               string           `json:"variant_key"`
	Revision                 int64            `json:"revision"`
	PredecessorRevision      int64            `json:"predecessor_revision"`
	ArtifactIDs              map[string]int64 `json:"artifact_ids"`
	ReleaseID                string           `json:"release_id,omitempty"`
	ArtifactManifestDigest   string           `json:"artifact_manifest_digest,omitempty"`
	CandidateID              string           `json:"candidate_id,omitempty"`
	DestinationRevisionID    string           `json:"destination_revision_id,omitempty"`
	AuthorizationEpoch       uint64           `json:"authorization_epoch,omitempty"`
	ReadinessReviewKey       string           `json:"readiness_review_key,omitempty"`
}

// GetChannelHead returns the current destination revision. A missing head is
// the initial revision zero and is safe for the first commercial promotion.
func (c *HTTPLPBSReleaseClient) GetChannelHead(ctx context.Context, req *Promotion) (*ChannelHead, error) {
	variantKey := lpbsVariantKey(req.Channel)
	path := "/admin/download-channels/head?app_key=" + url.QueryEscape(req.AppKey) + "&variant_key=" + url.QueryEscape(variantKey)
	body, err := (ramp.WebsiteClient{Request: c.adminRequest}).ProxyRequest(ctx, req.RemoteProfile, "GET", path, nil)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "status 404") {
			return &ChannelHead{}, nil
		}
		return nil, fmt.Errorf("get channel head: %w", err)
	}
	var head ChannelHead
	if err := json.Unmarshal(body, &head); err != nil {
		return nil, fmt.Errorf("decode channel head: %w", err)
	}
	if head.Revision < 0 || (head.AppKey != "" && head.AppKey != req.AppKey) || (head.VariantKey != "" && head.VariantKey != variantKey) {
		return nil, fmt.Errorf("unexpected website head identity")
	}
	return &head, nil
}

func (c *HTTPLPBSReleaseClient) PromoteChannel(ctx context.Context, req *Promotion, artifacts []PipelineDeployArtifact) error {
	if err := req.validate(); err != nil {
		return err
	}
	artifactIDs, err := projectPromotionArtifacts(artifacts)
	if err != nil {
		return err
	}
	if len(artifactIDs) == 0 {
		return fmt.Errorf("promotion requires at least one artifact")
	}
	if (artifactIDs["windows"] > 0) != (req.WindowsPackageDigest != "") || (artifactIDs["windows"] > 0) != (req.WindowsPredecessorDigest != "") {
		return fmt.Errorf("Windows promotion requires the reviewed package identity and an uploaded Windows target together")
	}
	if req.WindowsPackageDigest != "" && req.WindowsPackageDigest == req.WindowsPredecessorDigest {
		return fmt.Errorf("Windows update requires a distinct predecessor package")
	}
	for _, digest := range []string{req.WindowsPackageDigest, req.WindowsPredecessorDigest} {
		if digest == "" {
			continue
		}
		value, ok := strings.CutPrefix(digest, "sha256:")
		if !ok || len(value) != 64 || strings.Trim(value, "0123456789abcdef") != "" {
			return fmt.Errorf("invalid Windows package identity")
		}
	}
	head, err := c.GetChannelHead(ctx, req)
	if err != nil {
		return err
	}
	variantKey := lpbsVariantKey(req.Channel)
	if req.ExpectedRevision != nil && head.Revision != *req.ExpectedRevision {
		return fmt.Errorf("website revision changed after approval")
	}
	payload := map[string]interface{}{
		"app_key": req.AppKey, "variant_key": variantKey,
		"expected_revision": head.Revision, "artifact_ids": artifactIDs,
		"release_id": req.ReleaseID, "release_notes": req.ReleaseNotes,
		"artifact_manifest_digest": req.ArtifactManifestDigest,
		"candidate_id":             req.CandidateID,
		"destination_revision_id":  req.DestinationRevisionID,
		"authorization_epoch":      req.AuthorizationEpoch,
		"readiness_review_key":     req.ReadinessReviewKey,
	}
	if req.WindowsPackageDigest != "" {
		payload["windows_package_digest"] = req.WindowsPackageDigest
		payload["windows_predecessor_digest"] = req.WindowsPredecessorDigest
	}
	body, err := (ramp.WebsiteClient{Request: c.adminRequest}).ProxyRequest(ctx, req.RemoteProfile, "POST", "/admin/download-channels/promote", payload)
	if err != nil {
		return fmt.Errorf("promote channel: %w", err)
	}
	var receipt ChannelPromotionReceipt
	if err := json.Unmarshal(body, &receipt); err != nil {
		return fmt.Errorf("decode channel promotion receipt: %w", err)
	}
	if err := receipt.checkArtifacts(req.AppKey, variantKey, head.Revision, artifactIDs); err != nil {
		return err
	}
	return receipt.checkRelease(req)
}

func (req *Promotion) validate() error {
	if req == nil || req.ReleaseID == "" {
		return fmt.Errorf("release-bound upload request is required")
	}
	if strings.TrimSpace(req.ArtifactManifestDigest) == "" || strings.TrimSpace(req.CandidateID) == "" || strings.TrimSpace(req.DestinationRevisionID) == "" || req.AuthorizationEpoch == 0 || strings.TrimSpace(req.ReadinessReviewKey) == "" {
		return fmt.Errorf("release-bound promotion requires manifest, candidate, destination, authorization epoch, and readiness review identity")
	}
	return nil
}

func (receipt ChannelPromotionReceipt) checkArtifacts(appKey, variantKey string, previous int64, artifactIDs map[string]int64) error {
	if receipt.AppKey != appKey || receipt.VariantKey != variantKey || receipt.PredecessorRevision != previous || receipt.Revision != previous+1 {
		return fmt.Errorf("channel promotion receipt does not match observed predecessor")
	}
	if len(receipt.ArtifactIDs) != len(artifactIDs) {
		return fmt.Errorf("channel promotion receipt does not contain the complete artifact set")
	}
	for platform, artifactID := range artifactIDs {
		if receipt.ArtifactIDs[platform] != artifactID {
			return fmt.Errorf("channel promotion receipt artifact %q does not match request", platform)
		}
	}
	return nil
}

func (receipt ChannelPromotionReceipt) checkRelease(req *Promotion) error {
	if receipt.WindowsPredecessorDigest != req.WindowsPredecessorDigest || receipt.WindowsPackageDigest != req.WindowsPackageDigest || receipt.ReleaseID != req.ReleaseID || receipt.ArtifactManifestDigest != req.ArtifactManifestDigest || receipt.CandidateID != req.CandidateID || receipt.DestinationRevisionID != req.DestinationRevisionID || receipt.AuthorizationEpoch != req.AuthorizationEpoch || receipt.ReadinessReviewKey != req.ReadinessReviewKey {
		return fmt.Errorf("channel promotion receipt does not match release identity")
	}
	return nil
}

// projectPromotionArtifacts maps each uploaded target identifier to the
// operating-system platform the LPBS catalog keys on. It refuses an unknown
// target and refuses two architectures colliding on one platform, so a
// promotion can never silently drop an architecture.
func projectPromotionArtifacts(artifacts []PipelineDeployArtifact) (map[string]int64, error) {
	artifactIDs := make(map[string]int64, len(artifacts))
	resolvedTargets := make(map[string]string, len(artifacts))
	for _, artifact := range artifacts {
		if artifact.Platform == "" || artifact.ArtifactID <= 0 {
			return nil, fmt.Errorf("promotion artifact identity is incomplete")
		}
		osPlatform, _, err := targetmodel.ProjectDesktopPlatform(artifact.Platform)
		if err != nil {
			return nil, fmt.Errorf("promotion artifact platform %q: %w", artifact.Platform, err)
		}
		if prior, exists := resolvedTargets[osPlatform]; exists && prior != artifact.Platform {
			return nil, fmt.Errorf("promotion maps targets %q and %q to platform %q; one architecture per platform is supported", prior, artifact.Platform, osPlatform)
		}
		resolvedTargets[osPlatform] = artifact.Platform
		artifactIDs[osPlatform] = artifact.ArtifactID
	}
	return artifactIDs, nil
}

type WebsiteGate func(ctx context.Context, release *releases.Release, app, platform, digest, previousVersion string) (ramp.ShopRequest, error)

func (o *Orchestrator) WithWebsiteGate(gate WebsiteGate) { o.websiteGate = gate }

type ChannelReader interface {
	GetChannelHead(context.Context, *Promotion) (*ChannelHead, error)
}

type websitePublisher interface {
	ChannelReader
	PromoteChannel(context.Context, *Promotion, []PipelineDeployArtifact) error
}

func (o *Orchestrator) promoteWebsite(ctx context.Context, req DeployDesktopRequest, app, remote, key, channel string, artifacts []PipelineDeployArtifact) (*Trial, error) {
	owner, ok := o.lpbsClient.(websitePublisher)
	if !ok || o.websiteGate == nil {
		return nil, fmt.Errorf("website publication is not configured")
	}
	release, err := o.releasesRepo.Get(ctx, req.ReleaseID)
	if err != nil || !req.matchesWebsiteRelease(release, channel) {
		return nil, fmt.Errorf("website release identity changed")
	}
	revision, err := o.websiteRevision(ctx, req.DestinationRevisionID)
	if err != nil {
		return nil, err
	}
	head, err := ReadActiveHead(ctx, owner, &Promotion{AppKey: key, RemoteProfile: remote, Channel: channel}, revision)
	if err != nil {
		return nil, err
	}
	decision, err := o.websiteAudience(ctx, release, app, req.ExpectedArtifactDigests, artifacts, head)
	if err != nil {
		return nil, err
	}
	if decision.Predecessor != 0 && decision.Predecessor != revision {
		return nil, fmt.Errorf("website revision changed since the audience was selected")
	}
	// Upload may take long enough for a decision to expire or be revoked.
	// Recheck before either changing the public channel or opening a trial.
	if err := checkPromotionAuthority(ctx, req); err != nil {
		return nil, err
	}
	switch decision.Audience {
	case "first_ten":
		return o.beginTrial(ctx, decision, release, artifacts, remote, key, revision)
	case "", "everyone":
	default:
		return nil, fmt.Errorf("unknown release audience")
	}
	return nil, owner.PromoteChannel(ctx, &Promotion{WindowsPredecessorDigest: req.WindowsPredecessorDigest, WindowsPackageDigest: req.WindowsPackageDigest, ExpectedRevision: &revision, AppKey: key, RemoteProfile: remote, Channel: channel, ReleaseID: req.ReleaseID, ArtifactManifestDigest: req.ArtifactDigest, CandidateID: req.CandidateID, DestinationRevisionID: req.DestinationRevisionID, AuthorizationEpoch: req.AuthorizationEpoch, ReadinessReviewKey: req.ReadinessReviewKey, ReleaseNotes: release.ReleaseNotes}, artifacts)
}

func (req DeployDesktopRequest) matchesWebsiteRelease(release *releases.Release, channel string) bool {
	return release != nil && release.ID == req.ReleaseID && release.ProfileID == req.ProfileID &&
		release.ReadinessReviewKey == req.ReadinessReviewKey && release.ReleaseVersion == req.ReleaseVersion &&
		release.Channel == channel && req.matchesWebsiteCandidate(release)
}
func (req DeployDesktopRequest) matchesWebsiteCandidate(release *releases.Release) bool {
	return release.CandidateID == req.CandidateID && release.ArtifactDigest == req.ArtifactDigest &&
		release.DestinationRevisionID == req.DestinationRevisionID && release.AuthorizationEpoch == req.AuthorizationEpoch
}

var ErrWebsiteRevisionChanged = errors.New("the website changed after review")
var ErrWebsiteInactive = errors.New("the website is not offering this update path")

// ReadActiveHead checks the same approved snapshot during review and delivery.
// The website compares the revision again when committing the write.
func ReadActiveHead(ctx context.Context, owner ChannelReader, site *Promotion, revision int64) (*ChannelHead, error) {
	if owner == nil || revision <= 0 {
		return nil, fmt.Errorf("the review needs a current website revision")
	}
	head, err := owner.GetChannelHead(ctx, site)
	if err != nil || head == nil || head.AppKey != site.AppKey || head.VariantKey != lpbsVariantKey(site.Channel) {
		return nil, fmt.Errorf("cannot verify the website channel")
	}
	if head.Revision != revision {
		return nil, ErrWebsiteRevisionChanged
	}
	if head.Halted || head.Withdrawn {
		return nil, ErrWebsiteInactive
	}
	return head, nil
}

// Predecessor identifies the file customers can update from on this platform.
func (head *ChannelHead) Predecessor(platform, version string) (string, error) {
	previous := head.ArtifactVersions[platform]
	if head.ArtifactIDs[platform] <= 0 || strings.TrimSpace(previous) == "" || previous == version ||
		platform == "windows" && !desktopupdate.NewerVersion(version, previous) {
		return "", fmt.Errorf("cannot identify the previous website version for %s", platform)
	}
	return previous, nil
}

// A promotion changes a whole channel. Never let the last platform widen
// the audience granted for an earlier artifact in the same operation.
func (o *Orchestrator) websiteAudience(ctx context.Context, release *releases.Release, app string, digests map[string]string, artifacts []PipelineDeployArtifact, head *ChannelHead) (ramp.ShopRequest, error) {
	var decision ramp.ShopRequest
	if len(artifacts) == 0 {
		return decision, fmt.Errorf("promotion requires at least one artifact")
	}
	for i, artifact := range artifacts {
		next, err := o.approveWebsiteFile(ctx, release, app, artifact, digests[artifact.Platform], head)
		if err != nil {
			return ramp.ShopRequest{}, err
		}
		if i > 0 && (decision.Audience != next.Audience || decision.Predecessor != next.Predecessor) {
			return ramp.ShopRequest{}, fmt.Errorf("website files require different audiences")
		}
		decision = next
	}
	return decision, nil
}

func (o *Orchestrator) approveWebsiteFile(ctx context.Context, release *releases.Release, app string, artifact PipelineDeployArtifact, digest string, head *ChannelHead) (ramp.ShopRequest, error) {
	platform, _, err := targetmodel.ProjectDesktopPlatform(artifact.Platform)
	if err != nil {
		return ramp.ShopRequest{}, err
	}
	if artifact.ArtifactID <= 0 || artifact.SHA512 == "" || artifact.DestinationObject == "" || digest == "" {
		return ramp.ShopRequest{}, fmt.Errorf("incomplete staged file for %s", artifact.Platform)
	}
	previous, err := head.Predecessor(platform, release.ReleaseVersion)
	if err != nil {
		return ramp.ShopRequest{}, err
	}
	return o.websiteGate(ctx, release, app, platform, digest, previous)
}

func (o *Orchestrator) websiteRevision(ctx context.Context, id string) (int64, error) {
	destination, err := o.releaseIdentity.GetDestinationRevision(ctx, id)
	if err != nil || destination == nil {
		return 0, fmt.Errorf("website destination revision unavailable")
	}
	revision, err := parseChannelRevision(destination.Revision.ExpectedChannelRevision)
	if err != nil || revision < 0 {
		return 0, fmt.Errorf("publication needs the exact website revision")
	}
	return revision, nil
}

func validTrial(decision ramp.ShopRequest, channel string, revision int64) bool {
	return revision > 0 && decision.Predecessor == revision && decision.Platform == "linux" && channel == "stable" && decision.Compatibility == "compatible"
}

func (o *Orchestrator) beginTrial(ctx context.Context, decision ramp.ShopRequest, release *releases.Release, artifacts []PipelineDeployArtifact, remote, key string, revision int64) (*Trial, error) {
	trialOwner, ok := o.lpbsClient.(TrialOwner)
	if !ok || len(artifacts) != 1 || !validTrial(decision, release.Channel, revision) {
		return nil, fmt.Errorf("first ten requires one approved Linux file, a compatible data format and the current website revision")
	}
	action := "start"
	if decision.TrialArtifact > 0 {
		action = "repair"
	}
	artifact := artifacts[0]
	if o.trialLedger == nil {
		return nil, fmt.Errorf("missing trial reservation ledger")
	}
	if err := o.trialLedger.BindTrial(ctx, decision.Key, artifact.ArtifactID); err != nil {
		return nil, err
	}
	result, err := trialOwner.WebsiteTrial(ctx, remote, TrialChange{AppKey: key, Platform: "linux", Variant: "default", Action: action, Revision: revision, ExpectedID: decision.TrialArtifact, ArtifactID: artifact.ArtifactID, SHA512: artifact.SHA512, Version: release.ReleaseVersion, Notes: release.ReleaseNotes, ReleaseID: release.ID, Compatibility: decision.Compatibility})
	if err != nil {
		return nil, err
	}
	if err := o.trialLedger.ConfirmTrial(context.WithoutCancel(ctx), decision.App, decision.Profile, result.Version, result.Revision, result.ArtifactID, result.State); err != nil {
		return nil, err
	}
	return &result, nil

}
func (c *lazyLPBSReleaseClient) GetChannelHead(ctx context.Context, req *Promotion) (*ChannelHead, error) {
	client, err := c.resolve()
	if err != nil {
		return nil, err
	}
	return client.GetChannelHead(ctx, req)
}

func (c *HTTPLPBSReleaseClient) changeChannel(ctx context.Context, profile, action string, body json.RawMessage) ([]byte, error) {
	path := "/admin/download-channels/" + action
	if profile == "" {
		return c.adminRequest(ctx, "POST", "/api/v1"+path, body)
	}
	return (ramp.WebsiteClient{Request: c.adminRequest}).ProxyRequest(ctx, profile, "POST", path, body)
}

type headReader interface {
	GetChannelHead(context.Context, *Promotion) (*ChannelHead, error)
}

func (o *Orchestrator) verifyRecoveryHead(ctx context.Context, config *profiles.LPBSReleaseConfig, request *releases.RecoveryRequest, revision int64) error {
	owner, ok := o.lpbsClient.(headReader)
	if !ok || o.releasesRepo == nil {
		return fmt.Errorf("website recovery owner is unavailable")
	}
	head, err := owner.GetChannelHead(ctx, &Promotion{AppKey: config.LPBSAppKey, RemoteProfile: config.LPBSRemoteProfile, Channel: request.Channel})
	if err != nil || head == nil || head.Revision != revision || len(head.ArtifactIDs) == 0 {
		return fmt.Errorf("website revision no longer matches the release")
	}
	release, err := o.releasesRepo.Get(ctx, request.ReleaseID)
	if err != nil {
		return fmt.Errorf("website recovery needs the complete release")
	}
	return head.verifyFiles(release, request.ReleaseID)
}

func (head *ChannelHead) verifyFiles(release *releases.Release, id string) error {
	if release == nil || release.ID != id || len(release.Platforms) != len(head.ArtifactIDs) {
		return fmt.Errorf("website recovery needs the complete release")
	}
	seen := make(map[string]bool, len(release.Platforms))
	for _, p := range release.Platforms {
		platform, _, err := targetmodel.ProjectDesktopPlatform(p.Platform)
		if err != nil || seen[platform] || p.LPBSArtifactID <= 0 || head.ArtifactIDs[platform] != p.LPBSArtifactID {
			return fmt.Errorf("website files changed after publication")
		}
		seen[platform] = true
	}
	return nil
}

// SetRemoteWaitlist uses the local LPBS profile owner. Neither a browser
// session nor branding credentials enter Deployment Manager.
func (c *lazyLPBSReleaseClient) SetRemoteWaitlist(ctx context.Context, domain string, enabled bool) error {
	client, err := c.resolve()
	if err != nil {
		return err
	}
	return client.SetRemoteWaitlist(ctx, domain, enabled)
}
func (c *HTTPLPBSReleaseClient) SetRemoteWaitlist(ctx context.Context, domain string, enabled bool) error {
	data, err := c.adminRequest(ctx, "POST", "/api/v1/admin/remote-profiles/waitlist", map[string]any{"domain": domain, "enabled": enabled})
	if err != nil {
		return err
	}
	var result struct {
		Domain  string `json:"domain"`
		Enabled *bool  `json:"enabled"`
	}
	if json.Unmarshal(data, &result) != nil || result.Domain != domain || result.Enabled == nil || *result.Enabled != enabled {
		return errors.New("waitlist owner did not confirm the requested setting")
	}
	return nil
}
