//go:build image_tools_contract

// Run via TestOutsideCallers in scenarios/image-tools/api. The production
// client talks to an isolated Image Tools binary with invented images.
package modelinventory

import (
	"context"
	"os"
	"testing"
)

func TestImageToolsContract(t *testing.T) {
	base := os.Getenv("IMAGE_TOOLS_CONTRACT_API")
	if base == "" {
		t.Fatal("run through the Image Tools caller test")
	}

	reader := newImageToolsReader()
	reader.resolve = func(context.Context, string) (string, error) { return base, nil }
	got := reader.observe(t.Context())
	if got.reportErr != nil || got.locationErr != nil || got.ownerReport.GetReport().GetPolicy() == nil || got.managedRoot == "" || got.cacheRoot == "" {
		t.Fatalf("storage report: %+v errors %v %v", got.ownerReport, got.reportErr, got.locationErr)
	}

}
