//go:build image_tools_contract

// Run via TestOutsideCallers in scenarios/image-tools/api. The production
// client talks to an isolated Image Tools binary with invented images.
package artwork

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestImageToolsContract(t *testing.T) {
	base := os.Getenv("IMAGE_TOOLS_CONTRACT_API")
	if base == "" {
		t.Fatal("run through the Image Tools caller test")
	}

	c := NewImageTools()
	c.resolve = func(context.Context) (string, error) { return base, nil }
	model, err := c.ReadyModel(t.Context())
	if !errors.Is(err, ErrUnavailable) && (err != nil || model.ID == "") {
		t.Fatalf("model selection: %+v %v", model, err)
	}
	img, err := c.Download(t.Context(), Job{providerURL: base}, os.Getenv("IMAGE_TOOLS_CONTRACT_REF"))
	if err != nil || img.Width != 768 || img.Height != 512 {
		t.Fatalf("download: %dx%d %v", img.Width, img.Height, err)
	}

}
