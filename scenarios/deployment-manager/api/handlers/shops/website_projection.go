package shops

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"deployment-manager/readiness"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// Default only the direct website to its profile's declared OS. The store
// catalog and explicit operator requests keep their own destinations.
func (h *Handler) websitePlatform(ctx context.Context, app, profile string) string {
	site, ok := h.Adapters["website"].(Website)
	if !ok || site.Profiles == nil || site.DesktopTarget == nil || profile == "" || app == "" {
		return "linux"
	}
	p, err := site.Profiles.Get(ctx, profile)
	if err == nil && p != nil && p.ID == profile && p.Scenario == app {
		candidate, err := site.desktopCandidate(ctx, p)
		if err == nil && candidate.Platform != "" {
			return candidate.Platform
		}
	}
	return "linux"
}

// Project the most recent walk against the approved immutable candidate. A
// build log by itself can supply neither a ready state nor a public version.
func (a Website) Project(ctx context.Context, v *View, app, platform, channel string) error {
	if v.Profile == "" {
		err := a.Ledger.DB.QueryRowContext(ctx, "SELECT MIN(id) FROM profiles WHERE scenario=? HAVING count(*)=1", app).Scan(&v.Profile)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}

	if err := a.projectTrial(ctx, v, app, channel); err != nil {
		return err
	}
	allowBuild := true
	v.PrivateInstaller = a.Profiles != nil && directDesktop(v.ID, platform) && channel == "stable" && v.Profile != ""
	if v.PrivateInstaller {
		p, err := a.Profiles.Get(ctx, v.Profile)
		if err != nil || p == nil || p.ID != v.Profile || p.Scenario != app {
			allowBuild = false
		} else {
			capability, err := a.desktopCandidate(ctx, p)
			allowBuild = err == nil && (capability.Platform == "" || capability.Platform == platform)
			if allowBuild {
				v.DesktopCandidate = &capability
			}
		}
		v.PrivateInstaller = allowBuild
	}
	defer func() {
		websiteActions(v)
		if !allowBuild {
			v.Actions = slices.DeleteFunc(v.Actions, func(action string) bool { return action == "pack" })
		}
	}()
	return a.projectWalk(ctx, v, app, platform, channel)
}

func (a Website) projectTrial(ctx context.Context, v *View, app, channel string) error {
	// Website and Linux share the same limited channel. Advertise one
	// observation per profile, and only after a trial upload was bound.
	if v.ID == "linux" && v.Profile != "" && channel == "stable" {
		tracked, err := a.Ledger.HasTrial(ctx, app, v.Profile)
		if err != nil {
			return err
		}
		if tracked {
			v.TrialProfile = v.Profile
		}
	}
	return nil
}

func websiteActions(v *View) {
	v.Actions = []string{"check"}
	if v.Profile != "" {
		v.Actions = append(v.Actions, "status")
	}
	if v.Profile != "" && v.Version != "" && v.Digest != "" {
		v.Actions = append(v.Actions, "observe")
	}

	websiteStateActions(v)
}

func websiteStateActions(v *View) {
	switch v.State {
	case "ready":
		v.Actions = append(v.Actions, "open")
	case "open":
		if v.ReleaseID != "" {
			v.Actions = append(v.Actions, "halt", "withdraw")
		}
	case "closed", "halted":
		reopenActions(v)
	case "waiting", "not_sure":
		return
	default:
		v.Actions = append(v.Actions, "pack")
		return
	}
	if v.Profile != "" && directDesktop(v.ID, v.Platform) {
		v.Actions = append(v.Actions, "pack")
	}
}

func reopenActions(v *View) {
	if v.ApprovalID != "" && len(v.Parts) == 0 {
		v.Actions = append(v.Actions, "open")
	}
	if v.State == "halted" && v.ReleaseID != "" {
		v.Actions = append(v.Actions, "withdraw")
	}
}

func (a Website) projectWalk(ctx context.Context, v *View, app, platform, channel string) error {
	var version, digest string
	err := a.Ledger.DB.QueryRowContext(ctx, `SELECT version,digest FROM shopper_walks WHERE app=? AND shop=? AND platform=? ORDER BY seq DESC LIMIT 1`, app, v.ID, platform).Scan(&version, &digest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	if version == "" && v.Receipt == nil && v.Profile != "" {
		return a.projectPublished(ctx, v, app, platform, channel)
	}
	newWalk, err := a.walkAfterReceipt(ctx, v, app, platform, version, digest)
	if err != nil {
		return err
	}
	if version != "" && newWalk {
		v.Version, v.Digest = version, digest
		return a.projectApproval(ctx, v, app, platform, channel)
	}
	if !newWalk {
		return a.projectReceipt(ctx, v, app, platform, channel)
	}
	return nil
}

func (a Website) walkAfterReceipt(ctx context.Context, v *View, app, platform, version, digest string) (bool, error) {
	newWalk := v.Receipt == nil
	if v.Receipt != nil && version != "" && v.State != "not_sure" && v.State != "waiting" {
		walk, err := a.Shopper.Latest(ctx, app, v.ID, platform, version, digest)
		if err != nil {
			return false, err
		}
		newWalk = walk != nil && walk.CreatedAt.After(v.Receipt.At)
	}

	return newWalk, nil
}

func (a Website) projectPublished(ctx context.Context, v *View, app, platform, channel string) error {
	// Existing build logs can identify a copy to inspect. They never prove
	// that a visitor can download it.
	err := a.Ledger.DB.QueryRowContext(ctx, `SELECT r.id,r.release_version,json_extract(file.value,'$.digest')
 FROM releases r JOIN release_candidates c ON c.candidate_id=r.candidate_id
 JOIN release_destination_revisions d ON d.destination_revision_id=r.destination_revision_id
 JOIN json_each(c.canonical_json,'$.artifacts') file
 JOIN profiles p ON p.id=r.profile_id
 WHERE r.profile_id=? AND p.scenario=? AND r.channel=? AND r.status='published'
 AND json_extract(d.canonical_json,'$.kind')='lpbs'
 AND json_extract(file.value,'$.target.platform')=?
 AND json_extract(file.value,'$.digest') LIKE 'sha256:%'
 ORDER BY r.created_at DESC LIMIT 1`, v.Profile, app, channel, platform).Scan(&v.ReleaseID, &v.Version, &v.Digest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if v.Version != "" {
		v.State = "working"
	}

	return nil
}

func (a Website) projectApproval(ctx context.Context, v *View, app, platform, channel string) error {
	version, digest := v.Version, v.Digest
	previous, err := a.verifiedPredecessor(ctx, app, v.ID, platform, version, digest)
	if err != nil {
		return err
	}
	if previous == "" {
		v.State = "stuck"
		v.Parts = append(v.Parts, ramp.Part{Who: "agent", What: "Check this file and the current offer", Proof: "The listing and test checkout must agree on price, trial and who pays."})
		return nil
	}
	v.State = "working"
	if !a.canReview(v) {
		return nil
	}
	var key string
	err = a.Ledger.DB.QueryRowContext(ctx, `SELECT r.review_key FROM readiness_reviews r
 JOIN readiness_review_release_bindings b ON b.review_key=r.review_key
 JOIN release_candidates c ON c.candidate_id=b.candidate_id
 JOIN release_destination_revisions d ON d.destination_revision_id=b.destination_revision_id
 WHERE r.scenario=? AND r.channel=? AND r.profile_id=? AND r.status='approved'
 AND json_extract(d.canonical_json,'$.kind')='lpbs'
 AND json_array_length(c.canonical_json,'$.artifacts')=1
 AND json_extract(c.canonical_json,'$.artifacts[0].digest') IN (?,?)
 ORDER BY r.updated_at DESC,r.review_key LIMIT 1`, app, channel, v.Profile, digest, "sha256:"+strings.TrimPrefix(digest, "sha256:")).Scan(&key)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return a.projectReview(ctx, v, app, platform, channel, key, readiness.ReviewApproved, previous)
}

func (a Website) canReview(v *View) bool {
	return a.Reviews != nil && a.Config != nil && v.Profile != "" && len(v.Parts) == 0
}

func (a Website) projectReview(ctx context.Context, v *View, app, platform, channel, key string, required readiness.ReviewStatus, previous string) error {
	if key == "" || !a.canReview(v) {
		return nil
	}
	review, err := a.Reviews.Get(ctx, key)
	if err != nil {
		return err
	}
	if !matchesReview(review, required, key) {
		return nil
	}
	cfg, err := a.Config.Get(ctx, v.Profile)
	if err != nil {
		return err
	}
	q := ramp.ShopRequest{Shop: v.ID, Version: v.Version, App: app, Profile: v.Profile, Platform: platform, Channel: channel, ApprovalID: key, Digest: v.Digest}
	file, reason := a.approvedFile(ctx, q, cfg, review.Identity)
	if reason != "" {
		v.Parts = append(v.Parts, ramp.Part{Who: "agent", What: "Refresh the release review", Proof: reason})
		return nil
	}
	if required == readiness.ReviewPromoted {
		return a.projectResume(ctx, v, review)
	}
	if reason := a.updateBlocker(ctx, q, cfg, file, previous); reason != "" {
		v.State = "stuck"
		v.Parts = append(v.Parts, ramp.Part{Who: "agent", What: reason, Proof: "The website and the shopper agree on the starting version."})
		return nil
	}
	v.ApprovalID = key
	v.State = "ready"
	return nil
}

func matchesReview(review *readiness.Review, required readiness.ReviewStatus, key string) bool {
	return review != nil && review.Status == required && review.Key == key
}

// Resuming an existing file does not promote a new update. Reopen checks
// that the paused head still serves exactly this published artifact.
func (a Website) projectResume(ctx context.Context, v *View, review *readiness.Review) error {
	release, err := a.Releases.Get(ctx, v.ReleaseID)
	if err != nil {
		return err
	}
	if publishedFileMatches(release, review.Identity) {
		v.ApprovalID = review.Key
	}
	return nil
}

func (a Website) projectReceipt(ctx context.Context, v *View, app, platform, channel string) error {
	var key string
	// A release ID can support recovery before verification completes.
	// Only a published release with a matching binding can resume delivery.
	err := a.Ledger.DB.QueryRowContext(ctx, `SELECT r.id, CASE WHEN r.status='published' THEN COALESCE(r.readiness_review_key,'') ELSE '' END
 FROM releases r WHERE r.profile_id=? AND r.channel=? AND r.release_version=?
 AND r.status IN ('published','publishing','verify_failed','ambiguous')
 ORDER BY r.created_at DESC,r.id DESC LIMIT 1`, v.Receipt.Profile, channel, v.Version).Scan(&v.ReleaseID, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if (v.State != "closed" && v.State != "halted") || key == "" || v.Profile != v.Receipt.Profile {
		return nil
	}
	previous, err := a.verifiedPredecessor(ctx, app, v.ID, platform, v.Version, v.Digest)
	if err != nil || previous == "" {
		return err
	}
	return a.projectReview(ctx, v, app, platform, channel, key, readiness.ReviewPromoted, previous)
}
