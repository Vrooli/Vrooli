package control

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	agentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents"
)

func TestAgentConnectRejectsRunBoundsAboveServiceCeiling(t *testing.T) {
	_, err := (&agentConnect{h: &handler{}}).StartAgent(context.Background(), connect.NewRequest(
		&agentsv1.StartAgentRequest{MaxIterations: 9},
	))
	if got := connect.CodeOf(err); got != connect.CodeInvalidArgument {
		t.Fatalf("Connect error code = %s, want invalid_argument (error=%v)", got, err)
	}
}

func TestAgentConnectRejectsResearchOnlyPlanningMode(t *testing.T) {
	_, err := (&agentConnect{h: &handler{}}).StartAgent(context.Background(), connect.NewRequest(
		&agentsv1.StartAgentRequest{PlanningMode: "direct_agent_baseline"},
	))
	if got := connect.CodeOf(err); got != connect.CodeInvalidArgument {
		t.Fatalf("Connect error code = %s, want invalid_argument (error=%v)", got, err)
	}
}

func TestAgentConnectRejectsUnknownObservationPreference(t *testing.T) {
	_, err := (&agentConnect{h: &handler{}}).StartAgent(context.Background(), connect.NewRequest(
		&agentsv1.StartAgentRequest{ObservationPreference: "anything"},
	))
	if got := connect.CodeOf(err); got != connect.CodeInvalidArgument {
		t.Fatalf("Connect error code = %s, want invalid_argument (error=%v)", got, err)
	}
}

func TestAgentConnectRequiresConsentForRemoteInference(t *testing.T) {
	request := connect.NewRequest(&agentsv1.StartAgentRequest{AiSource: "own-key"})
	request.Header().Set("X-Vrooli-AI-Caller-Authorization", "Bearer gateway-user-token")
	_, err := (&agentConnect{h: &handler{}}).StartAgent(context.Background(), request)
	if got := connect.CodeOf(err); got != connect.CodeInvalidArgument {
		t.Fatalf("Connect error code = %s, want invalid_argument for missing consent (error=%v)", got, err)
	}
}
