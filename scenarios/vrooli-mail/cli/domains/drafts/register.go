// Package drafts exposes authorized local compose operations.
package drafts

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts"
	connectdrafts "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts/drafts_v1connect"
	"vrooli-mail/cli/internal/requestfile"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	client, base := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: connectdrafts.NewDraftsServiceClient(client, base)}
	service := connectdrafts.DraftsServiceName + "."
	return cliapp.LoadFromManifestPrimitives(manifest, "drafts", map[string]cliapp.PrimitiveHandler{
		service + "CreateDraft":        cliapp.ProtoMutation(h.create, h.mutationReport),
		service + "CreateReplyDraft":   cliapp.ProtoMutation(h.createReply, h.mutationReport),
		service + "CreateForwardDraft": cliapp.ProtoMutation(h.createForward, h.mutationReport),
		service + "SaveDraft":          cliapp.ProtoMutation(h.save, h.mutationReport),
		service + "GetDraft":           cliapp.ProtoList(h.get, h.getReport),
		service + "UploadAttachment":   cliapp.ProtoMutation(h.upload, h.uploadReport),
	})
}

func (h *handlers) createForward(ctx cliapp.OperationContext) (*pb.DraftResponse, error) {
	resp, err := h.client.CreateForwardDraft(context.Background(), connect.NewRequest(&pb.CreateForwardDraftRequest{AccountId: ctx.Flag("account"), Id: ctx.Flag("id"), MessageId: ctx.Flag("message")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("create forward draft; retain the same ID and inspect it before retrying", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Draft == nil {
		return nil, fmt.Errorf("draft receipt missing; inspect the same ID before retrying")
	}
	return resp.Msg, nil
}

func (h *handlers) createReply(ctx cliapp.OperationContext) (*pb.DraftResponse, error) {
	resp, err := h.client.CreateReplyDraft(context.Background(), connect.NewRequest(&pb.CreateReplyDraftRequest{AccountId: ctx.Flag("account"), Id: ctx.Flag("id"), MessageId: ctx.Flag("message")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("create reply draft; inspect the same ID before retrying", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Draft == nil {
		return nil, fmt.Errorf("draft receipt missing; inspect the same ID before retrying")
	}
	return resp.Msg, nil
}

func (h *handlers) upload(ctx cliapp.OperationContext) (*pb.UploadAttachmentResponse, error) {
	file, err := os.Open(ctx.Flag("file"))
	if err != nil {
		return nil, fmt.Errorf("open attachment: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (64<<20)+1))
	if err != nil || len(data) > 64<<20 {
		return nil, fmt.Errorf("attachment could not be read or exceeds 64 MiB")
	}
	req := &pb.UploadAttachmentRequest{AccountId: ctx.Flag("account"), Filename: filepath.Base(ctx.Flag("file")), MediaType: ctx.Flag("media-type"), Content: data}
	resp, err := h.client.UploadAttachment(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("upload draft attachment", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Ref == "" {
		return nil, fmt.Errorf("attachment receipt missing")
	}
	return resp.Msg, nil
}
func (*handlers) uploadReport(_ cliapp.OperationContext, msg *pb.UploadAttachmentResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Stored %s (%d bytes); attachment reference: %s. No email was sent.", msg.Filename, msg.SizeBytes, msg.Ref)}}
}

type handlers struct {
	client connectdrafts.DraftsServiceClient
}

func (h *handlers) create(ctx cliapp.OperationContext) (*pb.DraftResponse, error) {
	req := &pb.CreateDraftRequest{}
	if err := requestfile.Read(ctx.Flag("request-file"), req); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Id) == "" || req.Content == nil {
		return nil, fmt.Errorf("draft id and content are required")
	}
	resp, err := h.client.CreateDraft(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("create draft; inspect the same ID before retrying", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Draft == nil {
		return nil, fmt.Errorf("draft receipt missing; inspect the same ID before retrying")
	}
	return resp.Msg, nil
}
func (h *handlers) save(ctx cliapp.OperationContext) (*pb.DraftResponse, error) {
	req := &pb.SaveDraftRequest{}
	if err := requestfile.Read(ctx.Flag("request-file"), req); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Id) == "" || req.Revision < 1 || req.Content == nil {
		return nil, fmt.Errorf("draft id, current positive revision and content are required")
	}
	resp, err := h.client.SaveDraft(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("save draft; inspect its current revision before retrying", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Draft == nil {
		return nil, fmt.Errorf("draft receipt missing; inspect its current revision before retrying")
	}
	return resp.Msg, nil
}
func (h *handlers) get(ctx cliapp.OperationContext) (*pb.DraftResponse, error) {
	resp, err := h.client.GetDraft(context.Background(), connect.NewRequest(&pb.GetDraftRequest{AccountId: ctx.Flag("account"), Id: ctx.Flag("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get draft", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Draft == nil {
		return nil, fmt.Errorf("draft missing from response")
	}
	return resp.Msg, nil
}
func (*handlers) mutationReport(_ cliapp.OperationContext, msg *pb.DraftResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Saved draft %s, revision %d. No email was sent.", msg.Draft.Id, msg.Draft.Revision)}}
}
func (*handlers) getReport(_ cliapp.OperationContext, msg *pb.DraftResponse) cliapp.ListReport {
	d := msg.Draft
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Draft %s, account %s, revision %d, discarded: %t.", d.Id, d.AccountId, d.Revision, d.Discarded)}, Results: []string{fmt.Sprintf("From: %s\nTo: %s\nCc: %s\nBcc: %s\nSubject: %s\nMessage:\n%s\nHTML source:\n%s\nAttachment references: %s", d.Content.GetSender(), strings.Join(d.Content.GetTo(), ", "), strings.Join(d.Content.GetCc(), ", "), strings.Join(d.Content.GetBcc(), ", "), d.Content.GetSubject(), d.Content.GetTextBody(), d.Content.GetHtmlBody(), strings.Join(d.Content.GetAttachmentRefs(), ", "))}}
}
