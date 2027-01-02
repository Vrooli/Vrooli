package releases

import (
	"strings"
	"testing"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

func TestCloudReconcileShowsServiceAndUnchangedPublication(t *testing.T) {
	for _, kind := range []string{"cloud", "cloud-provision"} {
		view := typedReleaseView()
		view.OperationId, view.DeploymentId, view.Status = "release-op-r1", "east", "ambiguous"
		view.DestinationRevision = &pb.DestinationRevision{Kind: kind}
		view.Platforms = []*pb.ReleasePlatformView{{Platform: "linux-x64", Status: "pending"}}
		out := captureOutput(t, func() {
			if err := renderReconciledRelease(&pb.ReconcileReleaseResponse{Release: view}); err != nil {
				t.Fatal(err)
			}
		})
		for _, want := range []string{"Service check passed on east", "Release r1 remains ambiguous", "deployment-manager releases observe-cloud-health release-op-r1"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in %q", want, out)
			}
		}
		if strings.Contains(out, "pending") {
			t.Errorf("displayed pending desktop work for %s: %s", kind, out)
		}
	}
}
