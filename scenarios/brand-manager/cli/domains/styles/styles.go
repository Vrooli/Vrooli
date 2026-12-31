// Package styles is the CLI surface for container styles and product lines.
package styles

import (
	"context"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"

	stylesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles"
	stylesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles/styles_v1connect"
)

// GroupName is the command group name.
const GroupName = "styles"

type handlers struct {
	client stylesconnect.StylesServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{client: stylesconnect.NewStylesServiceClient(httpClient, baseURL)}
}

// Register builds the styles command group.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	return cliapp.LoadFromManifest(manifest, GroupName, map[string]func(cliapp.RunContext) error{
		"StylesService.ListContainerStyles":  h.list,
		"StylesService.GetContainerStyle":    h.get,
		"StylesService.CreateContainerStyle": h.create,
		"StylesService.UpdateContainerStyle": h.update,
		"StylesService.ListProductLines":     h.lines,
	})
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	resp, err := h.client.ListContainerStyles(context.Background(), connect.NewRequest(&stylesv1.ListContainerStylesRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("list container styles", err, nil)
	}
	rows := make([]string, 0, len(resp.Msg.GetStyles()))
	for _, s := range resp.Msg.GetStyles() {
		rows = append(rows, fmt.Sprintf("%s  %-22s %s  corner=%.4f scale=%.2f accent=%s", s.GetId(), s.GetName(), s.GetShape(), s.GetCornerRatio(), s.GetMarkScale(), s.GetAccentColor()))
	}
	return ctx.RenderList(cliapp.ListReport{Summary: []string{fmt.Sprintf("%d container style(s).", len(rows))}, ResultsHeading: "Styles", Results: rows})
}

func (h *handlers) get(ctx cliapp.RunContext) error {
	resp, err := h.client.GetContainerStyle(context.Background(), connect.NewRequest(&stylesv1.GetContainerStyleRequest{Id: ctx.Flag("id")}))
	if err != nil {
		return cliapp.WrapAPIError("get container style", err, nil)
	}
	s := resp.Msg.GetStyle()
	return ctx.RenderList(cliapp.ListReport{Summary: []string{fmt.Sprintf("Style %s (%s)", s.GetId(), s.GetName())}, ResultsHeading: "Style", Results: []string{fmt.Sprintf("shape=%s corner=%.4f bg=%s/%s mark_scale=%.2f maskable=%.2f accent=%s", s.GetShape(), s.GetCornerRatio(), s.GetBackgroundTop(), s.GetBackgroundBottom(), s.GetMarkScale(), s.GetMaskableScale(), s.GetAccentColor())}})
}

func (h *handlers) create(ctx cliapp.RunContext) error {
	resp, err := h.client.CreateContainerStyle(context.Background(), connect.NewRequest(&stylesv1.CreateContainerStyleRequest{
		Name:        ctx.Flag("name"),
		Shape:       ctx.Flag("shape"),
		CornerRatio: f64OrZero(ctx.Flag("corner-ratio")),
	}))
	if err != nil {
		return cliapp.WrapAPIError("create container style", err, nil)
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Created style %s", resp.Msg.GetStyle().GetId())}})
}

func (h *handlers) update(ctx cliapp.RunContext) error {
	resp, err := h.client.UpdateContainerStyle(context.Background(), connect.NewRequest(&stylesv1.UpdateContainerStyleRequest{
		Id:          ctx.Flag("id"),
		Name:        ctx.Flag("name"),
		CornerRatio: f64OrZero(ctx.Flag("corner-ratio")),
	}))
	if err != nil {
		return cliapp.WrapAPIError("update container style", err, nil)
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Updated style %s", resp.Msg.GetStyle().GetId())}})
}

func (h *handlers) lines(ctx cliapp.RunContext) error {
	resp, err := h.client.ListProductLines(context.Background(), connect.NewRequest(&stylesv1.ListProductLinesRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("list product lines", err, nil)
	}
	rows := make([]string, 0, len(resp.Msg.GetLines()))
	for _, l := range resp.Msg.GetLines() {
		rows = append(rows, fmt.Sprintf("%s  %-14s style=%s products=%v", l.GetId(), l.GetName(), l.GetContainerStyleId(), l.GetProducts()))
	}
	return ctx.RenderList(cliapp.ListReport{Summary: []string{fmt.Sprintf("%d product line(s).", len(rows))}, ResultsHeading: "Product lines", Results: rows})
}

func f64OrZero(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}
