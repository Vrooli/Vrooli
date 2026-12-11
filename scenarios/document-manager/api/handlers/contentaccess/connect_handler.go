package contentaccess

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	internal "document-manager/internal/contentaccess"
	contentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess"
)

type Handler struct {
	Ingest  internal.OwnedIngest
	Content internal.Service
}

func unavailable() error {
	return connect.NewError(connect.CodePermissionDenied, errors.New("document content unavailable"))
}

func (h Handler) IngestOwned(ctx context.Context, req *connect.Request[contentv1.IngestOwnedRequest]) (*connect.Response[contentv1.IngestOwnedResponse], error) {
	expiry := req.Msg.GetGrantExpiresAt()
	if expiry == nil || expiry.CheckValid() != nil {
		return nil, unavailable()
	}
	m, err := h.Ingest.Ingest(ctx, req.Msg.GetContent(), req.Msg.GetSourceName(), req.Msg.GetPrivacyClass(), expiry.AsTime())
	if err != nil {
		return nil, unavailable()
	}
	return connect.NewResponse(&contentv1.IngestOwnedResponse{DocumentId: m.ID, ContentSha256: m.Hash, MediaType: m.MediaType}), nil
}

func (h Handler) ReadOriginal(ctx context.Context, req *connect.Request[contentv1.ReadOriginalRequest]) (*connect.Response[contentv1.ReadOriginalResponse], error) {
	original, err := h.Content.Read(ctx, req.Msg.GetDocumentId())
	if err != nil {
		return nil, unavailable()
	}
	return connect.NewResponse(&contentv1.ReadOriginalResponse{DocumentId: original.DocumentID, ContentSha256: original.Hash, MediaType: original.MediaType, Content: original.Content}), nil
}

func (h Handler) DelegateRead(ctx context.Context, req *connect.Request[contentv1.DelegateReadRequest]) (*connect.Response[contentv1.DelegateReadResponse], error) {
	expiry := req.Msg.GetExpiresAt()
	if expiry == nil || expiry.CheckValid() != nil {
		return nil, unavailable()
	}
	if err := h.Ingest.Grants.DelegateRead(ctx, req.Msg.GetDocumentId(), req.Msg.GetAgentRunId(), expiry.AsTime()); err != nil {
		return nil, unavailable()
	}
	return connect.NewResponse(&contentv1.DelegateReadResponse{}), nil
}

func (h Handler) RevokeRead(ctx context.Context, req *connect.Request[contentv1.RevokeReadRequest]) (*connect.Response[contentv1.RevokeReadResponse], error) {
	if err := h.Ingest.Grants.RevokeRead(ctx, req.Msg.GetDocumentId(), req.Msg.GetAgentRunId()); err != nil {
		return nil, unavailable()
	}
	return connect.NewResponse(&contentv1.RevokeReadResponse{}), nil
}
