package drafts

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts"
	domain "vrooli-mail/internal/drafts"
	"vrooli-mail/internal/forwarddraft"
	"vrooli-mail/internal/replydraft"
)

type Handler struct {
	Service  domain.Service
	Replies  *replydraft.Service
	Forwards *forwarddraft.Service
}

func (h Handler) DescribeAttachments(ctx context.Context, r *connect.Request[pb.DescribeAttachmentsRequest]) (*connect.Response[pb.DescribeAttachmentsResponse], error) {
	items, err := h.Service.DescribeAttachments(ctx, r.Msg.AccountId, r.Msg.Refs)
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, domain.ErrDenied)
	}
	result := &pb.DescribeAttachmentsResponse{}
	for _, item := range items {
		result.Attachments = append(result.Attachments, &pb.UploadAttachmentResponse{Ref: item.Ref, Filename: item.Filename, MediaType: item.MediaType, Sha256: item.SHA256, SizeBytes: item.SizeBytes})
	}
	return connect.NewResponse(result), nil
}

func (h Handler) UploadAttachment(ctx context.Context, r *connect.Request[pb.UploadAttachmentRequest]) (*connect.Response[pb.UploadAttachmentResponse], error) {
	item, err := h.Service.UploadAttachment(ctx, r.Msg.AccountId, r.Msg.Filename, r.Msg.MediaType, r.Msg.Content)
	if errors.Is(err, domain.ErrDenied) {
		return nil, connect.NewError(connect.CodePermissionDenied, domain.ErrDenied)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, domain.ErrAttachmentUnavailable)
	}
	return connect.NewResponse(&pb.UploadAttachmentResponse{Ref: item.Ref, Filename: item.Filename, MediaType: item.MediaType, Sha256: item.SHA256, SizeBytes: item.SizeBytes}), nil
}

func content(c *pb.DraftContent) domain.Content {
	if c == nil {
		return domain.Content{}
	}
	return domain.Content{Sender: c.Sender, To: c.To, Cc: c.Cc, Bcc: c.Bcc, Subject: c.Subject, TextBody: c.TextBody, HTMLBody: c.HtmlBody, AttachmentRefs: c.AttachmentRefs, AttachmentContentIDs: c.AttachmentContentIds, ThreadID: c.ThreadId, InReplyTo: c.InReplyTo, References: c.References}
}
func response(d domain.Draft, err error) (*connect.Response[pb.DraftResponse], error) {
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrDenied):
			return nil, connect.NewError(connect.CodePermissionDenied, domain.ErrDenied)
		case errors.Is(err, domain.ErrConflict):
			return nil, connect.NewError(connect.CodeAborted, domain.ErrConflict)
		case errors.Is(err, domain.ErrInvalid):
			return nil, connect.NewError(connect.CodeInvalidArgument, domain.ErrInvalid)
		default:
			return nil, connect.NewError(connect.CodeInternal, errors.New("draft operation failed"))
		}
	}
	c := d.Content
	return connect.NewResponse(&pb.DraftResponse{Draft: &pb.Draft{Id: d.ID, AccountId: d.Scope.AccountID, Revision: d.Revision, Discarded: d.Discarded, UpdatedUnixMs: d.UpdatedUnixMS, Content: &pb.DraftContent{Sender: c.Sender, To: c.To, Cc: c.Cc, Bcc: c.Bcc, Subject: c.Subject, TextBody: c.TextBody, HtmlBody: c.HTMLBody, AttachmentRefs: c.AttachmentRefs, AttachmentContentIds: c.AttachmentContentIDs, ThreadId: c.ThreadID, InReplyTo: c.InReplyTo, References: c.References}}}), nil
}
func (h Handler) CreateDraft(ctx context.Context, r *connect.Request[pb.CreateDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	return response(h.Service.Create(ctx, r.Msg.AccountId, r.Msg.Id, content(r.Msg.Content)))
}
func (h Handler) CreateReplyDraft(ctx context.Context, r *connect.Request[pb.CreateReplyDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	if h.Replies == nil {
		return nil, connect.NewError(connect.CodeUnavailable, replydraft.ErrUnavailable)
	}
	d, err := h.Replies.Create(ctx, r.Msg.GetAccountId(), r.Msg.GetId(), r.Msg.GetMessageId())
	if errors.Is(err, replydraft.ErrUnavailable) {
		return nil, connect.NewError(connect.CodePermissionDenied, replydraft.ErrUnavailable)
	}
	return response(d, err)
}
func (h Handler) CreateForwardDraft(ctx context.Context, r *connect.Request[pb.CreateForwardDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	if h.Forwards == nil {
		return nil, connect.NewError(connect.CodeUnavailable, forwarddraft.ErrUnavailable)
	}
	d, err := h.Forwards.Create(ctx, r.Msg.GetAccountId(), r.Msg.GetId(), r.Msg.GetMessageId())
	if errors.Is(err, forwarddraft.ErrUnavailable) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, forwarddraft.ErrUnavailable)
	}
	return response(d, err)
}
func (h Handler) GetDraft(ctx context.Context, r *connect.Request[pb.GetDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	return response(h.Service.Get(ctx, r.Msg.AccountId, r.Msg.Id))
}
func (h Handler) SaveDraft(ctx context.Context, r *connect.Request[pb.SaveDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	if r.Msg.Content == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, domain.ErrInvalid)
	}
	return response(h.Service.Save(ctx, r.Msg.AccountId, r.Msg.Id, r.Msg.Revision, content(r.Msg.Content)))
}
func (h Handler) AssignDraft(ctx context.Context, r *connect.Request[pb.AssignDraftRequest]) (*connect.Response[pb.DraftResponse], error) {
	return response(h.Service.Assign(ctx, r.Msg.Id, r.Msg.Revision, r.Msg.AccountId))
}
func (h Handler) SetDiscarded(ctx context.Context, r *connect.Request[pb.SetDiscardedRequest]) (*connect.Response[pb.DraftResponse], error) {
	return response(h.Service.SetDiscarded(ctx, r.Msg.AccountId, r.Msg.Id, r.Msg.Revision, r.Msg.Discarded))
}
func (h Handler) ListDrafts(ctx context.Context, r *connect.Request[pb.ListDraftsRequest]) (*connect.Response[pb.ListDraftsResponse], error) {
	var cursor *domain.Cursor
	if r.Msg.Cursor != nil {
		cursor = &domain.Cursor{UpdatedUnixMS: r.Msg.Cursor.UpdatedUnixMs, ID: r.Msg.Cursor.Id}
	}
	limit := int(r.Msg.PageSize)
	if limit == 0 {
		limit = 25
	}
	page, err := h.Service.List(ctx, r.Msg.AccountId, r.Msg.IncludeDiscarded, limit, cursor)
	if err != nil {
		_, mapped := response(domain.Draft{}, err)
		return nil, mapped
	}
	out := &pb.ListDraftsResponse{Drafts: make([]*pb.Draft, 0, len(page.Drafts))}
	for _, d := range page.Drafts {
		item, _ := response(d, nil)
		out.Drafts = append(out.Drafts, item.Msg.Draft)
	}
	if page.Next != nil {
		out.Next = &pb.DraftCursor{UpdatedUnixMs: page.Next.UpdatedUnixMS, Id: page.Next.ID}
	}
	return connect.NewResponse(out), nil
}
