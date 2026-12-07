package proposals

import (
	"context"
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	proposalsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	proposalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals/proposals_v1connect"
	"vrooli-mail/internal/communication"
	"vrooli-mail/internal/module"
	"vrooli-mail/internal/replyawait"
)

type Requester interface {
	ReconcileReview(context.Context, string, string) (communication.DecisionReceipt, error)
	RequestReview(context.Context, string, string, int64, string, communication.DecisionContext, time.Time) (communication.DecisionReceipt, error)
}
type SendRecovery interface {
	Reconcile(context.Context, string, string) (communication.ProviderReceipt, error)
}
type ApprovedSender interface {
	Send(context.Context, string, string, string) (communication.ProviderReceipt, error)
}
type FollowUpReader interface {
	Get(context.Context, string, string) (communication.FollowUp, error)
}
type FollowUpLister interface {
	List(context.Context, string, string, int) ([]communication.FollowUpEntry, string, error)
}
type AssignedFollowUpLister interface {
	ListAssigned(context.Context, string, string, int) ([]communication.FollowUpEntry, string, error)
}
type ReplyWaiter interface {
	Create(context.Context, string, string, string, time.Time) (replyawait.Wait, error)
	Status(context.Context, string) (replyawait.Wait, error)
}
type ManagerReplyWaiter interface {
	StatusForRun(context.Context, string, string) (replyawait.Wait, error)
}
type Handler struct {
	Service   Requester
	Recovery  SendRecovery
	Sender    ApprovedSender
	FollowUp  FollowUpReader
	ReplyWait ReplyWaiter
}

var _ proposalsconnect.ProposalsServiceHandler = Handler{}

func Module(service Requester, recoveries ...SendRecovery) module.Module {
	var recovery SendRecovery
	if len(recoveries) > 0 {
		recovery = recoveries[0]
	}
	return ModuleWithSend(service, recovery, nil)
}
func ModuleWithSend(service Requester, recovery SendRecovery, sender ApprovedSender, followUps ...FollowUpReader) module.Module {
	var followUp FollowUpReader
	if len(followUps) > 0 {
		followUp = followUps[0]
	}
	return ModuleWithReplyWaits(service, recovery, sender, followUp, nil)
}
func ModuleWithReplyWaits(service Requester, recovery SendRecovery, sender ApprovedSender, followUp FollowUpReader, waits ReplyWaiter) module.Module {
	implementation := Handler{Service: service, Recovery: recovery, Sender: sender, FollowUp: followUp, ReplyWait: waits}
	path, handler := proposalsconnect.NewProposalsServiceHandler(implementation)
	_, reviewHandler := proposalsconnect.NewProposalsServiceHandler(implementation, connect.WithReadMaxBytes(90<<20))
	reviewHandler = limitReviewUploads(reviewHandler)
	return module.Module{Name: "proposals", Mount: func(r *mux.Router) {
		r.Handle(proposalsconnect.ProposalsServiceRequestReviewProcedure, reviewHandler).Methods(http.MethodPost)
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
	}, Endpoints: Endpoints}
}

// Review requests can contain file-sized evidence. Bound their concurrent
// decoding separately from the small recovery and delivery procedures.
func limitReviewUploads(next http.Handler) http.Handler {
	slots := make(chan struct{}, 2)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-timer.C:
			w.Header().Set("Retry-After", "5")
			http.Error(w, "review uploads are busy; retry", http.StatusServiceUnavailable)
			return
		case <-r.Context().Done():
			return
		}
		controller := http.NewResponseController(w)
		_ = controller.SetReadDeadline(time.Now().Add(10 * time.Minute))
		_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Minute))
		next.ServeHTTP(w, r)
	})
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "proposals_get_reply_wait_for_run", Path: proposalsconnect.ProposalsServiceGetReplyWaitForRunProcedure, Method: "POST", Summary: "Get a parked run's reply wait status", Description: "Checks possible replies for the dedicated Agent Manager service and exact run.", Category: "proposals"},
	{ID: "proposals_create_reply_wait", Path: proposalsconnect.ProposalsServiceCreateReplyWaitProcedure, Method: "POST", Summary: "Create an assigned reply wait", Description: "Creates a bounded wait for the verified assigned agent run.", Category: "proposals"},
	{ID: "proposals_get_reply_wait", Path: proposalsconnect.ProposalsServiceGetReplyWaitProcedure, Method: "POST", Summary: "Get assigned reply wait status", Description: "Checks possible captured replies for the same authorized run.", Category: "proposals"},
	{ID: "proposals_list_follow_ups", Path: proposalsconnect.ProposalsServiceListFollowUpsProcedure, Method: "POST", Summary: "List sent follow-up plans", Description: "Lists authorized sent commands with their saved follow-up plans.", Category: "proposals"},
	{ID: "proposals_get_follow_up", Path: proposalsconnect.ProposalsServiceGetFollowUpProcedure, Method: "POST", Summary: "Get sent follow-up context", Description: "Reads the approved follow-up plan for a verified sent command.", Category: "proposals"},
	{ID: "proposals_send_approved", Path: proposalsconnect.ProposalsServiceSendApprovedProcedure, Method: "POST", Summary: "Send an approved email", Description: "Submits one exact approved draft with current account and sender authority.", Category: "proposals"},
	{ID: "proposals_reconcile_send", Path: proposalsconnect.ProposalsServiceReconcileSendProcedure, Method: "POST", Summary: "Reconcile uncertain email delivery", Description: "Checks Sent evidence and records a matching receipt; never sends or retries.", Category: "proposals"},
	{ID: "proposals_reconcile_review", Path: proposalsconnect.ProposalsServiceReconcileReviewProcedure, Method: "POST", Summary: "Reconcile email review", Description: "Read-only recovery of a previously submitted review.", Category: "proposals"},
	{ID: "proposals_request_review", Path: proposalsconnect.ProposalsServiceRequestReviewProcedure, Method: "POST", Summary: "Request email review", Description: "Requests a decision on an exact saved draft revision; never sends email.", Category: "proposals"}}

func (h Handler) RequestReview(ctx context.Context, req *connect.Request[proposalsv1.RequestReviewRequest]) (*connect.Response[proposalsv1.RequestReviewResponse], error) {
	if h.Service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("review unavailable"))
	}
	m := req.Msg
	review := communication.DecisionContext{Question: m.GetQuestion(), Why: m.GetWhy(), FollowUpOwner: m.GetFollowUpOwner(), FollowUpAgentRunID: m.GetFollowUpAgentRunId(), OnReply: m.GetOnReply(), OnSilence: m.GetOnSilence(), NotifyAccountOwner: m.GetNotifyAccountOwner(), Verification: communication.RecipientCheck{Status: m.GetVerificationStatus(), Details: m.GetVerificationDetails()}}
	if m.GetVerificationCheckedAtUnix() != 0 {
		checked := time.Unix(m.GetVerificationCheckedAtUnix(), 0).UTC()
		review.Verification.CheckedAt = &checked
	}
	for _, f := range m.GetReviewFiles() {
		if f == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid review file"))
		}
		review.ReviewFiles = append(review.ReviewFiles, communication.ReviewFile{Name: f.GetName(), Ref: f.GetRef(), SHA256: f.GetSha256(), Content: f.GetContent(), MediaType: f.GetMediaType()})
	}
	receipt, err := h.Service.RequestReview(ctx, m.GetAccountId(), m.GetDraftId(), m.GetDraftRevision(), m.GetProposalId(), review, time.Unix(m.GetDeadlineUnix(), 0))
	if err != nil {
		switch {
		case errors.Is(err, communication.ErrDeniedProposal):
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("review access denied"))
		case errors.Is(err, communication.ErrInvalidDecision), errors.Is(err, communication.ErrInvalidSnapshot):
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("review details incomplete or invalid"))
		case errors.Is(err, communication.ErrDraftChanged), errors.Is(err, communication.ErrProposalConflict), errors.Is(err, communication.ErrDecisionFilesUnavailable):
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("draft changed, proposal conflicts, or review files are unavailable"))
		case errors.Is(err, communication.ErrDecisionOutcomeUnknown), errors.Is(err, communication.ErrDecisionReceiptUnrecorded), errors.Is(err, communication.ErrDecisionNeedsReview):
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("review outcome needs reconciliation; retain the same proposal ID"))
		default:
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("review unavailable; retain the same proposal ID"))
		}
	}
	return connect.NewResponse(&proposalsv1.RequestReviewResponse{AskId: receipt.AskID, Usable: receipt.Usable}), nil
}

func (h Handler) CreateReplyWait(ctx context.Context, req *connect.Request[proposalsv1.CreateReplyWaitRequest]) (*connect.Response[proposalsv1.CreateReplyWaitResponse], error) {
	if h.ReplyWait == nil {
		return nil, connect.NewError(connect.CodeUnavailable, replyawait.ErrUnavailable)
	}
	w, err := h.ReplyWait.Create(ctx, req.Msg.GetAccountId(), req.Msg.GetCommandId(), req.Msg.GetRequestId(), time.Unix(req.Msg.GetExpiresAtUnix(), 0))
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, replyawait.ErrUnavailable)
	}
	return connect.NewResponse(&proposalsv1.CreateReplyWaitResponse{Handle: w.Handle, ExpiresAtUnix: w.ExpiresAt.Unix()}), nil
}
func (h Handler) GetReplyWait(ctx context.Context, req *connect.Request[proposalsv1.GetReplyWaitRequest]) (*connect.Response[proposalsv1.GetReplyWaitResponse], error) {
	if h.ReplyWait == nil {
		return nil, connect.NewError(connect.CodeUnavailable, replyawait.ErrUnavailable)
	}
	w, err := h.ReplyWait.Status(ctx, req.Msg.GetHandle())
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, replyawait.ErrUnavailable)
	}
	return connect.NewResponse(&proposalsv1.GetReplyWaitResponse{PossibleReplyCount: w.PossibleReplyCount, ExpiresAtUnix: w.ExpiresAt.Unix()}), nil
}

func (h Handler) GetReplyWaitForRun(ctx context.Context, req *connect.Request[proposalsv1.GetReplyWaitForRunRequest]) (*connect.Response[proposalsv1.GetReplyWaitResponse], error) {
	manager, ok := h.ReplyWait.(ManagerReplyWaiter)
	if !ok {
		return nil, connect.NewError(connect.CodeUnavailable, replyawait.ErrUnavailable)
	}
	w, err := manager.StatusForRun(ctx, req.Msg.GetHandle(), req.Msg.GetRunId())
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, replyawait.ErrUnavailable)
	}
	return connect.NewResponse(&proposalsv1.GetReplyWaitResponse{PossibleReplyCount: w.PossibleReplyCount, ExpiresAtUnix: w.ExpiresAt.Unix()}), nil
}

func (h Handler) GetFollowUp(ctx context.Context, req *connect.Request[proposalsv1.GetFollowUpRequest]) (*connect.Response[proposalsv1.GetFollowUpResponse], error) {
	if h.FollowUp == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("follow-up context unavailable"))
	}
	follow, err := h.FollowUp.Get(ctx, req.Msg.GetAccountId(), req.Msg.GetCommandId())
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("follow-up context unavailable"))
	}
	return connect.NewResponse(followUpResponse(follow)), nil
}
func followUpResponse(follow communication.FollowUp) *proposalsv1.GetFollowUpResponse {
	return &proposalsv1.GetFollowUpResponse{ProposalId: follow.ProposalID, ProviderMessageId: follow.MessageID, ProviderThreadId: follow.ThreadID, InternetMessageId: follow.InternetMessageID, Owner: follow.Owner, FollowUpAgentRunId: follow.AgentRunID, OnReply: follow.OnReply, OnSilence: follow.OnSilence}
}
func (h Handler) ListFollowUps(ctx context.Context, req *connect.Request[proposalsv1.ListFollowUpsRequest]) (*connect.Response[proposalsv1.ListFollowUpsResponse], error) {
	lister, ok := h.FollowUp.(FollowUpLister)
	if !ok {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("follow-up context unavailable"))
	}
	limit := int(req.Msg.GetLimit())
	if limit == 0 {
		limit = 25
	}
	if limit < 1 || limit > 100 || len(req.Msg.GetAfterCommandId()) > 256 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid follow-up page"))
	}
	var entries []communication.FollowUpEntry
	var next string
	var err error
	if req.Msg.GetAssignedToMe() {
		assigned, ok := h.FollowUp.(AssignedFollowUpLister)
		if !ok {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("assigned follow-up context unavailable"))
		}
		entries, next, err = assigned.ListAssigned(ctx, req.Msg.GetAccountId(), req.Msg.GetAfterCommandId(), limit)
	} else {
		entries, next, err = lister.List(ctx, req.Msg.GetAccountId(), req.Msg.GetAfterCommandId(), limit)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("follow-up context unavailable"))
	}
	result := &proposalsv1.ListFollowUpsResponse{NextCommandId: next}
	for _, entry := range entries {
		result.Entries = append(result.Entries, &proposalsv1.FollowUpEntry{CommandId: entry.CommandID, FollowUp: followUpResponse(entry.FollowUp), PossibleReplyCount: entry.PossibleReplyCount, ReplyEvidenceAvailable: entry.ReplyEvidenceAvailable})
	}
	return connect.NewResponse(result), nil
}

func (h Handler) ReconcileReview(ctx context.Context, req *connect.Request[proposalsv1.ReconcileReviewRequest]) (*connect.Response[proposalsv1.RequestReviewResponse], error) {
	if h.Service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("review unavailable"))
	}
	receipt, err := h.Service.ReconcileReview(ctx, req.Msg.GetAccountId(), req.Msg.GetProposalId())
	if err != nil {
		if errors.Is(err, communication.ErrDeniedProposal) {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("review access denied"))
		}
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("review outcome remains unknown"))
	}
	return connect.NewResponse(&proposalsv1.RequestReviewResponse{AskId: receipt.AskID, Usable: receipt.Usable}), nil
}

func (h Handler) ReconcileSend(ctx context.Context, req *connect.Request[proposalsv1.ReconcileSendRequest]) (*connect.Response[proposalsv1.ReconcileSendResponse], error) {
	if h.Recovery == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("send recovery unavailable"))
	}
	if req.Msg.GetAccountId() == "" || req.Msg.GetCommandId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("account and command are required"))
	}
	receipt, err := h.Recovery.Reconcile(ctx, req.Msg.GetAccountId(), req.Msg.GetCommandId())
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("sent evidence unavailable or inconclusive; do not retry automatically"))
	}
	return connect.NewResponse(&proposalsv1.ReconcileSendResponse{ProviderMessageId: receipt.MessageID, ProviderThreadId: receipt.ThreadID}), nil
}

func (h Handler) SendApproved(ctx context.Context, req *connect.Request[proposalsv1.SendApprovedRequest]) (*connect.Response[proposalsv1.SendApprovedResponse], error) {
	if h.Sender == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("send unavailable"))
	}
	m := req.Msg
	if m.GetAccountId() == "" || m.GetProposalId() == "" || m.GetCommandId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("account, proposal and stable command IDs are required"))
	}
	receipt, err := h.Sender.Send(ctx, m.GetAccountId(), m.GetProposalId(), m.GetCommandId())
	if err != nil {
		switch {
		case errors.Is(err, communication.ErrSendNotAuthorized):
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("send authority or approval unavailable"))
		case errors.Is(err, communication.ErrSendNotDispatched):
			return nil, connect.NewError(connect.CodeAborted, errors.New("message was not submitted; retry the same command after resolving the issue"))
		case errors.Is(err, communication.ErrDraftChanged), errors.Is(err, communication.ErrSendConflict), errors.Is(err, communication.ErrDecisionFilesUnavailable):
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("draft changed or command already claimed; inspect its status before any retry"))
		case errors.Is(err, communication.ErrSendOutcomeUnknown), errors.Is(err, communication.ErrSendReceiptUnrecorded):
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("send outcome uncertain; reconcile the same command before any retry"))
		case errors.Is(err, communication.ErrSendRejected):
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("provider rejected the message"))
		default:
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("send unavailable; inspect the same command before retrying"))
		}
	}
	return connect.NewResponse(&proposalsv1.SendApprovedResponse{ProviderMessageId: receipt.MessageID, ProviderThreadId: receipt.ThreadID}), nil
}
