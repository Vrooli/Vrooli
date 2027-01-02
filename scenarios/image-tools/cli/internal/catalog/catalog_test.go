package catalog

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	a "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/adapters"
	j "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
	m "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"image-tools/cli/internal/testutil/clitest"
)

func TestInstallAcceptanceIsTypedAndTerminalWaitIsSingle(t *testing.T) {
	mux := http.NewServeMux()
	clitest.Unary(t, mux, api.JobsServiceWaitJobProcedure, &j.WaitJobRequest{Id: "accepted"}, &j.WaitJobResponse{Job: &j.Job{Id: "accepted", State: j.JobState_JOB_STATE_SUCCEEDED}})
	core := cliapptest.NewTestApp(t, mux)
	var out bytes.Buffer
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "wait", Bool: true}}}, BoolFlags: map[string]bool{"wait": true}, Core: core, Stdout: &out, JSON: true})
	reply := &a.InstallAdapterResponse{JobId: "accepted", EtaSeconds: 12, SizeMbApprox: 400}
	if err := Adapter.Install(ctx, core, "rain", reply); err != nil {
		t.Fatal(err)
	}
	var decoded a.InstallAdapterResponse
	if err := protojson.Unmarshal(out.Bytes(), &decoded); err != nil || !proto.Equal(&decoded, reply) {
		t.Errorf("JSON response %s %v", out.String(), err)
	}
	if err := Model.Install(ctx, core, "sky", &m.InstallModelResponse{}); err == nil {
		t.Error("unconfirmed installation accepted")
	}
}
func TestCatalogLifecycleHints(t *testing.T) {
	var out bytes.Buffer
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "wait", Bool: true}}}, Stdout: &out})
	checks := []struct {
		err  error
		hint string
	}{
		{Model.Install(ctx, nil, "sky", &m.InstallModelResponse{JobId: "run"}), "jobs wait run"},
		{Adapter.Install(ctx, nil, "rain", &a.InstallAdapterResponse{AlreadyInstalled: true}), "already installed"},
		{Model.Remove(ctx, "sky", &m.RemoveModelResponse{}), "no installed weights"},
		{Adapter.Remove(ctx, "rain", &a.RemoveAdapterResponse{Removed: true}), "Removed weights"},
		{Adapter.Import(ctx, "rain", "local", &a.ImportAdapterResponse{AlreadyInstalled: true}), "weights already present"},
		{Model.Import(ctx, "sky", "remote", &m.ImportModelResponse{JobId: "pending"}), "jobs wait pending"},
		{Model.Import(ctx, "sky", "remote", &m.ImportModelResponse{}), "models install sky"},
	}
	for _, tc := range checks {
		if tc.err != nil || !strings.Contains(out.String(), tc.hint) {
			t.Errorf("expected %s, error %v in %s", tc.hint, tc.err, out.String())
		}
	}
	status, lines := Findings(false, []string{"note", "problem"}, strings.ToUpper, func(s string) bool { return s == "note" })
	if !strings.Contains(status, "1 issue") || !strings.Contains(status, "1 informational") || strings.Join(lines, ",") != "NOTE,PROBLEM" {
		t.Fatalf("doctor %s %v", status, lines)
	}
}
