// Package artifacts mounts the draft-lifecycle Connect surface.
package artifacts

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	agentmanager "content-desk/integrations/agentmanager"
	assetstudio "content-desk/integrations/assetstudio"
	channelmanager "content-desk/integrations/channelmanager"
	internalartifacts "content-desk/internal/artifacts"
	"content-desk/internal/module"

	"connectrpc.com/connect"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts/artifacts_v1connect"
)

type handler struct {
	repo        internalartifacts.Repository
	submitter   channelmanager.Submitter
	eligibility channelmanager.EligibilityChecker
	assets      assetstudio.Resolver
	agents      agentmanager.Runner
}

var _ artifactsconnect.ArtifactsServiceHandler = handler{}

func (h handler) ListDrafts(ctx context.Context, _ *connect.Request[artifactsv1.ListDraftsRequest]) (*connect.Response[artifactsv1.ListDraftsResponse], error) {
	drafts, err := h.repo.List(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := &artifactsv1.ListDraftsResponse{}
	for _, draft := range drafts {
		response.Drafts = append(response.Drafts, draftMessage(draft))
	}
	return connect.NewResponse(response), nil
}

func (h handler) CreateDraft(ctx context.Context, request *connect.Request[artifactsv1.CreateDraftRequest]) (*connect.Response[artifactsv1.CreateDraftResponse], error) {
	input := internalartifacts.Draft{CampaignID: request.Msg.CampaignId, PostTypeID: request.Msg.PostTypeId, Body: request.Msg.Body, Channel: request.Msg.Channel, Format: request.Msg.Format, Lane: request.Msg.Lane, SKU: request.Msg.Sku, ScenarioName: request.Msg.ScenarioName, ProjectID: request.Msg.ProjectId, OneOff: request.Msg.OneOff, Creative: creativeContext(request.Msg.Creative)}
	var draft internalartifacts.Draft
	var err error
	if request.Msg.IdempotencyKey != "" {
		creator, ok := h.repo.(interface {
			CreateIdempotent(context.Context, internalartifacts.Draft, string) (internalartifacts.Draft, error)
		})
		if !ok {
			return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("draft-create idempotency is unavailable"))
		}
		draft, err = creator.CreateIdempotent(ctx, input, request.Msg.IdempotencyKey)
	} else {
		draft, err = h.repo.Create(ctx, input)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&artifactsv1.CreateDraftResponse{Draft: draftMessage(draft)}), nil
}

func (h handler) UpdateDraftBody(ctx context.Context, request *connect.Request[artifactsv1.UpdateDraftBodyRequest]) (*connect.Response[artifactsv1.UpdateDraftBodyResponse], error) {
	if g := request.Msg.Guard; g != nil {
		if request.Msg.Id != "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("provide the guarded draft identifier only"))
		}
		guard := internalartifacts.RevisionGuard{RevisionID: g.RevisionId, BodySHA256: g.BodySha256, Key: g.IdempotencyKey}
		if request.Msg.Creative != nil {
			creative := creativeContext(request.Msg.Creative)
			guard.Creative = &creative
		}
		draft, revision, err := h.repo.UpdateBodyExact(ctx, g.DraftId, request.Msg.Body, guard)
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return connect.NewResponse(&artifactsv1.UpdateDraftBodyResponse{Draft: &artifactsv1.Draft{Id: draft.ID, Body: draft.Body}, RevisionId: revision}), nil
	}
	if request.Msg.Creative != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("changes to the creative context require the exact revision guard"))
	}
	draft, err := h.repo.UpdateBody(ctx, request.Msg.Id, request.Msg.Body)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&artifactsv1.UpdateDraftBodyResponse{Draft: draftMessage(draft)}), nil
}

func (h handler) AttachReleasedAsset(ctx context.Context, request *connect.Request[artifactsv1.AttachReleasedAssetRequest]) (*connect.Response[artifactsv1.AttachReleasedAssetResponse], error) {
	if h.assets == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("asset studio integration is unavailable"))
	}
	asset, err := h.assets.ResolveReleasedAsset(ctx, request.Msg.AssetId)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if asset.ID != request.Msg.AssetId {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("asset studio returned a mismatched asset reference"))
	}
	var guard internalartifacts.RevisionGuard
	if g := request.Msg.Guard; g != nil {
		if g.DraftId != request.Msg.DraftId || g.RevisionId == "" || g.BodySha256 == "" || g.IdempotencyKey == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("an exact revision guard is required"))
		}
		guard = internalartifacts.RevisionGuard{RevisionID: g.RevisionId, BodySHA256: g.BodySha256, Key: g.IdempotencyKey}
	}
	attachment, err := h.repo.AttachExact(ctx, internalartifacts.Attachment{Language: request.Msg.Language, DraftID: request.Msg.DraftId, AssetID: asset.ID, Pin: asset.Pin, Role: request.Msg.Role, AspectRatio: request.Msg.AspectRatio, AltText: request.Msg.AltText, Position: int(request.Msg.Position)}, guard)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&artifactsv1.AttachReleasedAssetResponse{Attachment: attachmentMessage(attachment)}), nil
}

func (h handler) ListDraftAttachments(ctx context.Context, request *connect.Request[artifactsv1.ListDraftAttachmentsRequest]) (*connect.Response[artifactsv1.ListDraftAttachmentsResponse], error) {
	attachments, err := h.repo.ListAttachments(ctx, request.Msg.DraftId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := &artifactsv1.ListDraftAttachmentsResponse{}
	for _, attachment := range attachments {
		response.Attachments = append(response.Attachments, attachmentMessage(attachment))
	}
	return connect.NewResponse(response), nil
}

func (h handler) CommissionAgentWork(ctx context.Context, request *connect.Request[artifactsv1.CommissionAgentWorkRequest]) (*connect.Response[artifactsv1.CommissionAgentWorkResponse], error) {
	if h.agents == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("agent manager integration is unavailable"))
	}
	draft, err := h.repo.Get(ctx, request.Msg.DraftId)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	receipt, err := h.agents.Commission(ctx, agentmanager.Commission{DraftID: draft.ID, Action: request.Msg.Action, Body: draft.Body})
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	commission, err := h.repo.RecordAgentCommission(ctx, internalartifacts.AgentCommission{DraftID: draft.ID, Action: request.Msg.Action, TaskID: receipt.TaskID, RunID: receipt.RunID, Status: receipt.Status})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&artifactsv1.CommissionAgentWorkResponse{CommissionId: commission.ID, TaskId: commission.TaskID, RunId: commission.RunID, Status: commission.Status}), nil
}

func (h handler) GetAgentWorkResult(ctx context.Context, request *connect.Request[artifactsv1.GetAgentWorkResultRequest]) (*connect.Response[artifactsv1.GetAgentWorkResultResponse], error) {
	if h.agents == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("agent manager integration is unavailable"))
	}
	commission, err := h.repo.GetAgentCommission(ctx, request.Msg.CommissionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	result, err := h.agents.GetResult(ctx, commission.RunID)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return connect.NewResponse(&artifactsv1.GetAgentWorkResultResponse{RunId: commission.RunID, Status: result.Status, Body: result.Body}), nil
}

func (h handler) AdoptAgentSuggestion(ctx context.Context, request *connect.Request[artifactsv1.AdoptAgentSuggestionRequest]) (*connect.Response[artifactsv1.AdoptAgentSuggestionResponse], error) {
	commission, err := h.repo.GetAgentCommission(ctx, request.Msg.CommissionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if request.Msg.Body == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("agent suggestion body is required"))
	}
	draft, err := h.repo.UpdateBody(ctx, commission.DraftID, request.Msg.Body)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err := h.repo.RecordAgentAdoption(ctx, commission.ID, commission.DraftID, commission.RunID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&artifactsv1.AdoptAgentSuggestionResponse{Draft: draftMessage(draft)}), nil
}

func (h handler) RecordReleaseOutcome(ctx context.Context, request *connect.Request[artifactsv1.RecordReleaseOutcomeRequest]) (*connect.Response[artifactsv1.RecordReleaseOutcomeResponse], error) {
	return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("use RecordReleaseOutcomeV2 with exact submission and observation evidence"))
}

func (h handler) RecordReleaseOutcomeV2(ctx context.Context, request *connect.Request[artifactsv1.RecordReleaseOutcomeRequest]) (*connect.Response[artifactsv1.RecordReleaseOutcomeResponse], error) {
	m := request.Msg
	observedAt, err := time.Parse(time.RFC3339Nano, m.ObservedAt)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("parse observed_at: %w", err))
	}
	publishedAt, err := time.Parse(time.RFC3339Nano, m.PublishedAt)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("parse published_at: %w", err))
	}
	draft, recordID, err := h.repo.RecordReleaseOutcome(ctx, internalartifacts.ReleaseOutcome{DraftRevisionID: m.DraftRevisionId, ObservationID: m.ObservationId, EvidenceSource: m.EvidenceSource, PackageDigest: m.PackageDigest, AttemptID: m.AttemptId, ObservedAt: observedAt, FirstCommentStatus: m.FirstCommentStatus, ReceiptID: request.Msg.ReceiptId, DraftID: request.Msg.DraftId, Status: request.Msg.Status, PlatformPostID: request.Msg.PlatformPostId, PublishedURL: request.Msg.PublishedUrl, PublishedAt: publishedAt})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&artifactsv1.RecordReleaseOutcomeResponse{Draft: draftMessage(draft), PublishRecordId: recordID, ReceiptId: m.ReceiptId, DraftRevisionId: m.DraftRevisionId, ObservationId: m.ObservationId}), nil
}

func (h handler) TransitionDraft(ctx context.Context, request *connect.Request[artifactsv1.TransitionDraftRequest]) (*connect.Response[artifactsv1.TransitionDraftResponse], error) {
	draft, err := h.repo.Transition(ctx, request.Msg.Id, internalartifacts.DraftEvent(request.Msg.Event))
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&artifactsv1.TransitionDraftResponse{Draft: draftMessage(draft)}), nil
}

func (h handler) ApproveDraft(ctx context.Context, request *connect.Request[artifactsv1.ApproveDraftRequest]) (*connect.Response[artifactsv1.ApproveDraftResponse], error) {
	if request.Msg.ExpectedBody == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("expected body is required for exact approval"))
	}
	current, err := h.repo.GetCurrentRevision(ctx, request.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("read exact approval basis: %w", err))
	}
	if current.RevisionID != request.Msg.ExpectedRevisionId || current.Body != request.Msg.ExpectedBody {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("draft content changed; refresh the exact wording before approving"))
	}
	var target *internalartifacts.ReleaseTarget
	m := request.Msg
	response := &artifactsv1.ApproveDraftResponse{}
	if m.Intent != nil || m.IdentityId != "" || m.Lane != "" || m.ExpectedPackageDigest != "" {
		i := m.Intent
		if i == nil || m.ExpectedPackageDigest == "" || (m.IdentityId != "" && i.IdentityId != m.IdentityId) || (m.Lane != "" && i.Lane != m.Lane) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("targeted approval requires the exact release preview and digest"))
		}
		preview, err := h.inspect(ctx, m.Id, i)
		if err != nil {
			return nil, err
		}
		if preview.Decision != "needs_decision" || preview.Preview.PackageDigest != m.ExpectedPackageDigest {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("approval requires a current release preview: %s", preview.NextPrivateAction))
		}
		response.DecisionId, response.PackageDigest = uuid.NewString(), m.ExpectedPackageDigest
		target = &internalartifacts.ReleaseTarget{IdentityID: i.IdentityId, Lane: i.Lane, Eligibility: "eligible",
			Decision: &internalartifacts.ReleaseDecision{ID: response.DecisionId, Digest: response.PackageDigest, Package: preview.pkg}}
	}
	draft, err := h.repo.ApproveExact(ctx, request.Msg.Id, request.Msg.ExpectedRevisionId, request.Msg.ExpectedBody, target)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	response.Draft = draftMessage(draft)
	return connect.NewResponse(response), nil
}

// GetDraftCurrentRevision exposes the honest current-state read: the effective
// body and only the review/approval that still applies to it. A consumer must
// use this rather than a prior review or approval, which a revision may have
// invalidated.
func (h handler) GetDraftCurrentRevision(ctx context.Context, request *connect.Request[artifactsv1.GetDraftCurrentRevisionRequest]) (*connect.Response[artifactsv1.GetDraftCurrentRevisionResponse], error) {
	current, err := h.repo.GetCurrentRevision(ctx, request.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&artifactsv1.GetDraftCurrentRevisionResponse{CurrentRevision: currentRevisionMessage(current)}), nil
}

// GetDraftRevision reads exact historical wording only. It does not return or
// grant review, approval, or publication authority for that historical body.
func (h handler) GetDraftRevision(ctx context.Context, request *connect.Request[artifactsv1.GetDraftRevisionRequest]) (*connect.Response[artifactsv1.GetDraftRevisionResponse], error) {
	if request.Msg.DraftId == "" || request.Msg.RevisionId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("draft and revision ids are required"))
	}
	stored, err := h.repo.GetStoredRevision(ctx, request.Msg.DraftId, request.Msg.RevisionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	rev := &artifactsv1.DraftRevisionSnapshot{Creative: creativeMessage(stored.Creative), DraftId: stored.DraftID, RevisionId: stored.RevisionID, Body: stored.Body, ActorKind: stored.ActorKind, Capacity: stored.Capacity, CreatedAt: formatTimestamp(stored.CreatedAt)}
	for _, a := range stored.Attachments {
		rev.Attachments = append(rev.Attachments, attachmentMessage(a))
	}
	return connect.NewResponse(&artifactsv1.GetDraftRevisionResponse{Revision: rev}), nil
}

func creativeContext(m *artifactsv1.CreativeContext) internalartifacts.CreativeContext {
	return internalartifacts.CreativeContext{Title: m.GetTitle(), DestinationURL: m.GetDestinationUrl(), SourceWorkID: m.GetSourceWorkId(), Disclosure: m.GetDisclosure(), BrandID: m.GetBrandId(), BrandVersion: m.GetBrandVersion()}
}
func creativeMessage(c internalartifacts.CreativeContext) *artifactsv1.CreativeContext {
	if c == (internalartifacts.CreativeContext{}) {
		return nil
	}
	return &artifactsv1.CreativeContext{Title: c.Title, DestinationUrl: c.DestinationURL, SourceWorkId: c.SourceWorkID, Disclosure: c.Disclosure, BrandId: c.BrandID, BrandVersion: c.BrandVersion}
}
func draftMessage(draft internalartifacts.Draft) *artifactsv1.Draft {
	return &artifactsv1.Draft{Id: draft.ID, CampaignId: draft.CampaignID, Status: string(draft.Status), PostTypeId: draft.PostTypeID, Body: draft.Body, Channel: draft.Channel, Format: draft.Format, Lane: draft.Lane, Sku: draft.SKU, ScenarioName: draft.ScenarioName, ProjectId: draft.ProjectID, OneOff: draft.OneOff, Creative: creativeMessage(draft.Creative)}
}

func attachmentMessage(attachment internalartifacts.Attachment) *artifactsv1.DraftAttachment {
	pin := attachment.Pin
	return &artifactsv1.DraftAttachment{Language: attachment.Language, ContentSha256: pin.ContentSHA256, ByteLength: pin.ByteLength, ReleaseVersion: pin.ReleaseVersion, RightsRef: pin.RightsRef, Disclosure: pin.Disclosure, MediaType: pin.MediaType, ProducingScenario: pin.ProducingScenario, ProducerVersion: pin.ProducerVersion, Width: pin.Width, Height: pin.Height, AiGenerated: pin.AIGenerated, Id: attachment.ID, DraftId: attachment.DraftID, AssetId: attachment.AssetID, Role: attachment.Role, AspectRatio: attachment.AspectRatio, AltText: attachment.AltText, Position: int32(attachment.Position)}
}

func currentRevisionMessage(current internalartifacts.CurrentRevision) *artifactsv1.DraftCurrentRevision {
	return &artifactsv1.DraftCurrentRevision{
		DraftId:               current.DraftID,
		Status:                string(current.Status),
		Body:                  current.Body,
		RevisionId:            current.RevisionID,
		RevisionActorKind:     current.ActorKind,
		RevisionCapacity:      current.Capacity,
		CreatedAt:             formatTimestamp(current.CreatedAt),
		ReviewRunId:           current.ReviewRunID,
		ReviewAt:              formatTimestamp(current.ReviewAt),
		ApprovalActorKind:     current.ApprovalActorKind,
		ApprovalCapacity:      current.ApprovalCapacity,
		ApprovedAt:            formatTimestamp(current.ApprovedAt),
		HasStoredRevision:     current.HasStoredRevision(),
		HasApplicableReview:   current.HasApplicableReview(),
		HasApplicableApproval: current.HasApplicableApproval(),
		BodySha256:            fmt.Sprintf("%x", sha256.Sum256([]byte(current.Body))),
	}
}

func formatTimestamp(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func Module(db *database.RoutedDB) module.Module {
	client := channelmanager.NewClient()
	path, h := artifactsconnect.NewArtifactsServiceHandler(handler{repo: internalartifacts.NewSQLiteRepository(db), submitter: client, eligibility: client, assets: assetstudio.NewClient(), agents: agentmanager.NewClient()})
	return module.Module{Name: "artifacts", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: h}) }, Endpoints: Endpoints}
}
func Schema() string { return internalartifacts.Schema() }

var Endpoints = []module.EndpointDescriptor{
	{ID: "artifacts_list_release_targets", Path: artifactsconnect.ArtifactsServiceListReleaseTargetsProcedure, Method: "POST", Summary: "Inspect Channel Manager choices for this draft", Category: "artifacts"},
	{ID: "artifacts_record_return", Path: artifactsconnect.ArtifactsServiceRecordStudioReturnProcedure, Method: "POST", Summary: "Retain an exact studio take for private comparison", Category: "artifacts"},
	{ID: "artifacts_decide_return", Path: artifactsconnect.ArtifactsServiceDecideStudioReturnProcedure, Method: "POST", Summary: "Decline or adopt a returned take against its source revision", Category: "artifacts"},
	{ID: "artifacts_list_returns", Path: artifactsconnect.ArtifactsServiceListStudioReturnsProcedure, Method: "POST", Summary: "List takes, dispositions and successor revisions", Category: "artifacts"},
	{ID: "artifacts_release_readiness", Path: artifactsconnect.ArtifactsServiceGetReleaseReadinessProcedure, Method: "POST", Summary: "Check the exact private release preview and outstanding evidence", Category: "artifacts"},
	{ID: "artifacts_resolve_release", Path: artifactsconnect.ArtifactsServiceResolveApprovedReleaseProcedure, Method: "POST", Summary: "Verify a specific destination decision and released media", Category: "artifacts"},
	{ID: "artifacts_approve", Path: artifactsconnect.ArtifactsServiceApproveDraftProcedure, Method: "POST", Summary: "Approve draft after all gates pass", Category: "artifacts"},
	{ID: "artifacts_create", Path: artifactsconnect.ArtifactsServiceCreateDraftProcedure, Method: "POST", Summary: "Create draft", Category: "artifacts"},
	{ID: "artifacts_list", Path: artifactsconnect.ArtifactsServiceListDraftsProcedure, Method: "POST", Summary: "List drafts", Category: "artifacts"},
	{ID: "artifacts_submit_release", Path: artifactsconnect.ArtifactsServiceSubmitReleaseDraftProcedure, Method: "POST", Summary: "Submit an approved draft to Channel Manager", Category: "artifacts"},
	{ID: "artifacts_record_release_outcome", Path: artifactsconnect.ArtifactsServiceRecordReleaseOutcomeProcedure, Method: "POST", Summary: "Reject unbound legacy publication evidence", Category: "artifacts"},
	{ID: "artifacts_record_release_outcome_v2", Path: artifactsconnect.ArtifactsServiceRecordReleaseOutcomeV2Procedure, Method: "POST", Summary: "Match exact Channel Manager publication evidence", Category: "artifacts"},
	{ID: "artifacts_transition", Path: artifactsconnect.ArtifactsServiceTransitionDraftProcedure, Method: "POST", Summary: "Transition draft", Category: "artifacts"},
	{ID: "artifacts_get_current_revision", Path: artifactsconnect.ArtifactsServiceGetDraftCurrentRevisionProcedure, Method: "POST", Summary: "Read a draft's effective body and applicable review/approval authority", Category: "artifacts"},
	{ID: "artifacts_get_revision", Path: artifactsconnect.ArtifactsServiceGetDraftRevisionProcedure, Method: "POST", Summary: "Read exact historical draft wording without review or release authority", Category: "artifacts"},
	{ID: "artifacts_update_body", Path: artifactsconnect.ArtifactsServiceUpdateDraftBodyProcedure, Method: "POST", Summary: "Create attributed draft revision", Category: "artifacts"},
	{ID: "artifacts_attach_asset", Path: artifactsconnect.ArtifactsServiceAttachReleasedAssetProcedure, Method: "POST", Summary: "Attach a released Asset Studio reference", Category: "artifacts"},
	{ID: "artifacts_list_attachments", Path: artifactsconnect.ArtifactsServiceListDraftAttachmentsProcedure, Method: "POST", Summary: "List draft asset references", Category: "artifacts"},
	{ID: "artifacts_commission_agent_work", Path: artifactsconnect.ArtifactsServiceCommissionAgentWorkProcedure, Method: "POST", Summary: "Commission a governed editorial Agent Manager run", Category: "artifacts"},
	{ID: "artifacts_get_agent_work_result", Path: artifactsconnect.ArtifactsServiceGetAgentWorkResultProcedure, Method: "POST", Summary: "Read a governed editorial Agent Manager result", Category: "artifacts"},
	{ID: "artifacts_adopt_agent_suggestion", Path: artifactsconnect.ArtifactsServiceAdoptAgentSuggestionProcedure, Method: "POST", Summary: "Operator-adopt an editable Agent Manager suggestion", Category: "artifacts"},
}
