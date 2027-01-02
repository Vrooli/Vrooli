package jobs

import (
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	internaljobs "image-tools/internal/jobs"

	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	jobsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
)

// fakeManager is a hand-rolled JobManager for unary error-path coverage.
type fakeManager struct {
	job        internaljobs.Job
	getErr     error
	controlErr error
	waitErr    error
	list       []internaljobs.Job
	cancelErr  error
	canceled   string
}

func (f *fakeManager) Get(context.Context, string) (internaljobs.Job, error) {
	return f.job, f.getErr
}

func (f *fakeManager) Wait(context.Context, string) (internaljobs.Job, error) {
	return f.job, f.waitErr
}

func (f *fakeManager) ActivityPage(ctx context.Context, n int, cursor string) ([]internaljobs.Job, string, error) {
	return f.ListPage(ctx, n, cursor)
}

func (f *fakeManager) CanPause(context.Context, string) (bool, error) { return false, f.controlErr }

func (f *fakeManager) ListPage(_ context.Context, _ int, _ string) ([]internaljobs.Job, string, error) {
	return f.list, "next-page", nil
}

func (f *fakeManager) Cancel(_ context.Context, id string) error {
	f.canceled = id
	return f.cancelErr
}

func (f *fakeManager) Subscribe(context.Context, string) (<-chan internaljobs.ProgressEvent, func(), error) {
	ch := make(chan internaljobs.ProgressEvent)
	close(ch)
	return ch, func() {}, nil
}

func newHandler(m JobManager) *connectHandler {
	return NewConnectHandler(Deps{Manager: m, Logger: log.New(testWriter{}, "", 0)})
}

type testWriter struct{}

func (testWriter) Write(p []byte) (int, error) { return len(p), nil }

func TestGetJobOK(t *testing.T) {
	h := newHandler(&fakeManager{job: internaljobs.Job{ID: "j1", Operation: "resize", Lane: internaljobs.LaneCPU, State: internaljobs.StateSucceeded, Progress: 100}})
	resp, err := h.GetJob(context.Background(), connect.NewRequest(&jobsv1.GetJobRequest{Id: "j1"}))
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.Msg.Job.Id != "j1" || resp.Msg.Job.State != jobsv1.JobState_JOB_STATE_SUCCEEDED {
		t.Fatalf("unexpected job: %+v", resp.Msg.Job)
	}
	if resp.Msg.Job.Lane != jobsv1.JobLane_JOB_LANE_CPU {
		t.Fatalf("lane = %v, want CPU", resp.Msg.Job.Lane)
	}
	if resp.Msg.Job.SchedulingQueue != jobsv1.JobQueue_JOB_QUEUE_CAPACITY {
		t.Fatalf("scheduling_queue = %v, want CAPACITY", resp.Msg.Job.SchedulingQueue)
	}
}

func TestGetFailedJobExposesPartialGatewayEvidenceWithoutResultRefs(t *testing.T) {
	evidence := `{"schema_version":1,"complete":false,"requested_variations":1,"variations":[{"index":0,"outcome":"failed","gateway_execution_id":"gw-1","gateway_status":"FAILED","cost_state":"known","cost_usd":0}]}`
	h := newHandler(&fakeManager{job: internaljobs.Job{
		ID: "j-failed", Operation: "text_to_image", Lane: internaljobs.LaneNetwork, State: internaljobs.StateFailed,
		Meta: map[string]string{internaljobs.MetaGatewayExecutionEvidence: evidence},
	}})
	resp, err := h.GetJob(context.Background(), connect.NewRequest(&jobsv1.GetJobRequest{Id: "j-failed"}))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Msg.Job.State != jobsv1.JobState_JOB_STATE_FAILED || resp.Msg.Job.ResultRef != "" || len(resp.Msg.Job.ResultRefs) != 0 {
		t.Fatalf("failed job wire result = %+v", resp.Msg.Job)
	}
	if resp.Msg.Job.ResultMeta[internaljobs.MetaGatewayExecutionEvidence] != evidence {
		t.Fatalf("failed job result metadata = %#v", resp.Msg.Job.ResultMeta)
	}
}

func TestGetJobNotFound(t *testing.T) {
	h := newHandler(&fakeManager{getErr: internaljobs.ErrNotFound})
	_, err := h.GetJob(context.Background(), connect.NewRequest(&jobsv1.GetJobRequest{Id: "x"}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("code = %v, want NotFound", connect.CodeOf(err))
	}
}

func TestWaitJobClientCancelMapsToCanceled(t *testing.T) {
	h := newHandler(&fakeManager{waitErr: context.Canceled})
	_, err := h.WaitJob(context.Background(), connect.NewRequest(&jobsv1.WaitJobRequest{Id: "x"}))
	if connect.CodeOf(err) != connect.CodeCanceled {
		t.Fatalf("code = %v, want Canceled", connect.CodeOf(err))
	}
}

func TestListJobs(t *testing.T) {
	h := newHandler(&fakeManager{list: []internaljobs.Job{{ID: "a"}, {ID: "b"}}})
	resp, err := h.ListJobs(context.Background(), connect.NewRequest(&jobsv1.ListJobsRequest{Limit: 10}))
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(resp.Msg.Jobs) != 2 {
		t.Fatalf("got %d jobs, want 2", len(resp.Msg.Jobs))
	}
	if resp.Msg.NextCursor != "next-page" {
		t.Fatalf("next_cursor = %q, want cursor passthrough", resp.Msg.NextCursor)
	}
}

func TestCancelJobInvokesManagerAndReturnsRecord(t *testing.T) {
	fm := &fakeManager{job: internaljobs.Job{ID: "j9", State: internaljobs.StateCanceled}}
	h := newHandler(fm)
	resp, err := h.CancelJob(context.Background(), connect.NewRequest(&jobsv1.CancelJobRequest{Id: "j9"}))
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if fm.canceled != "j9" {
		t.Fatalf("manager.Cancel not called with id, got %q", fm.canceled)
	}
	if resp.Msg.Job.State != jobsv1.JobState_JOB_STATE_CANCELED {
		t.Fatalf("state = %v, want CANCELED", resp.Msg.Job.State)
	}
}

func TestCancelJobNotFound(t *testing.T) {
	h := newHandler(&fakeManager{cancelErr: internaljobs.ErrNotFound})
	_, err := h.CancelJob(context.Background(), connect.NewRequest(&jobsv1.CancelJobRequest{Id: "x"}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("code = %v, want NotFound", connect.CodeOf(err))
	}
}

func TestTimeToProtoZeroIsNil(t *testing.T) {
	var zero time.Time
	if got := timeToProto(&zero); got != nil {
		t.Fatalf("zero time should map to nil, got %v", got)
	}
	if got := timeToProto(nil); got != nil {
		t.Fatalf("nil time should map to nil")
	}
	now := time.Unix(1700000000, 0)
	if got := timeToProto(&now); got == nil {
		t.Fatal("non-zero time should map to a timestamp")
	}
}

func TestStateAndLaneMapping(t *testing.T) {
	if stateToProto(internaljobs.StateFailed) != jobsv1.JobState_JOB_STATE_FAILED {
		t.Fatal("failed state mapping")
	}
	if stateToProto(internaljobs.State("bogus")) != jobsv1.JobState_JOB_STATE_UNSPECIFIED {
		t.Fatal("unknown state should map to unspecified")
	}
	if laneToProto(internaljobs.LaneGPU) != jobsv1.JobLane_JOB_LANE_GPU {
		t.Fatal("gpu lane mapping")
	}
	if queueToProto(internaljobs.LaneGPU) != jobsv1.JobQueue_JOB_QUEUE_CAPACITY {
		t.Fatal("local queue mapping")
	}
	if queueToProto(internaljobs.LaneCPU) != jobsv1.JobQueue_JOB_QUEUE_CAPACITY {
		t.Fatal("cpu queue mapping")
	}
	if queueToProto(internaljobs.LaneNetwork) != jobsv1.JobQueue_JOB_QUEUE_NETWORK_POOL {
		t.Fatal("network queue mapping")
	}
}

// ensure the WatchJob subscriber-closed path returns cleanly (no panic) using
// the fake's pre-closed channel via a direct progress conversion.
func TestProgressToProto(t *testing.T) {
	ev := internaljobs.ProgressEvent{JobID: "j1", State: internaljobs.StateRunning, Progress: 42, Message: "halfway", At: time.Unix(1700000000, 0)}
	p := progressToProto(ev)
	if p.JobId != "j1" || p.Progress != 42 || p.State != jobsv1.JobState_JOB_STATE_RUNNING {
		t.Fatalf("unexpected progress proto: %+v", p)
	}
}

// slowManager blocks for a fixed delay before returning a terminal job.
type slowManager struct {
	fakeManager
	delay time.Duration
}

func (s *slowManager) Wait(ctx context.Context, id string) (internaljobs.Job, error) {
	select {
	case <-time.After(s.delay):
		return internaljobs.Job{ID: id, Operation: "text_to_image", Lane: internaljobs.LaneGPU, State: internaljobs.StateSucceeded, Progress: 100}, nil
	case <-ctx.Done():
		return internaljobs.Job{}, ctx.Err()
	}
}

// TestWaitJobSurvivesShortServerWriteTimeout is the F3 regression: a wait that
// outlives the server's write timeout must still return. The wrapper clears the
// deadline for exactly the two long-lived procedure paths.
func TestWaitJobSurvivesShortServerWriteTimeout(t *testing.T) {
	mgr := &slowManager{delay: 2500 * time.Millisecond}
	_, h := jobsconnect.NewJobsServiceHandler(NewConnectHandler(Deps{Manager: mgr, Logger: log.New(testWriter{}, "", 0)}))

	srv := httptest.NewUnstartedServer(waitDeadlineClearer{next: h})
	srv.Config.WriteTimeout = 1 * time.Second
	srv.Start()
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := jobsconnect.NewJobsServiceClient(http.DefaultClient, srv.URL)
	resp, err := client.WaitJob(ctx, connect.NewRequest(&jobsv1.WaitJobRequest{Id: "j1"}))
	if err != nil {
		t.Fatalf("WaitJob after 2.5s with a 1s server write timeout: %v", err)
	}
	if resp.Msg.GetJob().GetId() != "j1" {
		t.Fatalf("job id = %q, want j1", resp.Msg.GetJob().GetId())
	}
}

func TestWaitJobWithoutDeadlineClearFails(t *testing.T) {
	mgr := &slowManager{delay: 2500 * time.Millisecond}
	_, h := jobsconnect.NewJobsServiceHandler(NewConnectHandler(Deps{Manager: mgr, Logger: log.New(testWriter{}, "", 0)}))
	srv := httptest.NewUnstartedServer(h)
	srv.Config.WriteTimeout = 1 * time.Second
	srv.Start()
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := jobsconnect.NewJobsServiceClient(http.DefaultClient, srv.URL)
	if _, err := client.WaitJob(ctx, connect.NewRequest(&jobsv1.WaitJobRequest{Id: "j1"})); err == nil {
		t.Fatal("expected the bare handler to fail when the write deadline is not cleared")
	}
}

func TestDownloadNamesAndPauseReachActivity(t *testing.T) {
	job := domainToProto(internaljobs.Job{
		Operation: "adapter_install", State: internaljobs.StateQueued,
		Meta:    map[string]string{"start_after": "paused"},
		Payload: []byte(`{"adapter_id":"ink"}`),
	})
	if job.ResultMeta["start_after"] != "paused" || len(job.GetRequest().GetAdapters()) != 1 || job.Request.Adapters[0] != "ink" {
		t.Fatalf("incomplete activity: %+v", job)
	}
}

func TestSetupAssetEcho(t *testing.T) {
	for _, c := range []struct{ payload, model, tool string }{
		{`{"model_ids":["short"]}`, "short", ""},
		{`{"model_ids":["first","second"]}`, "", ""},
		{`{"tool":"renderer"}`, "", "renderer"},
	} {
		r := payloadToRequest([]byte(c.payload))
		if r.GetModelId() != c.model || r.GetBackend() != c.tool {
			t.Fatalf("got %+v for %s", r, c.payload)
		}
	}
}

func TestFailedOutcomeWriteDoesNotKeepShowingStaleProgress(t *testing.T) {
	h := newHandler(&fakeManager{getErr: internaljobs.ErrOutcomeUnavailable, controlErr: internaljobs.ErrOutcomeUnavailable, list: []internaljobs.Job{
		{ID: "unconfirmed", State: internaljobs.StateRunning, Progress: 97, Message: "working"},
		{ID: "saved", State: internaljobs.StateSucceeded},
	}})
	page, err := h.ListJobs(t.Context(), connect.NewRequest(&jobsv1.ListJobsRequest{Activity: true}))
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Msg.Jobs) != 2 || page.Msg.Jobs[1].State != jobsv1.JobState_JOB_STATE_SUCCEEDED {
		t.Fatalf("independent history hidden: %v", page.Msg)
	}
	j := page.Msg.Jobs[0]
	if j.State != jobsv1.JobState_JOB_STATE_UNSPECIFIED || j.GetCanPause() || j.ResultMeta["outcome_unavailable"] != "true" || j.Message != "" || j.Progress != 0 {
		t.Fatalf("showing stale progress: %v", j)
	}
	if _, err := h.GetJob(t.Context(), connect.NewRequest(&jobsv1.GetJobRequest{Id: j.Id})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("GetJob error %v", err)
	}
}
