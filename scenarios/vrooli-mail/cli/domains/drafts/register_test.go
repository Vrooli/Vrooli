package drafts

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts"
	connectdrafts "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts/drafts_v1connect"
)

type fixture struct {
	connectdrafts.UnimplementedDraftsServiceHandler
	create  *pb.CreateDraftRequest
	reply   *pb.CreateReplyDraftRequest
	forward *pb.CreateForwardDraftRequest
	save    *pb.SaveDraftRequest
	get     *pb.GetDraftRequest
	upload  *pb.UploadAttachmentRequest
}

func (f *fixture) CreateForwardDraft(_ context.Context, r *connect.Request[pb.CreateForwardDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	f.forward = r.Msg
	return connect.NewResponse(&pb.DraftResponse{Draft: &pb.Draft{Id: r.Msg.Id, AccountId: r.Msg.AccountId, Revision: 1, Content: &pb.DraftContent{}}}), nil
}

func (f *fixture) CreateReplyDraft(_ context.Context, r *connect.Request[pb.CreateReplyDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	f.reply = r.Msg
	return connect.NewResponse(&pb.DraftResponse{Draft: &pb.Draft{Id: r.Msg.Id, AccountId: r.Msg.AccountId, Revision: 1, Content: &pb.DraftContent{}}}), nil
}

func (f *fixture) UploadAttachment(_ context.Context, r *connect.Request[pb.UploadAttachmentRequest]) (*connect.Response[pb.UploadAttachmentResponse], error) {
	f.upload = r.Msg
	return connect.NewResponse(&pb.UploadAttachmentResponse{Ref: "synthetic-ref", Filename: r.Msg.Filename, SizeBytes: int64(len(r.Msg.Content))}), nil
}

func (f *fixture) CreateDraft(_ context.Context, r *connect.Request[pb.CreateDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	f.create = r.Msg
	return connect.NewResponse(&pb.DraftResponse{Draft: &pb.Draft{Id: r.Msg.Id, AccountId: r.Msg.AccountId, Revision: 1, Content: r.Msg.Content}}), nil
}
func (f *fixture) SaveDraft(_ context.Context, r *connect.Request[pb.SaveDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	f.save = r.Msg
	return connect.NewResponse(&pb.DraftResponse{Draft: &pb.Draft{Id: r.Msg.Id, AccountId: r.Msg.AccountId, Revision: r.Msg.Revision + 1, Content: r.Msg.Content}}), nil
}
func (f *fixture) GetDraft(_ context.Context, r *connect.Request[pb.GetDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	f.get = r.Msg
	return connect.NewResponse(&pb.DraftResponse{Draft: &pb.Draft{Id: r.Msg.Id, AccountId: r.Msg.AccountId, Revision: 2, Content: &pb.DraftContent{TextBody: "synthetic message"}}}), nil
}
func TestCommandsCarrySavedContentAndRevision(t *testing.T) {
	f := &fixture{}
	path, handler := connectdrafts.NewDraftsServiceHandler(f)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	core := cliapptest.NewTestApp(t, mux)
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(core, manifest)
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) string {
		for _, cmd := range group.Subcommands {
			if cmd.Name == name {
				var output strings.Builder
				ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, args, core, &output, nil)
				if err != nil {
					t.Fatal(err)
				}
				if err = cmd.RunCtx(ctx); err != nil {
					t.Fatal(err)
				}
				return output.String()
			}
		}
		t.Fatalf("missing %s", name)
		return ""
	}
	file := filepath.Join(t.TempDir(), "draft.json")
	if out := run("reply", "--account", "account", "--id", "reply-draft", "--message", "message"); !strings.Contains(out, "revision 1") {
		t.Fatal(out)
	}
	if f.reply == nil || f.reply.AccountId != "account" || f.reply.Id != "reply-draft" || f.reply.MessageId != "message" {
		t.Fatalf("reply %+v", f.reply)
	}
	if out := run("forward", "--account", "account", "--id", "forward-draft", "--message", "message"); !strings.Contains(out, "revision 1") {
		t.Fatal(out)
	}
	if f.forward == nil || f.forward.AccountId != "account" || f.forward.Id != "forward-draft" || f.forward.MessageId != "message" {
		t.Fatalf("forward %+v", f.forward)
	}
	if err = os.WriteFile(file, []byte(`{"id":"draft","accountId":"account","content":{"to":["a@example.test"],"textBody":"hello"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if out := run("create", "--request-file", file); !strings.Contains(out, "revision 1") {
		t.Fatal(out)
	}
	if f.create == nil || f.create.Content.TextBody != "hello" || f.create.AccountId != "account" {
		t.Fatalf("create %+v", f.create)
	}
	if err = os.WriteFile(file, []byte(`{"id":"draft","accountId":"account","revision":"1","content":{"textBody":"updated"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if out := run("save", "--request-file", file); !strings.Contains(out, "revision 2") {
		t.Fatal(out)
	}
	if f.save == nil || f.save.Revision != 1 || f.save.Content.TextBody != "updated" {
		t.Fatalf("save %+v", f.save)
	}
	if out := run("get", "--account", "account", "--id", "draft"); !strings.Contains(out, "synthetic message") {
		t.Fatal(out)
	}
	if f.get == nil || f.get.Id != "draft" || f.get.AccountId != "account" {
		t.Fatalf("get %+v", f.get)
	}
	attachment := filepath.Join(t.TempDir(), "file.txt")
	if err = os.WriteFile(attachment, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if out := run("upload-attachment", "--account", "account", "--file", attachment, "--media-type", "text/plain"); !strings.Contains(out, "synthetic-ref") {
		t.Fatal(out)
	}
	if f.upload == nil || f.upload.AccountId != "account" || f.upload.Filename != "file.txt" || string(f.upload.Content) != "synthetic" {
		t.Fatalf("upload %+v", f.upload)
	}
}
