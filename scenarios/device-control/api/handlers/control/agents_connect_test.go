package control

import (
	"context"
	"errors"
	"github.com/vrooli/cli-core/cliutil"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"strings"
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

func TestAgentConnectRefusedTurnExplainsHandoff(t *testing.T) {
	h := &handler{authorizeAgentRun: func(context.Context, string, string) (func(context.Context) error, internal.Session, error) {
		return nil, internal.Session{}, errors.New("private details")
	}}
	req := connect.NewRequest(&agentsv1.StartAgentRequest{DeviceId: "android-0123456789abcdef"})
	req.Header().Set(cliutil.HeaderAgentIdentityToken, "fixture")
	_, err := (&agentConnect{h: h}).StartAgent(context.Background(), req)
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "Share with") || !strings.Contains(err.Error(), "agent attach") || strings.Contains(err.Error(), "private details") {
		t.Fatalf("unexpected refusal: %v", err)
	}
}
