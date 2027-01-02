package channelmanager

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"time"

	"channel-manager/integrations/contentdesk"
	core "channel-manager/internal/channelmanager"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
)

func (h *api) control(ctx context.Context, m *pb.ReleaseControlRequest) (*core.Service, *core.ReleaseReceipt, string, error) {
	actor, err := owner(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	s, err := h.readLedger(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	r := s.FindRelease(m.ReleaseId)
	if r == nil || r.Package == nil || r.Package.Digest != m.PackageDigest {
		return nil, nil, "", gateError(errors.New("choose the original release and approved digest"))
	}
	return s, r, actor, nil
}

// Project only changes that committed with the release. A normal workspace
// save cannot enter or leave any of these states for a linked post.
func (h *api) commitRelease(ctx context.Context, s *core.Service, r *core.ReleaseReceipt, guard *core.Workspace) error {
	if r.Package.Origin == "workspace" {
		ws, doc, err := h.readCampaign(ctx)
		if err != nil {
			return gateError(err)
		}
		if guard != nil && guard.Revision != ws.Revision {
			return gateError(core.ErrWorkspaceConflict)
		}
		index := slices.IndexFunc(doc.S.Posts, func(p workspacePost) bool { return p.ID == r.Package.WorkspacePostID && p.ReleaseID == r.ID })
		if index < 0 {
			return gateError(core.ErrWorkspaceConflict)
		}
		patch, err := doc.releaseChange(index, r)
		if err != nil {
			return gateError(err)
		}
		if err := patchCampaign(&ws, "posts", index, patch); err != nil {
			return gateError(err)
		}
		guard = &ws
	}
	if err := h.store.Commit(ctx, s, guard); err != nil {
		return commitError(err)
	}
	return nil
}

func (doc workspaceDocument) releaseChange(index int, r *core.ReleaseReceipt) (map[string]any, error) {
	patch := map[string]any{}
	switch {
	case r.Status == "cancelled":
		patch["st"], patch["releaseId"], patch["scheduledAt"] = "Canceled", nil, nil
		patch["link"] = r.Package.OriginalURL
	case r.Complete():
		return doc.publishedChange(index, r)
	default:
		campaign, err := doc.campaign(r.Package.WorkspaceCampaign)
		if err != nil || campaign.URL != r.Package.CampaignURL || campaign.Broken && campaign.URL == r.Package.OriginalURL {
			return nil, errors.New("repair the reviewed campaign destination")
		}
		patch["st"] = "Uncertain"
	}
	return patch, nil
}
func (doc workspaceDocument) publishedChange(index int, r *core.ReleaseReceipt) (map[string]any, error) {
	patch := map[string]any{}
	zone, _, err := doc.schedulePreferences()
	if err != nil {
		return nil, err
	}
	actual := r.CompletedAt.In(zone)
	patch["st"], patch["receipt"], patch["permalink"] = "Published", r.PublishedURL, r.PublishedURL
	patch["d"], patch["t"] = actual.Format(time.DateOnly), actual.Format("15:04")
	patch["outcomeSource"] = r.OutcomeSource
	patch["publishedAt"] = stamp(r.CompletedAt)
	account := doc.S.Accounts[doc.S.Posts[index].A]
	incoming := receiptKey(r.PublishedURL, account, true)
	if incoming == "" {
		return nil, errors.New("the URL does not match this publisher")
	}
	for _, p := range doc.S.Posts {
		if p.ID != r.Package.WorkspacePostID && p.St == "Published" && receiptKey(p.Receipt, doc.S.Accounts[p.A], p.External) == incoming {
			return nil, errors.New("this public post is already recorded")
		}
	}
	return patch, nil
}

func (h *api) BeginRelease(ctx context.Context, req *connect.Request[pb.ReleaseControlRequest]) (*connect.Response[pb.ReleaseReceipt], error) {
	s, r, actor, err := h.control(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	p := r.Package
	if r.Attempt != nil || r.Status != "queued" {
		return nil, gateError(core.ErrReconcile)
	}
	if err := h.revalidateRelease(ctx, p); err != nil {
		return nil, err
	}
	guard, err := h.checkProfile(ctx, s.Identities[p.IdentityID])
	if err != nil {
		return nil, gateError(err)
	}
	if err := s.BeginRelease(r, actor); err != nil {
		return nil, gateError(err)
	}
	if err := h.commitRelease(ctx, s, r, guard); err != nil {
		return nil, err
	}
	if p.Route == "provider" {
		// Only the winner of the durable transition may cross this boundary.
		// Even an acknowledgement leaves the release awaiting independent proof.
		if err := s.Provider.Submit(ctx, *p, r.Attempt.ID); err != nil {
			return nil, gateError(core.ErrReconcile)
		}
	}
	return connect.NewResponse(h.receipt(r, true)), nil
}

func (h *api) revalidateRelease(ctx context.Context, p *core.ReleasePackage) error {
	if p.Origin == "content-desk" {
		latest, err := h.resolveDecision(ctx, p.DraftID, p.Revision, p.Digest, p.DecisionID)
		if err != nil {
			return err
		}
		latest.RequestDigest = p.RequestDigest
		if !reflect.DeepEqual(latest, *p) {
			return gateError(errors.New("the source decision changed. Review a new release"))
		}
	}
	if err := h.verifyMedia(ctx, *p); err != nil {
		return gateError(err)
	}
	return nil
}
func (h *api) CancelRelease(ctx context.Context, req *connect.Request[pb.ReleaseControlRequest]) (*connect.Response[pb.ReleaseReceipt], error) {
	s, r, _, err := h.control(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	if err := s.CancelRelease(r); err != nil {
		return nil, gateError(err)
	}
	if err := h.commitRelease(ctx, s, r, nil); err != nil {
		return nil, err
	}
	return connect.NewResponse(h.receipt(r, true)), nil
}

func (h *api) ReportPublication(ctx context.Context, req *connect.Request[pb.ReportPublicationRequest]) (*connect.Response[pb.ReleaseReceipt], error) {
	if _, err := owner(ctx); err != nil {
		return nil, err
	}
	s, err := h.readLedger(ctx)
	if err != nil {
		return nil, err
	}
	m := req.Msg
	r := s.FindRelease(m.ReleaseId)
	if r == nil || r.Package == nil || r.Attempt == nil || m.AttemptId != r.Attempt.ID {
		return nil, gateError(errors.New("select the original handoff"))
	}
	at, err := time.Parse(time.RFC3339Nano, m.PublishedAt)
	if err != nil {
		return nil, gateError(errors.New("include the actual publication time and offset"))
	}
	o := core.PublicationObservation{ID: "manual-" + r.Attempt.ID, AttemptID: m.AttemptId, Source: "manual_owner_report",
		PlatformPostID: m.PlatformPostId, PublishedURL: m.PublishedUrl, PublishedAt: at.UTC(), ObservedAt: h.clock.Now().UTC(),
		FirstCommentStatus: m.FirstCommentStatus, FirstCommentEvidence: m.FirstCommentEvidence}
	return h.recordObservation(ctx, s, r, o)
}

func (h *api) ReconcileRelease(ctx context.Context, req *connect.Request[pb.ReleaseControlRequest]) (*connect.Response[pb.ReleaseReceipt], error) {
	s, r, _, err := h.control(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	if r.Attempt == nil || s.Provider == nil {
		return nil, gateError(errors.New("no independent readback is available for this attempt. Check the original post without sending it again"))
	}
	o, err := s.Provider.Lookup(ctx, *r.Package, r.Attempt.ID)
	if err != nil || o.Source != "verified_provider_receipt" {
		return nil, gateError(core.ErrReconcile)
	}
	return h.recordObservation(ctx, s, r, o)
}

func (h *api) recordObservation(ctx context.Context, s *core.Service, r *core.ReleaseReceipt, o core.PublicationObservation) (*connect.Response[pb.ReleaseReceipt], error) {
	i := s.Identities[r.IdentityID]
	if i == nil {
		return nil, gateError(errors.New("original identity is missing"))
	}
	a := workspaceAccount{H: i.Handle, P: map[string]string{"youtube": "YouTube", "x": "X", "linkedin": "LinkedIn", "site": "Website"}[i.PlatformID], URL: r.Package.Destination}
	if !a.matchesPost(o.PublishedURL, o.PlatformPostID) {
		return nil, gateError(errors.New("supply a public post ID and link for this account"))
	}
	before := len(r.Evidence)
	if err := s.ObservePublication(r, o); err != nil {
		return nil, gateError(err)
	}
	if len(r.Evidence) != before {
		if err := h.commitRelease(ctx, s, r, nil); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(h.receipt(r, true)), nil
}

// Deliver one observation per explicit call. A manual report and its later
// corroboration have independent acknowledgements and keep their original IDs.
func (h *api) DeliverReleaseOutcome(ctx context.Context, req *connect.Request[pb.DeliverReleaseOutcomeRequest]) (*connect.Response[pb.DeliverReleaseOutcomeResponse], error) {
	if h.deliverer == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Content Desk unavailable"))
	}
	s, err := h.readLedger(ctx)
	if err != nil {
		return nil, err
	}
	r := s.FindRelease(req.Msg.ReleaseId)
	if r == nil || !r.Complete() || r.Package != nil && r.Package.Origin != "content-desk" {
		return nil, gateError(errors.New("choose a completed Content Desk release"))
	}
	if r.DeliveryStatus == "delivered" {
		return connect.NewResponse(&pb.DeliverReleaseOutcomeResponse{DeliveryStatus: r.DeliveryStatus}), nil
	}
	outcome, err := nextObservation(r)
	if err != nil {
		return nil, err
	}
	return h.confirmDelivery(ctx, outcome, h.deliverer.DeliverRelease(ctx, outcome))
}

func nextObservation(r *core.ReleaseReceipt) (contentdesk.ReleaseOutcome, error) {
	outcome := contentdesk.ReleaseOutcome{ReceiptID: r.ID, DraftID: r.DraftID, DraftRevisionID: r.DraftRevisionID, Status: r.Status, PlatformPostID: r.PlatformPostID, PublishedURL: r.PublishedURL, PublishedAt: r.CompletedAt, FirstCommentStatus: r.FirstCommentStatus}
	if r.Package != nil {
		pending := slices.IndexFunc(r.Evidence, func(o core.PublicationObservation) bool { return o.DeliveryStatus == "pending" })
		if pending < 0 {
			return outcome, gateError(errors.New("no pending observation"))
		}
		o := r.Evidence[pending]
		outcome.PackageDigest, outcome.AttemptID, outcome.ObservationID, outcome.Source, outcome.ObservedAt = r.Package.Digest, o.AttemptID, o.ID, o.Source, o.ObservedAt
	}
	return outcome, nil
}

func (h *api) confirmDelivery(ctx context.Context, outcome contentdesk.ReleaseOutcome, deliveryErr error) (*connect.Response[pb.DeliverReleaseOutcomeResponse], error) {
	// Merge the acknowledgement with any observation committed while the
	// receiver was unavailable. Never acknowledge a different revision.
	s, err := h.readLedger(ctx)
	if err != nil {
		return nil, err
	}
	r := s.FindRelease(outcome.ReceiptID)
	if r == nil || r.DraftRevisionID != outcome.DraftRevisionID {
		return nil, gateError(core.ErrLedgerConflict)
	}
	if err := applyAcknowledgement(r, outcome, deliveryErr); err != nil {
		return nil, err
	}
	pending := slices.ContainsFunc(r.Evidence, func(o core.PublicationObservation) bool { return o.DeliveryStatus == "pending" })
	detail := ""
	if deliveryErr != nil {
		detail = "Content Desk did not confirm the observation. Retry delivery explicitly."
	}
	if err := s.MarkReleaseDelivery(r.ID, deliveryErr == nil && !pending, detail); err != nil {
		return nil, gateError(err)
	}
	if err := h.store.Save(ctx, s); err != nil {
		return nil, commitError(err)
	}
	if deliveryErr != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New(detail))
	}
	return connect.NewResponse(&pb.DeliverReleaseOutcomeResponse{DeliveryStatus: r.DeliveryStatus}), nil
}

func applyAcknowledgement(r *core.ReleaseReceipt, outcome contentdesk.ReleaseOutcome, deliveryErr error) error {
	if r.Package != nil {
		index := slices.IndexFunc(r.Evidence, func(o core.PublicationObservation) bool {
			return o.ID == outcome.ObservationID && o.Source == outcome.Source
		})
		if index < 0 {
			return gateError(core.ErrLedgerConflict)
		}
		if deliveryErr == nil {
			r.Evidence[index].DeliveryStatus = "delivered"
		}
	}
	return nil
}
