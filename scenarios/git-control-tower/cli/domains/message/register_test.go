package message

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"git-control-tower/cli/internal/callerheader"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
	"github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory/advisory_v1connect"
)

type recordingOwner struct {
	advisory_v1connect.UnimplementedAdvisoryServiceHandler
	calls       []string
	start       *v1.StartStagedMessageRequest
	retry       *v1.RetryStagedMessageRequest
	worktree    *v1.StartWorktreeStagedMessageRequest
	job         *v1.StagedMessageJobRequest
	evidence    *v1.ReadStagedMessageEvidenceRequest
	metrics     bool
	timeline    *v1.GetWorktreeSelectionTimelineRequest
	caller      string
	evidenceErr error
}

func (o *recordingOwner) CollectStagedMessage(_ context.Context, r *connect.Request[v1.CollectStagedMessageRequest]) (*connect.Response[v1.StagedMessageCollection], error) {
	o.calls = append(o.calls, "collect")
	o.caller = r.Header().Get("X-Vrooli-Caller")
	return connect.NewResponse(&v1.StagedMessageCollection{Id: "collection-1", Status: "no_suggestions", Snapshot: &v1.StagedMessageSnapshot{Digest: "snapshot-1", RepositoryId: r.Msg.GetRepositoryId()}}), nil
}
func (o *recordingOwner) GetStagedMessageMetrics(context.Context, *connect.Request[v1.GetStagedMessageMetricsRequest]) (*connect.Response[v1.StagedMessageMetrics], error) {
	o.calls = append(o.calls, "metrics")
	o.metrics = true
	return connect.NewResponse(&v1.StagedMessageMetrics{ObservedAt: "2026-11-21T00:00:00Z", Jobs: 7, FailedJobs: 2, FailuresByCode: map[string]int64{"provider_precondition_failed": 2}}), nil
}
func (o *recordingOwner) GetWorktreeSelectionTimeline(_ context.Context, r *connect.Request[v1.GetWorktreeSelectionTimelineRequest]) (*connect.Response[v1.WorktreeSelectionTimeline], error) {
	o.calls = append(o.calls, "timeline")
	o.timeline = r.Msg
	return connect.NewResponse(&v1.WorktreeSelectionTimeline{
		SelectionId: r.Msg.GetSelectionId(), EntryId: "entry-1", QueueAcceptedAt: "2026-12-09T06:00:00Z",
	}), nil
}
func (o *recordingOwner) CheckStagedMessage(_ context.Context, r *connect.Request[v1.CheckStagedMessageRequest]) (*connect.Response[v1.CheckStagedMessageResponse], error) {
	o.calls = append(o.calls, "check")
	return connect.NewResponse(&v1.CheckStagedMessageResponse{Applicable: r.Msg.GetSnapshotDigest() == "snapshot-1", CurrentSnapshotDigest: "snapshot-1"}), nil
}
func (o *recordingOwner) StartStagedMessage(_ context.Context, r *connect.Request[v1.StartStagedMessageRequest]) (*connect.Response[v1.StagedMessageJob], error) {
	o.calls = append(o.calls, "start")
	o.start = r.Msg
	return connect.NewResponse(&v1.StagedMessageJob{Id: "job-1", Status: "queued", SnapshotDigest: r.Msg.GetSnapshotDigest()}), nil
}
func (o *recordingOwner) RetryStagedMessage(_ context.Context, r *connect.Request[v1.RetryStagedMessageRequest]) (*connect.Response[v1.StagedMessageJob], error) {
	o.calls = append(o.calls, "retry")
	o.retry = r.Msg
	return connect.NewResponse(&v1.StagedMessageJob{Id: "retried-job", Status: "queued", SnapshotDigest: r.Msg.GetSnapshotDigest()}), nil
}
func (o *recordingOwner) StartWorktreeStagedMessage(_ context.Context, r *connect.Request[v1.StartWorktreeStagedMessageRequest]) (*connect.Response[v1.StagedMessageJob], error) {
	o.calls = append(o.calls, "start-worktree")
	o.worktree = r.Msg
	return connect.NewResponse(&v1.StagedMessageJob{Id: "worktree-job-1", Status: "queued", SnapshotDigest: "worktree-snapshot"}), nil
}
func (o *recordingOwner) GetStagedMessageJob(_ context.Context, r *connect.Request[v1.StagedMessageJobRequest]) (*connect.Response[v1.StagedMessageJob], error) {
	o.calls = append(o.calls, "status")
	o.job = r.Msg
	return connect.NewResponse(&v1.StagedMessageJob{Id: "job-1", Status: "running"}), nil
}
func (o *recordingOwner) WaitStagedMessageJob(_ context.Context, r *connect.Request[v1.StagedMessageJobRequest]) (*connect.Response[v1.StagedMessageJob], error) {
	o.calls = append(o.calls, "wait")
	o.job = r.Msg
	return connect.NewResponse(&v1.StagedMessageJob{Id: "job-1", Status: "running"}), nil
}
func (o *recordingOwner) CancelStagedMessageJob(_ context.Context, r *connect.Request[v1.StagedMessageJobRequest]) (*connect.Response[v1.StagedMessageJob], error) {
	o.calls = append(o.calls, "cancel")
	o.job = r.Msg
	return connect.NewResponse(&v1.StagedMessageJob{Id: "job-1", Status: "cancelling", CancelRequested: true}), nil
}

func (o *recordingOwner) ReadStagedMessageEvidence(_ context.Context, r *connect.Request[v1.ReadStagedMessageEvidenceRequest]) (*connect.Response[v1.ReadStagedMessageEvidenceResponse], error) {
	o.calls = append(o.calls, "evidence")
	o.evidence = r.Msg
	o.caller = r.Header().Get("X-Vrooli-Caller")
	if o.evidenceErr != nil {
		return nil, o.evidenceErr
	}
	return connect.NewResponse(&v1.ReadStagedMessageEvidenceResponse{SnapshotDigest: r.Msg.GetSnapshotDigest(), NextCursor: 128, TotalFiles: 285, Receipt: "page-receipt", Files: []*v1.StagedMessageEvidenceFile{{FileId: 65, Path: "source.go", Patch: "@@ -1 +1 @@\n-old\n+staged\n", CompletePatch: true}}}), nil
}

func TestMetricsReportShowsTerminalDurationSampleCoverageAndWithheldQuantiles(t *testing.T) {
	p50 := int64(125)
	report := metricsReport(nil, &v1.StagedMessageMetrics{
		TerminalJobs: 40, TerminalDurationCount: 40, TerminalDurationMillisTotal: 8_000,
		TerminalDurationSampleCount: 20, TerminalDurationUnknownCount: 2,
		TerminalDurationSamplesCapped: true, TerminalDurationP50Millis: &p50,
	})
	joined := strings.Join(report.Status, "\n")
	for _, want := range []string{"20 samples", "unknown 2", "capped true", "p50 125 ms", "p95 unavailable", "p99 unavailable"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("metrics report omitted %q: %s", want, joined)
		}
	}
}

func TestMetricsReportShowsQueueWaitSamplesAndWithheldQuantiles(t *testing.T) {
	activeP50 := int64(900)
	stageP50 := int64(1_200)
	jobP50 := int64(1_800)
	report := metricsReport(nil, &v1.StagedMessageMetrics{
		ActiveQueueAgeCount: 4, ActiveQueueAgeUnknownCount: 1, ActiveQueueAgeP50Millis: &activeP50,
		QueueToStageCount: 3, QueueToStageUnknownCount: 2, QueueToStageSamplesCapped: true, QueueToStageP50Millis: &stageP50,
		QueueToAttachedJobCount: 2, QueueToAttachedJobUnknownCount: 5, QueueToAttachedJobP50Millis: &jobP50,
		ProviderStartCallSampleCount: 1, ProviderStartCallUnknownCount: 2, ProviderStartCallPendingCount: 3,
		ProviderStartCallSamplesCapped: true, ProviderStartCallP50Millis: &stageP50,
	})
	joined := strings.Join(report.Status, "\n")
	for _, want := range []string{
		"Active queue age: 4 samples (unknown 1), p50 900 ms, p95 unavailable, p99 unavailable",
		"Queue capture to first stage: 3 samples (unknown 2, capped true), p50 1200 ms, p95 unavailable, p99 unavailable",
		"Queue capture to suggestion job: 2 samples (unknown 5, capped false), p50 1800 ms, p95 unavailable, p99 unavailable",
		"Agent Manager Start call: 1 samples (unknown 2, pending 3, capped true), p50 1200 ms, p95 unavailable, p99 unavailable",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("metrics report omitted %q: %s", want, joined)
		}
	}
}

func TestMetricsReportDistinguishesActualRetriesDuplicatesAndUnknownLineage(t *testing.T) {
	retryRate, ambiguousRate := 0.25, 0.05
	report := metricsReport(nil, &v1.StagedMessageMetrics{
		Jobs: 20, RetryAttempts: 3, RetryEligibleJobs: 8, RetriedEligibleJobs: 2, RetryRate: &retryRate,
		RetryLineageKnownJobs: 18, RetryLineageUnknownJobs: 2,
		AmbiguousOutcomeJobs: 1, AmbiguousOutcomeRate: &ambiguousRate, JobsWithDuplicateRetries: 4,
	})
	joined := strings.Join(report.Status, "\n")
	for _, want := range []string{
		"Actual retries: 3 attempts; 2 of 8 retry-eligible jobs retried (25.00%); lineage known for 18 jobs (2 unknown)",
		"ambiguous owner outcomes: 1 of 20 jobs (5.00%); jobs with duplicate retries: 4",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("metrics report omitted %q: %s", want, joined)
		}
	}
}

func fixture(t *testing.T) (*recordingOwner, cliapp.SubcommandGroup) {
	t.Helper()
	owner := &recordingOwner{}
	path, handler := advisory_v1connect.NewAdvisoryServiceHandler(owner)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	before := clientFactory
	t.Cleanup(func() { clientFactory = before })
	clientFactory = func(*cliapp.ScenarioApp) advisory_v1connect.AdvisoryServiceClient {
		return advisory_v1connect.NewAdvisoryServiceClient(server.Client(), server.URL, connect.WithInterceptors(callerheader.New()))
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(nil, raw)
	if err != nil {
		t.Fatal(err)
	}
	return owner, group
}
func invoke(group cliapp.SubcommandGroup, name string, args ...string) (string, error) {
	for _, command := range group.Subcommands {
		if command.Name == name {
			out := &bytes.Buffer{}
			ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, args, nil, out, out)
			if err != nil {
				return out.String(), err
			}
			err = command.RunCtx(ctx)
			return out.String(), err
		}
	}
	panic("unknown test command")
}

func TestMessageCollectCheckNeverStartAndUseTypedCallerTransport(t *testing.T) {
	owner, group := fixture(t)
	out, err := invoke(group, "collect", "--repo-id", "42", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var collection v1.StagedMessageCollection
	if err = json.Unmarshal([]byte(out), &collection); err != nil {
		t.Fatal(err)
	}
	if collection.GetId() != "collection-1" || collection.GetSnapshot().GetRepositoryId() != "42" || owner.caller == "" {
		t.Fatalf("typed collection or caller metadata lost: %s", out)
	}
	if _, err := invoke(group, "check", "--snapshot", "snapshot-1", "--json"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(owner.calls, ",") != "collect,check" {
		t.Fatalf("read steps started agent: %v", owner.calls)
	}
}

func TestMessageStartRequiresExplicitImmutableInputAndRequestKey(t *testing.T) {
	owner, group := fixture(t)
	for _, args := range [][]string{{}, {"--collection", "c", "--snapshot", "s"}, {"--collection", "c", "--snapshot", "s", "--request-key", " "}, {"--collection", "c", "--snapshot", "s", "--request-key", "k", "--context-id", "a", "--context-id", "a"}} {
		if _, err := invoke(group, "start", args...); err == nil {
			t.Fatalf("invalid admission accepted: %v", args)
		}
	}
	if len(owner.calls) != 0 {
		t.Fatal("invalid arguments reached owner")
	}
	out, err := invoke(group, "start", "--collection", "collection-1", "--snapshot", "snapshot-1", "--request-key", "stable-1", "--context-id", "ctx-1", "--context-id", "ctx-2", "--note", "why\nchange", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if owner.start.GetRequestKey() != "stable-1" || len(owner.start.GetSelectedContextIds()) != 2 || owner.start.GetOperatorNote() != "why\nchange" || !strings.Contains(out, "queued") {
		t.Fatalf("explicit input lost: %+v %s", owner.start, out)
	}
}

func TestMessageRetryUsesSavedImmutableJobAndExplicitMode(t *testing.T) {
	owner, group := fixture(t)
	if _, err := invoke(group, "retry", "failed-job", "--snapshot", "snapshot-1", "--request-key", "retry-1", "--mode", "deep", "--json"); err != nil {
		t.Fatal(err)
	}
	if owner.retry == nil || owner.retry.GetJobId() != "failed-job" || owner.retry.GetSnapshotDigest() != "snapshot-1" || owner.retry.GetRequestKey() != "retry-1" || owner.retry.GetMode() != v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP {
		t.Fatalf("retry request lost saved subject or explicit intent: %+v", owner.retry)
	}
}

func TestWorktreeSuggestionRequiresPathsAndStartsSelectedMode(t *testing.T) {
	owner, group := fixture(t)
	for _, args := range [][]string{{}, {"--request-key", "key"}, {"--path", "a.go"}, {"--path", "a.go", "--request-key", "key", "--mode", "exhaustive"}} {
		if _, err := invoke(group, "start-worktree", args...); err == nil {
			t.Fatalf("invalid worktree admission accepted: %v", args)
		}
	}
	if len(owner.calls) != 0 {
		t.Fatalf("invalid admission reached owner: %v", owner.calls)
	}
	if _, err := invoke(group, "start-worktree", "--repo-id", "42", "--path", "a.go", "--path", "b.go", "--request-key", "queue-1", "--mode", "deep", "--note", "follow-up", "--json"); err != nil {
		t.Fatal(err)
	}
	if owner.worktree.GetRepositoryId() != "42" || strings.Join(owner.worktree.GetPaths(), ",") != "a.go,b.go" || owner.worktree.GetRequestKey() != "queue-1" || owner.worktree.GetMode() != v1.StagedMessageMode_STAGED_MESSAGE_MODE_DEEP || owner.worktree.GetOperatorNote() != "follow-up" {
		t.Fatalf("worktree job input was not preserved: %+v", owner.worktree)
	}
}

func TestMessageReconnectWaitAndCancelNeverRestartOrPoll(t *testing.T) {
	owner, group := fixture(t)
	if _, err := invoke(group, "status", "--request-key", "stable-1", "--json"); err != nil {
		t.Fatal(err)
	}
	if owner.job.GetRequestKey() != "stable-1" || owner.job.GetJobId() != "" {
		t.Fatal("reconnect key lost")
	}
	if _, err := invoke(group, "wait", "job-1", "--timeout", "55", "--json"); err != nil {
		t.Fatal(err)
	}
	if owner.job.GetTimeoutSeconds() != 55 {
		t.Fatal("wait deadline lost")
	}
	out, err := invoke(group, "cancel", "job-1", "--json")
	if err != nil || !strings.Contains(out, "cancelling") {
		t.Fatalf("cancel falsely terminal: %s %v", out, err)
	}
	if strings.Join(owner.calls, ",") != "status,wait,cancel" {
		t.Fatalf("command repeated/started owner calls: %v", owner.calls)
	}
	for _, args := range [][]string{{"job-1", "--timeout", "0"}, {"job-1", "--timeout", "56"}, {"job-1", "--timeout", "not-a-number"}} {
		if _, err := invoke(group, "wait", args...); err == nil {
			t.Fatalf("invalid wait accepted: %v", args)
		}
	}
	if _, err := invoke(group, "status"); err == nil {
		t.Fatal("missing job identity accepted")
	}
	if len(owner.calls) != 3 {
		t.Fatal("invalid lifecycle arguments reached owner")
	}
}

func TestMessageContinuationPreservesParentAndUsesExplicitNewKey(t *testing.T) {
	owner, group := fixture(t)
	_, err := invoke(group, "start", "--repo-id", "42", "--continue-from", "partial-job", "--snapshot", "snapshot-1", "--request-key", "investigate-1", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if owner.start.GetContinuationOfJobId() != "partial-job" || owner.start.GetRequestKey() != "investigate-1" || owner.start.GetSnapshotDigest() != "snapshot-1" || owner.start.GetRepositoryId() != "42" || owner.start.GetCollectionId() != "" {
		t.Fatalf("continuation identity lost: %v", owner.start)
	}
	for _, args := range [][]string{
		{"--continue-from", "partial-job", "--snapshot", "snapshot-1"},
		{"--continue-from", "partial-job", "--snapshot", "snapshot-1", "--request-key", "new", "--collection", "different"},
		{"--continue-from", "partial-job", "--snapshot", "snapshot-1", "--request-key", "new", "--note", "changed intent"},
		{"--continue-from", "partial-job", "--snapshot", "snapshot-1", "--request-key", "new", "--context-id", "different"},
	} {
		if _, err := invoke(group, "start", args...); err == nil {
			t.Fatalf("ambiguous continuation accepted: %v", args)
		}
	}
	if strings.Join(owner.calls, ",") != "start" {
		t.Fatalf("invalid continuation reached owner: %v", owner.calls)
	}
}

func TestMessageEvidenceReturnsOneTypedPageWithoutStartingOrFollowing(t *testing.T) {
	owner, group := fixture(t)
	out, err := invoke(group, "evidence", "investigation-job", "--repo-id", "42", "--snapshot", "snapshot-1", "--cursor", "64", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var page v1.ReadStagedMessageEvidenceResponse
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		t.Fatal(err)
	}
	if page.GetSnapshotDigest() != "snapshot-1" || page.GetNextCursor() != 128 || page.GetTotalFiles() != 285 || page.GetComplete() || page.GetReceipt() != "page-receipt" || len(page.GetFiles()) != 1 || !page.GetFiles()[0].GetCompletePatch() || page.GetFiles()[0].GetFileId() != 65 {
		t.Fatalf("page identity or coverage lost: %s", out)
	}
	if owner.evidence.GetJobId() != "investigation-job" || owner.evidence.GetRepositoryId() != "42" || owner.evidence.GetCursor() != 64 || owner.evidence.GetMaxBytes() != 24576 || owner.caller == "" || strings.Join(owner.calls, ",") != "evidence" {
		t.Fatalf("page read changed identity, lost caller or followed cursor: %v %v", owner.evidence, owner.calls)
	}
	for _, args := range [][]string{
		{"investigation-job"},
		{"--snapshot", "snapshot-1"},
		{"investigation-job", "--snapshot", "snapshot-1", "--cursor", "-1"},
		{"investigation-job", "--snapshot", "snapshot-1", "--cursor", "32769"},
		{"investigation-job", "--snapshot", "snapshot-1", "--max-bytes", "0"},
		{"investigation-job", "--snapshot", "snapshot-1", "--max-bytes", "49153"},
	} {
		if _, err := invoke(group, "evidence", args...); err == nil {
			t.Fatalf("invalid evidence read accepted: %v", args)
		}
	}
	if strings.Join(owner.calls, ",") != "evidence" {
		t.Fatalf("invalid evidence read reached owner: %v", owner.calls)
	}
}

func TestMessageEvidencePermissionFailureExplainsRequiredCaller(t *testing.T) {
	owner, group := fixture(t)
	owner.evidenceErr = connect.NewError(connect.CodePermissionDenied, errors.New("evidence requires a verified workflow-bound child identity"))
	_, err := invoke(group, "evidence", "job-1", "--snapshot", "snapshot-1")
	if err == nil || !strings.Contains(err.Error(), "verified workflow-bound child with git-control-tower:read") || !strings.Contains(err.Error(), "ask its owner to read it") {
		t.Fatalf("permission failure did not explain the authorized route: %v", err)
	}
}
func TestMessageManifestCoversTypedAdvisorySurface(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	cliapp.RequireProtoServiceCoverage(t, raw, v1.File_git_control_tower_v1_advisory_advisory_proto, "AdvisoryService")
}

func TestMessageMetricsUsesTypedReadAndReportsOwnerValues(t *testing.T) {
	owner, group := fixture(t)
	out, err := invoke(group, "metrics", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Jobs           string            `json:"jobs"`
		FailuresByCode map[string]string `json:"failures_by_code"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if !owner.metrics || strings.Join(owner.calls, ",") != "metrics" || got.Jobs != "7" || got.FailuresByCode["provider_precondition_failed"] != "2" {
		t.Fatalf("typed metrics read or owner values lost: calls=%v output=%s", owner.calls, out)
	}
}

func TestMessageTimelineReadsOnlyTheBoundSelectionAndPreservesMissingReceipts(t *testing.T) {
	owner, group := fixture(t)
	out, err := invoke(group, "timeline", "selection-1", "--repo-id", "repo-1", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if owner.timeline.GetRepositoryId() != "repo-1" || owner.timeline.GetSelectionId() != "selection-1" ||
		strings.Join(owner.calls, ",") != "timeline" {
		t.Fatalf("timeline called the wrong operation: %+v, %v", owner.timeline, owner.calls)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got["queue_accepted_at"] != "2026-12-09T06:00:00Z" || got["first_staged_at"] != nil || got["execution_started"] != nil {
		t.Fatalf("receipt lost presence information: %s", out)
	}
}

func TestEvidenceInventoryAndTargetedReadsRemainSingleTypedOperations(t *testing.T) {
	owner, group := fixture(t)
	if _, err := invoke(group, "evidence", "job-1", "--snapshot", "snapshot-1", "--inventory", "--cursor", "64", "--json"); err != nil {
		t.Fatal(err)
	}
	if !owner.evidence.InventoryOnly || owner.evidence.Cursor != 64 || len(owner.calls) != 1 {
		t.Fatal("inventory did not reach typed owner once")
	}
	if _, err := invoke(group, "evidence", "job-1", "--snapshot", "snapshot-1", "--file-id", "1", "--file-id", "4096", "--json"); err != nil {
		t.Fatal(err)
	}
	if owner.evidence.InventoryOnly || len(owner.evidence.FileIds) != 2 || owner.evidence.FileIds[1] != 4096 || len(owner.calls) != 2 {
		t.Fatal("targeted IDs lost or extra calls")
	}
	for _, args := range [][]string{{"--inventory", "--file-id", "1"}, {"--cursor", "1", "--file-id", "1"}, {"--file-id", "0"}, {"--file-id", "32769"}, {"--file-id", "1", "--file-id", "1"}} {
		args = append([]string{"job-1", "--snapshot", "snapshot-1"}, args...)
		if _, err := invoke(group, "evidence", args...); err == nil {
			t.Fatalf("invalid selection accepted: %v", args)
		}
	}
	if len(owner.calls) != 2 {
		t.Fatal("invalid arguments reached owner")
	}
}
