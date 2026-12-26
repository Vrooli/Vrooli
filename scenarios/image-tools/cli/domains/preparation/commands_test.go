package preparation

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	p "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/preparation"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/preparation/preparation_v1connect"
	s "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"

	"image-tools/cli/internal/testutil/clitest"
)

func TestPreparationThroughManifest(t *testing.T) {
	item := &p.StoredPhotograph{Id: "photo", Label: "Sky", ParentId: "previous", BundleRef: "bundle", Manifest: &p.PreparedPhotograph{Review: &p.VisualReview{Decision: "pending"}}}
	response := &p.PhotographResponse{Photograph: item}
	file := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(file, []byte(`{"label":"Sky"}`), 0600); err != nil {
		t.Fatal(err)
	}
	clitest.RPC(t, Register, "assess-repair mask --crop-to-mask --context-pixels 42 --max-edge-px 128", api.PreparationServiceAssessRepairProcedure, &p.AssessRepairRequest{MaskRef: "mask", Inpaint: &s.InpaintParams{CropToMask: true, ContextPixels: 42, MaxEdgePx: 128}}, &p.AssessRepairResponse{Assessment: &p.RepairAssessment{RiskLevel: "low", MaskAreaFraction: .25, RiskSignals: []string{"adjacent"}}}, "25.00%", "low", "adjacent")
	clitest.RPC(t, Register, "list --limit 10", api.PreparationServiceListPhotographsProcedure, &p.ListPhotographsRequest{Limit: 10}, &p.ListPhotographsResponse{Photographs: []*p.StoredPhotograph{item}}, "photo", "pending")
	clitest.RPC(t, Register, "get photo", api.PreparationServiceGetPhotographProcedure, &p.GetPhotographRequest{Id: "photo"}, response, "Sky", "pending")
	clitest.RPC(t, Register, "create --file "+file, api.PreparationServiceCreatePhotographProcedure, &p.CreatePhotographRequest{Label: "Sky"}, response, "photo", "bundle")
	clitest.RPC(t, Register, `review --request {"id":"photo","operationId":"request"}`, api.PreparationServiceReviewPhotographProcedure, &p.ReviewPhotographRequest{Id: "photo", OperationId: "request"}, response, "previous", "pending")
	for _, tc := range []struct{ args, want string }{
		{"list --limit -1", "--limit"}, {"assess-repair key --context-pixels bad", "--context-pixels"}, {"assess-repair key --max-edge-px -1", "--max-edge-px"},
		{"create --file " + file + " --request {}", "exactly one"}, {"review --request bad", "preparation request"}, {"create", "--file"},
	} {
		clitest.Check(t, Register, http.NotFoundHandler(), tc.args, tc.want)
	}
}
