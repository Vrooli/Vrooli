package channelmanager

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"channel-manager/integrations/contentdesk"
	core "channel-manager/internal/channelmanager"
	"channel-manager/internal/module"
	"channel-manager/internal/operator"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager/channelmanager_v1connect"
	"google.golang.org/protobuf/proto"
)

var publicationEndpoints = []module.EndpointDescriptor{
	{ID: "channel_manager_activate_identity", Path: rpc.ChannelManagerServiceActivateIdentityProcedure, Method: http.MethodPost, Summary: "Attest or disconnect a manual publisher as the owner", Category: "channel-manager"},
	{ID: "channel_manager_submit_release_v2", Path: rpc.ChannelManagerServiceSubmitReleaseV2Procedure, Method: http.MethodPost, Summary: "Reserve an exact approved Content Desk release", Category: "channel-manager"},
	{ID: "channel_manager_get_release", Path: rpc.ChannelManagerServiceGetReleaseProcedure, Method: http.MethodPost, Summary: "Inspect the original release, attempt and next safe action", Category: "channel-manager"},
	{ID: "channel_manager_prepare_workspace_release", Path: rpc.ChannelManagerServicePrepareWorkspaceReleaseProcedure, Method: http.MethodPost, Summary: "Preview the exact workspace release", Category: "channel-manager"},
	{ID: "channel_manager_admit_workspace_release", Path: rpc.ChannelManagerServiceAdmitWorkspaceReleaseProcedure, Method: http.MethodPost, Summary: "Approve and reserve the exact preview as the owner", Category: "channel-manager"},
	{ID: "channel_manager_begin_release", Path: rpc.ChannelManagerServiceBeginReleaseProcedure, Method: http.MethodPost, Summary: "Commit the one authorized handoff", Category: "channel-manager"},
	{ID: "channel_manager_cancel_release", Path: rpc.ChannelManagerServiceCancelReleaseProcedure, Method: http.MethodPost, Summary: "Cancel an unstarted local reservation", Category: "channel-manager"},
	{ID: "channel_manager_reconcile_release", Path: rpc.ChannelManagerServiceReconcileReleaseProcedure, Method: http.MethodPost, Summary: "Verify the original attempt by read-only lookup", Category: "channel-manager"},
	{ID: "channel_manager_report_publication", Path: rpc.ChannelManagerServiceReportPublicationProcedure, Method: http.MethodPost, Summary: "Record an owner report without claiming independent verification", Category: "channel-manager"},
}

func owner(ctx context.Context) (string, error) {
	if !operator.Verified(ctx) {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("open Channel Manager as the verified owner"))
	}
	if p, ok := identity.PrincipalFromContext(ctx); ok && p.Subject != "" {
		return p.Subject, nil
	}
	return "local-owner", nil
}
func gateError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, core.ErrLedgerConflict) || errors.Is(err, core.ErrWorkspaceConflict) {
		return connect.NewError(connect.CodeAborted, err)
	}
	return connect.NewError(connect.CodeFailedPrecondition, err)
}
func commitError(err error) error {
	if errors.Is(err, core.ErrLedgerConflict) || errors.Is(err, core.ErrWorkspaceConflict) {
		return gateError(err)
	}
	return connect.NewError(connect.CodeUnavailable, errors.New("the ledger could not confirm the change. Inspect the original release before continuing"))
}
func (h *api) readLedger(ctx context.Context) (*core.Service, error) {
	s, err := h.store.Snapshot(ctx, h.service)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("publishing ledger unavailable"))
	}
	return s, nil
}
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
func requestDigest(m proto.Message) string {
	wire, _ := (proto.MarshalOptions{Deterministic: true}).Marshal(m)
	hash := sha256.Sum256(append([]byte(string(m.ProtoReflect().Descriptor().FullName())+":"), wire...))
	return hex.EncodeToString(hash[:])
}

func (h *api) receipt(r *core.ReleaseReceipt, preview bool) *pb.ReleaseReceipt {
	out := &pb.ReleaseReceipt{Id: r.ID, DraftId: r.DraftID, ActionId: r.ActionID, Status: r.Status, PlatformPostId: r.PlatformPostID, PublishedUrl: r.PublishedURL, FirstCommentStatus: r.FirstCommentStatus, DraftRevisionId: r.DraftRevisionID,
		NextAction: r.NextAction(h.clock.Now()), OutcomeSource: r.OutcomeSource, DeliveryStatus: r.DeliveryStatus, PublishedAt: stamp(r.CompletedAt)}
	if p := r.Package; p != nil {
		out.PackageDigest, out.DecisionId, out.ScheduledAt = p.Digest, p.DecisionID, p.ScheduledAt
		if preview {
			out.ApprovedAt = stamp(p.ApprovedAt)
			if r.DeliveryError != "" {
				out.DeliveryError = "Content Desk has not confirmed the result. Check the original record and redeliver this observation."
			}
			for _, o := range r.Evidence {
				out.Observations = append(out.Observations, &pb.ReleaseObservation{Id: o.ID, Source: o.Source, ObservedAt: stamp(o.ObservedAt), PublishedAt: stamp(o.PublishedAt), DeliveryStatus: o.DeliveryStatus, FirstCommentStatus: o.FirstCommentStatus})
			}
			out.Preview = &pb.ReleasePreview{Body: p.Body, Title: p.Title, DestinationUrl: p.DestinationURL, Destination: p.Destination, Route: p.Route, IdentityId: p.IdentityID,
				IdentityRevision: p.IdentityRevision, Lane: p.Lane, Visibility: p.Visibility, TimeZone: p.Zone, ExpiresAt: stamp(p.ExpiresAt), Disclosure: p.Disclosure,
				FirstComment: p.FirstComment, FormatKind: p.Format, Origin: p.Origin, PlatformId: p.PlatformID, WorkspacePostId: p.WorkspacePostID}
			for _, m := range p.Media {
				out.Preview.Media = append(out.Preview.Media, &pb.ReleaseMedia{AssetId: m.ID, Role: m.Role, Language: m.Language, MediaType: m.MediaType, ContentSha256: m.SHA256, ReleaseVersion: m.Version, AltText: m.Alt, ByteLength: m.Bytes, Width: int32(m.Width), Height: int32(m.Height)})
			}
		}
	}
	if r.Attempt != nil {
		out.AttemptId, out.AttemptStatus = r.Attempt.ID, r.Attempt.State
	}
	if len(r.Evidence) > 0 {
		out.ObservationId = r.Evidence[len(r.Evidence)-1].ID
	}
	return out
}

func (h *api) GetRelease(ctx context.Context, req *connect.Request[pb.GetReleaseRequest]) (*connect.Response[pb.ReleaseReceipt], error) {
	if _, err := owner(ctx); err != nil {
		return nil, err
	}
	if (req.Msg.ReleaseId == "") == (req.Msg.IdempotencyKey == "") {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("supply one release ID or key"))
	}
	s, err := h.readLedger(ctx)
	if err != nil {
		return nil, err
	}
	r := s.Releases[req.Msg.IdempotencyKey]
	if req.Msg.ReleaseId != "" {
		r = s.FindRelease(req.Msg.ReleaseId)
	}
	if r == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("release not found"))
	}
	return connect.NewResponse(h.receipt(r, true)), nil
}

func (h *api) GetEligibility(ctx context.Context, req *connect.Request[pb.GetEligibilityRequest]) (*connect.Response[pb.GetEligibilityResponse], error) {
	m := req.Msg
	if m.IdentityId == "" || m.Lane == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("identity_id and lane are required"))
	}
	s, err := h.readLedger(ctx)
	if err != nil {
		return nil, err
	}
	cap := s.Capability(core.CapabilityQuery{IdentityID: m.IdentityId, Lane: m.Lane, Destination: m.Destination, Action: m.Action, Format: m.FormatKind, Route: m.Route})
	if cap.Eligibility == "eligible" {
		if _, err := h.checkProfile(ctx, s.Identities[m.IdentityId]); err != nil {
			cap.Eligibility, cap.Reason, cap.Repair = "not_eligible", "profile_unavailable", err.Error()
		}
	}
	out := capabilityResponse(s, m, cap)
	if i := s.Identities[m.IdentityId]; i != nil && i.Binding != nil {
		out.AttestedAt = stamp(i.Binding.CheckedAt)
	}
	return connect.NewResponse(out), nil
}

func capabilityResponse(s *core.Service, m *pb.GetEligibilityRequest, cap core.Capability) *pb.GetEligibilityResponse {
	out := &pb.GetEligibilityResponse{Eligibility: cap.Eligibility, Reason: cap.Reason, Repair: cap.Repair, PlatformId: cap.PlatformID, IdentityRevision: cap.Revision, Destination: cap.Destination, Route: cap.Route, CheckedAt: stamp(cap.CheckedAt), ExpiresAt: stamp(cap.ExpiresAt), Action: m.Action, FormatKind: m.FormatKind, Lane: m.Lane}
	if out.Action == "" {
		out.Action = "publish"
	}
	if platform, ok := s.Platforms[cap.PlatformID]; ok {
		out.DescriptorCapturedAt = platform.Provenance.CapturedAt
		out.SourceReferences = platform.Provenance.Sources
		out.DailyCeiling = int32(platform.DailyCeiling)
		for _, post := range platform.PostTypes {
			out.SupportedFormats = append(out.SupportedFormats, post.FormatKind)
		}
		if out.FormatKind == "" && len(out.SupportedFormats) == 1 {
			out.FormatKind = out.SupportedFormats[0]
		}
	}
	return out
}
func (h *api) eligibility(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := h.GetEligibility(r.Context(), connect.NewRequest(&pb.GetEligibilityRequest{IdentityId: mux.Vars(r)["id"], Lane: q.Get("lane"), Destination: q.Get("destination"), Action: q.Get("action"), FormatKind: q.Get("format_kind"), Route: q.Get("route")}))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res.Msg)
}

// Never interpret an old unversioned request as immediate executable work.
func (h *api) SubmitRelease(ctx context.Context, req *connect.Request[pb.SubmitReleaseRequest]) (*connect.Response[pb.SubmitReleaseResponse], error) {
	return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("use SubmitReleaseV2 with the approved decision, revision and digest"))
}

func (h *api) SubmitReleaseV2(ctx context.Context, req *connect.Request[pb.SubmitReleaseRequest]) (*connect.Response[pb.SubmitReleaseResponse], error) {
	m := req.Msg
	if !submittedDecision(m) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("supply the approved revision, decision, identity, lane and package digest"))
	}
	s, err := h.readLedger(ctx)
	if err != nil {
		return nil, err
	}
	fingerprint := requestDigest(m)
	r, err := s.LookupRequest(m.IdempotencyKey, fingerprint)
	if err != nil {
		return nil, gateError(err)
	}
	if r == nil {
		p, err := h.resolveDecision(ctx, m.DraftId, m.DraftRevisionId, m.PackageDigest, m.DecisionId)
		if err != nil {
			return nil, err
		}
		r, err = h.reserveDecision(ctx, s, p, m, fingerprint)
		if err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(&pb.SubmitReleaseResponse{Receipt: h.receipt(r, false)}), nil
}

func submittedDecision(m *pb.SubmitReleaseRequest) bool {
	return m.DraftId != "" && m.DraftRevisionId != "" && m.PackageDigest != "" && m.DecisionId != "" && m.IdentityId != "" && m.Lane != ""
}

func submittedTarget(m *pb.SubmitReleaseRequest, p core.ReleasePackage) error {
	if p.IdentityID != m.IdentityId || p.Lane != m.Lane || p.DisclosureVisible != m.DisclosureVisible || len(p.Media) != len(m.AssetIds) {
		return errors.New("submitted target differs from review")
	}
	for index, asset := range p.Media {
		if asset.ID != m.AssetIds[index] {
			return errors.New("media order differs from review")
		}
	}
	return nil
}

func (h *api) reserveDecision(ctx context.Context, s *core.Service, p core.ReleasePackage, m *pb.SubmitReleaseRequest, fingerprint string) (*core.ReleaseReceipt, error) {
	if err := submittedTarget(m, p); err != nil {
		return nil, gateError(err)
	}
	if err := h.verifyMedia(ctx, p); err != nil {
		return nil, gateError(err)
	}
	ws, err := h.checkProfile(ctx, s.Identities[p.IdentityID])
	if err != nil {
		return nil, gateError(err)
	}
	p.RequestDigest = fingerprint
	r, err := s.Admit(p, m.IdempotencyKey)
	if err != nil {
		return nil, gateError(err)
	}
	if err := h.store.Commit(ctx, s, ws); err != nil {
		return nil, commitError(err)
	}
	return r, nil
}

func (h *api) resolveDecision(ctx context.Context, draft, revision, digest, decision string) (core.ReleasePackage, error) {
	resolver, ok := h.deliverer.(contentdesk.ApprovalResolver)
	if !ok {
		return core.ReleasePackage{}, connect.NewError(connect.CodeUnavailable, errors.New("Content Desk approval lookup unavailable"))
	}
	p, err := resolver.ResolveApproved(ctx, draft, revision, digest, decision)
	if err != nil || p.DraftID != draft || p.Revision != revision || p.Digest != digest || p.DecisionID != decision || p.Origin != "content-desk" {
		return core.ReleasePackage{}, gateError(errors.New("Content Desk could not confirm this exact approval. Check the revision and expiry"))
	}
	return p, nil
}

func (h *api) resolveMedia(ctx context.Context, id, alt string) (core.Media, error) {
	if h.assets == nil {
		return core.Media{}, errors.New("Asset Studio unavailable")
	}
	ref, err := h.assets.ResolveReleasedAsset(ctx, id)
	if err != nil || ref.ID != id {
		return core.Media{}, errors.New("verify this media release and its rights in Asset Studio")
	}
	return core.Media{ID: ref.ID, ProducingScenario: ref.ProducingScenario, ProducerVersion: ref.ProducerVersion, Version: ref.ReleaseVersion, SHA256: ref.ContentSHA256, RightsRef: ref.RightsRef, Bytes: ref.ByteLength, MediaType: ref.MediaType, Width: ref.Width, Height: ref.Height, AI: ref.AI, Disclosure: ref.Disclosure, Alt: alt}, nil
}
func (h *api) verifyMedia(ctx context.Context, p core.ReleasePackage) error {
	for _, approved := range p.Media {
		current, err := h.resolveMedia(ctx, approved.ID, approved.Alt)
		if err != nil {
			return err
		}
		current.Role, current.Language = approved.Role, approved.Language
		if current != approved {
			return errors.New("media bytes, release metadata or rights changed since review")
		}
	}
	return nil
}
