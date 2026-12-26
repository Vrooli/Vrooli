package safety

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	s "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/safety"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/safety/safety_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"image-tools/cli/internal/testutil/clitest"
)

func TestSafetyCommands(t *testing.T) {
	now := timestamppb.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	const since = "2026-01-01T00:00:00Z"
	const label = s.SafetyFeedbackLabel_SAFETY_FEEDBACK_LABEL_UNCERTAIN
	entry := &s.SafetyFeedbackCase{JobId: "demo", OutputRef: "sample", Label: label, ModelId: "cpu", Operation: "caption", ProfileName: "test", RecordedAt: now}
	clitest.RPC(t, Register, "policy", api.SafetyServiceGetPolicyProcedure, &s.GetPolicyRequest{}, &s.SafetyPolicy{Tier: s.DeploymentTier_DEPLOYMENT_TIER_LOCAL, RequireConsent: true, Summary: "fixture", OpWeights: []*s.OpWeight{{Operation: "sample", Weight: s.ConsentWeight_CONSENT_WEIGHT_HIGH}}}, "fixture", "local", "true", "consent-gated")
	clitest.RPC(t, Register, "feedback demo --label uncertain --ref sample --actor reviewer --note verify", api.SafetyServiceRecordSafetyFeedbackProcedure, &s.RecordSafetyFeedbackRequest{JobId: "demo", OutputRef: "sample", Label: label, Note: "verify", Actor: "reviewer"}, entry, "Recorded uncertain", "model=cpu", "profile=test")
	clitest.RPC(t, Register, "unmark demo --ref sample", api.SafetyServiceClearSafetyFeedbackProcedure, &s.ClearSafetyFeedbackRequest{JobId: "demo", OutputRef: "sample"}, &s.ClearSafetyFeedbackResponse{Cleared: true}, "Removed the judgement")
	clitest.RPC(t, Register, "feedback-list --label uncertain --job demo --operation caption --model cpu --reason review --offset 2 --limit 1001", api.SafetyServiceListSafetyFeedbackProcedure, &s.ListSafetyFeedbackRequest{JobId: "demo", Operation: "caption", ModelId: "cpu", ReasonCode: "review", Label: label, Offset: 2, Limit: 1000}, &s.ListSafetyFeedbackResponse{Cases: []*s.SafetyFeedbackCase{entry}, Total: 3}, "Found 1 case(s) of 3", "demo")
	clitest.RPC(t, Register, "feedback-stats --since "+since, api.SafetyServiceGetSafetyFeedbackStatsProcedure, &s.GetSafetyFeedbackStatsRequest{Since: now}, &s.SafetyFeedbackStats{Total: 3, FalsePositives: 1, Confirmed: 1, Uncertain: 1, FalsePositiveRate: .5, ByReason: []*s.SafetyFeedbackReasonStat{{ReasonCode: "flag"}}, ByProfile: []*s.SafetyFeedbackProfileStat{{ProfileName: "test"}}}, "50.0%", "flag", "test")
	const line = "{\"case\":1}\n"
	clitest.RPC(t, Register, "corpus --since "+since+" --label uncertain", api.SafetyServiceExportSafetyCorpusProcedure, &s.ExportSafetyCorpusRequest{Label: label, Since: now, Limit: 5000}, &s.SafetyCorpus{Cases: 1, Jsonl: line}, line)
	path := filepath.Join(t.TempDir(), "cases.jsonl")
	clitest.RPC(t, Register, "corpus --limit 2 --out "+path, api.SafetyServiceExportSafetyCorpusProcedure, &s.ExportSafetyCorpusRequest{Limit: 2}, &s.SafetyCorpus{Cases: 1, Jsonl: line}, "Exported 1")
	if b, err := os.ReadFile(path); err != nil || string(b) != line {
		t.Errorf("exported %s, error %v", b, err)
	}
}
func TestQuarantineListsMetadataOnly(t *testing.T) {
	t.Setenv("IMAGE_TOOLS_SAFETY_QUARANTINE_TOKEN", "fixture")
	mux := http.NewServeMux()
	path := api.SafetyServiceListQuarantinedOutputsProcedure
	mux.Handle(path, connect.NewUnaryHandler(path, func(_ context.Context, r *connect.Request[s.ListQuarantinedOutputsRequest]) (*connect.Response[s.ListQuarantinedOutputsResponse], error) {
		if r.Header().Get("Authorization") != "Bearer fixture" || r.Msg.Offset != 2 || r.Msg.Limit != 500 {
			t.Errorf("wrong authorization or page %v", r.Msg)
		}
		return connect.NewResponse(&s.ListQuarantinedOutputsResponse{Total: 3, Outputs: []*s.QuarantinedOutput{{Id: 22, JobId: "sample", OriginalRef: "a", ReasonCode: "review", ExpiresAt: timestamppb.Now()}}}), nil
	}))
	clitest.Check(t, Register, mux, "quarantine --offset 2 --limit 800", "", "1 quarantined", "id=22", "sample", "review", "expires=")
}
func TestFeedbackFiltersFailBeforeCallingAPI(t *testing.T) {
	for _, arg := range []string{"feedback sample --label invalid", "feedback-list --offset -1", "feedback-list --label invalid", "feedback-list --limit bad", "quarantine --offset 99999999999", "quarantine --limit 0", "feedback-stats --since 2000", "corpus --since no", "corpus --label unknown", "corpus --limit -5"} {
		clitest.Check(t, Register, http.NotFoundHandler(), arg, "invalid")
	}
}
