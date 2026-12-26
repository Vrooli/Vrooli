package heartbeat

import (
	"context"
	"errors"
	"strings"
	"testing"

	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/types/known/timestamppb"
	"prompt-manager/internal/paths"
	"prompt-manager/internal/store"
	"prompt-manager/internal/teamconfig"
)

const seededWakeFinding = "ST2-CANARY-SEED-20261202"

// TestSeededWakePathCanary runs the wake prompt and dispatch path against
// temporary stores and a controlled Agent Manager client. The injected
// CreateRun failure must make the same canary red; no live team state or
// external service is involved.
func TestSeededWakePathCanary(t *testing.T) {
	for _, tc := range []struct {
		name        string
		createError error
		wantRed     bool
	}{
		{name: "seeded wake reaches a run"},
		{name: "seeded dispatch break turns canary red", createError: errors.New("seeded canary dispatch break"), wantRed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roots := paths.RootsForTest(t)
			files := newFileStore(t, roots)
			teamStore := files.Teams().(*store.FileTeamStore)
			agentStore := files.Agents().(*store.FileAgentStore)
			team := newLeaderLedSingleProcessTestTeam("team-1", "ST2 seed fixture", "agent-1")
			team.Purpose = teamconfig.PurposeDelivery
			team.PurposeSet = true
			team.Lifetime = teamconfig.LifetimeFinite
			team.LifetimeSet = true
			team.Mission = "Investigate seeded finding " + seededWakeFinding
			team.EffortRefs = []string{"effort:delivery"}
			team.HomePath = ".vrooli/work/delivery/team-1"
			team.Runtime.Mode = "single-process"
			team.Coordination.Pattern = teamconfig.CoordinationPatternLeaderLed
			team.Coordination.LeadAgentID = "agent-1"
			team.Coordination.ReportingMode = teamconfig.ReportingModeLeader
			team.Coordination.MessagingMode = teamconfig.MessagingModeInSession
			team.Execution.QueuePolicy = teamconfig.QueuePolicySerialized
			team.Execution.MaxConcurrentRuns = 1
			if err := teamStore.Create(context.Background(), team); err != nil {
				t.Fatal(err)
			}
			if err := agentStore.Create(context.Background(), &store.Agent{ID: "agent-1", DisplayName: "Seeded canary agent", Status: store.AgentStatusActive}); err != nil {
				t.Fatal(err)
			}
			if err := files.Relations().SetTeamMember(context.Background(), &store.TeamMemberRelation{TeamID: "team-1", AgentID: "agent-1", Status: store.MemberStatusActive}); err != nil {
				t.Fatal(err)
			}
			profile, err := DefaultProfileKeyForRuntimeMode(team.Runtime.Mode)
			if err != nil {
				t.Fatal(err)
			}
			if err := teamStore.SetHeartbeatConfig(context.Background(), "team-1", "agent-1", &store.HeartbeatConfig{TeamID: "team-1", AgentID: "agent-1", Schedule: "0 * * * *", Enabled: true, ProfileKey: profile}); err != nil {
				t.Fatal(err)
			}
			client := newMockAgentClient().WithCreateRunResponse(&Run{ID: "seeded-wake-run", Status: "RUN_STATUS_RUNNING"}).WithCreateRunError(tc.createError).WithEffortEnrollment(&domainpb.EffortEnrollment{EffortRef: "effort:delivery", TargetRevision: "seeded-canary-revision", Delivery: &domainpb.EffortDelivery{CommissionId: "seeded-canary", State: "running", BudgetSeconds: 86400, MaxWorkers: 1, StartedAt: timestamppb.Now()}})
			executor := newTestExecutor(t, teamStore, agentStore, client, t.TempDir(), NewRunRegistry(t.TempDir()), nil)
			result, runErr := executor.Execute(context.Background(), "team-1", "agent-1", profile)

			client.mu.Lock()
			calls := len(client.createTaskCalls)
			prompt := ""
			if calls > 0 {
				prompt = client.createTaskCalls[0].Description
			}
			runCalls := len(client.createRunCalls)
			client.mu.Unlock()
			canaryErr := evaluateSeededWakeCanary(prompt, runCalls, result, runErr)
			if tc.wantRed {
				if canaryErr == nil || !strings.Contains(canaryErr.Error(), "dispatch") {
					t.Fatalf("injected dispatch break did not turn the canary red: %v", canaryErr)
				}
				return
			}
			if canaryErr != nil {
				t.Fatalf("seeded wake canary unexpectedly red: %v", canaryErr)
			}
		})
	}
}

func evaluateSeededWakeCanary(prompt string, runCalls int, result *ExecutionResult, runErr error) error {
	if !strings.Contains(prompt, seededWakeFinding) {
		return errors.New("seeded finding did not reach the wake prompt")
	}
	if runErr != nil {
		return errors.New("wake dispatch failed: " + runErr.Error())
	}
	if runCalls == 0 || result == nil || result.RunID == "" {
		return errors.New("wake did not create and record a run")
	}
	return nil
}
