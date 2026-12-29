package runhierarchy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"research-desk/internal/childresult"
	"research-desk/internal/home"
	"research-desk/internal/peer"

	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

type stubAgentManager struct {
	apiconnect.UnimplementedAgentManagerServiceHandler
	t              *testing.T
	runID          string
	sessionID      string
	threadID       string
	managedCalls   int
	runCalls       int
	engineRun      *domainv1.Run
	engineStop     string
	signals        []float64
	truncated      bool
	windowCalls    int
	nativeCalls    int
	artifactCalls  int
	artifactRunID  string
	artifactStatus apiv1.ArtifactVerificationStatus
	artifactReason apiv1.ArtifactVerificationReason
	artifactActual string
	windowFrom     time.Time
	windowTo       time.Time
}

func (s *stubAgentManager) GetRun(ctx context.Context, req *connect.Request[apiv1.GetRunRequest]) (*connect.Response[apiv1.GetRunResponse], error) {
	s.runCalls++
	s.runID = req.Msg.GetRunId()
	if got := req.Header().Get("Authorization"); got != "Bearer research-desk" {
		s.t.Errorf("exact run auth = %q", got)
	}
	if s.engineRun != nil {
		return connect.NewResponse(&apiv1.GetRunResponse{Run: s.engineRun}), nil
	}
	return connect.NewResponse(&apiv1.GetRunResponse{Run: &domainv1.Run{Id: s.runID}}), nil
}

func (s *stubAgentManager) VerifyRunArtifacts(ctx context.Context, req *connect.Request[apiv1.VerifyRunArtifactsRequest]) (*connect.Response[apiv1.VerifyRunArtifactsResponse], error) {
	s.artifactCalls++
	s.artifactRunID = req.Msg.GetRunId()
	if got := req.Header().Get("Authorization"); got != "Bearer research-desk" {
		s.t.Errorf("artifact verification auth = %q", got)
	}
	results := make([]*apiv1.ArtifactVerificationResult, 0, len(req.Msg.GetArtifacts()))
	for _, artifact := range req.Msg.GetArtifacts() {
		status, reason, actual := s.artifactStatus, s.artifactReason, s.artifactActual
		if status == apiv1.ArtifactVerificationStatus_ARTIFACT_VERIFICATION_STATUS_UNSPECIFIED {
			status = apiv1.ArtifactVerificationStatus_ARTIFACT_VERIFICATION_STATUS_VERIFIED
			reason = apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_NONE
			actual = artifact.GetSha256()
		}
		results = append(results, &apiv1.ArtifactVerificationResult{
			ArtifactId: artifact.GetArtifactId(), Status: status, Reason: reason,
			ActualSha256: actual, ContentSize: 512,
		})
	}
	return connect.NewResponse(&apiv1.VerifyRunArtifactsResponse{Results: results}), nil
}

func (s *stubAgentManager) GetRunTree(ctx context.Context, req *connect.Request[apiv1.GetRunTreeRequest]) (*connect.Response[apiv1.RunTree], error) {
	s.managedCalls++
	s.runID = req.Msg.GetRunId()
	if got := req.Header().Get("Authorization"); got != "Bearer research-desk" {
		s.t.Errorf("managed tree auth = %q", got)
	}
	return connect.NewResponse(&apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: s.runID}, NodeCount: 1}), nil
}

func (s *stubAgentManager) GetRunTreeEffortWindow(ctx context.Context, req *connect.Request[apiv1.GetRunTreeEffortWindowRequest]) (*connect.Response[apiv1.RunTree], error) {
	s.windowCalls++
	s.runID = req.Msg.GetRunId()
	s.windowFrom, s.windowTo = req.Msg.GetFrom().AsTime(), req.Msg.GetTo().AsTime()
	if got := req.Header().Get("Authorization"); got != "Bearer research-desk" {
		s.t.Errorf("effort window auth = %q", got)
	}
	active := int64(9000)
	return connect.NewResponse(&apiv1.RunTree{Root: &apiv1.RunTreeNode{RunId: s.runID, EffortActiveMs: &active, EffortCoverage: "complete"}, NodeCount: 1}), nil
}

func (s *stubAgentManager) GetRunTreeByWebConsoleThread(ctx context.Context, req *connect.Request[apiv1.GetRunTreeByWebConsoleThreadRequest]) (*connect.Response[apiv1.GetRunTreeByWebConsoleThreadResponse], error) {
	s.nativeCalls++
	s.sessionID, s.threadID = req.Msg.GetWebConsoleSessionId(), req.Msg.GetThreadId()
	if got := req.Header().Get("Authorization"); got != "Bearer research-desk" {
		s.t.Errorf("native tree auth = %q", got)
	}
	return connect.NewResponse(&apiv1.GetRunTreeByWebConsoleThreadResponse{
		Resolution:     apiv1.RunTreeResolution_RUN_TREE_RESOLUTION_EXACT,
		CandidateCount: 1, RootRunId: uuid.NewString(), Tree: &apiv1.RunTree{NodeCount: 1},
	}), nil
}

func TestReaderUsesTheExistingDeskIdentityForExactTreeReads(t *testing.T) {
	owner := &stubAgentManager{t: t}
	path, handler := apiconnect.NewAgentManagerServiceHandler(owner)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	reader := &Reader{Peer: &peer.Peer{
		Name:       "agent-manager",
		BaseURL:    func(context.Context) (string, error) { return server.URL, nil },
		Credential: func(context.Context) (string, error) { return "Bearer research-desk", nil },
	}}

	runID := uuid.NewString()
	tree, err := reader.GetRunTree(context.Background(), runID)
	if err != nil || tree.GetRoot().GetRunId() != runID || owner.managedCalls != 1 || owner.runID != runID {
		t.Fatalf("managed root tree = %+v; calls=%d run=%q err=%v", tree, owner.managedCalls, owner.runID, err)
	}
	run, err := reader.GetRun(context.Background(), runID)
	if err != nil || run.GetId() != runID || owner.runCalls != 1 || owner.runID != runID {
		t.Fatalf("exact run = %+v; calls=%d run=%q err=%v", run, owner.runCalls, owner.runID, err)
	}
	artifactRef := childresult.ArtifactRef{Ref: childresult.ArtifactRefPrefix + "94089746-e6da-4974-bf3e-b9c46b1905cb", SHA256: strings.Repeat("a", 64)}
	artifacts, err := reader.VerifyRunArtifacts(context.Background(), runID, []childresult.ArtifactRef{artifactRef})
	if err != nil || len(artifacts) != 1 || artifacts[0].State != childresult.StateVerified || artifacts[0].ActualSHA256 != artifactRef.SHA256 || artifacts[0].ContentSize != 512 || owner.artifactCalls != 1 || owner.artifactRunID != runID {
		t.Fatalf("exact run artifact verification = %+v; calls=%d run=%q err=%v", artifacts, owner.artifactCalls, owner.artifactRunID, err)
	}
	owner.artifactStatus = apiv1.ArtifactVerificationStatus_ARTIFACT_VERIFICATION_STATUS_MISMATCH
	owner.artifactReason = apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_WRONG_RUN
	artifacts, err = reader.VerifyRunArtifacts(context.Background(), runID, []childresult.ArtifactRef{artifactRef})
	if err != nil || len(artifacts) != 1 || artifacts[0].State != childresult.StateInvalid || artifacts[0].Reason != "artifact_belongs_to_another_run" {
		t.Fatalf("wrong-run artifact must be invalid: %+v err=%v", artifacts, err)
	}
	owner.artifactReason = apiv1.ArtifactVerificationReason_ARTIFACT_VERIFICATION_REASON_NONE
	owner.artifactActual = strings.Repeat("b", 64)
	artifacts, err = reader.VerifyRunArtifacts(context.Background(), runID, []childresult.ArtifactRef{artifactRef})
	if err != nil || len(artifacts) != 1 || artifacts[0].State != childresult.StateInvalid || artifacts[0].Reason != "artifact_payload_digest_mismatch" || artifacts[0].ActualSHA256 != owner.artifactActual {
		t.Fatalf("digest mismatch must be invalid with observed digest: %+v err=%v", artifacts, err)
	}
	from, to := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	windowTree, err := reader.GetRunTreeEffortWindow(context.Background(), runID, from, to)
	if err != nil || windowTree.GetRoot().GetEffortActiveMs() != 9000 || owner.windowCalls != 1 || owner.runID != runID || !owner.windowFrom.Equal(from) || !owner.windowTo.Equal(to) {
		t.Fatalf("effort window = %+v; calls=%d run=%q interval=[%v,%v) err=%v", windowTree, owner.windowCalls, owner.runID, owner.windowFrom, owner.windowTo, err)
	}
	resolved, err := reader.GetRunTreeByWebConsoleThread(context.Background(), "web-session", "codex-thread")
	if err != nil || resolved.GetResolution() != apiv1.RunTreeResolution_RUN_TREE_RESOLUTION_EXACT || owner.nativeCalls != 1 || owner.sessionID != "web-session" || owner.threadID != "codex-thread" {
		t.Fatalf("native root resolution = %+v; calls=%d selector=(%q,%q) err=%v", resolved, owner.nativeCalls, owner.sessionID, owner.threadID, err)
	}
	if _, err := reader.GetRunTree(context.Background(), "bad-id"); err == nil {
		t.Fatal("non-UUID managed binding was sent to Agent Manager")
	}
	if _, err := reader.GetRun(context.Background(), "bad-id"); err == nil {
		t.Fatal("non-UUID exact run was sent to Agent Manager")
	}
	if _, err := reader.GetRunTreeByWebConsoleThread(context.Background(), "web-session", " "); err == nil {
		t.Fatal("incomplete exact native selector was sent to Agent Manager")
	}
	if _, err := reader.GetRunTreeEffortWindow(context.Background(), runID, to, from); err == nil {
		t.Fatal("reversed effort interval was sent to Agent Manager")
	}
	if owner.managedCalls != 1 || owner.windowCalls != 1 || owner.nativeCalls != 1 || owner.artifactCalls != 3 {
		t.Fatalf("invalid bindings reached Agent Manager: managed=%d window=%d native=%d artifacts=%d", owner.managedCalls, owner.windowCalls, owner.nativeCalls, owner.artifactCalls)
	}
}

func (s *stubAgentManager) GetRunEvents(_ context.Context, req *connect.Request[apiv1.GetRunEventsRequest]) (*connect.Response[apiv1.GetRunEventsResponse], error) {
	response := &apiv1.GetRunEventsResponse{HasMore: s.truncated}
	for i, status := range []string{"active", "stopped"} {
		if i == 1 && len(req.Msg.EventTypes) == 2 {
			for _, value := range s.signals {
				response.Events = append(response.Events, &domainv1.RunEvent{RunId: req.Msg.RunId, Sequence: int64(len(response.Events) + 1), Data: &domainv1.RunEvent_Metric{Metric: &domainv1.MetricEventData{Name: "goal.loop.repeated_step", Unit: "boolean", Value: value}}})
			}
			break
		}
		reason := "engine session ses"
		if i == 1 {
			reason = s.engineStop
			if reason == "" {
				break
			}
		}
		response.Events = append(response.Events, &domainv1.RunEvent{RunId: req.Msg.RunId, Sequence: int64(i + 1), Data: &domainv1.RunEvent_GoalStatusChanged{GoalStatusChanged: &domainv1.GoalStatusChangedEventData{Objective: "test", Status: status, LastReason: reason}}})
	}
	if !s.truncated {
		for len(response.Events) > 0 && response.Events[0].Sequence <= req.Msg.GetAfterSequence() {
			response.Events = response.Events[1:]
		}
		if limit := int(req.Msg.GetLimit()); limit > 0 && len(response.Events) > limit {
			response.Events, response.HasMore = response.Events[:limit], true
		}
	}
	return connect.NewResponse(response), nil
}

func TestOpenCodeManagerMatchesExactRoot(t *testing.T) {
	runID := uuid.NewString()
	run := &domainv1.Run{Id: runID, SessionId: "ses", CharterPath: "/charter", ExecutionMode: domainv1.ExecutionMode_EXECUTION_MODE_CODEC_PIPE, ResolvedConfig: &domainv1.RunConfig{RunnerType: domainv1.RunnerType_RUNNER_TYPE_OPENCODE}}
	run.ResolvedConfig.Until = "test"
	owner := &stubAgentManager{t: t, engineRun: run, engineStop: "pending_verification"}
	path, handler := apiconnect.NewAgentManagerServiceHandler(owner)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	r := &Reader{Peer: &peer.Peer{Name: "agent-manager", BaseURL: func(context.Context) (string, error) { return server.URL, nil }, Credential: func(context.Context) (string, error) { return "Bearer research-desk", nil }}}
	for status, want := range map[domainv1.RunStatus]home.State{domainv1.RunStatus_RUN_STATUS_RUNNING: home.StateLive, domainv1.RunStatus_RUN_STATUS_PARKED: home.StatePaused, domainv1.RunStatus_RUN_STATUS_FAILED: home.StateStopped, domainv1.RunStatus_RUN_STATUS_COMPLETE: home.StateStopped, domainv1.RunStatus_RUN_STATUS_UNKNOWN: home.StateUnknown} {
		run.Status = status
		got, err := r.OpenCodeManager(context.Background(), runID, "ses", "/charter")
		if err != nil || got.State != want {
			t.Fatalf("%s: %+v %v", status, got, err)
		}
	}
	run.Status = domainv1.RunStatus_RUN_STATUS_PARKED
	active, inactive := true, false
	for _, tc := range []struct {
		watch             *bool
		pending, timedOut bool
		detail, attention string
	}{
		{nil, false, false, "unknown", ""},
		{&active, false, false, "awaiting a result", ""},
		{&inactive, false, false, "No watcher", "No watcher"},
		{&active, true, false, "saved result", "Delivery is held"},
		{&active, true, true, "saved timeout", "Delivery is held"},
		{&inactive, true, false, "saved result", "No watcher"},
	} {
		run.AwaitHandle = &domainv1.AwaitHandle{WatcherActive: tc.watch, DeliveryPending: tc.pending, WaitTimedOut: tc.timedOut}
		got, err := r.OpenCodeManager(context.Background(), runID, "ses", "/charter")
		if err != nil || got.State != home.StatePaused || !strings.Contains(got.Detail, tc.detail) || !strings.HasPrefix(got.WaitAttention, tc.attention) || tc.attention == "" && got.WaitAttention != "" {
			t.Fatalf("wait %+v: %+v %v", tc, got, err)
		}
	}
	run.AwaitHandle = nil
	run.Status = domainv1.RunStatus_RUN_STATUS_RUNNING
	for _, tc := range []struct {
		signals         []float64
		truncated, want bool
	}{
		{[]float64{0, 1}, false, true}, {[]float64{0, 1, 0}, false, false}, {[]float64{1}, true, false},
	} {
		owner.signals, owner.truncated = tc.signals, tc.truncated
		got, err := r.OpenCodeManager(context.Background(), runID, "ses", "/charter")
		if err != nil || got.State != home.StateLive || got.RepeatedStep != tc.want {
			t.Fatalf("%+v: %+v %v", tc, got, err)
		}
	}
	owner.truncated = false
	for _, latest := range []float64{1, 0} {
		owner.signals = make([]float64, 1001)
		owner.signals[998], owner.signals[1000] = 1-latest, latest
		got, err := r.OpenCodeManager(context.Background(), runID, "ses", "/charter")
		if err != nil || got.RepeatedStep != (latest == 1) {
			t.Fatalf("failed to follow latest signal across pages: %+v %v", got, err)
		}
	}
	run.Status = domainv1.RunStatus_RUN_STATUS_COMPLETE
	if got, err := r.OpenCodeManager(context.Background(), runID, "ses", "/charter"); err != nil || !strings.Contains(got.Detail, "independent evidence") {
		t.Fatalf("missing review request: %+v, %v", got, err)
	}
	owner.engineStop = "goal_blocked"
	if got, err := r.OpenCodeManager(context.Background(), runID, "ses", "/charter"); err != nil || got.State != home.StateStopped || !strings.Contains(got.Detail, "independent work") {
		t.Fatalf("missing blocker review instructions: %+v, %v", got, err)
	}
	owner.engineStop = "goal_loop_disabled"
	if got, err := r.OpenCodeManager(context.Background(), runID, "ses", "/charter"); err != nil || got.State != home.StateStopped || !strings.Contains(got.Detail, "remaining allowance") {
		t.Fatalf("missing disabled engine stop: %+v, %v", got, err)
	}
	owner.engineStop = ""
	if _, err := r.OpenCodeManager(context.Background(), runID, "ses", "/charter"); err == nil {
		t.Fatal("between-turn exit reported as terminal")
	}
	for _, binding := range [][3]string{{uuid.NewString(), "ses", "/charter"}, {runID, "other", "/charter"}, {runID, "ses", "/other"}} {
		if _, err := r.OpenCodeManager(context.Background(), binding[0], binding[1], binding[2]); err == nil {
			t.Fatal("accepted wrong binding")
		}
	}
}
