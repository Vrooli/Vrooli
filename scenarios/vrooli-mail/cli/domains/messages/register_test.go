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
	request    *pb.ListMessagesRequest
	get        *pb.GetMessageRequest
	attachment *pb.GetAttachmentRequest
}

func TestHTMLDerivedTextIsQuotedAndLabelled(t *testing.T) {
	message := &pb.GetMessageResponse{Message: &pb.Message{Summary: &pb.MessageSummary{}, Payload: &pb.MimePart{MimeType: "text/html"}, HtmlText: "hello\x1b[2J"}}
	report := (&handlers{}).getReport(nil, message)
	joined := strings.Join(report.Results, "\n")
	if !strings.Contains(joined, "HTML-derived text (lossy, untrusted)") || strings.Contains(joined, "\x1b") || !strings.Contains(joined, `\x1b`) {
		t.Fatalf("unsafe output %q", joined)
	}
}

func (f *fixture) GetAttachment(_ context.Context, req *connect.Request[pb.GetAttachmentRequest]) (*connect.Response[pb.GetAttachmentResponse], error) {
	f.attachment = req.Msg
	return connect.NewResponse(&pb.GetAttachmentResponse{Filename: "untrusted.txt", Content: []byte("synthetic bytes")}), nil
}

func TestDownloadAttachmentUsesExplicitNewFile(t *testing.T) {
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
		if cmd.Name != "download-attachment" {
			continue
		}
		output := filepath.Join(t.TempDir(), "attachment")
		var out strings.Builder
		ctx, e := cliapp.NewTestRunContextFromArgs(cmd.Args, []string{"--account", "a", "--message", "m", "--attachment", "p", "--output", output}, core, &out, nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = cmd.RunCtx(ctx); e != nil {
			t.Fatal(e)
		}
		data, e := os.ReadFile(output)
		if e != nil || string(data) != "synthetic bytes" || f.attachment.GetAccountId() != "a" || f.attachment.GetMessageId() != "m" || f.attachment.GetAttachmentId() != "p" {
			t.Fatalf("file %q request=%+v err=%v", data, f.attachment, e)
		}
		if e = cmd.RunCtx(ctx); e == nil {
			t.Fatal("overwrote existing file")
		}
		return
	}
	t.Fatal("download command missing")
}

func (f *fixture) ListMessages(_ context.Context, req *connect.Request[pb.ListMessagesRequest]) (*connect.Response[pb.ListMessagesResponse], error) {
	f.request = req.Msg
	return connect.NewResponse(&pb.ListMessagesResponse{Messages: []*pb.MessageSummary{{MessageId: "synthetic-reply", Subject: "Reply"}}, CaptureCoverage: "unknown", Next: &pb.Cursor{MessageId: "next", CapturedUnixMs: 42}}), nil
}
func (f *fixture) GetMessage(_ context.Context, req *connect.Request[pb.GetMessageRequest]) (*connect.Response[pb.GetMessageResponse], error) {
	f.get = req.Msg
	return connect.NewResponse(&pb.GetMessageResponse{Message: &pb.Message{PlainTextAvailable: true, PlainText: "hello\x1b[2J", Summary: &pb.MessageSummary{MessageId: req.Msg.MessageId, Sender: "sender\x1b[2J", Subject: "Synthetic"}, Payload: &pb.MimePart{MimeType: "text/plain", BodyBase64Url: base64.RawURLEncoding.EncodeToString([]byte("hello\x1b[2J"))}}}), nil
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
	var cmd cliapp.Command
	for _, candidate := range group.Subcommands {
		if candidate.Name == "thread" {
			cmd = candidate
			break
		}
	}
	if cmd.Name == "" {
		t.Fatal("thread command missing")
	}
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

func TestMessageReportProvidesDownloadIDsAndDoesNotRenderAttachmentBodies(t *testing.T) {
	msg := &pb.GetMessageResponse{Message: &pb.Message{Summary: &pb.MessageSummary{}, Payload: &pb.MimePart{Parts: []*pb.MimePart{
		{Filename: "report.pdf", MimeType: "application/pdf", AttachmentId: "provider-id"},
		{PartId: "1.2", MimeType: "text/plain", BodyBase64Url: base64.RawURLEncoding.EncodeToString([]byte("secret attachment")), Headers: []*pb.Header{{Name: "Content-Disposition", Value: "attachment; filename=secret"}}},
	}}}}
	report := (&handlers{}).getReport(nil, msg)
	text := strings.Join(report.Results, "\n")
	if !strings.Contains(text, `ID: "provider-id"`) || !strings.Contains(text, `ID: "inline:1.2"`) || strings.Contains(text, "secret attachment") {
		t.Fatalf("attachment output %q", text)
	}
}

type organizeContext struct {
	cliapp.OperationContext
	flags map[string]string
}

func (c organizeContext) Flag(name string) string { return c.flags[name] }

type organizeClient struct {
	msgconnect.MessagesServiceClient
	input *pb.OrganizeMessageRequest
}

func (c *organizeClient) OrganizeMessage(_ context.Context, req *connect.Request[pb.OrganizeMessageRequest]) (*connect.Response[pb.OrganizeMessageResponse], error) {
	c.input = req.Msg
	return connect.NewResponse(&pb.OrganizeMessageResponse{MessageId: req.Msg.MessageId, LabelIds: []string{"STARRED"}, CaptureRefreshRequired: true}), nil
}
func TestOrganizeCommandCarriesAccountMessageAndAction(t *testing.T) {
	client := &organizeClient{}
	h := &handlers{client: client}
	ctx := organizeContext{flags: map[string]string{"account": "account", "message": "message", "action": "archive"}}
	result, err := h.organize(ctx)
	if err != nil || client.input.GetAccountId() != "account" || client.input.GetMessageId() != "message" || client.input.GetAction() != "archive" {
		t.Fatalf("input=%+v err=%v", client.input, err)
	}
	report := h.organizeReport(ctx, result)
	if !strings.Contains(strings.Join(report.Result, " "), "Synchronize") {
		t.Fatalf("report %+v", report)
	}
}

type semanticClient struct {
	msgconnect.MessagesServiceClient
	request *pb.SemanticSearchRequest
}

func (c *semanticClient) SemanticSearch(_ context.Context, req *connect.Request[pb.SemanticSearchRequest]) (*connect.Response[pb.SemanticSearchResponse], error) {
	c.request = req.Msg
	return connect.NewResponse(&pb.SemanticSearchResponse{RankScope: "capture_page", CaptureCoverage: "unknown"}), nil
}
func TestSemanticCommandCarriesAccountQueryAndCursor(t *testing.T) {
	client := &semanticClient{}
	h := &handlers{client: client}
	ctx := organizeContext{flags: map[string]string{"account": "a", "query": "find a proposal", "limit": "2", "cursor-id": "m", "cursor-time": "42"}}
	response, err := h.semantic(ctx)
	if err != nil || client.request.GetAccountId() != "a" || client.request.GetQuery() != "find a proposal" || client.request.GetCursor().GetMessageId() != "m" || client.request.GetCursor().GetCapturedUnixMs() != 42 {
		t.Fatalf("request=%+v err=%v", client.request, err)
	}
	report := h.semanticReport(ctx, response)
	if !strings.Contains(strings.Join(report.Summary, " "), "page only") {
		t.Fatalf("report %+v", report)
	}
}
