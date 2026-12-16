package surfaces

import (
	"connectrpc.com/connect"
	"context"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	agent "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents"
	agentRPC "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents/agents_v1connect"
	d "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	skills "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/skills"
	skillRPC "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/skills/skills_v1connect"
	"google.golang.org/protobuf/types/known/structpb"
	"net/http"
	"net/http/httptest"
	"portal/internal/chatauth"
	"sync/atomic"
	"testing"
)

func TestBoundedDeviceSelection(t *testing.T) {
	var calls atomic.Int32
	owner := http.NewServeMux()
	owner.Handle(rpc.DeviceServiceListDevicesProcedure, connect.NewUnaryHandler(rpc.DeviceServiceListDevicesProcedure, func(context.Context, *connect.Request[d.ListDevicesRequest]) (*connect.Response[d.ListDevicesResponse], error) {
		return connect.NewResponse(&d.ListDevicesResponse{Devices: []*d.Device{{Id: "phone", Name: "Phone", Status: "available", Health: "available", Capabilities: []*d.CapabilitySnapshot{{Name: "input", Status: "available"}, {Name: "semantic-tree", Status: "available"}}}}}), nil
	}))
	owner.Handle(skillRPC.SkillsServiceGetSkillProcedure, connect.NewUnaryHandler(skillRPC.SkillsServiceGetSkillProcedure, func(_ context.Context, r *connect.Request[skills.GetSkillRequest]) (*connect.Response[skills.GetSkillResponse], error) {
		if r.Header().Get("Authorization") != "" || r.Msg.Id != "device-control" {
			t.Error("unexpected skill request")
		}
		return connect.NewResponse(&skills.GetSkillResponse{Skill: &skills.Skill{Id: "device-control", Content: "skill"}}), nil
	}))
	owner.Handle(agentRPC.AgentServiceStartAgentProcedure, connect.NewUnaryHandler(agentRPC.AgentServiceStartAgentProcedure, func(_ context.Context, r *connect.Request[agent.StartAgentRequest]) (*connect.Response[agent.StartAgentResponse], error) {
		count := calls.Add(1)
		m := r.Msg
		if r.Header().Get("Authorization") != "Bearer write" || m.DeviceId != "phone" || m.ExpectSelected != "Library" || !m.SkillAvailable || m.AiSource != "local" || m.ObservationPreference != "semantic-only" || m.Goal != "select_visible_control" || m.PlanningMode != "direct" || m.MaxIterations != 1 || m.MaxDurationMs != 20000 {
			t.Error("selection policy mismatch")
		}
		data, _ := structpb.NewStruct(map[string]any{"DeviceID": "phone", "State": "completed", "goal_verified": count == 1, "private": "hidden"})
		return connect.NewResponse(&agent.StartAgentResponse{Agent: data}), nil
	}))
	upstream := httptest.NewServer(owner)
	defer upstream.Close()
	router := mux.NewRouter()
	deviceAppModule(deviceApps{func(context.Context, string) (string, error) { return upstream.URL, nil }}, chatauth.New(deviceIdentity{}, nil)).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := agentRPC.NewAgentServiceClient(server.Client(), server.URL)
	run := func(auth, id string) (*connect.Response[agent.StartAgentResponse], error) {
		r := connect.NewRequest(&agent.StartAgentRequest{DeviceId: id, ExpectSelected: "Library"})
		r.Header().Set("Authorization", "Bearer "+auth)
		return client.StartAgent(context.Background(), r)
	}
	_, err := run("read", "phone")
	require.Error(t, err)
	_, err = run("write", "other")
	require.Error(t, err)
	require.Zero(t, calls.Load())
	for _, verified := range []bool{true, false} {
		result, err := run("write", "phone")
		require.NoError(t, err)
		require.Equal(t, map[string]any{"device_id": "phone", "goal_verified": verified}, result.Msg.Agent.AsMap())
	}
}
