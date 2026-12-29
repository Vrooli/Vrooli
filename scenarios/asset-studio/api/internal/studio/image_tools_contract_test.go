//go:build image_tools_contract

// Run via TestOutsideCallers in scenarios/image-tools/api. The production
// client talks to an isolated Image Tools binary with invented images.
package studio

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

	d := ImageToolsDispatcher{BaseURL: base}
	res, err := d.wait(t.Context(), http.DefaultClient, os.Getenv("IMAGE_TOOLS_CONTRACT_JOB"))
	if err != nil || res.Job.ResultRef != os.Getenv("IMAGE_TOOLS_CONTRACT_REF") || res.Job.State != "JOB_STATE_SUCCEEDED" {
		t.Fatalf("wait: %+v %v", res, err)
	}
	a := ImageToolsAdvisoryAnalyzer{BaseURL: os.Getenv("IMAGE_TOOLS_CONTRACT_ANALYSIS")}
	got, err := a.Analyze(t.Context(), "image-tools://"+res.Job.ResultRef)
	if err != nil || got.Source != "image-tools/quality_assessment" || got.Score <= 0 {
		t.Fatalf("quality: %+v %v", got, err)
	}

}
