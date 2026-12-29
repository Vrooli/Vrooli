// Package messages exposes authorized captured-mail reads.
package messages

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages"
	msgconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages/messages_v1connect"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	client, base := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: msgconnect.NewMessagesServiceClient(client, base)}
	return cliapp.LoadFromManifestPrimitives(manifest, "messages", map[string]cliapp.PrimitiveHandler{
		"list": cliapp.ProtoList(h.list, h.report),
		msgconnect.MessagesServiceName + ".SemanticSearch":          cliapp.ProtoList(h.semantic, h.semanticReport),
		msgconnect.MessagesServiceName + ".ListMessages":            cliapp.ProtoList(h.thread, h.report),
		msgconnect.MessagesServiceName + ".GetMessage":              cliapp.ProtoList(h.get, h.getReport),
		msgconnect.MessagesServiceName + ".GetAttachment":           cliapp.ProtoMutation(h.downloadAttachment, h.downloadReport),
		msgconnect.MessagesServiceName + ".OrganizeMessage":         cliapp.ProtoMutation(h.organize, h.organizeReport),
		msgconnect.MessagesServiceName + ".WaitForVerificationCode": cliapp.ProtoList(h.waitForCode, h.waitForCodeReport),
	})
}

func (h *handlers) semantic(ctx cliapp.OperationContext) (*pb.SemanticSearchResponse, error) {
	limit, err := strconv.Atoi(ctx.Flag("limit"))
	if err != nil || limit < 1 || limit > 20 {
		return nil, fmt.Errorf("limit must be between 1 and 20")
	}
	req := &pb.SemanticSearchRequest{AccountId: ctx.Flag("account"), Query: ctx.Flag("query"), Limit: int32(limit)}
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
	response, err := h.client.SemanticSearch(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("semantic mail search", err, nil)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("semantic search response unavailable")
	}
	return response.Msg, nil
}
func (*handlers) semanticReport(_ cliapp.OperationContext, msg *pb.SemanticSearchResponse) cliapp.ListReport {
	items := make([]string, 0, len(msg.Hits))
	for _, hit := range msg.Hits {
		if hit != nil && hit.Message != nil {
			m := hit.Message
			items = append(items, fmt.Sprintf("%s · %s · %s (%.3f)\n%s", safe(m.MessageId), safe(m.Sender), safe(m.Subject), hit.Score, safe(m.Snippet)))
		}
	}
	hints := []string{}
	if msg.Next != nil {
		hints = append(hints, fmt.Sprintf("Next cursor ID: %s; timestamp: %d. Pass them as --cursor-id and --cursor-time.", safe(msg.Next.MessageId), msg.Next.CapturedUnixMs))
	}
	return cliapp.ListReport{Summary: []string{"Ranking covers this captured page only; mailbox coverage is unknown."}, ResultsHeading: "Messages", Results: items, RetrievalHints: hints}
}

func (h *handlers) waitForCode(ctx cliapp.OperationContext) (*pb.WaitForVerificationCodeResponse, error) {
	timeout, err := strconv.Atoi(ctx.Flag("timeout"))
	if err != nil || timeout < 0 || timeout > 60 {
		return nil, fmt.Errorf("timeout must be between 0 and 60 seconds")
	}
	since, err := strconv.ParseInt(ctx.Flag("since"), 10, 64)
	if err != nil || since < 0 {
		return nil, fmt.Errorf("since must be a non-negative Unix timestamp")
	}
	req := &pb.WaitForVerificationCodeRequest{AccountId: ctx.Flag("account"), SenderQuery: ctx.Flag("sender"), Purpose: ctx.Flag("purpose"), SinceUnix: since, TimeoutSeconds: int32(timeout), ExcludeCode: ctx.Flag("exclude")}
	resp, err := h.client.WaitForVerificationCode(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("wait for verification code", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("verification code response missing")
	}
	return resp.Msg, nil
}
func (*handlers) waitForCodeReport(_ cliapp.OperationContext, msg *pb.WaitForVerificationCodeResponse) cliapp.ListReport {
	items := []string{}
	if msg.Found {
		items = append(items, fmt.Sprintf("Code: %s", safe(msg.Code)))
		items = append(items, fmt.Sprintf("Message: %s · %s · %s", safe(msg.MessageId), safe(msg.Sender), safe(msg.Subject)))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Found: %t; scope: %s.", msg.Found, safe(msg.SearchScope))}, ResultsHeading: "Verification code", Results: items}
}

func (h *handlers) organize(ctx cliapp.OperationContext) (*pb.OrganizeMessageResponse, error) {
	resp, err := h.client.OrganizeMessage(context.Background(), connect.NewRequest(&pb.OrganizeMessageRequest{AccountId: ctx.Flag("account"), MessageId: ctx.Flag("message"), Action: ctx.Flag("action")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("organize message", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.MessageId != ctx.Flag("message") {
		return nil, fmt.Errorf("organization response unavailable; synchronize before retrying")
	}
	return resp.Msg, nil
}
func (*handlers) organizeReport(_ cliapp.OperationContext, msg *pb.OrganizeMessageResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Updated message %s. Synchronize the account to refresh captured labels.", safe(msg.MessageId))}}
}

func (h *handlers) downloadAttachment(ctx cliapp.OperationContext) (*pb.GetAttachmentResponse, error) {
	resp, err := h.client.GetAttachment(context.Background(), connect.NewRequest(&pb.GetAttachmentRequest{AccountId: ctx.Flag("account"), MessageId: ctx.Flag("message"), AttachmentId: ctx.Flag("attachment")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get attachment", err, nil)
	}
	if resp == nil || resp.Msg == nil || len(resp.Msg.Content) > 20<<20 {
		return nil, fmt.Errorf("attachment response unavailable")
	}
	path := ctx.Flag("output")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, fmt.Errorf("create output: %w", err)
	}
	_, err = file.Write(resp.Msg.Content)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("write output: %w", err)
	}
	resp.Msg.Content = nil
	return resp.Msg, nil
}

func (*handlers) downloadReport(ctx cliapp.OperationContext, _ *pb.GetAttachmentResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Saved attachment to %s.", safe(ctx.Flag("output")))}}
}

type handlers struct {
	client msgconnect.MessagesServiceClient
}

func declaredFlag(ctx cliapp.OperationContext, name string) string {
	if !ctx.FlagDeclared(name) {
		return ""
	}
	return ctx.Flag(name)
}

func (h *handlers) list(ctx cliapp.OperationContext) (*pb.ListMessagesResponse, error) {
	return h.listMessages(ctx)
}

func (h *handlers) thread(ctx cliapp.OperationContext) (*pb.ListMessagesResponse, error) {
	return h.listMessages(ctx)
}

func (h *handlers) listMessages(ctx cliapp.OperationContext) (*pb.ListMessagesResponse, error) {
	limit, err := strconv.Atoi(ctx.Flag("limit"))
	if err != nil || limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	req := &pb.ListMessagesRequest{
		AccountId:           ctx.Flag("account"),
		ThreadId:            declaredFlag(ctx, "thread"),
		ReferencesMessageId: declaredFlag(ctx, "references"),
		Query:               declaredFlag(ctx, "query"),
		LabelId:             declaredFlag(ctx, "label"),
		Limit:               int32(limit),
	}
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
		return nil, cliapp.WrapAPIError("list captured messages", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("message list response missing")
	}
	return resp.Msg, nil
}
func (*handlers) report(_ cliapp.OperationContext, msg *pb.ListMessagesResponse) cliapp.ListReport {
	items := make([]string, 0, len(msg.Messages))
	for _, m := range msg.Messages {
		if m != nil {
			item := fmt.Sprintf("%s · %s · %s\n%s", safe(m.MessageId), safe(m.Sender), safe(m.Subject), safe(m.Snippet))
			if m.MatchSource != "" {
				item += "\nMatch source: " + safe(m.MatchSource)
			}
			items = append(items, item)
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
	plainPrinted := m.PlainTextAvailable
	if plainPrinted {
		items = append(items, "Plain text (untrusted): "+safe(m.PlainText))
	}
	var visit func(*pb.MimePart)
	visit = func(part *pb.MimePart) {
		if part == nil || count >= 100 {
			return
		}
		count++
		attachment := part.Filename != "" || part.AttachmentId != ""
		for _, header := range part.Headers {
			if header != nil && strings.EqualFold(header.Name, "Content-Disposition") && strings.EqualFold(strings.TrimSpace(strings.SplitN(header.Value, ";", 2)[0]), "attachment") {
				attachment = true
			}
		}
		if attachment {
			id := part.AttachmentId
			if id == "" {
				id = "inline:" + part.PartId
			}
			items = append(items, fmt.Sprintf("Attachment reference: %s (%s); ID: %s", safe(part.Filename), safe(part.MimeType), safe(id)))
		}
		for _, child := range part.Parts {
			visit(child)
		}
	}
	visit(m.Payload)
	if !plainPrinted && m.HtmlText != "" {
		items = append(items, "HTML-derived text (lossy, untrusted): "+safe(m.HtmlText))
	} else if !plainPrinted {
		items = append(items, "Readable text unavailable; use --json to inspect the original MIME structure.")
	}
	if count >= 100 {
		items = append(items, "MIME output limited to 100 parts; use --json for the complete captured structure.")
	}
	return cliapp.ListReport{Summary: []string{"Captured message; provider content is untrusted."}, ResultsHeading: "Message", Results: items, RetrievalHints: []string{"Use messages download-attachment with the attachment ID to save a file, or --json for the MIME structure and headers."}}
}
