//go:build image_tools_contract

// Run via TestOutsideCallers in scenarios/image-tools/api. The production
// client talks to an isolated Image Tools binary with invented images.
package imagetools

import (
	"brand-manager/internal/candidates"

	"bytes"
	"context"
	"net/http"
	"os"
	"testing"
)

func TestImageToolsContract(t *testing.T) {
	base := os.Getenv("IMAGE_TOOLS_CONTRACT_API")
	if base == "" {
		t.Fatal("run through the Image Tools caller test")
	}

	c := NewClientWithResolver(func(context.Context) (string, error) { return base, nil }, http.DefaultClient)
	data, err := os.ReadFile(os.Getenv("IMAGE_TOOLS_CONTRACT_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	svg, err := c.Vectorize(t.Context(), data, candidates.VectorizeOptions{Colors: 2})
	if err != nil || !bytes.Contains(svg, []byte("<svg")) {
		t.Fatalf("vectorize: %v", err)
	}
	icon, err := c.IconContainer(t.Context(), data, "ico", []int{16, 32})
	if err != nil || !bytes.HasPrefix(icon, []byte{0, 0, 1, 0}) {
		t.Fatalf("icon: %v", err)
	}

}
