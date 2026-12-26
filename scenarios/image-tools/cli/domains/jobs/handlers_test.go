package jobs

import (
	"context"

	"connectrpc.com/connect"
	jobsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
	"testing"

	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
)

func TestJobQueueLabel(t *testing.T) {
	tests := []struct {
		name       string
		queue      jobsv1.JobQueue
		legacyLane jobsv1.JobLane
		want       string
	}{
		{name: "local serialized queue", queue: jobsv1.JobQueue_JOB_QUEUE_LOCAL_SERIAL, legacyLane: jobsv1.JobLane_JOB_LANE_GPU, want: "local-serial"},
		{name: "legacy gpu value means local serialized queue", legacyLane: jobsv1.JobLane_JOB_LANE_GPU, want: "local-serial"},
		{name: "cpu worker pool", queue: jobsv1.JobQueue_JOB_QUEUE_CPU_POOL, legacyLane: jobsv1.JobLane_JOB_LANE_CPU, want: "cpu-pool"},
		{name: "network worker pool", queue: jobsv1.JobQueue_JOB_QUEUE_NETWORK_POOL, legacyLane: jobsv1.JobLane_JOB_LANE_NETWORK, want: "network-pool"},
		{name: "unknown", want: "unspecified"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := jobQueueLabel(tt.queue, tt.legacyLane); got != tt.want {
				t.Fatalf("jobQueueLabel(%v, %v) = %q, want %q", tt.queue, tt.legacyLane, got, tt.want)
			}
		})
	}
}

type collectingClient struct {
	jobsconnect.JobsServiceClient
	requests []*jobsv1.ListJobsRequest
}

func (c *collectingClient) ListJobs(_ context.Context, req *connect.Request[jobsv1.ListJobsRequest]) (*connect.Response[jobsv1.ListJobsResponse], error) {
	c.requests = append(c.requests, req.Msg)
	out := &jobsv1.ListJobsResponse{Jobs: []*jobsv1.Job{{Id: "newer"}}, NextCursor: "next"}
	if req.Msg.Cursor == "next" {
		out.Jobs = []*jobsv1.Job{{Id: "older"}}
		out.NextCursor = ""
	}
	return connect.NewResponse(out), nil
}

func TestJobsListFollowsCursorsToRequestedLimit(t *testing.T) {
	for _, tc := range []struct {
		limit int32
		count int
	}{{0, 1}, {1, 1}, {2, 2}, {1000000, 2}} {
		client := &collectingClient{}
		h := &handlers{client: client}
		response, err := h.listJobs(t.Context(), tc.limit)
		if err != nil || len(response.Jobs) != tc.count || len(client.requests) != tc.count {
			t.Fatalf("limit %d: %+v %v (%d requests)", tc.limit, response, err, len(client.requests))
		}
		if tc.count == 2 && (client.requests[1].Limit != tc.limit-1 || response.Jobs[1].Id != "older" || response.NextCursor != "") {
			t.Errorf("lost older job or ignored remaining limit: %+v %+v", response, client.requests)
		}
	}
}
