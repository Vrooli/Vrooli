package builds

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	runs "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs/runs_v1connect"
)

// Test Genie owns execution. The persisted track is a subscription and may
// share its run with another caller. Cancelling a build only detaches it.
func (h *Handler) TestGenie(ctx context.Context, run Build, report func(BuildTrack)) {
	h.trackSuite(ctx, run, report, func(ctx context.Context) (rpc.RunsServiceClient, error) {
		base, err := discovery.ResolveScenarioURLDefault(ctx, "test-genie")
		if err != nil {
			return nil, err
		}
		return rpc.NewRunsServiceClient(http.DefaultClient, base), nil
	})
}

type suiteConnection func(context.Context) (rpc.RunsServiceClient, error)

func (h *Handler) trackSuite(ctx context.Context, run Build, report func(BuildTrack), connectTo suiteConnection) {
	for _, track := range run.Tracks {
		if track.ID != "test-genie" {
			continue
		}
		track.State = "running"
		track.Steps = slices.Clone(track.Steps)
		track.Message = "Reconnecting to Test Genie"
		if track.JobID == "" {
			track.Message = "Starting comprehensive suite"
			track.Steps = []Step{}
		}
		report(track)
		s := suite{target: run.Scenario, track: track, report: report, connectTo: connectTo}
		if err := s.run(ctx, h); err != nil {
			s.track.State = "unknown"
			s.track.Message = err.Error()
			if ctx.Err() != nil {
				s.track.Message = "Stopped following Test Genie. Its run may continue."
			}
			s.closeRunning("unknown")
		}
		report(s.track)
		return
	}
}

type suite struct {
	target    string
	track     BuildTrack
	report    func(BuildTrack)
	connectTo suiteConnection
	cursor    uint64
}

func (s *suite) run(ctx context.Context, h *Handler) error {
	if s.track.JobID == "" {
		active, err := h.pauses(s.target, time.Now())
		if err != nil {
			return errors.New("Couldn’t read deployment pauses.")
		}
		if err := s.start(ctx, slices.Sorted(maps.Keys(active))); err != nil {
			return err
		}
	}
	return s.wait(ctx)
}

func (s *suite) wait(ctx context.Context) error {
	for failures := 0; failures < 6; {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		response, err := s.observe(ctx)
		if err != nil {
			failures++
			s.track.Message = "Reconnecting to Test Genie"
			s.report(s.track)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(failures) * time.Second):
			}
			continue
		}
		failures = 0
		if response.GetStatus().GetStanding().GetLifecycle() == "terminal" {
			return s.finish(response)
		}
		if err := s.live(response.GetStatus()); err != nil {
			return err
		}
		s.report(s.track)
	}
	return errors.New("Couldn’t confirm the suite. Check its run before retrying.")
}

func (s *suite) start(ctx context.Context, skip []string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	client, err := s.connectTo(ctx)
	if err != nil {
		return errors.New("Connect Test Genie to start the suite.")
	}
	req := connect.NewRequest(&runs.StartRunRequest{Target: s.target, Preset: "comprehensive", Skip: skip})
	response, err := client.StartRun(ctx, req)
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeFailedPrecondition:
			return errors.New("Check the current Test Genie run before starting another suite.")
		case connect.CodeResourceExhausted:
			return errors.New("The Test Genie queue is full. Retry later.")
		default:
			return errors.New("Start unconfirmed. Check Test Genie before retrying.")
		}
	}
	if response.Msg.Target != s.target || response.Msg.RunId == "" {
		return errors.New("Test Genie returned an invalid run receipt.")
	}
	s.track.JobID = response.Msg.RunId
	s.track.Message = "Waiting for Test Genie"
	for _, phase := range skip {
		s.track.Steps = append(s.track.Steps, Step{phase, "skipped"})
	}
	// Persist the receipt synchronously before the first network read.
	s.report(s.track)
	return nil
}

// Events provide live transitions. Only WaitRun can establish the final
// outcome, even when a follower disconnects or loses its replay cursor.
func (s *suite) observe(ctx context.Context) (*runs.WaitRunResponse, error) {
	client, err := s.connectTo(ctx)
	if err != nil {
		return nil, err
	}
	s.follow(ctx, client)
	wait, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, err := client.WaitRun(wait, connect.NewRequest(&runs.WaitRunRequest{Target: s.target, RunId: s.track.JobID, TimeoutSeconds: 3}))
	if err != nil {
		return nil, err
	}
	st := res.Msg.GetStatus()
	if st.GetTarget() != s.target || st.GetRunId() != s.track.JobID {
		return nil, errors.New("unexpected Test Genie run")
	}
	return res.Msg, nil
}

func (s *suite) follow(ctx context.Context, client rpc.RunsServiceClient) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	stream, err := client.FollowRun(ctx, connect.NewRequest(&runs.FollowRunRequest{Target: s.target, RunId: s.track.JobID, AfterSequence: s.cursor, SuppressHeartbeats: true}))
	if err != nil {
		return
	}
	defer stream.Close()
	for stream.Receive() {
		e := stream.Msg()
		if e.Event == "run_completed" {
			return
		}
		s.cursor = e.Sequence
		if s.event(e) {
			s.report(s.track)
		}
	}
	if connect.CodeOf(stream.Err()) == connect.CodeFailedPrecondition {
		s.cursor = 0
	}
}

func (s *suite) event(e *runs.RunEvent) bool {
	if !pauseKey.MatchString(e.Phase) {
		return false
	}
	switch e.Event {
	case "phase_started":
		s.track.PhaseIndex, s.track.PhaseTotal = int(e.PhaseIndex), int(e.PhaseTotal)
		s.step(e.Phase, "running")
	case "phase_completed", "phase_failed":
		s.step(e.Phase, phaseState(e.Status))
	default:
		return false
	}
	s.track.State = "running"
	s.track.Message = e.Phase + " · " + e.Status
	if e.Event == "phase_started" {
		s.track.Message = e.Phase + " · running"
	}
	return true
}

func (s *suite) live(st *runs.RunLiveStatus) error {
	standing := st.GetStanding()
	if standing.GetDirective() != "wait" {
		return errors.New("Test Genie needs attention. Check this run before retrying.")
	}
	s.track.State = "running"
	s.track.Message = "Preparing suite"
	if st.PhaseTotal > 0 {
		s.track.PhaseIndex, s.track.PhaseTotal = int(st.PhaseIndex), int(st.PhaseTotal)
	}
	switch standing.Lifecycle {
	case "queued":
		s.track.State = "queued"
		s.track.Message = "Queued in Test Genie"
		if st.QueuePosition > 0 {
			s.track.Message = fmt.Sprintf("Queue position %d", st.QueuePosition)
		}
	case "executing":
		if pauseKey.MatchString(standing.ActivePhase) {
			s.track.Message = standing.ActivePhase + " · running"
			s.step(standing.ActivePhase, "running")
		}
	case "finalizing":
		s.track.Message = "Saving suite results"
	}
	return nil
}

func phaseState(status string) string {
	switch status {
	case "passed":
		return "completed"
	case "provider_unavailable":
		return "unavailable"
	case "failed", "skipped":
		return status
	default:
		return "unknown"
	}
}

// Each checkpoint owns its steps, including when replaying a retained tail.
func (s *suite) step(name, state string) {
	i := slices.IndexFunc(s.track.Steps, func(step Step) bool { return step.ID == name })
	s.track.Steps = slices.Clone(s.track.Steps)
	if i < 0 {
		s.track.Steps = append(s.track.Steps, Step{name, state})
		return
	}
	if state == "running" && !active(s.track.Steps[i].State) {
		return
	}
	s.track.Steps[i].State = state
}

func (s *suite) closeRunning(state string) {
	s.track.Steps = slices.Clone(s.track.Steps)
	for i, step := range s.track.Steps {
		if active(step.State) {
			s.track.Steps[i].State = state
		}
	}
}

func (s *suite) finish(response *runs.WaitRunResponse) error {
	st := response.GetStatus()
	record := response.GetTerminalRun()
	outcome := st.GetStanding().GetTerminalOutcome()
	if len(response.DegradedReasons) > 0 || len(st.GetDegradedReasons()) > 0 {
		return errors.New("Test Genie couldn’t verify the saved results.")
	}
	if record.GetRunId() != s.track.JobID || record.GetTarget() != s.target || record.GetStatus() != outcome {
		return errors.New("Test Genie didn’t return a matching suite receipt.")
	}
	if err := s.results(record); err != nil {
		return err
	}
	s.track.Findings = compactFindings(record.Phases)
	return s.verdict(outcome, len(record.Phases))
}

func (s *suite) verdict(outcome string, count int) error {
	switch outcome {
	case "aborted":
		s.track.State = "cancelled"
		s.track.Message = "Suite aborted by Test Genie"
	case "failed":
		s.track.State = "failed"
		s.track.Message = "Suite failed"
	case "passed":
		if count == 0 || count < s.track.PhaseTotal {
			return errors.New("The saved phase results are incomplete.")
		}
		s.track.State = "completed"
		s.track.Message = "Suite complete"
	default:
		return errors.New("Test Genie couldn’t confirm the outcome.")
	}
	return nil
}

// Reconcile the durable snapshot independently of a partial event replay.
// Pauses are client selections and can be absent from the server plan.
func (s *suite) results(record *runs.RunInfo) error {
	if len(record.Phases) > 10000 || len(record.PlannedPhases) > 10000 {
		return errors.New("Invalid suite size.")
	}
	prior := s.track.Steps
	s.track.Steps = slices.DeleteFunc(slices.Clone(prior), func(step Step) bool { return step.State != "skipped" })
	seen := map[string]bool{}
	for _, phase := range record.Phases {
		name := phase.GetName()
		if !pauseKey.MatchString(name) || seen[name] {
			return errors.New("Invalid phase receipt.")
		}
		seen[name] = true
		s.step(name, phaseState(phase.Status))
	}
	for _, name := range record.PlannedPhases {
		if !pauseKey.MatchString(name) {
			return errors.New("Invalid phase plan.")
		}
		if !seen[name] {
			s.step(name, "unknown")
		}
	}
	for _, step := range prior {
		if !seen[step.ID] && step.State != "skipped" {
			s.step(step.ID, "unknown")
		}
	}
	s.track.PhaseIndex = len(record.Phases)
	s.track.PhaseTotal = max(s.track.PhaseTotal, s.track.PhaseIndex, len(record.PlannedPhases))
	return nil
}
