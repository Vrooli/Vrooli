package jobstate

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapptest"
	j "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"

	"image-tools/cli/internal/testutil/clitest"
)

func TestTerminalJobIdentityAndState(t *testing.T) {
	for _, tc := range []struct {
		name    string
		reply   *j.WaitJobResponse
		problem string
		retain  bool
	}{
		{"missing", &j.WaitJobResponse{}, "no job", false},
		{"mismatch", &j.WaitJobResponse{Job: &j.Job{Id: "elsewhere", State: j.JobState_JOB_STATE_SUCCEEDED}}, "elsewhere", false},
		{"admitting", &j.WaitJobResponse{Job: &j.Job{Id: "one", State: j.JobState_JOB_STATE_ADMITTING}}, "still admitting", false},
		{"canceling", &j.WaitJobResponse{Job: &j.Job{Id: "one", State: j.JobState_JOB_STATE_CANCELING}}, "still canceling", false},
		{"denied", nil, "permission", false},
		{"failed", &j.WaitJobResponse{Job: &j.Job{Id: "one", State: j.JobState_JOB_STATE_FAILED, Error: "disk"}}, "failed: disk", true},
		{"cancelled", &j.WaitJobResponse{Job: &j.Job{Id: "one", State: j.JobState_JOB_STATE_CANCELED}}, "canceled", true},
		{"complete", &j.WaitJobResponse{Job: &j.Job{Id: "one", State: j.JobState_JOB_STATE_SUCCEEDED}}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			clitest.Unary(t, mux, api.JobsServiceWaitJobProcedure, &j.WaitJobRequest{Id: "one"}, tc.reply)
			job, err := WaitSuccess(context.Background(), cliapptest.NewTestApp(t, mux), "one")
			if tc.retain != (job != nil) || (err == nil) != (tc.problem == "") || err != nil && !strings.Contains(err.Error(), tc.problem) {
				t.Fatalf("job %v err %v", job, err)
			}
		})
	}
	if _, err := Wait(context.Background(), nil, ""); err == nil {
		t.Error("empty job id accepted")
	}
}
