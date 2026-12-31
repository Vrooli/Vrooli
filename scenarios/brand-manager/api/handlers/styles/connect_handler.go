package styles

import (
	"cmp"
	"context"
	"errors"
	"log"

	"brand-manager/handlers/internal/rpcerr"
	"brand-manager/internal/styles"

	"connectrpc.com/connect"

	stylesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles"
	stylesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles/styles_v1connect"
)

// Deps wires the handler's seams.
type Deps struct {
	Service *styles.Service
	Logger  *log.Logger
}

type connectHandler struct {
	deps Deps
}

// NewConnectHandler builds the StylesService handler.
func NewConnectHandler(d Deps) *connectHandler { return &connectHandler{deps: d} }

var _ stylesconnect.StylesServiceHandler = (*connectHandler)(nil)

func (h *connectHandler) ListContainerStyles(ctx context.Context, _ *connect.Request[stylesv1.ListContainerStylesRequest]) (*connect.Response[stylesv1.ListContainerStylesResponse], error) {
	list, err := h.deps.Service.ListStyles(ctx)
	if err != nil {
		return nil, h.translate("styles.ListContainerStyles", err)
	}
	resp := &stylesv1.ListContainerStylesResponse{}
	for _, s := range list {
		resp.Styles = append(resp.Styles, styleToProto(s))
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) GetContainerStyle(ctx context.Context, req *connect.Request[stylesv1.GetContainerStyleRequest]) (*connect.Response[stylesv1.GetContainerStyleResponse], error) {
	s, err := h.deps.Service.GetStyle(ctx, req.Msg.GetId())
	if err != nil {
		return nil, h.translate("styles.GetContainerStyle", err)
	}
	return connect.NewResponse(&stylesv1.GetContainerStyleResponse{Style: styleToProto(s)}), nil
}

func (h *connectHandler) CreateContainerStyle(ctx context.Context, req *connect.Request[stylesv1.CreateContainerStyleRequest]) (*connect.Response[stylesv1.CreateContainerStyleResponse], error) {
	m := req.Msg
	s, err := h.deps.Service.CreateStyle(ctx, styles.ContainerStyle{
		Name:                 m.GetName(),
		Shape:                m.GetShape(),
		CornerRatio:          m.GetCornerRatio(),
		BackgroundKind:       m.GetBackgroundKind(),
		BackgroundTop:        m.GetBackgroundTop(),
		BackgroundBottom:     m.GetBackgroundBottom(),
		MarkScale:            m.GetMarkScale(),
		MaskableScale:        m.GetMaskableScale(),
		AccentColor:          m.GetAccentColor(),
		Glow:                 glowFromProto(m.GetGlow()),
		SmallMarkThresholdPx: int(m.GetSmallMarkThresholdPx()),
	})
	if err != nil {
		return nil, h.translate("styles.CreateContainerStyle", err)
	}
	return connect.NewResponse(&stylesv1.CreateContainerStyleResponse{Style: styleToProto(s)}), nil
}

func (h *connectHandler) UpdateContainerStyle(ctx context.Context, req *connect.Request[stylesv1.UpdateContainerStyleRequest]) (*connect.Response[stylesv1.UpdateContainerStyleResponse], error) {
	m := req.Msg
	// Load, then merge non-zero fields: a partial update keeps stored values.
	current, err := h.deps.Service.GetStyle(ctx, m.GetId())
	if err != nil {
		return nil, h.translate("styles.UpdateContainerStyle", err)
	}
	current.Name = cmp.Or(m.GetName(), current.Name)
	current.Shape = cmp.Or(m.GetShape(), current.Shape)
	current.CornerRatio = cmp.Or(m.GetCornerRatio(), current.CornerRatio)
	current.BackgroundKind = cmp.Or(m.GetBackgroundKind(), current.BackgroundKind)
	current.BackgroundTop = cmp.Or(m.GetBackgroundTop(), current.BackgroundTop)
	current.BackgroundBottom = cmp.Or(m.GetBackgroundBottom(), current.BackgroundBottom)
	current.MarkScale = cmp.Or(m.GetMarkScale(), current.MarkScale)
	current.MaskableScale = cmp.Or(m.GetMaskableScale(), current.MaskableScale)
	current.AccentColor = cmp.Or(m.GetAccentColor(), current.AccentColor)
	if len(m.GetGlow()) > 0 {
		current.Glow = glowFromProto(m.GetGlow())
	}
	if m.GetSmallMarkThresholdPx() != 0 {
		current.SmallMarkThresholdPx = int(m.GetSmallMarkThresholdPx())
	}
	updated, err := h.deps.Service.UpdateStyle(ctx, current)
	if err != nil {
		return nil, h.translate("styles.UpdateContainerStyle", err)
	}
	return connect.NewResponse(&stylesv1.UpdateContainerStyleResponse{Style: styleToProto(updated)}), nil
}

func (h *connectHandler) ListProductLines(ctx context.Context, _ *connect.Request[stylesv1.ListProductLinesRequest]) (*connect.Response[stylesv1.ListProductLinesResponse], error) {
	lines, err := h.deps.Service.ListProductLines(ctx)
	if err != nil {
		return nil, h.translate("styles.ListProductLines", err)
	}
	resp := &stylesv1.ListProductLinesResponse{}
	for _, l := range lines {
		resp.Lines = append(resp.Lines, lineToProto(l))
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) CreateProductLine(ctx context.Context, req *connect.Request[stylesv1.CreateProductLineRequest]) (*connect.Response[stylesv1.CreateProductLineResponse], error) {
	line, err := h.deps.Service.CreateProductLine(ctx, styles.ProductLine{
		Name:             req.Msg.GetName(),
		ContainerStyleID: req.Msg.GetContainerStyleId(),
		Products:         req.Msg.GetProducts(),
	})
	if err != nil {
		return nil, h.translate("styles.CreateProductLine", err)
	}
	return connect.NewResponse(&stylesv1.CreateProductLineResponse{Line: lineToProto(line)}), nil
}

func (h *connectHandler) translate(op string, err error) error {
	if errors.Is(err, styles.ErrNameRequired) {
		return connect.NewError(connect.CodeInvalidArgument, styles.ErrNameRequired)
	}
	if e, ok := errors.AsType[styles.ErrNotFound](err); ok {
		return connect.NewError(connect.CodeNotFound, e)
	}
	return rpcerr.Failure(h.deps.Logger, op, err)
}
