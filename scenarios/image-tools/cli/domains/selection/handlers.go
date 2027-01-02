package selection

import (
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	selectionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/selection"
	selectionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/selection/selection_v1connect"

	"image-tools/cli/internal/media"
	"image-tools/cli/internal/rpc"
)

type handlers struct {
	core *cliapp.ScenarioApp
}

func newHandlers(core *cliapp.ScenarioApp) *handlers { return &handlers{core: core} }

// classes mirrors SelectionService.ListRegionClasses (Connect discovery).
func (h *handlers) classes(ctx cliapp.RunContext) error {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(h.core)
	client := selectionconnect.NewSelectionServiceClient(httpClient, baseURL)
	resp, err := rpc.Call("list region classes", client.ListRegionClasses, &selectionv1.ListRegionClassesRequest{})
	if err != nil {
		return err
	}
	results := make([]string, 0, len(resp.Classes))
	for _, c := range resp.Classes {
		results = append(results, fmt.Sprintf("%-11s %s (%d edits)", c.Name, c.Summary, len(c.Edits)))
	}
	return cliapp.RenderProtoList(ctx, resp, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d region classes.", len(resp.Classes))},
		ResultsHeading: "Classes",
		Results:        results,
	})
}

// suggest mirrors SelectionService.SuggestEdits (the contextual-edit compiler).
func (h *handlers) suggest(ctx cliapp.RunContext) error {
	class := ctx.Positional("class")
	httpClient, baseURL := cliapp.NewConnectHTTPClient(h.core)
	client := selectionconnect.NewSelectionServiceClient(httpClient, baseURL)
	resp, err := rpc.Call("suggest edits", client.SuggestEdits, &selectionv1.SuggestEditsRequest{RegionClass: class})
	if err != nil {
		return err
	}
	return cliapp.RenderProtoList(ctx, resp, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Contextual edits for %q:", resp.RegionClass)},
		ResultsHeading: "Edits",
		Results:        editLines(resp.Edits),
	})
}

// segment drives the REST segment edge and writes the produced mask to --out.
func (h *handlers) segment(ctx cliapp.RunContext) error {
	input := ctx.Positional("input")
	if input == "" {
		return fmt.Errorf("an input image path is required")
	}
	params, err := buildSegmentParams(ctx)
	if err != nil {
		return err
	}
	res, err := segment(h.core, input, params)
	if err != nil {
		return err
	}

	out := ctx.Flag("out")
	changes := media.Warnings(res.Warnings)
	if out != "" && res.MaskRef != "" {
		if err := media.Save(h.core, res.MaskRef, out); err != nil {
			return err
		}
		changes = append(changes, fmt.Sprintf("wrote mask %s", out))
	} else {
		changes = append(changes, fmt.Sprintf("mask blob: %s (fetch via image-tools blobs)", res.MaskRef))
	}
	changes = append(changes, editLines(res.SuggestedEdits)...)

	return ctx.RenderMutation(cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Selected %s (confidence %.2f, %.1f%% of image) on %s",
			res.RegionClass, res.Confidence, res.AreaFraction*100, res.Tier)},
		Changes: changes,
	})
}

// buildSegmentParams assembles SegmentParams from the segment command flags.
func buildSegmentParams(ctx cliapp.RunContext) (*selectionv1.SegmentParams, error) {
	point, box := ctx.Flag("point"), ctx.Flag("box")
	if point != "" && box != "" {
		return nil, fmt.Errorf("use either --point or --box")
	}
	mode := selectionMode(ctx.Flag("mode"), point, box)
	tolerance, err := media.Tolerance(ctx.Flag("tolerance"))
	if err != nil {
		return nil, err
	}
	p := &selectionv1.SegmentParams{ModelOverride: ctx.Flag("model"), Tolerance: tolerance}
	switch mode {
	case "point":
		v, err := media.Fractions("point", point, 2)
		if err != nil {
			return nil, err
		}
		p.Mode = selectionv1.SegmentMode_SEGMENT_MODE_POINT
		p.Points = []*selectionv1.Point{{X: v[0], Y: v[1]}}
	case "box":
		b, err := parseBox(box)
		if err != nil {
			return nil, err
		}
		p.Mode = selectionv1.SegmentMode_SEGMENT_MODE_BOX
		p.Box = b
	case "auto":
		p.Mode = selectionv1.SegmentMode_SEGMENT_MODE_AUTO
	default:
		return nil, fmt.Errorf("unknown --mode %q (point|box|auto)", mode)
	}
	return p, nil
}

func parseBox(raw string) (*selectionv1.Box, error) {
	v, err := media.Fractions("box", raw, 4)
	if err != nil {
		return nil, err
	}
	if v[2] == 0 || v[3] == 0 || v[0]+v[2] > 1 || v[1]+v[3] > 1 {
		return nil, fmt.Errorf("--box must be a nonempty rectangle within the image")
	}
	return &selectionv1.Box{X: v[0], Y: v[1], Width: v[2], Height: v[3]}, nil
}

func editLines(edits []*selectionv1.SuggestedEdit) []string {
	out := make([]string, 0, len(edits))
	for _, e := range edits {
		mask := ""
		if e.RequiresMask {
			mask = " [masked]"
		}
		prompt := ""
		if e.RequiresPrompt {
			prompt = " (needs prompt)"
		}
		out = append(out, fmt.Sprintf("%-16s → %s%s%s — %s", e.Id, e.Operation, mask, prompt, e.Label))
	}
	return out
}

func selectionMode(mode, point, box string) string {
	mode = strings.ToLower(mode)
	if mode != "" && mode != "auto" {
		return mode
	}
	if point != "" {
		return "point"
	}
	if box != "" {
		return "box"
	}
	return "auto"
}
