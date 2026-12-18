package artifacts

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"

	assetstudio "content-desk/integrations/assetstudio"
	channelmanager "content-desk/integrations/channelmanager"
	internalartifacts "content-desk/internal/artifacts"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
)

type repositoryStub struct {
	internalartifacts.Repository
	draft                          internalartifacts.Draft
	target                         internalartifacts.ReleaseTarget
	attachment                     internalartifacts.Attachment
	current                        internalartifacts.CurrentRevision
	stored                         internalartifacts.StoredRevision
	approvedRevision, approvedBody string
}

func (r repositoryStub) GetCurrentRevision(context.Context, string) (internalartifacts.CurrentRevision, error) {
	return r.current, nil
}

func (r repositoryStub) GetStoredRevision(context.Context, string, string) (internalartifacts.StoredRevision, error) {
	return r.stored, nil
}

func (r *repositoryStub) ApproveExact(_ context.Context, _ string, revisionID, body string, target *internalartifacts.ReleaseTarget) (internalartifacts.Draft, error) {
	if target != nil {
		r.target = *target
	}
	r.approvedRevision, r.approvedBody = revisionID, body
	r.draft.Status = internalartifacts.DraftApproved
	return r.draft, nil
}

func (r *repositoryStub) Create(_ context.Context, draft internalartifacts.Draft) (internalartifacts.Draft, error) {
	if draft.ProjectID == "" {
		draft.ProjectID = "unassigned"
	}
	r.draft = draft
	return draft, nil
}

func (r *repositoryStub) Attach(_ context.Context, attachment internalartifacts.Attachment) (internalartifacts.Attachment, error) {
	attachment.ID = "attachment-1"
	r.attachment = attachment
	return attachment, nil
}

func (r *repositoryStub) ListAttachments(_ context.Context, _ string) ([]internalartifacts.Attachment, error) {
	if r.attachment.ID == "" {
		return nil, nil
	}
	return []internalartifacts.Attachment{r.attachment}, nil
}

func (r repositoryStub) Get(context.Context, string) (internalartifacts.Draft, error) {
	return r.draft, nil
}

func (r repositoryStub) RevalidateForRelease(ctx context.Context, id string) (internalartifacts.ReleaseSnapshot, error) {
	if r.draft.Status != internalartifacts.DraftApproved {
		return internalartifacts.ReleaseSnapshot{}, context.Canceled
	}
	attachments, err := r.ListAttachments(ctx, id)
	snapshot := internalartifacts.ReleaseSnapshot{Draft: r.draft, DraftRevisionID: r.current.RevisionID, Attachments: attachments}
	if r.target.Eligibility != "" {
		snapshot.Target = &r.target
	}
	return snapshot, err
}

func (r repositoryStub) GetReleaseTarget(_ context.Context, _ string) (internalartifacts.ReleaseTarget, bool, error) {
	if r.target.Eligibility == "" {
		return internalartifacts.ReleaseTarget{}, false, nil
	}
	return r.target, true, nil
}

type submitterStub struct {
	receipt channelmanager.Receipt
	request channelmanager.Submission
	err     error
}

func TestCreateDraftReturnsCampaignFreeUnassignedDraft(t *testing.T) {
	repo := &repositoryStub{}
	h := handler{repo: repo}
	response, err := h.CreateDraft(context.Background(), connect.NewRequest(&artifactsv1.CreateDraftRequest{PostTypeId: "dev-log", Channel: "x-twitter", Format: "post"}))
	require.NoError(t, err)
	require.Equal(t, "", repo.draft.CampaignID)
	require.Equal(t, "unassigned", repo.draft.ProjectID)
	require.Equal(t, "", response.Msg.Draft.CampaignId)
	require.Equal(t, "unassigned", response.Msg.Draft.ProjectId)
}

func TestCreateDraftPassesThroughOneOffMode(t *testing.T) {
	repo := &repositoryStub{current: internalartifacts.CurrentRevision{DraftID: "one-off-fixture", Body: "fixture text", RevisionID: "revision-fixture"}}
	h := handler{repo: repo}
	response, err := h.CreateDraft(context.Background(), connect.NewRequest(&artifactsv1.CreateDraftRequest{Body: "fixture text", Channel: "reddit", Format: "text", OneOff: true}))
	require.NoError(t, err)
	require.True(t, repo.draft.OneOff)
	require.True(t, response.Msg.Draft.OneOff)
	require.Empty(t, response.Msg.Draft.PostTypeId)
	readback, err := h.GetDraftCurrentRevision(context.Background(), connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: response.Msg.Draft.Id}))
	require.NoError(t, err)
	require.Equal(t, "fixture text", readback.Msg.CurrentRevision.Body)
	require.Equal(t, "revision-fixture", readback.Msg.CurrentRevision.RevisionId)
	digest := sha256.Sum256([]byte(readback.Msg.CurrentRevision.Body))
	require.Equal(t, fmt.Sprintf("%x", digest), readback.Msg.CurrentRevision.BodySha256)
	t.Logf("handler readback: draft_id=%s revision_id=%s body_sha256=%s", readback.Msg.CurrentRevision.DraftId, readback.Msg.CurrentRevision.RevisionId, readback.Msg.CurrentRevision.BodySha256)
}

type eligibilityStub struct {
	result string
	err    error
}

type assetStub struct {
	reference assetstudio.Reference
	err       error
}

func (s assetStub) ResolveReleasedAsset(context.Context, string) (assetstudio.Reference, error) {
	return s.reference, s.err
}

func (s eligibilityStub) CheckEligibility(context.Context, string, string) (string, error) {
	return s.result, s.err
}

func (s *submitterStub) SubmitRelease(_ context.Context, request channelmanager.Submission) (channelmanager.Receipt, error) {
	s.request = request
	return s.receipt, s.err
}

// [REQ:CONTENTD-P1-006]
func TestSubmitReleaseDraftDelegatesOnlyApprovedDrafts(t *testing.T) {
	submitter := &submitterStub{receipt: channelmanager.Receipt{ID: "release-1", ActionID: "action-1", Status: "scheduled"}}
	repo := &repositoryStub{draft: internalartifacts.Draft{ID: "draft-1", Status: internalartifacts.DraftApproved}, current: internalartifacts.CurrentRevision{DraftID: "draft-1", RevisionID: "human-approved-rev-1"}, attachment: internalartifacts.Attachment{ID: "attachment-1", DraftID: "draft-1", AssetID: "asset-1"}}
	h := handler{repo: repo, submitter: submitter}
	request := connect.NewRequest(&artifactsv1.SubmitReleaseDraftRequest{Id: "draft-1", IdentityId: "identity-1", Lane: "main", IdempotencyKey: "release-key", DisclosureVisible: true})
	_, err := h.SubmitReleaseDraft(context.Background(), request)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Empty(t, submitter.request.DraftID)
	repo.target = internalartifacts.ReleaseTarget{IdentityID: "identity-1", Lane: "main", Eligibility: "eligible"}
	response, err := h.SubmitReleaseDraft(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, "release-1", response.Msg.ReleaseId)
	require.Equal(t, channelmanager.Submission{IdentityID: "identity-1", Lane: "main", DraftID: "draft-1", DraftRevisionID: "human-approved-rev-1", IdempotencyKey: "release-key", AssetIDs: []string{"asset-1"}, DisclosureVisible: true}, submitter.request)
}

func TestSubmitReleaseDraftFailsClosedForNonApprovedDraft(t *testing.T) {
	h := handler{repo: &repositoryStub{draft: internalartifacts.Draft{ID: "draft-1", Status: internalartifacts.DraftReviewed}}, submitter: &submitterStub{}}
	_, err := h.SubmitReleaseDraft(context.Background(), connect.NewRequest(&artifactsv1.SubmitReleaseDraftRequest{Id: "draft-1", IdentityId: "identity-1", Lane: "main", IdempotencyKey: "release-key"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

func TestSubmitReleaseDraftFailsClosedWithoutExactApprovedRevision(t *testing.T) {
	submitter := &submitterStub{}
	repo := &repositoryStub{
		draft:  internalartifacts.Draft{ID: "draft-legacy", Status: internalartifacts.DraftApproved},
		target: internalartifacts.ReleaseTarget{IdentityID: "identity-1", Lane: "main", Eligibility: "eligible"},
	}
	h := handler{repo: repo, submitter: submitter}
	_, err := h.SubmitReleaseDraft(context.Background(), connect.NewRequest(&artifactsv1.SubmitReleaseDraftRequest{Id: "draft-legacy", IdempotencyKey: "release-legacy"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Empty(t, submitter.request.DraftID)
}

// A draft approved for a specific account must release to that account. A
// request that names a different identity or lane is refused before any Channel
// Manager dispatch, so approval and release cannot diverge.
func TestSubmitReleaseDraftRejectsTargetThatDiffersFromApproved(t *testing.T) {
	submitter := &submitterStub{}
	repo := &repositoryStub{draft: internalartifacts.Draft{ID: "draft-1", Status: internalartifacts.DraftApproved}, current: internalartifacts.CurrentRevision{RevisionID: "approved-revision-1"}, target: internalartifacts.ReleaseTarget{IdentityID: "identity-1", Lane: "main", Eligibility: "eligible"}}
	h := handler{repo: repo, submitter: submitter}
	_, err := h.SubmitReleaseDraft(context.Background(), connect.NewRequest(&artifactsv1.SubmitReleaseDraftRequest{Id: "draft-1", IdentityId: "identity-2", Lane: "main", IdempotencyKey: "release-key"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Empty(t, submitter.request.IdentityID)
}

// When the request omits the target, the recorded approved target is used
// instead of failing on an empty identity.
func TestSubmitReleaseDraftUsesApprovedTargetWhenRequestOmitsIt(t *testing.T) {
	submitter := &submitterStub{receipt: channelmanager.Receipt{ID: "release-1"}}
	repo := &repositoryStub{draft: internalartifacts.Draft{ID: "draft-1", Status: internalartifacts.DraftApproved}, current: internalartifacts.CurrentRevision{RevisionID: "approved-revision-1"}, target: internalartifacts.ReleaseTarget{IdentityID: "identity-1", Lane: "main", Eligibility: "eligible"}}
	h := handler{repo: repo, submitter: submitter}
	if _, err := h.SubmitReleaseDraft(context.Background(), connect.NewRequest(&artifactsv1.SubmitReleaseDraftRequest{Id: "draft-1", IdempotencyKey: "release-key"})); err != nil {
		t.Fatal(err)
	}
	require.Equal(t, "identity-1", submitter.request.IdentityID)
	require.Equal(t, "main", submitter.request.Lane)
}

// A targetless approval cannot release without naming both an identity and a
// lane, and a recorded ineligible target is never released.
func TestSubmitReleaseDraftFailsClosedWithoutUsableTarget(t *testing.T) {
	approved := internalartifacts.Draft{ID: "draft-1", Status: internalartifacts.DraftApproved}
	h := handler{repo: &repositoryStub{draft: approved}, submitter: &submitterStub{}}
	_, err := h.SubmitReleaseDraft(context.Background(), connect.NewRequest(&artifactsv1.SubmitReleaseDraftRequest{Id: "draft-1", IdempotencyKey: "release-key"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	ineligible := handler{repo: &repositoryStub{draft: approved, target: internalartifacts.ReleaseTarget{IdentityID: "identity-1", Lane: "main", Eligibility: "not_eligible"}}, submitter: &submitterStub{}}
	_, err = ineligible.SubmitReleaseDraft(context.Background(), connect.NewRequest(&artifactsv1.SubmitReleaseDraftRequest{Id: "draft-1", IdentityId: "identity-1", Lane: "main", IdempotencyKey: "release-key"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

// [REQ:CONTENTD-P1-005]
func TestTargetedApprovalRequiresEligibleChannelManagerIdentity(t *testing.T) {
	repo := &repositoryStub{draft: internalartifacts.Draft{ID: "draft-1", Status: internalartifacts.DraftReviewed}, current: internalartifacts.CurrentRevision{RevisionID: "rev-1", Body: "exact text"}}
	h := handler{repo: repo, eligibility: eligibilityStub{result: "not_eligible"}}
	_, err := h.ApproveDraft(context.Background(), connect.NewRequest(&artifactsv1.ApproveDraftRequest{Id: "draft-1", ExpectedRevisionId: "rev-1", ExpectedBody: "exact text", IdentityId: "identity-1", Lane: "main"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Empty(t, repo.target.Eligibility)
}

func TestApproveDraftRequiresExactDisplayedRevisionAndWording(t *testing.T) {
	repo := &repositoryStub{draft: internalartifacts.Draft{ID: "draft-1", Status: internalartifacts.DraftReviewed}, current: internalartifacts.CurrentRevision{RevisionID: "rev-current", Body: "current text"}}
	h := handler{repo: repo}
	_, err := h.ApproveDraft(context.Background(), connect.NewRequest(&artifactsv1.ApproveDraftRequest{Id: "draft-1", ExpectedRevisionId: "rev-old", ExpectedBody: "old text"}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Empty(t, repo.approvedBody)
	_, err = h.ApproveDraft(context.Background(), connect.NewRequest(&artifactsv1.ApproveDraftRequest{Id: "draft-1", ExpectedRevisionId: "rev-current", ExpectedBody: "current text"}))
	require.NoError(t, err)
	require.Equal(t, "rev-current", repo.approvedRevision)
	require.Equal(t, "current text", repo.approvedBody)
}

func TestApproveDraftRejectsMissingExactBasis(t *testing.T) {
	h := handler{repo: &repositoryStub{}}
	_, err := h.ApproveDraft(context.Background(), connect.NewRequest(&artifactsv1.ApproveDraftRequest{Id: "draft-1"}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// [REQ:CONTENTD-P1-009]
func TestAttachReleasedAssetStoresOnlyValidatedMetadataReference(t *testing.T) {
	repo := &repositoryStub{}
	h := handler{repo: repo, assets: assetStub{reference: assetstudio.Reference{ID: "asset-1", AltText: "Asset Studio alt", MediaType: "image/png", Width: 1600, Height: 900}}}
	response, err := h.AttachReleasedAsset(context.Background(), connect.NewRequest(&artifactsv1.AttachReleasedAssetRequest{DraftId: "draft-1", AssetId: "asset-1", Role: "hero", AspectRatio: "16:9", AltText: "Operator-provided accessible description", Position: 0}))
	require.NoError(t, err)
	require.Equal(t, "asset-1", response.Msg.Attachment.AssetId)
	require.Equal(t, "Operator-provided accessible description", repo.attachment.AltText)
	require.Empty(t, response.Msg.Attachment.ProtoReflect().GetUnknown())
}

// The current-revision read must report only authority that still applies to the
// effective body: a revision that invalidated the prior review/approval resolves
// to has_* = false, so a consumer cannot release under stale authority.
func TestGetDraftCurrentRevisionExposesOnlyApplicableAuthority(t *testing.T) {
	repo := &repositoryStub{current: internalartifacts.CurrentRevision{
		DraftID:    "draft-1",
		Status:     internalartifacts.DraftBlocked,
		Body:       "effective body",
		RevisionID: "rev-2",
		ActorKind:  "operator",
		Capacity:   "editor",
	}}
	h := handler{repo: repo}
	response, err := h.GetDraftCurrentRevision(context.Background(), connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: "draft-1"}))
	require.NoError(t, err)
	current := response.Msg.CurrentRevision
	require.Equal(t, "draft-1", current.DraftId)
	require.Equal(t, "effective body", current.Body)
	digest := sha256.Sum256([]byte(current.Body))
	require.Equal(t, fmt.Sprintf("%x", digest), current.BodySha256)
	require.Equal(t, "rev-2", current.RevisionId)
	require.True(t, current.HasStoredRevision)
	require.False(t, current.HasApplicableReview)
	require.False(t, current.HasApplicableApproval)
	require.Empty(t, current.ReviewRunId)
	require.Empty(t, current.ApprovalActorKind)
}

// A still-applicable review and approval are reported with their stored
// provenance, not collapsed into a boolean.
func TestGetDraftCurrentRevisionReportsApplicableAuthority(t *testing.T) {
	repo := &repositoryStub{current: internalartifacts.CurrentRevision{
		DraftID:           "draft-1",
		Status:            internalartifacts.DraftApproved,
		Body:              "approved body",
		RevisionID:        "rev-1",
		ReviewRunID:       "run-1",
		ApprovalActorKind: "operator",
		ApprovalCapacity:  "editor",
	}}
	h := handler{repo: repo}
	response, err := h.GetDraftCurrentRevision(context.Background(), connect.NewRequest(&artifactsv1.GetDraftCurrentRevisionRequest{Id: "draft-1"}))
	require.NoError(t, err)
	current := response.Msg.CurrentRevision
	require.True(t, current.HasStoredRevision)
	require.True(t, current.HasApplicableReview)
	require.True(t, current.HasApplicableApproval)
	require.Equal(t, "run-1", current.ReviewRunId)
	require.Equal(t, "operator", current.ApprovalActorKind)
}

func TestGetDraftRevisionReturnsExactHistoricalTextWithoutAuthority(t *testing.T) {
	repo := &repositoryStub{stored: internalartifacts.StoredRevision{DraftID: "draft-1", RevisionID: "rev-old", Body: "old body", ActorKind: "operator", Capacity: "editor"}}
	h := handler{repo: repo}
	response, err := h.GetDraftRevision(context.Background(), connect.NewRequest(&artifactsv1.GetDraftRevisionRequest{DraftId: "draft-1", RevisionId: "rev-old"}))
	require.NoError(t, err)
	require.Equal(t, "draft-1", response.Msg.Revision.DraftId)
	require.Equal(t, "rev-old", response.Msg.Revision.RevisionId)
	require.Equal(t, "old body", response.Msg.Revision.Body)
	_, err = h.GetDraftRevision(context.Background(), connect.NewRequest(&artifactsv1.GetDraftRevisionRequest{DraftId: "draft-1"}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
