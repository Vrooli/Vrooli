//go:build image_tools_contract

// Run via TestOutsideCallers in scenarios/image-tools/api. The production
// client talks to an isolated Image Tools binary with invented images.
package workspaces

import (
	"bytes"
	"context"
	"image/png"
	"net/http"
	"os"
	"testing"
)

func TestImageToolsContract(t *testing.T) {
	base := os.Getenv("IMAGE_TOOLS_CONTRACT_API")
	if base == "" {
		t.Fatal("run through the Image Tools caller test")
	}

	c := BASImageToolsCompare{ImageTools: imageToolsComparator{client: http.DefaultClient, resolve: func(context.Context, string) (string, error) { return base, nil }}}
	baseImage, err := os.ReadFile(os.Getenv("IMAGE_TOOLS_CONTRACT_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.ReadFile(os.Getenv("IMAGE_TOOLS_CONTRACT_SECOND"))
	if err != nil {
		t.Fatal(err)
	}
	diff, err := c.CompareImages(t.Context(), baseImage, other)
	if err != nil {
		t.Fatal(err)
	}
	heatmap, err := c.FetchHeatmap(t.Context(), diff.GetHeatmapRef())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.DecodeConfig(bytes.NewReader(heatmap)); err != nil {
		t.Fatalf("invalid heatmap: %v", err)
	}

}
