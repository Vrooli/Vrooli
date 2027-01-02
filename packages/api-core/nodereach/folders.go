package nodereach

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"

	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
)

// folderPatience is enough for every folder call: Bridge answers at once and
// carries the files afterwards.
const folderPatience = 30 * time.Second

// SendFolder starts sending a folder, or reads it when its key is known.
func (c *Client) SendFolder(ctx context.Context, in *artifactsv1.SendFolderRequest) (*artifactsv1.FolderTransfer, error) {
	return folderCall(ctx, c, in.GetNodeId(), "send-folder", in, artifactsconnect.ArtifactsServiceClient.SendFolder)
}

// ReturnFolder starts or prepares a return, or reads it when its key is known.
func (c *Client) ReturnFolder(ctx context.Context, in *artifactsv1.ReturnFolderRequest) (*artifactsv1.FolderTransfer, error) {
	return folderCall(ctx, c, in.GetNodeId(), "return-folder", in, artifactsconnect.ArtifactsServiceClient.ReturnFolder)
}

// StartFolderReturn starts a prepared return now.
func (c *Client) StartFolderReturn(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	return folderCall(ctx, c, "", "start-return", &artifactsv1.FolderTransferRequest{Id: id}, artifactsconnect.ArtifactsServiceClient.StartFolderReturn)
}

// ChangeFolderReturn changes when a prepared return leaves, and who holds it.
func (c *Client) ChangeFolderReturn(ctx context.Context, in *artifactsv1.ChangeFolderReturnRequest) (*artifactsv1.FolderTransfer, error) {
	return folderCall(ctx, c, "", "change-return", in, artifactsconnect.ArtifactsServiceClient.ChangeFolderReturn)
}

// FolderTransfer reads one transfer.
func (c *Client) FolderTransfer(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	return folderCall(ctx, c, "", "get-folder", &artifactsv1.FolderTransferRequest{Id: id}, artifactsconnect.ArtifactsServiceClient.GetFolderTransfer)
}

// CancelFolder stops a transfer and removes what arrived only in part.
func (c *Client) CancelFolder(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	return folderCall(ctx, c, "", "cancel-folder", &artifactsv1.FolderTransferRequest{Id: id}, artifactsconnect.ArtifactsServiceClient.CancelFolderTransfer)
}

// RemoveSentFolder takes the folder a finished send made away from its node.
func (c *Client) RemoveSentFolder(ctx context.Context, id string) (*artifactsv1.FolderTransfer, error) {
	return folderCall(ctx, c, "", "remove-folder", &artifactsv1.FolderTransferRequest{Id: id}, artifactsconnect.ArtifactsServiceClient.RemoveSentFolder)
}

// FolderPlaces says where files of this size could go.
func (c *Client) FolderPlaces(ctx context.Context, in *artifactsv1.CheckFolderPlacesRequest) ([]*artifactsv1.FolderPlace, error) {
	reply, err := artifactsCall(ctx, c, in.GetStandbyNodeId(), "check-folder", in, artifactsconnect.ArtifactsServiceClient.CheckFolderPlaces)
	return reply.GetPlaces(), err
}

func folderCall[In any](ctx context.Context, c *Client, node, verb string, in *In,
	call func(artifactsconnect.ArtifactsServiceClient, context.Context, *connect.Request[In]) (*connect.Response[artifactsv1.FolderTransferResponse], error),
) (*artifactsv1.FolderTransfer, error) {
	reply, err := artifactsCall(ctx, c, node, verb, in, call)
	if err != nil {
		return nil, err
	}
	if reply.GetTransfer().GetId() == "" {
		return nil, &Error{Kind: ErrTransport, Node: node, Verb: verb, Err: errors.New("Bridge returned no transfer")}
	}
	return reply.GetTransfer(), nil
}

func artifactsCall[In, Out any](ctx context.Context, c *Client, node, verb string, in *In,
	call func(artifactsconnect.ArtifactsServiceClient, context.Context, *connect.Request[In]) (*connect.Response[Out], error),
) (*Out, error) {
	ctx, cancel := c.requestContext(ctx, folderPatience)
	defer cancel()
	base, err := c.endpoint(ctx)
	if err != nil {
		return nil, err
	}
	reply, err := call(artifactsconnect.NewArtifactsServiceClient(c.transport(ctx, base), base), ctx, connect.NewRequest(in))
	if err == nil {
		return reply.Msg, nil
	}
	failed := &Error{Kind: ErrTransport, Node: node, Verb: verb, Err: err}
	var said *connect.Error
	if !errors.As(err, &said) || !connect.IsWireError(err) {
		failed.Kind = ErrBridgeUnavailable
		return nil, failed
	}
	failed.Detail = said.Message()
	switch said.Code() {
	case connect.CodeInvalidArgument, connect.CodeAlreadyExists, connect.CodeFailedPrecondition:
		failed.Kind, failed.Final = ErrInvalidRequest, true
	case connect.CodeNotFound:
		failed.Kind, failed.Final = ErrNodeNotFound, true
	case connect.CodePermissionDenied:
		failed.Kind, failed.Final = ErrMissingScope, true
	case connect.CodeUnauthenticated:
		failed.Kind = ErrUnauthenticated
	}
	return nil, failed
}
