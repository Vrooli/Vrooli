package artifacts

import (
	"context"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	cm "content-desk/integrations/channelmanager"
	core "content-desk/internal/artifacts"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
)

func invalidRelease(reason string) error {
	return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("release held: %s", reason))
}

// Channel Manager calls back while admitting or dispatching a release. Resolve
// source authority and bytes here. The caller owns live account permissions,
// avoiding a recursive eligibility call into a locked Channel Manager.
func (h handler) ResolveApprovedRelease(ctx context.Context, req *connect.Request[v1.ResolveApprovedReleaseRequest]) (*connect.Response[v1.ResolveApprovedReleaseResponse], error) {
	m := req.Msg
	state, err := h.repo.ReleaseState(ctx, m.DraftId, "")
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	d := state.Decision
	if !state.CurrentDecision() || d.ID != m.DecisionId || d.Digest != m.PackageDigest || d.Package.RevisionID != m.DraftRevisionId || !validWindow(d.Package.Intent, time.Now(), true) {
		return nil, invalidRelease("missing, expired or superseded approval")
	}
	if err = h.verifyReleaseMedia(ctx, d.Package); err != nil {
		return nil, err
	}
	out := packageMessage(d.Package)
	out.DecisionId, out.ApprovedAt = d.ID, d.ApprovedAt
	return connect.NewResponse(out), nil
}

// SubmitReleaseDraft has no scheduling authority. Channel Manager rechecks
// the exact current decision via ResolveApprovedRelease before admission.
// A retry of a lost response can recover a receipt after the source changes,
// but cannot create a new action for a withdrawn decision.
func (h handler) SubmitReleaseDraft(ctx context.Context, req *connect.Request[v1.SubmitReleaseDraftRequest]) (*connect.Response[v1.SubmitReleaseDraftResponse], error) {
	if h.submitter == nil {
		return nil, connect.NewError(connect.CodeUnavailable, nil)
	}
	m := req.Msg
	if m.Id == "" || m.DecisionId == "" || m.DraftRevisionId == "" || m.PackageDigest == "" || strings.TrimSpace(m.IdempotencyKey) == "" {
		return nil, invalidRelease("provide the exact decision, revision, package digest and original handoff key")
	}
	d, replay, err := h.repo.PriorSubmission(ctx, m.Id, m.IdempotencyKey)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	var draft core.Draft
	if replay {
		draft, err = h.repo.Get(ctx, m.Id)
		if err != nil {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
	} else {
		s, err := h.repo.RevalidateForRelease(ctx, m.Id)
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		if !s.CurrentDecision() || !validWindow(s.Decision.Package.Intent, time.Now(), true) {
			return nil, invalidRelease("approved package is no longer current")
		}
		draft, d = s.Draft, s.Decision
	}
	p := d.Package
	if d.ID != m.DecisionId || d.Digest != m.PackageDigest || p.RevisionID != m.DraftRevisionId ||
		(m.IdentityId != "" && m.IdentityId != p.Intent.IdentityID) || (m.Lane != "" && m.Lane != p.Intent.Lane) ||
		(m.DisclosureVisible && p.Intent.Disclosure == "") {
		return nil, invalidRelease("submission differs from the approved package")
	}
	if !replay {
		if err = h.verifyReleaseMedia(ctx, p); err != nil {
			return nil, err
		}
		if err = h.repo.BeginSubmission(ctx, d, m.IdempotencyKey); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
	}
	sub := cm.Submission{IdentityID: p.Intent.IdentityID, Lane: p.Intent.Lane, DraftID: p.DraftID, DraftRevisionID: p.RevisionID,
		PackageDigest: d.Digest, DecisionID: d.ID, IdempotencyKey: m.IdempotencyKey, DisclosureVisible: p.Intent.Disclosure != ""}
	for _, a := range p.Attachments {
		sub.AssetIDs = append(sub.AssetIDs, a.AssetID)
	}
	receipt, err := h.submitter.SubmitRelease(ctx, sub)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if err = h.repo.SaveReceipt(ctx, d.ID, m.IdempotencyKey, receipt.ID); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&v1.SubmitReleaseDraftResponse{Draft: draftMessage(draft), ReleaseId: receipt.ID, ActionId: receipt.ActionID, ReleaseStatus: receipt.Status}), nil
}

func (h handler) verifyReleaseMedia(ctx context.Context, p core.ReleasePackage) error {
	r := &readiness{GetReleaseReadinessResponse: &v1.GetReleaseReadinessResponse{}, pkg: p}
	h.verifyMedia(ctx, r)
	if len(r.Reasons) > 0 {
		return invalidRelease(r.Reasons[0].Code + " slot " + r.Reasons[0].Evidence)
	}
	return nil
}
