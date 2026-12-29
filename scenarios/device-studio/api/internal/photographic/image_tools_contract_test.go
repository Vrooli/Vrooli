//go:build image_tools_contract

// Run via TestOutsideCallers in scenarios/image-tools/api. The production
// client talks to an isolated Image Tools binary with invented images.
package photographic

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"
)

func TestImageToolsContract(t *testing.T) {
	base := os.Getenv("IMAGE_TOOLS_CONTRACT_API")
	if base == "" {
		t.Fatal("run through the Image Tools caller test")
	}

	c := NewClient(func(context.Context, string) (string, error) { return base, nil }, http.DefaultClient)
	_, err := c.Lookup(t.Context(), "00000000-0000-4000-8000-000000000001")
	var status OwnerHTTPError
	if !errors.As(err, &status) || status.Status != 404 {
		t.Fatalf("unknown operation: %v", err)
	}
	op, err := c.Wait(t.Context(), os.Getenv("IMAGE_TOOLS_CONTRACT_JOB"))
	if err != nil || op.State != "succeeded" || op.ResultRef != os.Getenv("IMAGE_TOOLS_CONTRACT_REF") {
		t.Fatalf("wait: %+v %v", op, err)
	}
	data, err := c.PNG(t.Context(), op.ResultRef, 768, 512)
	if err != nil || len(data) == 0 {
		t.Fatalf("download: %v", err)
	}

}
