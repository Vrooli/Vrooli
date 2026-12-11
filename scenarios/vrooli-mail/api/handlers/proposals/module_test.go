package proposals

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	proposalsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
	proposalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals/proposals_v1connect"
	"vrooli-mail/internal/communication"
)

func TestReviewUploadGateBoundsConcurrentDecoding(t *testing.T) {
	entered := make(chan struct{}, 3)
	release := make(chan struct{})
	done := make(chan struct{}, 3)
	h := limitReviewUploads(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { entered <- struct{}{}; <-release }))
	call := func(ctx context.Context) {
		defer func() { done <- struct{}{} }()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil).WithContext(ctx))
	}
	go call(context.Background())
	go call(context.Background())
	<-entered
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	go call(ctx)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancelled request remained queued")
	}
	select {
	case <-entered:
		t.Fatal("third request entered while both slots were held")
	default:
	}
	close(release)
	<-done
	<-done
}

type requestFixture struct {
	calls    int
	err      error
	review   communication.DecisionContext
	proposal string
}

func (f *requestFixture) RequestReview(_ context.Context, _, _ string, _ int64, id string, review communication.DecisionContext, _ time.Time) (communication.DecisionReceipt, error) {
	f.calls++
	f.review = review
	f.proposal = id
	if f.err != nil {
		return communication.DecisionReceipt{}, f.err
	}
	return communication.DecisionReceipt{AskID: "ask", Usable: true}, nil
}
func (f *requestFixture) ReconcileReview(_ context.Context, _, id string) (communication.DecisionReceipt, error) {
	f.calls++
	f.proposal = id
	if f.err != nil {
		return communication.DecisionReceipt{}, f.err
	}
	return communication.DecisionReceipt{AskID: "recovered", Usable: false}, nil
}
func TestRequestReviewTransportPreservesContextAndReportsUncertainOutcome(t *testing.T) {
	f := &requestFixture{}
	_, handler := proposalsconnect.NewProposalsServiceHandler(Handler{Service: f})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := proposalsconnect.NewProposalsServiceClient(server.Client(), server.URL)
	now := time.Now().Unix()
	build := func() *connect.Request[proposalsv1.RequestReviewRequest] {
		return connect.NewRequest(&proposalsv1.RequestReviewRequest{AccountId: "account", DraftId: "draft", DraftRevision: 4, ProposalId: "stable", Question: "Send?", Why: "Context", VerificationStatus: "partial", VerificationDetails: "Role unconfirmed", VerificationCheckedAtUnix: now, FollowUpOwner: "Owner", OnReply: "Review", OnSilence: "Wait", DeadlineUnix: now + 3600, ReviewFiles: []*proposalsv1.ReviewFile{{Name: "file", Ref: "packet/file", Sha256: strings.Repeat("a", 64), Content: []byte("synthetic review evidence"), MediaType: "text/plain"}}})
	}
	result, err := client.RequestReview(context.Background(), build())
	if err != nil || result.Msg.AskId != "ask" || !result.Msg.Usable || f.proposal != "stable" || len(f.review.ReviewFiles) != 1 || f.review.Verification.CheckedAt == nil {
		t.Fatalf("result %+v %v", result, err)
	}
	if file := f.review.ReviewFiles[0]; string(file.Content) != "synthetic review evidence" || file.MediaType != "text/plain" {
		t.Fatalf("review evidence did not survive transport: %+v", file)
	}
	f.err = communication.ErrDecisionOutcomeUnknown
	if _, err = client.RequestReview(context.Background(), build()); connect.CodeOf(err) != connect.CodeUnavailable || !strings.Contains(err.Error(), "same proposal ID") {
		t.Fatalf("uncertain %v", err)
	}
	f.err = communication.ErrDeniedProposal
	if _, err = client.RequestReview(context.Background(), build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("denied %v", err)
	}
	f.err = communication.ErrDecisionFilesUnavailable
	if _, err = client.RequestReview(context.Background(), build()); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("files %v", err)
	}
}

type recoveryFixture struct {
	calls            int
	err              error
	account, command string
}

func (f *recoveryFixture) Reconcile(_ context.Context, account, command string) (communication.ProviderReceipt, error) {
	f.calls++
	f.account = account
	f.command = command
	if f.err != nil {
		return communication.ProviderReceipt{}, f.err
	}
	return communication.ProviderReceipt{MessageID: "provider-msg", ThreadID: "provider-thread"}, nil
}
func TestReconcileSendTransportReportsOnlyVerifiedReceipt(t *testing.T) {
	f := &recoveryFixture{}
	_, handler := proposalsconnect.NewProposalsServiceHandler(Handler{Recovery: f})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := proposalsconnect.NewProposalsServiceClient(server.Client(), server.URL)
	req := func(account, command string) *connect.Request[proposalsv1.ReconcileSendRequest] {
		return connect.NewRequest(&proposalsv1.ReconcileSendRequest{AccountId: account, CommandId: command})
	}
	if _, err := client.ReconcileSend(context.Background(), req("", "command")); connect.CodeOf(err) != connect.CodeInvalidArgument || f.calls != 0 {
		t.Fatalf("invalid: %v", err)
	}
	resp, err := client.ReconcileSend(context.Background(), req("account", "command"))
	if err != nil || resp.Msg.ProviderMessageId != "provider-msg" || resp.Msg.ProviderThreadId != "provider-thread" || f.account != "account" || f.command != "command" {
		t.Fatalf("receipt %+v %v", resp, err)
	}
	f.err = communication.ErrSendReconciliation
	if _, err = client.ReconcileSend(context.Background(), req("account", "command")); connect.CodeOf(err) != connect.CodeUnavailable || !strings.Contains(err.Error(), "do not retry automatically") {
		t.Fatalf("uncertain %v", err)
	}
}

type approvedSenderFixture struct {
	calls                      int
	err                        error
	account, proposal, command string
}

func (f *approvedSenderFixture) Send(_ context.Context, account, proposal, command string) (communication.ProviderReceipt, error) {
	f.calls++
	f.account, f.proposal, f.command = account, proposal, command
	if f.err != nil {
		return communication.ProviderReceipt{}, f.err
	}
	return communication.ProviderReceipt{MessageID: "provider-message", ThreadID: "provider-thread"}, nil
}
func TestSendApprovedTransportPreservesStableCommandAndUncertainOutcome(t *testing.T) {
	f := &approvedSenderFixture{}
	_, handler := proposalsconnect.NewProposalsServiceHandler(Handler{Sender: f})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := proposalsconnect.NewProposalsServiceClient(server.Client(), server.URL)
	request := func(command string) *connect.Request[proposalsv1.SendApprovedRequest] {
		return connect.NewRequest(&proposalsv1.SendApprovedRequest{AccountId: "account", ProposalId: "proposal", CommandId: command})
	}
	if _, err := client.SendApproved(context.Background(), request("")); connect.CodeOf(err) != connect.CodeInvalidArgument || f.calls != 0 {
		t.Fatalf("invalid %v", err)
	}
	response, err := client.SendApproved(context.Background(), request("command"))
	if err != nil || response.Msg.ProviderMessageId != "provider-message" || f.command != "command" || f.proposal != "proposal" {
		t.Fatalf("receipt %+v %v", response, err)
	}
	f.err = communication.ErrSendOutcomeUnknown
	if _, err = client.SendApproved(context.Background(), request("command")); connect.CodeOf(err) != connect.CodeUnavailable || !strings.Contains(err.Error(), "reconcile the same command") {
		t.Fatalf("uncertain %v", err)
	}
	f.err = communication.ErrSendNotDispatched
	if _, err = client.SendApproved(context.Background(), request("command")); connect.CodeOf(err) != connect.CodeAborted || !strings.Contains(err.Error(), "retry the same command") {
		t.Fatalf("not dispatched %v", err)
	}
	f.err = communication.ErrDraftChanged
	if _, err = client.SendApproved(context.Background(), request("command")); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("changed %v", err)
	}
}
