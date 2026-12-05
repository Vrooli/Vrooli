package messages

import (
	"context"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages"
	msgconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages/messages_v1connect"
)

type fixture struct {
	msgconnect.UnimplementedMessagesServiceHandler
	request *pb.ListMessagesRequest
	get     *pb.GetMessageRequest
}

func (f *fixture) ListMessages(_ context.Context, req *connect.Request[pb.ListMessagesRequest]) (*connect.Response[pb.ListMessagesResponse], error) {
	f.request = req.Msg
	return connect.NewResponse(&pb.ListMessagesResponse{Messages: []*pb.MessageSummary{{MessageId: "synthetic-reply", Subject: "Reply"}}, CaptureCoverage: "unknown", Next: &pb.Cursor{MessageId: "next", CapturedUnixMs: 42}}), nil
}
func (f *fixture) GetMessage(_ context.Context, req *connect.Request[pb.GetMessageRequest]) (*connect.Response[pb.GetMessageResponse], error) {
	f.get = req.Msg
	return connect.NewResponse(&pb.GetMessageResponse{Message: &pb.Message{Summary: &pb.MessageSummary{MessageId: req.Msg.MessageId, Sender: "sender\x1b[2J", Subject: "Synthetic"}, Payload: &pb.MimePart{MimeType: "text/plain", BodyBase64Url: base64.RawURLEncoding.EncodeToString([]byte("hello\x1b[2J"))}}}), nil
}
func TestThreadCommandScopesAndContinuesCapturedPage(t *testing.T) {
	f := &fixture{}
	path, handler := msgconnect.NewMessagesServiceHandler(f)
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
	cmd := group.Subcommands[0]
	var out strings.Builder
	ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, []string{"--account", "a", "--thread", "thread", "--references", "<original@example.test>", "--cursor-id", "previous", "--cursor-time", "10"}, core, &out, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if f.request == nil || f.request.AccountId != "a" || f.request.ThreadId != "thread" || f.request.ReferencesMessageId != "<original@example.test>" || f.request.Cursor.GetMessageId() != "previous" || f.request.Cursor.GetCapturedUnixMs() != 10 {
		t.Fatalf("request %+v", f.request)
	}
	if !strings.Contains(out.String(), "coverage: unknown") || !strings.Contains(out.String(), `Next cursor ID: "next"; timestamp: 42`) {
		t.Fatal(out.String())
	}
}

func TestGetMessageShowsSafePlainTextAndScopedIDs(t *testing.T) {
	f := &fixture{}
	path, handler := msgconnect.NewMessagesServiceHandler(f)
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
	for _, cmd := range group.Subcommands {
		if cmd.Name == "get" {
			var out strings.Builder
			ctx, e := cliapp.NewTestRunContextFromArgs(cmd.Args, []string{"--account", "a", "--id", "message"}, core, &out, nil)
			if e != nil {
				t.Fatal(e)
			}
			if e = cmd.RunCtx(ctx); e != nil {
				t.Fatal(e)
			}
			if f.get == nil || f.get.AccountId != "a" || f.get.MessageId != "message" {
				t.Fatalf("request %+v", f.get)
			}
			if !strings.Contains(out.String(), `hello\x1b[2J`) || strings.Contains(out.String(), "\x1b") {
				t.Fatalf("unsafe or missing body: %q", out.String())
			}
			return
		}
	}
	t.Fatal("get command missing")
}
