package diff

import (
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	diffv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/diff"
	diffconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/diff/diff_v1connect"

	"image-tools/cli/internal/media"
	"image-tools/cli/internal/rpc"
)

type handlers struct {
	core *cliapp.ScenarioApp
}

func newHandlers(core *cliapp.ScenarioApp) *handlers { return &handlers{core: core} }

// modes mirrors DiffService.ListDiffModes (Connect discovery).
func (h *handlers) modes(ctx cliapp.RunContext) error {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(h.core)
	client := diffconnect.NewDiffServiceClient(httpClient, baseURL)
	resp, err := rpc.Call("list diff modes", client.ListDiffModes, &diffv1.ListDiffModesRequest{})
	if err != nil {
		return err
	}
	results := make([]string, 0, len(resp.Modes))
	for _, m := range resp.Modes {
		results = append(results, fmt.Sprintf("%-11s %s", m.Name, m.Summary))
	}
	return cliapp.RenderProtoList(ctx, resp, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d comparison modes.", len(resp.Modes))},
		ResultsHeading: "Modes",
		Results:        results,
	})
}

// compare drives the REST compare edge and reports the metrics + heat-map.
func (h *handlers) compare(ctx cliapp.RunContext) error {
	base := ctx.Positional("base")
	cmp := ctx.Positional("compare")
	if base == "" || cmp == "" {
		return fmt.Errorf("two image paths are required: <base> <compare>")
	}
	params, err := buildDiffParams(ctx)
	if err != nil {
		return err
	}
	res, err := compare(h.core, base, cmp, params)
	if err != nil {
		return err
	}

	changes := media.Warnings(res.Warnings)
	if out := ctx.Flag("out"); out != "" && res.HeatmapRef != "" {
		if err := media.Save(h.core, res.HeatmapRef, out); err != nil {
			return err
		}
		changes = append(changes, fmt.Sprintf("wrote heat-map %s", out))
	} else if res.HeatmapRef != "" {
		changes = append(changes, fmt.Sprintf("heat-map blob: %s (fetch via image-tools blobs)", res.HeatmapRef))
	}
	changes = append(changes,
		fmt.Sprintf("changed pixels: %d / %d (%.2f%%)", res.ChangedPixels, res.TotalPixels, res.ChangedFraction*100),
		fmt.Sprintf("MAE %.2f · RMSE %.2f · PSNR %.2f dB", res.Mae, res.Rmse, res.Psnr),
		fmt.Sprintf("pHash distance %d (similarity %.2f) · SSIM %.4f", res.PhashDistance, res.PhashSimilarity, res.Ssim),
	)
	if !res.DimensionsMatch {
		changes = append(changes, fmt.Sprintf("dimensions differ: base %dx%d vs compare %dx%d",
			res.BaseWidth, res.BaseHeight, res.CompareWidth, res.CompareHeight))
	}

	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Verdict: %s", strings.ToUpper(res.Verdict))},
		Changes: changes,
	})
}

// buildDiffParams assembles DiffParams from the compare command flags.
func buildDiffParams(ctx cliapp.RunContext) (*diffv1.DiffParams, error) {
	mode := diffv1.DiffMode_DIFF_MODE_PIXEL
	switch strings.ToLower(ctx.Flag("mode")) {
	case "perceptual":
		mode = diffv1.DiffMode_DIFF_MODE_PERCEPTUAL
	case "pixel", "":
	default:
		return nil, fmt.Errorf("unknown --mode %q (pixel|perceptual)", ctx.Flag("mode"))
	}
	tolerance, err := media.Tolerance(ctx.Flag("tolerance"))
	if err != nil {
		return nil, err
	}
	return &diffv1.DiffParams{Mode: mode, Tolerance: tolerance, IncludeHeatmap: !ctx.BoolFlag("no-heatmap"), HighlightHex: ctx.Flag("highlight")}, nil
}
