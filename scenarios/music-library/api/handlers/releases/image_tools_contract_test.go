//go:build image_tools_contract

// Run via TestOutsideCallers in scenarios/image-tools/api. The production
// client talks to an isolated Image Tools binary with invented images.
package releases

import (
	"music-library/internal/releases"
	"net/http"
	"os"
	"testing"
)

func TestImageToolsContract(t *testing.T) {
	base := os.Getenv("IMAGE_TOOLS_CONTRACT_API")
	if base == "" {
		t.Fatal("run through the Image Tools caller test")
	}

	t.Setenv("IMAGE_TOOLS_URL", base)
	v := newImageToolsAssetVerifier()
	watch := &observedImageToolsRequest{}
	v.client.Transport = watch
	id := os.Getenv("IMAGE_TOOLS_CONTRACT_JOB")
	// A real, deterministic conversion has no model provenance. It must
	// reach GetJob and then fail the claim that a named model made it.
	ok, err := v.VerifyAsset(t.Context(), releases.Asset{OwnerScenario: "image-tools", OperationID: id, Ref: os.Getenv("IMAGE_TOOLS_CONTRACT_REF"), ModelID: "fixture", ProvenanceRef: "image-tools:" + id, LicenseLane: "MIT"})
	if err != nil || ok || watch.path != "/vrooli.image_tools.v1.jobs.JobsService/GetJob" || watch.status != 200 {
		t.Fatalf("provenance: verified=%v request=%+v err=%v", ok, watch, err)
	}

}

type observedImageToolsRequest struct {
	path   string
	status int
}

func (o *observedImageToolsRequest) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	o.path = req.URL.Path
	if resp != nil {
		o.status = resp.StatusCode
	}
	return resp, err
}
