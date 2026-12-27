package handoff

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	selectionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/selection"
	selectionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/selection/selectionv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/handoff"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type strictJSONCodec struct{ name string }

func (c *strictJSONCodec) Name() string { return c.name }
func (c *strictJSONCodec) Marshal(message any) ([]byte, error) {
	value, ok := message.(proto.Message)
	if !ok {
		return nil, fmt.Errorf("handoff JSON codec received %T", message)
	}
	return protojson.Marshal(value)
}
func (c *strictJSONCodec) Unmarshal(data []byte, message any) error {
	value, ok := message.(proto.Message)
	if !ok {
		return fmt.Errorf("handoff JSON codec received %T", message)
	}
	return (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(data, value)
}

type connectHandler struct {
	selectionconnect.UnimplementedSelectionServiceHandler
	service handoff.Service
}

func NewConnectHandler(service handoff.Service) selectionconnect.SelectionServiceHandler {
	return &connectHandler{service: service}
}

func (h *connectHandler) CreateHandoff(ctx context.Context, req *connect.Request[selectionv1.CreateHandoffRequest]) (*connect.Response[selectionv1.CreateHandoffResponse], error) {
	if req.Msg.GetDesiredSelection() == nil && strings.TrimSpace(req.Msg.GetNodeId()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("node_id is required"))
	}
	return unary(ctx, func(ctx context.Context) (*selectionv1.CreateHandoffResponse, error) {
		return h.service.Create(ctx, req.Msg)
	})
}

func (h *connectHandler) GetHandoff(ctx context.Context, req *connect.Request[selectionv1.GetHandoffRequest]) (*connect.Response[selectionv1.GetHandoffResponse], error) {
	if strings.TrimSpace(req.Msg.GetReference()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("handoff reference is required"))
	}
	return unary(ctx, func(ctx context.Context) (*selectionv1.GetHandoffResponse, error) {
		return h.service.Get(ctx, req.Msg)
	})
}

func unary[T any](ctx context.Context, call func(context.Context) (*T, error)) (*connect.Response[T], error) {
	value, err := call(ctx)
	if err != nil {
		return nil, handoffError(err)
	}
	return connect.NewResponse(value), nil
}

func handoffError(err error) error {
	if strings.Contains(err.Error(), "unsupported setup selection schema version") {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if strings.Contains(err.Error(), "stale or outside the authorized target revision") {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewError(connect.CodeInternal, fmt.Errorf("handoff: %w", err))
}
