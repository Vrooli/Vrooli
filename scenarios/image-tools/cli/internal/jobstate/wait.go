package jobstate

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	jobs "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
)

// Wait makes one server-owned terminal wait. Downloads and inference can outlast
// the ordinary request timeout. The caller's context still controls cancellation.
func Wait(ctx context.Context, core *cliapp.ScenarioApp, id string) (*jobs.WaitJobResponse, error) {
	if id == "" {
		return nil, fmt.Errorf("wait requires a job id")
	}
	hc, base := cliapp.NewConnectHTTPClientWithTimeout(core, 0)
	return waitOn(ctx, hc, base, id)
}

func waitOn(ctx context.Context, hc connect.HTTPClient, base, id string) (*jobs.WaitJobResponse, error) {
	resp, err := api.NewJobsServiceClient(hc, base).WaitJob(ctx, connect.NewRequest(&jobs.WaitJobRequest{Id: id}))
	if err != nil {
		return nil, cliapp.WrapAPIError("wait for job "+id, err, nil)
	}
	job := resp.Msg.GetJob()
	if job == nil {
		return nil, fmt.Errorf("job %s wait returned no job", id)
	}
	if job.Id != id {
		return nil, fmt.Errorf("waited for job %s, got %q", id, job.Id)
	}
	if !Terminal(job) {
		return nil, fmt.Errorf("wait returned job %s still %s", id, DisplayName(job.State))
	}
	return resp.Msg, nil
}

func Terminal(job *jobs.Job) bool {
	switch job.GetState() {
	case jobs.JobState_JOB_STATE_SUCCEEDED, jobs.JobState_JOB_STATE_FAILED, jobs.JobState_JOB_STATE_CANCELED:
		return true
	}
	return false
}

// WaitSuccess retains a failed terminal job so callers can report its evidence.
func WaitSuccess(ctx context.Context, core *cliapp.ScenarioApp, id string) (*jobs.Job, error) {
	return succeeded(Wait(ctx, core, id))
}

// WaitSuccessWithClient keeps the original transport for a library import,
// including the identity used to submit the job.
func WaitSuccessWithClient(ctx context.Context, hc connect.HTTPClient, base, id string) (*jobs.Job, error) {
	if id == "" {
		return nil, fmt.Errorf("wait requires a job id")
	}
	return succeeded(waitOn(ctx, hc, base, id))
}

func succeeded(result *jobs.WaitJobResponse, err error) (*jobs.Job, error) {
	if err != nil {
		return nil, err
	}
	job := result.Job
	if job.State != jobs.JobState_JOB_STATE_SUCCEEDED {
		return job, fmt.Errorf("job %s %s: %s", job.Id, DisplayName(job.State), job.Error)
	}
	return job, nil
}
