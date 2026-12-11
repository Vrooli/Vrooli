package drafts

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/identity"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts"
	connectdrafts "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts/drafts_v1connect"
	_ "modernc.org/sqlite"
	domain "vrooli-mail/internal/drafts"
)

type uploadGrant bool

func (g uploadGrant) CanDraft(context.Context, identity.Principal, string) (bool, error) {
	return bool(g), nil
}

func TestUploadAttachmentTransportRequiresAccountAuthority(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(domain.Schema()); err != nil {
		t.Fatal(err)
	}
	blobs := blobstore.NewMemoryBlobStore()
	store := &domain.AttachmentStore{Repository: domain.NewSQLRepository(db), Blobs: func(context.Context) (blobstore.BlobStore, error) { return blobs, nil }}
	svc := domain.Service{Repository: domain.NewSQLRepository(db), Grants: uploadGrant(true), Attachments: store, AttachmentStorage: store}
	_, handler := connectdrafts.NewDraftsServiceHandler(Handler{Service: svc})
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, Scopes: []string{"vrooli-mail:write"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
	}))
	defer server.Close()
	client := connectdrafts.NewDraftsServiceClient(server.Client(), server.URL)
	result, err := client.UploadAttachment(context.Background(), connect.NewRequest(&pb.UploadAttachmentRequest{AccountId: "account", Filename: "file.txt", MediaType: "text/plain", Content: []byte("synthetic")}))
	if err != nil || result.Msg.Ref == "" || result.Msg.SizeBytes != 9 {
		t.Fatalf("upload %+v %v", result, err)
	}
	described, err := client.DescribeAttachments(context.Background(), connect.NewRequest(&pb.DescribeAttachmentsRequest{AccountId: "account", Refs: []string{result.Msg.Ref}}))
	if err != nil || len(described.Msg.Attachments) != 1 || described.Msg.Attachments[0].Filename != "file.txt" {
		t.Fatalf("describe %+v %v", described, err)
	}
	if _, err = client.DescribeAttachments(context.Background(), connect.NewRequest(&pb.DescribeAttachmentsRequest{AccountId: "other", Refs: []string{result.Msg.Ref}})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("cross-account metadata: %v", err)
	}
	created, err := client.CreateDraft(context.Background(), connect.NewRequest(&pb.CreateDraftRequest{AccountId: "account", Id: "draft", Content: &pb.DraftContent{AttachmentRefs: []string{result.Msg.Ref}}}))
	if err != nil || len(created.Msg.Draft.Content.AttachmentRefs) != 1 {
		t.Fatalf("draft %+v %v", created, err)
	}
	if _, err = client.UploadAttachment(context.Background(), connect.NewRequest(&pb.UploadAttachmentRequest{Filename: "file.txt", MediaType: "text/plain"})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("unassigned upload: %v", err)
	}
}

func TestDraftTransportRequiresIdentityAndProtectsRevisions(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(domain.Schema()); err != nil {
		t.Fatal(err)
	}
	_, handler := connectdrafts.NewDraftsServiceHandler(Handler{Service: domain.Service{Repository: domain.NewSQLRepository(db)}})
	anon := httptest.NewServer(handler)
	defer anon.Close()
	anonymous := connectdrafts.NewDraftsServiceClient(anon.Client(), anon.URL)
	ctx := context.Background()
	create := connect.NewRequest(&pb.CreateDraftRequest{Id: "draft", Content: &pb.DraftContent{TextBody: "work"}})
	if _, err = anonymous.CreateDraft(ctx, create); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err = anonymous.ListDrafts(ctx, connect.NewRequest(&pb.ListDraftsRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous list: %v", err)
	}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, Scopes: []string{"vrooli-mail:write"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
	}))
	defer server.Close()
	client := connectdrafts.NewDraftsServiceClient(server.Client(), server.URL)
	created, err := client.CreateDraft(ctx, connect.NewRequest(&pb.CreateDraftRequest{Id: "draft", Content: &pb.DraftContent{TextBody: "work", ThreadId: "thread", InReplyTo: "<original@example.test>", References: []string{"<original@example.test>"}}}))
	if err != nil || created.Msg.Draft.Revision != 1 {
		t.Fatalf("create %+v %v", created, err)
	}
	if created.Msg.Draft.Content.ThreadId != "thread" || created.Msg.Draft.Content.InReplyTo != "<original@example.test>" || len(created.Msg.Draft.Content.References) != 1 {
		t.Fatalf("reply context lost: %+v", created.Msg.Draft.Content)
	}
	saved, err := client.SaveDraft(ctx, connect.NewRequest(&pb.SaveDraftRequest{Id: "draft", Revision: 1, Content: &pb.DraftContent{TextBody: "new"}}))
	if err != nil || saved.Msg.Draft.Revision != 2 {
		t.Fatalf("save %+v %v", saved, err)
	}
	if _, err = client.SaveDraft(ctx, connect.NewRequest(&pb.SaveDraftRequest{Id: "draft", Revision: 1, Content: &pb.DraftContent{TextBody: "old"}})); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("stale save: %v", err)
	}
	if _, err = client.SaveDraft(ctx, connect.NewRequest(&pb.SaveDraftRequest{Id: "draft", Revision: 2})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing content: %v", err)
	}
	got, err := client.GetDraft(ctx, connect.NewRequest(&pb.GetDraftRequest{Id: "draft"}))
	if err != nil || got.Msg.Draft.Content.TextBody != "new" {
		t.Fatalf("get %+v %v", got, err)
	}
	list, err := client.ListDrafts(ctx, connect.NewRequest(&pb.ListDraftsRequest{}))
	if err != nil || len(list.Msg.Drafts) != 1 || list.Msg.Drafts[0].Id != "draft" {
		t.Fatalf("list %+v %v", list, err)
	}
}
