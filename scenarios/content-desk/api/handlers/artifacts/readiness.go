package artifacts

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	cm "content-desk/integrations/channelmanager"
	core "content-desk/internal/artifacts"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
)

type readiness struct {
	*v1.GetReleaseReadinessResponse
	source core.ReleaseState
	pkg    core.ReleasePackage
}

// Recommendations come only from owner-defined actions. Draft text, replies,
// media descriptions and provider error strings are never instructions.
func (r *readiness) hold(owner, code, action, evidence string) {
	if len(r.Reasons) == 0 {
		r.NextPrivateAction = action
	}
	r.Reasons = append(r.Reasons, &v1.ReadinessReason{Owner: owner, Code: code, Action: action, Evidence: evidence})
}

func packageMessage(p core.ReleasePackage) *v1.ResolveApprovedReleaseResponse {
	i := p.Intent
	m := &v1.ResolveApprovedReleaseResponse{
		SourceWorkId: p.SourceWorkID, BrandId: p.BrandID, DraftId: p.DraftID, DraftRevisionId: p.RevisionID, ProjectId: p.ProjectID, CampaignId: p.CampaignID,
		Body: p.Body, FormatKind: p.FormatKind, IdentityId: i.IdentityID, Lane: i.Lane, Destination: i.Destination, Route: i.Route,
		Visibility: i.Visibility, Title: i.Title, FirstComment: i.FirstComment, Disclosure: i.Disclosure, DisclosureVisible: i.Disclosure != "" && strings.Contains(p.Body, i.Disclosure),
		DestinationUrl: i.DestinationURL, ScheduledAt: i.ScheduledAt, ExpiresAt: i.ExpiresAt, TimeZone: i.TimeZone,
		IdentityRevision: p.IdentityRevision, PlatformId: p.PlatformID, EditorialPackageId: p.EditorialPackageID, EditorialPackageDigest: p.EditorialPackageDigest,
		BrandVersion: i.BrandVersion, PackageDigest: p.Digest(),
	}
	for _, a := range p.Attachments {
		m.Attachments = append(m.Attachments, attachmentMessage(a))
	}
	return m
}

func releaseIntent(m *v1.ReleaseIntent) core.ReleaseIntent {
	return core.ReleaseIntent{IdentityID: m.IdentityId, Lane: m.Lane, Destination: m.Destination, Route: m.Route, Visibility: m.Visibility, Title: m.Title,
		FirstComment: m.FirstComment, Disclosure: m.Disclosure, DestinationURL: m.DestinationUrl, ScheduledAt: m.ScheduledAt, ExpiresAt: m.ExpiresAt,
		TimeZone: m.TimeZone, BrandVersion: m.BrandVersion}
}

func (h handler) GetReleaseReadiness(ctx context.Context, req *connect.Request[v1.GetReleaseReadinessRequest]) (*connect.Response[v1.GetReleaseReadinessResponse], error) {
	r, err := h.inspect(ctx, req.Msg.DraftId, req.Msg.Intent)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(r.GetReleaseReadinessResponse), nil
}

func (h handler) inspect(ctx context.Context, id string, intent *v1.ReleaseIntent) (*readiness, error) {
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("draft id is required"))
	}
	s, err := h.repo.ReleaseState(ctx, id, intent.GetEditorialPackageId())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	now := time.Now().UTC()
	r := &readiness{source: s, GetReleaseReadinessResponse: &v1.GetReleaseReadinessResponse{
		AsOf: formatTimestamp(now), WorkScope: s.Scope, Decision: "hold", Approval: "absent", Execution: "not_requested",
		CustomerOutcome: "unknown", DraftStatus: string(s.Draft.Status), ReviewRunId: s.Current.ReviewRunID, Channel: s.Draft.Channel,
		HandoffKey: s.HandoffKey, ReleaseId: s.ReceiptID, EvidenceSource: s.EvidenceSource, ObservedAt: s.ObservedAt, ReceiptRevisionId: s.ReceiptRevision, ReceiptPackageDigest: s.ReceiptDigest,
	}}
	if s.HandoffKey != "" {
		r.Execution = "unconfirmed"
		if s.ReceiptID != "" {
			r.Execution = "submitted"
		}
		if s.ObservationStatus != "" {
			r.Execution = s.ObservationStatus
		}
		r.hold("channel-manager", "existing_handoff", "Reconcile the original release and its observations before considering another handoff.", s.ReceiptID)
	}
	if s.Scope != "production" {
		r.hold("content-desk", "private_work", "Keep this comparison private. Capture the evidence needed for a separate production proposal.", s.Draft.CampaignID)
	}
	if s.PendingTakes > 0 && len(s.Attachments) == 0 && s.Decision.ID == "" {
		r.hold("asset-studio", "pending_takes", "Compare the returned takes and check rights before selecting released media.", fmt.Sprint(s.PendingTakes))
	}
	if s.Draft.Status == core.DraftAbandoned {
		r.hold("content-desk", "abandoned", "Keep the refusal with this draft and compare a different premise.", id)
	}
	if !s.Current.HasStoredRevision() || strings.TrimSpace(s.Draft.Body) == "" {
		r.hold("content-desk", "missing_revision", "Save the exact draft wording.", id)
	}
	if s.Unverified > 0 {
		r.hold("content-desk", "claim_unverified", "Verify or qualify the cited claim against its evidence.", fmt.Sprint(s.Unverified))
	}
	if !s.Current.HasApplicableReview() || (s.Draft.Status != core.DraftReviewed && s.Draft.Status != core.DraftApproved && s.Draft.Status != core.DraftPublished) {
		r.hold("content-desk", "review_required", "Review the exact revision, claims and attachments.", s.Current.RevisionID)
	}
	if s.EditorialPackageID == "" {
		r.hold("content-desk", "wording_package_missing", "Capture a wording package for this revision.", s.Current.RevisionID)
	}
	creative := s.Draft.Creative
	i := s.Decision.Package.Intent
	if s.Decision.ID == "" {
		i = core.ReleaseIntent{Title: creative.Title, DestinationURL: creative.DestinationURL, Disclosure: creative.Disclosure, BrandVersion: creative.BrandVersion}
	}
	if intent != nil {
		i = releaseIntent(intent)
	}
	if (creative.Title != "" && creative.Title != i.Title) || (creative.DestinationURL != "" && creative.DestinationURL != i.DestinationURL) ||
		(creative.Disclosure != "" && creative.Disclosure != i.Disclosure) || creative.BrandVersion != i.BrandVersion {
		r.hold("content-desk", "creative_changed", "Save a new source revision for the proposed title, link, disclosure or brand.", s.Current.RevisionID)
	}
	r.pkg = s.Package(i, "", "")
	h.verifyMedia(ctx, r)
	r.checkIntent(now)
	if r.pkg.FormatKind == "video" || r.pkg.FormatKind == "image" {
		present := false
		for _, a := range r.pkg.Attachments {
			if strings.HasPrefix(a.Pin.MediaType, r.pkg.FormatKind+"/") {
				present = true
			}
		}
		if !present {
			r.hold("asset-studio", "media_required", "Select the released media for this format.", r.pkg.FormatKind)
		}
	}
	if i.IdentityID != "" && i.Lane != "" && i.Destination != "" && i.Route != "" {
		h.checkTarget(ctx, r)
	}
	r.Preview = packageMessage(r.pkg)
	if s.Current.HasApplicableApproval() {
		r.Approval = "editorial_only"
	}
	switch {
	case s.Decision.ID != "" && (!s.CurrentDecision() || r.Preview.PackageDigest != s.Decision.Digest):
		r.Approval = "stale"
		r.hold("content-desk", "stale_decision", "Compare the changed package with the last decision.", s.Decision.ID)
	case s.CurrentDecision():
		r.Approval = "exact"
		r.Preview.DecisionId, r.Preview.ApprovedAt = s.Decision.ID, s.Decision.ApprovedAt
		if len(r.Reasons) == 0 {
			r.Decision = "ready_for_handoff"
			r.NextPrivateAction = "Inspect the approved placement and current route in Channel Manager."
		}
	default:
		if len(r.Reasons) == 0 {
			r.Decision = "needs_decision"
		}
		r.hold("content-desk", "exact_approval_required", "Present this exact preview for an operator decision.", s.Current.RevisionID)
	}
	// This read cannot authorize any external action, including a fresh dispatch.
	return r, nil
}

func (h handler) verifyMedia(ctx context.Context, r *readiness) {
	for _, a := range r.pkg.Attachments {
		slot := fmt.Sprintf("%d", a.Position)
		if a.Pin.ReleaseVersion == "" || a.Pin.ContentSHA256 == "" || a.Pin.ByteLength <= 0 || a.Pin.RightsRef == "" {
			r.hold("asset-studio", "unpinned_media", "Select a released asset with rights and byte evidence.", slot)
			continue
		}
		if h.assets == nil {
			r.hold("asset-studio", "media_unavailable", "Restore the Asset Studio connection and recheck this slot.", slot)
			continue
		}
		actual, err := h.assets.ResolveReleasedAsset(ctx, a.AssetID)
		switch {
		case err != nil && connect.CodeOf(err) == connect.CodeDataLoss:
			r.hold("asset-studio", "media_changed", "Compare the selected export with the stored bytes.", slot)
		case err != nil && (connect.CodeOf(err) == connect.CodeFailedPrecondition || connect.CodeOf(err) == connect.CodeNotFound):
			r.hold("asset-studio", "media_withdrawn", "Replace this missing or withdrawn release.", slot)
		case err != nil:
			r.hold("asset-studio", "media_unavailable", "Restore the Asset Studio connection and recheck this slot.", slot)
		case actual.ID != a.AssetID || actual.Pin != a.Pin:
			r.hold("asset-studio", "media_changed", "Compare the changed export or release evidence.", slot)
		}
		if a.Pin.AIGenerated && (r.pkg.Intent.Disclosure == "" || !strings.Contains(r.pkg.Intent.Disclosure, a.Pin.Disclosure)) {
			r.hold("content-desk", "missing_disclosure", "Include the asset disclosure in the visible copy.", slot)
		}
	}
}

func validWindow(i core.ReleaseIntent, now time.Time, approved bool) bool {
	if i.TimeZone == "" || i.TimeZone == "Local" {
		return false
	}
	zone, err := time.LoadLocation(i.TimeZone)
	if err != nil {
		return false
	}
	parse := func(raw string) (time.Time, bool) {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return time.Time{}, false
		}
		_, given := t.Zone()
		_, actual := t.In(zone).Zone()
		return t, given == actual
	}
	start, ok := parse(i.ScheduledAt)
	if !ok || (!approved && start.Before(now)) {
		return false
	}
	end, ok := parse(i.ExpiresAt)
	return ok && end.After(start) && end.After(now)
}

func (r *readiness) checkIntent(now time.Time) {
	i := r.pkg.Intent
	if i.IdentityID == "" || i.Lane == "" || i.Destination == "" || i.Route == "" || i.Visibility == "" {
		r.hold("channel-manager", "target_missing", "Choose the account, destination, lane, route and visibility.", r.Channel)
	}
	if !validWindow(i, now, r.source.CurrentDecision()) {
		r.hold("content-desk", "window_invalid", "Choose an unexpired release window with explicit offsets in the named time zone.", i.TimeZone)
	}
	if i.DestinationURL != "" {
		link, err := url.Parse(i.DestinationURL)
		exact := false
		for _, word := range strings.Fields(r.pkg.Body) {
			if word == i.DestinationURL {
				exact = true
			}
		}
		if err != nil || link.Scheme != "https" || link.Hostname() == "" || link.User != nil || !exact {
			r.hold("content-desk", "link_mismatch", "Compare the exact HTTPS placement link with the visible wording.", r.pkg.RevisionID)
		}
	}
	if i.Disclosure != "" && (strings.TrimSpace(i.Disclosure) == "" || !strings.Contains(r.pkg.Body, i.Disclosure)) {
		r.hold("content-desk", "missing_disclosure", "Place the complete disclosure in the visible copy.", r.pkg.RevisionID)
	}
	if r.pkg.BrandID != "" || i.BrandVersion != "" {
		r.hold("brand-manager", "brand_unverified", "Resolve the pinned visual brand version and mark rights.", i.BrandVersion)
	}
}

func (h handler) checkTarget(ctx context.Context, r *readiness) {
	i := r.pkg.Intent
	var e cm.Eligibility
	var err error
	if h.eligibility != nil {
		e, err = h.eligibility.CheckEligibility(ctx, cm.Target{IdentityID: i.IdentityID, Lane: i.Lane, Destination: i.Destination, Route: i.Route, FormatKind: r.pkg.FormatKind})
	}
	r.EligibilityCheckedAt, r.EligibilityExpiresAt = e.CheckedAt, e.ExpiresAt
	r.pkg.IdentityRevision, r.pkg.PlatformID = e.IdentityRevision, e.PlatformID
	checked, readErr := time.Parse(time.RFC3339Nano, e.CheckedAt)
	expires, expiryErr := time.Parse(time.RFC3339Nano, e.ExpiresAt)
	now := time.Now()
	switch {
	case h.eligibility == nil || err != nil || e.Status == "" || e.Status == "unknown":
		r.hold("channel-manager", "eligibility_unavailable", "Restore the account eligibility read and check again.", r.Channel)
	case e.Status != "eligible":
		r.hold("channel-manager", "eligibility_denied", "Inspect the account permission and supported route.", e.Reason)
	case readErr != nil || expiryErr != nil || !expires.After(checked) || !expires.After(now) || checked.After(now.Add(time.Minute)):
		r.hold("channel-manager", "eligibility_stale", "Refresh this account and route before requesting a decision.", e.CheckedAt)
	case e.IdentityRevision == "" || e.Destination != i.Destination || e.Route != i.Route || e.PlatformID != platform(r.Channel):
		r.hold("channel-manager", "target_changed", "Compare the current account, platform and destination.", r.Channel)
	}
	if e.PlatformID == "youtube" {
		if strings.TrimSpace(i.Title) == "" {
			r.hold("content-desk", "video_incomplete", "Provide a title for this video.", r.pkg.RevisionID)
		}
		if err := core.CheckVideoPackage(r.pkg.Attachments); err != nil {
			r.hold("content-desk", "companion_mismatch", err.Error(), r.pkg.RevisionID)
		}
	}
}

func platform(channel string) string {
	switch channel {
	case "website":
		return "site"
	case "x-twitter":
		return "x"
	}
	return channel
}

func (h handler) ListReleaseTargets(ctx context.Context, req *connect.Request[v1.ListReleaseTargetsRequest]) (*connect.Response[v1.ListReleaseTargetsResponse], error) {
	lister, ok := h.eligibility.(cm.TargetLister)
	if !ok {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("channel manager target discovery unavailable"))
	}
	s, err := h.repo.ReleaseState(ctx, req.Msg.DraftId, "")
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	out := &v1.ListReleaseTargetsResponse{}
	if s.Scope != "production" {
		return connect.NewResponse(out), nil
	}
	items, err := lister.ListTargets(ctx, platform(s.Draft.Channel), s.Package(core.ReleaseIntent{}, "", "").FormatKind)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	for _, item := range items {
		out.Targets = append(out.Targets, &v1.ReleaseTargetChoice{IdentityId: item.IdentityID, Label: item.Label, Destination: item.Destination, Lane: item.Lane, Route: item.Route, Eligibility: item.Status, Reason: item.Reason})
	}
	return connect.NewResponse(out), nil
}
