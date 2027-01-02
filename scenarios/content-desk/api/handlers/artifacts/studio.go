package artifacts

import (
	"context"
	"crypto/sha256"
	"fmt"

	"connectrpc.com/connect"
	core "content-desk/internal/artifacts"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	"google.golang.org/protobuf/proto"
)

func returnMessage(t core.StudioReturn) *v1.StudioReturn {
	return &v1.StudioReturn{Id: t.ID, DraftId: t.DraftID, ProjectId: t.ProjectID, CampaignId: t.CampaignID, BaseRevisionId: t.BaseRevisionID, Disposition: t.Disposition,
		Candidate: attachmentMessage(t.Candidate), ReturnedAt: formatTimestamp(t.ReturnedAt), RevisionId: t.RevisionID, Correction: t.Correction, Brief: t.Brief, ParentReturnId: t.ParentReturnID, AssetStatus: t.AssetStatus}
}

func studioGuard(g *v1.DraftRevisionGuard, msg proto.Message) (core.RevisionGuard, string, error) {
	if g.GetDraftId() == "" || g.RevisionId == "" || g.IdempotencyKey == "" || g.BodySha256 == "" {
		return core.RevisionGuard{}, "", connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("an exact studio return guard is required"))
	}
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(msg)
	if err != nil {
		return core.RevisionGuard{}, "", connect.NewError(connect.CodeInvalidArgument, err)
	}
	return core.RevisionGuard{Key: g.IdempotencyKey, RevisionID: g.RevisionId, BodySHA256: g.BodySha256}, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (h handler) RecordStudioReturn(ctx context.Context, req *connect.Request[v1.RecordStudioReturnRequest]) (*connect.Response[v1.RecordStudioReturnResponse], error) {
	m := req.Msg
	g, fingerprint, err := studioGuard(m.Guard, m)
	if err != nil {
		return nil, err
	}
	prior, ok, err := h.repo.ReplayReturn(ctx, g.Key, fingerprint, false)
	if err != nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, err)
	}
	if ok {
		return connect.NewResponse(&v1.RecordStudioReturnResponse{Result: returnMessage(prior)}), nil
	}
	if h.assets == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("asset studio is unavailable"))
	}
	ref, err := h.assets.ResolveCandidate(ctx, m.AssetId)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if m.ProducingScenario == "" || m.ProducerVersion == "" || m.ExpectedContentSha256 == "" || ref.ID != m.AssetId || ref.Pin.ProducingScenario != m.ProducingScenario || ref.Pin.ProducerVersion != m.ProducerVersion || ref.Pin.ContentSHA256 != m.ExpectedContentSha256 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("producer, version or bytes differ from the selected export"))
	}
	a := core.Attachment{Language: m.Language, DraftID: m.Guard.DraftId, AssetID: m.AssetId, Pin: ref.Pin, Role: m.Role, AltText: m.AltText, Position: int(m.Position), AspectRatio: m.AspectRatio}
	take, err := h.repo.RecordReturn(ctx, core.StudioReturn{DraftID: a.DraftID, ProjectID: m.ProjectId, CampaignID: m.CampaignId, Candidate: a, Brief: m.Brief, ParentReturnID: m.ParentReturnId, AssetStatus: ref.Status}, g, fingerprint)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&v1.RecordStudioReturnResponse{Result: returnMessage(take)}), nil
}

func (h handler) DecideStudioReturn(ctx context.Context, req *connect.Request[v1.DecideStudioReturnRequest]) (*connect.Response[v1.DecideStudioReturnResponse], error) {
	m := req.Msg
	g, fingerprint, err := studioGuard(m.Guard, m)
	if err != nil {
		return nil, err
	}
	prior, ok, err := h.repo.ReplayReturn(ctx, g.Key, fingerprint, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, err)
	}
	if ok {
		return connect.NewResponse(&v1.DecideStudioReturnResponse{Result: returnMessage(prior)}), nil
	}
	d := core.StudioDecision{ID: m.ReturnId, DraftID: m.Guard.DraftId, Guard: g, Disposition: m.Disposition, Correction: m.Correction, Fingerprint: fingerprint}
	if len(m.Companions) > 0 && m.Disposition != "adopted" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("companions require adoption"))
	}
	if m.Disposition == "adopted" {
		if h.assets == nil {
			return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("asset studio is unavailable"))
		}
		resolve := func(id, version string) (core.AssetPin, error) {
			item, err := h.repo.GetReturn(ctx, d.DraftID, id)
			if err != nil {
				return core.AssetPin{}, connect.NewError(connect.CodeNotFound, err)
			}
			ref, err := h.assets.ResolveReleasedAsset(ctx, item.Candidate.AssetID)
			if err != nil {
				return core.AssetPin{}, connect.NewError(connect.CodeFailedPrecondition, err)
			}
			if ref.ID != item.Candidate.AssetID || version == "" || ref.Pin.ReleaseVersion != version {
				return core.AssetPin{}, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("release changed, inspect the asset again"))
			}
			return ref.Pin, nil
		}
		if d.Pin, err = resolve(d.ID, m.ExpectedReleaseVersion); err != nil {
			return nil, err
		}
		for _, side := range m.Companions {
			pin, err := resolve(side.GetReturnId(), side.GetExpectedReleaseVersion())
			if err != nil {
				return nil, err
			}
			d.Companions = append(d.Companions, core.Companion{ReturnID: side.ReturnId, Pin: pin})
		}
	}
	take, err := h.repo.DecideReturn(ctx, d)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&v1.DecideStudioReturnResponse{Result: returnMessage(take)}), nil
}

func (h handler) ListStudioReturns(ctx context.Context, req *connect.Request[v1.ListStudioReturnsRequest]) (*connect.Response[v1.ListStudioReturnsResponse], error) {
	takes, err := h.repo.ListReturns(ctx, req.Msg.DraftId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &v1.ListStudioReturnsResponse{}
	for _, t := range takes {
		row := returnMessage(t)
		if t.Disposition != "declined" {
			row.AssetStatus = "unavailable"
			if h.assets != nil {
				if ref, err := h.assets.ResolveCandidate(ctx, t.Candidate.AssetID); err == nil {
					row.AssetStatus = "changed"
					p := t.Candidate.Pin
					if p.ReleaseVersion == "" {
						p.ReleaseVersion, p.RightsRef = ref.Pin.ReleaseVersion, ref.Pin.RightsRef
					}
					if ref.ID == t.Candidate.AssetID && ref.Pin == p {
						row.AssetStatus = ref.Status
						row.Candidate.ReleaseVersion, row.Candidate.RightsRef = p.ReleaseVersion, p.RightsRef
					}
				}
			}
		}
		out.Results = append(out.Results, row)
	}
	return connect.NewResponse(out), nil
}
