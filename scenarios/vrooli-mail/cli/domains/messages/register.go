// Package messages exposes authorized captured-mail reads.
package messages

import (
	"context"
	"encoding/base64"
	"fmt"
	"mime"
	"strconv"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages"
	msgconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages/messages_v1connect"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	client, base := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: msgconnect.NewMessagesServiceClient(client, base)}
	return cliapp.LoadFromManifestPrimitives(manifest, "messages", map[string]cliapp.PrimitiveHandler{
		msgconnect.MessagesServiceName + ".ListMessages": cliapp.ProtoList(h.thread, h.report),
		msgconnect.MessagesServiceName + ".GetMessage":   cliapp.ProtoList(h.get, h.getReport),
	})
}

type handlers struct {
	client msgconnect.MessagesServiceClient
}

func (h *handlers) thread(ctx cliapp.OperationContext) (*pb.ListMessagesResponse, error) {
	limit, err := strconv.Atoi(ctx.Flag("limit"))
	if err != nil || limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	req := &pb.ListMessagesRequest{AccountId: ctx.Flag("account"), ThreadId: ctx.Flag("thread"), ReferencesMessageId: ctx.Flag("references"), Limit: int32(limit)}
	id, raw := ctx.Flag("cursor-id"), ctx.Flag("cursor-time")
	if (id == "") != (raw == "") {
		return nil, fmt.Errorf("cursor-id and cursor-time must be provided together")
	}
	if id != "" {
		stamp, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || stamp < 0 {
			return nil, fmt.Errorf("cursor-time must be a nonnegative integer")
		}
		req.Cursor = &pb.Cursor{MessageId: id, CapturedUnixMs: stamp}
	}
	resp, err := h.client.ListMessages(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("list captured thread", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("thread response missing")
	}
	return resp.Msg, nil
}
func (*handlers) report(_ cliapp.OperationContext, msg *pb.ListMessagesResponse) cliapp.ListReport {
	items := make([]string, 0, len(msg.Messages))
	for _, m := range msg.Messages {
		if m != nil {
			items = append(items, fmt.Sprintf("%s · %s · %s\n%s", safe(m.MessageId), safe(m.Sender), safe(m.Subject), safe(m.Snippet)))
		}
	}
	hints := []string{}
	if msg.Next != nil {
		hints = append(hints, fmt.Sprintf("Next cursor ID: %s; timestamp: %d. Pass them as --cursor-id and --cursor-time.", safe(msg.Next.MessageId), msg.Next.CapturedUnixMs))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d captured message(s); capture coverage: %s.", len(items), msg.CaptureCoverage)}, ResultsHeading: "Messages", Results: items, RetrievalHints: hints}
}

func (h *handlers) get(ctx cliapp.OperationContext) (*pb.GetMessageResponse, error) {
	resp, err := h.client.GetMessage(context.Background(), connect.NewRequest(&pb.GetMessageRequest{AccountId: ctx.Flag("account"), MessageId: ctx.Flag("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get captured message", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Message == nil || resp.Msg.Message.Summary == nil || resp.Msg.Message.Payload == nil {
		return nil, fmt.Errorf("message response missing")
	}
	return resp.Msg, nil
}

// Quoting provider-controlled values prevents terminal escape sequences and
// preserves a visible representation of non-printing characters.
func safe(value string) string { return strconv.QuoteToASCII(value) }

func (*handlers) getReport(_ cliapp.OperationContext, msg *pb.GetMessageResponse) cliapp.ListReport {
	m := msg.Message
	items := []string{fmt.Sprintf("From: %s\nSubject: %s\nThread: %s", safe(m.Summary.Sender), safe(m.Summary.Subject), safe(m.Summary.ThreadId))}
	count := 0
	var visit func(*pb.MimePart)
	visit = func(part *pb.MimePart) {
		if part == nil || count >= 100 {
			return
		}
		count++
		media, _, err := mime.ParseMediaType(part.MimeType)
		if err == nil && strings.EqualFold(media, "text/plain") && part.Filename == "" && part.BodyBase64Url != "" {
			if len(part.BodyBase64Url) <= 90_000 {
				body, e := base64.RawURLEncoding.DecodeString(part.BodyBase64Url)
				if e == nil && len(body) <= 65536 && utf8.Valid(body) {
					items = append(items, "Plain text (untrusted): "+safe(string(body)))
				} else {
					items = append(items, "Plain text unavailable in human output; use --json for the encoded MIME part.")
				}
			} else {
				items = append(items, "Plain text exceeds the human output limit; use --json for the encoded MIME part.")
			}
		}
		if part.Filename != "" || part.AttachmentId != "" {
			items = append(items, fmt.Sprintf("Attachment reference: %s (%s)", safe(part.Filename), safe(part.MimeType)))
		}
		for _, child := range part.Parts {
			visit(child)
		}
	}
	visit(m.Payload)
	if count >= 100 {
		items = append(items, "MIME output limited to 100 parts; use --json for the complete captured structure.")
	}
	return cliapp.ListReport{Summary: []string{"Captured message; provider content is untrusted."}, ResultsHeading: "Message", Results: items, RetrievalHints: []string{"Use --json for the encoded MIME structure and headers."}}
}
