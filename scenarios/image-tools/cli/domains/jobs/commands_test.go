package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	j "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"image-tools/cli/internal/testutil/clitest"
)

func TestJobCommands(t *testing.T) {
	t.Setenv("IMAGE_TOOLS_ACTOR", "fixture")
	rating := &j.JobRating{JobId: "one", Score: 4, RatedBy: "fixture", Note: "good", RatedAt: timestamppb.Now()}
	job := &j.Job{Id: "one", Operation: "crop", State: j.JobState_JOB_STATE_FAILED, CreatedAt: timestamppb.Now(), Rating: rating, ResultRef: "preview", Error: "aborted", ResultMeta: map[string]string{"failure_kind": "host"}}
	clitest.RPC(t, Register, "get one", api.JobsServiceGetJobProcedure, &j.GetJobRequest{Id: "one"}, &j.GetJobResponse{Job: job}, "failed", "created=", "rating=4/5", "result=preview", "error=aborted", "failure_kind=host")
	clitest.RPC(t, Register, "wait one", api.JobsServiceWaitJobProcedure, &j.WaitJobRequest{Id: "one"}, &j.WaitJobResponse{Job: job}, "finished: failed")
	clitest.RPC(t, Register, "list --limit 2", api.JobsServiceListJobsProcedure, &j.ListJobsRequest{Limit: 2}, &j.ListJobsResponse{Jobs: []*j.Job{job}}, "Found 1", "one")
	clitest.RPC(t, Register, "cancel one", api.JobsServiceCancelJobProcedure, &j.CancelJobRequest{Id: "one"}, &j.CancelJobResponse{Job: &j.Job{Id: "one", State: j.JobState_JOB_STATE_CANCELING}}, "Cancel requested", "canceling")
	clitest.RPC(t, Register, "rate one --score 4 --note good", api.JobsServiceRateJobProcedure, &j.RateJobRequest{JobId: "one", Score: 4, Actor: "fixture", Note: "good"}, &j.RateJobResponse{Rating: rating}, "Rated job one", "fixture", "good")
	clitest.RPC(t, Register, "unrate one", api.JobsServiceClearJobRatingProcedure, &j.ClearJobRatingRequest{JobId: "one"}, &j.ClearJobRatingResponse{}, "Removed the rating")
	clitest.RPC(t, Register, "ratings --limit 4 --model sky --operation crop", api.JobsServiceListJobRatingsProcedure, &j.ListJobRatingsRequest{ModelId: "sky", Operation: "crop", Limit: 4}, &j.ListJobRatingsResponse{Ratings: []*j.JobRating{rating}}, "1 rating", "4 of 5")
	for _, arg := range []string{"list --limit -1", "ratings --limit bad", "rate one --score 6", "rate one --score bad", "download one --index -1", "download one"} {
		clitest.Check(t, Register, http.NotFoundHandler(), arg, "--")
	}
}
func TestJobProgressStream(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(api.JobsServiceWatchJobProcedure, connect.NewServerStreamHandler(api.JobsServiceWatchJobProcedure, func(_ context.Context, r *connect.Request[j.WatchJobRequest], stream *connect.ServerStream[j.ProgressEvent]) error {
		if r.Msg.Id != "one" {
			t.Error(r.Msg)
		}
		if err := stream.Send(&j.ProgressEvent{JobId: "one", State: j.JobState_JOB_STATE_ADMITTING, Progress: 8}); err != nil {
			return err
		}
		return stream.Send(&j.ProgressEvent{JobId: "one", State: j.JobState_JOB_STATE_SUCCEEDED, Progress: 100, Message: "done"})
	}))
	clitest.Check(t, Register, mux, "watch one", "", "admitting 8%", "succeeded 100% done")
	out := clitest.Check(t, Register, mux, "watch one --json", "")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected one complete JSON record per update, got %q", out)
	}
	for i, state := range []string{"JOB_STATE_ADMITTING", "JOB_STATE_SUCCEEDED"} {
		var event map[string]any
		if err := json.Unmarshal([]byte(lines[i]), &event); err != nil || event["job_id"] != "one" || event["state"] != state {
			t.Fatalf("watch record %d: %q, err=%v", i, lines[i], err)
		}
	}
}
func TestJobDownloadResolvesManagedRefs(t *testing.T) {
	for _, tc := range []struct {
		index, ref, wantErr string
		refs                []string
	}{
		{"0", "old", "", nil}, {"1", "second", "", []string{"first", "second"}}, {"3", "", "out of range", []string{"first"}}, {"0", "missing", "download result failed", []string{"missing"}},
	} {
		t.Run(tc.index+tc.ref, func(t *testing.T) {
			mux := http.NewServeMux()
			clitest.Unary(t, mux, api.JobsServiceGetJobProcedure, &j.GetJobRequest{Id: "one"}, &j.GetJobResponse{Job: &j.Job{Id: "one", ResultRef: "old", ResultRefs: tc.refs}})
			mux.HandleFunc("GET /api/v1/blobs/{ref}", func(w http.ResponseWriter, r *http.Request) {
				if r.PathValue("ref") == "missing" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprint(w, r.PathValue("ref"))
			})
			path := filepath.Join(t.TempDir(), "result")
			clitest.Check(t, Register, mux, "download one --out "+path+" --index "+tc.index, tc.wantErr)
			data, err := os.ReadFile(path)
			if tc.wantErr == "" && (err != nil || string(data) != tc.ref) {
				t.Errorf("download %q, %v", data, err)
			}
			if tc.wantErr != "" && !os.IsNotExist(err) {
				t.Errorf("unexpected download on error: %s", data)
			}
		})
	}
}
