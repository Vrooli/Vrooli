package communication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/servicetoken"
	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	conversationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations/conversations_v1connect"
	_ "modernc.org/sqlite"
)

type hubFixture struct {
	conversationsconnect.UnimplementedConversationsServiceHandler
	calls []string
	ask   *conversations.Ask
}

func (f *hubFixture) PutAttachmentBlob(_ context.Context, req *connect.Request[conversations.PutAttachmentBlobRequest]) (*connect.Response[conversations.PutAttachmentBlobResponse], error) {
	if req.Header().Get("Authorization") != "Bearer fixture-token" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nil)
	}
	f.calls = append(f.calls, "upload")
	return connect.NewResponse(&conversations.PutAttachmentBlobResponse{Sha256: req.Msg.Sha256, SizeBytes: int64(len(req.Msg.Content))}), nil
}

func (f *hubFixture) GetAsk(_ context.Context, req *connect.Request[conversations.GetAskRequest]) (*connect.Response[conversations.GetAskResponse], error) {
	if req.Header().Get("Authorization") != "Bearer fixture-token" || f.ask == nil || req.Msg.AskId != f.ask.Id {
		return nil, connect.NewError(connect.CodePermissionDenied, ErrApprovalUnavailable)
	}
	return connect.NewResponse(&conversations.GetAskResponse{Ask: f.ask}), nil
}

func (f *hubFixture) CheckAsk(_ context.Context, req *connect.Request[conversations.CheckAskRequest]) (*connect.Response[conversations.CheckAskResponse], error) {
	if req.Header().Get("Authorization") != "Bearer fixture-token" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nil)
	}
	f.calls = append(f.calls, "check")
	return connect.NewResponse(&conversations.CheckAskResponse{}), nil
}
func (f *hubFixture) Ask(_ context.Context, req *connect.Request[conversations.AskRequest]) (*connect.Response[conversations.AskResponse], error) {
	if req.Header().Get("Authorization") != "Bearer fixture-token" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nil)
	}
	f.calls = append(f.calls, "ask")
	return connect.NewResponse(&conversations.AskResponse{AskId: "fixture-ask"}), nil
}

func TestHubClientUsesSenderIdentityAndPersistsReceipt(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	fixture := &hubFixture{}
	_, handler := conversationsconnect.NewConversationsServiceHandler(fixture)
	server := httptest.NewServer(handler)
	defer server.Close()
	config := HubClientConfig{Resolve: func(context.Context) (string, error) { return server.URL, nil }, HTTPClient: server.Client(), TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "fixture-token", ExpiresAt: time.Now().Add(time.Hour), Subject: hubsender.Principal("vrooli-mail"), Audience: hubsender.Audience, Scopes: []string{hubsender.Scope}}, nil
	})}}
	ctx := context.Background()
	submitter, err := NewHubSubmitter(ctx, db, func(context.Context) (string, error) { return "fixture-credential", nil }, config)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := exampleSnapshot()
	snapshot.Attachments = nil
	review := DecisionContext{Question: "Send?", Why: "Relevant.", FollowUpOwner: "Team", OnReply: "Review.", OnSilence: "Review later.", Verification: RecipientCheck{Status: "unverified", Details: "Not checked."}}
	request, err := BuildDecisionAsk("proposal", snapshot, review, time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := submitter.Submit(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", snapshot, request)
	if err != nil || receipt.AskID != "fixture-ask" || !receipt.Usable {
		t.Fatalf("receipt=%+v err=%v", receipt, err)
	}
	stored, err := NewSQLProposalLedger(db).Get(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal")
	if err != nil || stored.AskID != "fixture-ask" || stored.Status != "ready" {
		t.Fatalf("stored=%+v err=%v", stored, err)
	}
	if len(fixture.calls) != 2 || fixture.calls[0] != "check" || fixture.calls[1] != "ask" {
		t.Fatalf("calls=%v", fixture.calls)
	}
	fixture.ask = &conversations.Ask{Id: receipt.AskID, Source: "vrooli-mail", RequesterRef: request.IdempotencyKey, Kind: "decision", TemplateName: request.TemplateName, Question: request.Question, Options: request.Options, TemplateData: request.TemplateData, State: "answered", Answer: "approve", AnsweredBy: "owner", AnsweredByIdentityKind: "verified_human", AnsweredByIdentitySource: "cloudflare_access", AnsweredAt: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano), Deadline: request.Deadline}
	observation, err := submitter.ReadApproval(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", snapshot, time.Now())
	if err != nil || observation.AskID != receipt.AskID {
		t.Fatalf("approval=%+v err=%v", observation, err)
	}
	fixture.ask.Answer = "decline"
	if _, err := submitter.ReadApproval(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", snapshot, time.Now()); err == nil {
		t.Fatal("declined ask accepted")
	}
}

func TestHubClientRejectsWrongSenderIdentity(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	fixture := &hubFixture{}
	_, handler := conversationsconnect.NewConversationsServiceHandler(fixture)
	server := httptest.NewServer(handler)
	defer server.Close()
	config := HubClientConfig{Resolve: func(context.Context) (string, error) { return server.URL, nil }, HTTPClient: server.Client(), TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "fixture-token", ExpiresAt: time.Now().Add(time.Hour), Subject: hubsender.Principal("another-scenario"), Audience: hubsender.Audience, Scopes: []string{hubsender.Scope}}, nil
	})}}
	ctx := context.Background()
	submitter, err := NewHubSubmitter(ctx, db, func(context.Context) (string, error) { return "fixture-credential", nil }, config)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := exampleSnapshot()
	snapshot.Attachments = nil
	review := DecisionContext{Question: "Send?", Why: "Relevant.", FollowUpOwner: "Team", OnReply: "Review.", OnSilence: "Review later.", Verification: RecipientCheck{Status: "unverified", Details: "Not checked."}}
	request, err := BuildDecisionAsk("proposal", snapshot, review, time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := submitter.Submit(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "proposal", snapshot, request); err == nil {
		t.Fatal("wrong sender identity accepted")
	}
	if len(fixture.calls) != 0 {
		t.Fatalf("wrong identity reached Hub: %v", fixture.calls)
	}
}

func TestDecisionSessionPinsUploadAndSubmissionToOneHub(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	first, second := &hubFixture{}, &hubFixture{}
	_, firstHandler := conversationsconnect.NewConversationsServiceHandler(first)
	_, secondHandler := conversationsconnect.NewConversationsServiceHandler(second)
	server1, server2 := httptest.NewServer(firstHandler), httptest.NewServer(secondHandler)
	defer server1.Close()
	defer server2.Close()
	resolutions := 0
	cfg := HubClientConfig{Resolve: func(context.Context) (string, error) {
		resolutions++
		if resolutions == 1 {
			return server1.URL, nil
		}
		return server2.URL, nil
	}, TokenOptions: []servicetoken.Option{servicetoken.WithExchanger(func(context.Context, string) (servicetoken.Exchanged, error) {
		return servicetoken.Exchanged{AccessToken: "fixture-token", ExpiresAt: time.Now().Add(time.Hour), Subject: hubsender.Principal("vrooli-mail"), Audience: hubsender.Audience, Scopes: []string{hubsender.Scope}}, nil
	})}}
	lazy := LazyHubSubmitter{DB: db, Credential: func(context.Context) (string, error) { return "fixture-credential", nil }, Config: cfg}
	ctx, err := lazy.BeginDecisionSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("evidence")
	sum := sha256.Sum256(data)
	if err = lazy.UploadBlob(ctx, hex.EncodeToString(sum[:]), int64(len(data)), "text/plain", bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	snapshot := exampleSnapshot()
	snapshot.Attachments = nil
	review := DecisionContext{Question: "Send?", Why: "Relevant.", FollowUpOwner: "Team", OnReply: "Review.", OnSilence: "Review later.", Verification: RecipientCheck{Status: "unverified", Details: "Not checked."}}
	ask, err := BuildDecisionAsk("pinned", snapshot, review, time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lazy.Submit(ctx, ProposalScope{OwnerSubject: "owner", AccountID: snapshot.AccountID}, "pinned", snapshot, ask); err != nil {
		t.Fatal(err)
	}
	if resolutions != 1 || len(first.calls) != 3 || first.calls[0] != "upload" || first.calls[1] != "check" || first.calls[2] != "ask" || len(second.calls) != 0 {
		t.Fatalf("resolutions=%d first=%v second=%v", resolutions, first.calls, second.calls)
	}
}
