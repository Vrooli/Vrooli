package capabilities

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	"github.com/vrooli/cli-core/cliapp"
	capabilitiesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/capabilities"
	capabilitiesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/capabilities/capabilities_v1connect"
)

type capabilitiesTestClient struct {
	capabilitiesconnect.CapabilitiesServiceClient
	target, agent string
}

func (capabilitiesTestClient) Get(context.Context, *connect.Request[capabilitiesv1.GetRequest]) (*connect.Response[capabilitiesv1.GetResponse], error) {
	return connect.NewResponse(&capabilitiesv1.GetResponse{}), nil
}
func (capabilitiesTestClient) Liveness(context.Context, *connect.Request[capabilitiesv1.LivenessRequest]) (*connect.Response[capabilitiesv1.LivenessResponse], error) {
	return connect.NewResponse(&capabilitiesv1.LivenessResponse{}), nil
}

func (c capabilitiesTestClient) ListHarnesses(_ context.Context, req *connect.Request[capabilitiesv1.ListHarnessesRequest]) (*connect.Response[capabilitiesv1.ListHarnessesResponse], error) {
	c.target = req.Msg.GetTargetId()
	return connect.NewResponse(&capabilitiesv1.ListHarnessesResponse{TargetId: req.Msg.GetTargetId(), Harnesses: []*capabilitiesv1.HarnessDescriptor{{AgentId: "codex", DisplayName: "Codex"}}}), nil
}
func (c capabilitiesTestClient) AgentUpdate(_ context.Context, req *connect.Request[capabilitiesv1.AgentUpdateRequest]) (*connect.Response[capabilitiesv1.AgentUpdateResponse], error) {
	return connect.NewResponse(&capabilitiesv1.AgentUpdateResponse{TargetId: req.Msg.GetTargetId(), AgentId: req.Msg.GetAgentId(), State: "up_to_date"}), nil
}
func (c capabilitiesTestClient) AgentUsage(_ context.Context, req *connect.Request[capabilitiesv1.AgentUsageRequest]) (*connect.Response[capabilitiesv1.AgentUsageResponse], error) {
	return connect.NewResponse(&capabilitiesv1.AgentUsageResponse{TargetId: req.Msg.GetTargetId(), AgentId: req.Msg.GetAgentId(), Match: "verified", Windows: []*capabilitiesv1.AgentUsageWindow{{Pool: "weekly", UsedPercent: 20}}}), nil
}

func TestRunRendersBothModes(t *testing.T) {
	h := &handlers{client: capabilitiesTestClient{}}
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "liveness", Bool: true}}}
	for _, live := range []bool{false, true} {
		if err := h.run(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Schema: schema, BoolFlags: map[string]bool{"liveness": live}, JSON: true})); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTargetAgentReadCommandsRender(t *testing.T) {
	h := &handlers{client: capabilitiesTestClient{}}
	for _, tc := range []struct {
		name        string
		call        func(cliapp.RunContext) error
		schema      cliapp.ArgSchema
		positionals map[string]string
	}{
		{"harnesses", h.harnesses, cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "target-id"}}}, map[string]string{"target-id": "local"}},
		{"agent-update", h.agentUpdate, cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "target-id"}, {Name: "agent-id"}}}, map[string]string{"target-id": "local", "agent-id": "codex"}},
		{"agent-usage", h.agentUsage, cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "target-id"}, {Name: "agent-id"}}}, map[string]string{"target-id": "local", "agent-id": "codex"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Schema: tc.schema, Positionals: tc.positionals, JSON: true})); err != nil {
				t.Fatal(err)
			}
		})
	}
}
