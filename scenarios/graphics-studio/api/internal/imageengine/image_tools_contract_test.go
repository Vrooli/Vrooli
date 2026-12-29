//go:build image_tools_contract

// Run via TestOutsideCallers in scenarios/image-tools/api. The production
// client talks to an isolated Image Tools binary with invented images.
package imageengine

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"testing"
)

func TestImageToolsContract(t *testing.T) {
	base := os.Getenv("IMAGE_TOOLS_CONTRACT_API")
	if base == "" {
		t.Fatal("run through the Image Tools caller test")
	}

	c := NewClient()
	c.Resolve = func(context.Context) (string, error) { return base, nil }
	data, err := os.ReadFile(os.Getenv("IMAGE_TOOLS_CONTRACT_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Resize(t.Context(), data, 96, 64)
	if err != nil {
		t.Fatal(err)
	}
	pngBytes, err := c.ToPNG(t.Context(), out)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil || cfg.Width != 96 || cfg.Height != 64 {
		t.Fatalf("resize and convert: %+v %v", cfg, err)
	}

}
