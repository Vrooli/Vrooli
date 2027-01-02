//go:build image_tools_contract

// Run via TestOutsideCallers in scenarios/image-tools/api. The production
// client talks to an isolated Image Tools binary with invented images.
package services

import (
	"net/http"
	"os"
	"testing"
)

func TestImageToolsContract(t *testing.T) {
	base := os.Getenv("IMAGE_TOOLS_CONTRACT_API")
	if base == "" {
		t.Fatal("run through the Image Tools caller test")
	}

	source, err := NewHTTPHeavyJobSource(base, http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	got, err := source.GetHeavyJobs(t.Context())
	if err != nil || !got.Complete || got.ObservedAt.IsZero() {
		t.Fatalf("heavy jobs: %+v %v", got, err)
	}

}
