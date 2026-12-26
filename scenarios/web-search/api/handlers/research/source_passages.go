package research

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research"

	internalresearch "web-search/internal/research"
)

func (h *connectHandler) PinSourcePassages(ctx context.Context, req *connect.Request[researchv1.PinSourcePassagesRequest]) (*connect.Response[researchv1.PinSourcePassagesResponse], error) {
	if h.deps.Service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, internalresearch.ErrSourceEvidenceUnavailable)
	}
	out, err := h.deps.Service.PinSourcePassages(ctx, req.Msg.GetUrl(), int(req.Msg.GetMaxPassageBytes()))
	if err != nil {
		switch {
		case errors.Is(err, internalresearch.ErrInvalidInput):
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		case errors.Is(err, internalresearch.ErrSourceEvidenceUnavailable):
			return nil, connect.NewError(connect.CodeUnavailable, err)
		case errors.Is(err, context.Canceled):
			return nil, connect.NewError(connect.CodeCanceled, err)
		case errors.Is(err, context.DeadlineExceeded):
			return nil, connect.NewError(connect.CodeDeadlineExceeded, err)
		default:
			h.deps.Logger.Printf("research.PinSourcePassages: %v", err)
			return nil, connect.NewError(connect.CodeInternal, errors.New("source evidence could not be retained"))
		}
	}
	response := &researchv1.PinSourcePassagesResponse{
		AccessStatus: sourceAccessToProto[out.Access], RequestedUrl: out.RequestedURL,
		FetchedUrl: out.FetchedURL, Locator: out.Locator, Receipt: receiptToProto(out.Receipt),
		PassageTruncated: out.PassageTruncated, HttpStatus: int32(out.HTTPStatus),
	}
	response.Recovery = sourceRecovery(out.RequestedURL, string(out.Access), out.HTTPStatus, response.GetReceipt().GetReceiptId())
	if out.Passage != nil {
		passage, err := passageToProto(*out.Passage)
		if err != nil {
			return nil, err
		}
		response.Passages = []*researchv1.GetEvidencePassageResponse{passage}
	}
	return connect.NewResponse(response), nil
}

var sourceAccessToProto = map[internalresearch.SourceAccessStatus]researchv1.SourceAccessStatus{
	internalresearch.SourceReadable:           researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_READABLE,
	internalresearch.SourcePDFOnly:            researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_PDF_ONLY,
	internalresearch.SourceAccessRestricted:   researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_ACCESS_RESTRICTED,
	internalresearch.SourceUnreachable:        researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_UNREACHABLE,
	internalresearch.SourceDestinationBlocked: researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_DESTINATION_BLOCKED,
	internalresearch.SourceUnsupportedContent: researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_UNSUPPORTED_CONTENT,
	internalresearch.SourceContentTooLarge:    researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_CONTENT_TOO_LARGE,
	internalresearch.SourceLocatorUnavailable: researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_LOCATOR_UNAVAILABLE,
	internalresearch.SourceEmptyContent:       researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_EMPTY_CONTENT,
}
