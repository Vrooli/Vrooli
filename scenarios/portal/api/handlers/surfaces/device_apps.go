package surfaces

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/scopecatalog"
	agent "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents"
	agentRPC "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents/agents_v1connect"
	d "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	skills "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/skills"
	skillRPC "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/skills/skills_v1connect"
	"google.golang.org/protobuf/types/known/structpb"
	"portal/internal/chatauth"
	"portal/internal/module"
)

var DeviceAppEndpoints = []module.EndpointDescriptor{
	{ID: "device_apps_list", Path: rpc.DeviceServiceListDevicesProcedure, Method: "POST", Summary: "List connected app launch targets", Category: "devices"},
	{ID: "device_apps_launch", Path: rpc.DeviceServiceLaunchAppProcedure, Method: "POST", Summary: "Open an app on an exact connected device", Category: "devices"},
	{ID: "device_select", Path: agentRPC.AgentServiceStartAgentProcedure, Method: "POST", Summary: "Select a control on a named device by exact visible label", Category: "devices"},
}

type deviceApps struct {
	devices rpc.DeviceServiceClient
	agents  agentRPC.AgentServiceClient
	resolve func(context.Context, string) (string, error)
}

func newDeviceApps(transport http.RoundTripper) deviceApps {
	// Portal checks the account at ingress. The private hop carries no
	// caller credentials, cookies, or user-selected Device Control endpoint.
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return deviceApps{
		devices: rpc.NewDeviceServiceClient(client, localhttp.BaseURL, connect.WithReadMaxBytes(2<<20)),
		agents:  agentRPC.NewAgentServiceClient(client, localhttp.BaseURL),
		resolve: discovery.ResolveScenarioURLDefault,
	}
}

func DeviceAppsModule() module.Module {
	return deviceAppModule(newDeviceApps(localhttp.NewScenarioTransport("device-control", false)), chatauth.FromEnvironment(nil))
}

func deviceAppModule(h deviceApps, auth connect.Interceptor) module.Module {
	opts := connect.WithHandlerOptions(connect.WithInterceptors(auth), connect.WithReadMaxBytes(4096))
	return module.Module{Name: "device-apps", Endpoints: DeviceAppEndpoints, Mount: func(r *mux.Router) {
		for i, handler := range []*connect.Handler{
			connect.NewUnaryHandler(rpc.DeviceServiceListDevicesProcedure, h.list, opts),
			connect.NewUnaryHandler(rpc.DeviceServiceLaunchAppProcedure, h.launch, opts),
			connect.NewUnaryHandler(agentRPC.AgentServiceStartAgentProcedure, h.selectControl, opts),
		} {
			r.HandleFunc(DeviceAppEndpoints[i].Path, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				handler.ServeHTTP(w, r)
			}).Methods("POST")
		}
	}}
}

var localSkillHTTP = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{IdleConnTimeout: 30 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (h deviceApps) owner(ctx context.Context, header http.Header, write bool) (rpc.DeviceServiceClient, error) {
	p, ok := chatauth.VerifiedAccount(ctx)
	if !ok || len(header.Values("X-Agent-Identity-Token")) > 0 || len(header.Values("X-Agent-Operation-Token")) > 0 || len(header.Values("X-Vrooli-Workspace-Target-Credential")) > 0 || !scopecatalog.MatchCapability(p.Scopes, "device-control:read") || (write && !scopecatalog.MatchCapability(p.Scopes, "device-control:write")) {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("operator device permission required"))
	}
	return h.devices, nil
}

func (h deviceApps) localURL(ctx context.Context, name string) (string, error) {
	base, err := h.resolve(ctx, name)
	u, parseErr := url.Parse(base)
	if parseErr == nil && u.Hostname() == "localhost" {
		u.Host = net.JoinHostPort("127.0.0.1", u.Port())
		base = u.String()
	}
	if err != nil || parseErr != nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https") {
		return "", connect.NewError(connect.CodeUnavailable, errors.New("local owner unavailable"))
	}
	return base, nil
}

func deviceCall[I, O any](ctx context.Context, msg *I, call func(context.Context, *connect.Request[I]) (*connect.Response[O], error)) (*O, error) {
	req := connect.NewRequest(msg)
	res, err := call(ctx, req)
	if err != nil {
		return nil, connect.NewError(connect.CodeOf(err), errors.New("device operation unconfirmed"))
	}
	return res.Msg, nil
}

func deviceTargets(ctx context.Context, client rpc.DeviceServiceClient, allowLaunch, allowSelection bool) ([]*d.Device, error) {
	inventory, err := deviceCall(ctx, &d.ListDevicesRequest{}, client.ListDevices)
	if err != nil {
		return nil, err
	}
	var targets []*d.Device
	for _, v := range inventory.Devices {
		if v.Id == "" || v.Name == "" || v.Health != "available" || v.Status != "available" {
			continue
		}
		caps := map[string]bool{}
		for _, c := range v.Capabilities {
			if c.Status == "available" {
				caps[c.Name] = true
			}
		}
		if (allowLaunch && caps["app-lifecycle"]) || (allowSelection && caps["input"] && caps["semantic-tree"]) {
			targets = append(targets, &d.Device{Id: v.Id, Name: v.Name})
		}
	}
	return targets, nil
}

func (h deviceApps) list(ctx context.Context, r *connect.Request[d.ListDevicesRequest]) (*connect.Response[d.ListDevicesResponse], error) {
	client, err := h.owner(ctx, r.Header(), false)
	if err != nil {
		return nil, err
	}
	targets, err := deviceTargets(ctx, client, true, true)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&d.ListDevicesResponse{Devices: targets}), nil
}

func (h deviceApps) launch(ctx context.Context, r *connect.Request[d.LaunchAppRequest]) (*connect.Response[d.LaunchAppResponse], error) {
	client, err := h.owner(ctx, r.Header(), true)
	if err != nil {
		return nil, err
	}
	id, pinned := strings.CutPrefix(r.Msg.Device, "id:")
	app := strings.TrimSpace(r.Msg.App)
	if !pinned || id == "" || app == "" || len(app) > 256 || strings.IndexFunc(app, unicode.IsControl) >= 0 || r.Msg.Wake || r.Msg.Actor != "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("exact device and app required"))
	}
	targets, err := deviceTargets(ctx, client, true, false)
	if err != nil {
		return nil, err
	}
	for _, target := range targets {
		if target.Id != id {
			continue
		}
		result, err := deviceCall(ctx, &d.LaunchAppRequest{Device: "id:" + id, App: app, Actor: "portal"}, client.LaunchApp)
		if err != nil {
			return nil, err
		}
		if result.DeviceId != id {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("unexpected device"))
		}
		return connect.NewResponse(&d.LaunchAppResponse{DeviceId: id, Status: result.Status, Package: result.Package, ForegroundPackage: result.ForegroundPackage}), nil
	}
	return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("device unavailable"))
}

// Only the selection label and durable device identity come from Portal.
// Never relay caller planning flags, spend credentials, or owner evidence.
func (h deviceApps) selectControl(ctx context.Context, r *connect.Request[agent.StartAgentRequest]) (*connect.Response[agent.StartAgentResponse], error) {
	client, err := h.owner(ctx, r.Header(), true)
	if err != nil {
		return nil, err
	}
	id, label := r.Msg.DeviceId, strings.TrimSpace(r.Msg.ExpectSelected)
	if id == "" || label == "" || len(label) > 128 || strings.IndexFunc(label, unicode.IsControl) >= 0 || r.Msg.Goal != "" || r.Msg.Actor != "" || r.Msg.DryRun || r.Msg.AiSource != "" || r.Msg.ExpectScreenState != "" || r.Msg.ExpectForegroundPackage != "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("exact device and selection required"))
	}
	targets, err := deviceTargets(ctx, client, false, true)
	if err != nil {
		return nil, err
	}
	matches := 0
	for _, target := range targets {
		if target.Id == id {
			matches++
		}
	}
	if matches != 1 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("device selection unavailable"))
	}
	manager, err := h.localURL(ctx, "prompt-manager")
	if err != nil {
		return nil, err
	}
	skill, err := skillRPC.NewSkillsServiceClient(localSkillHTTP, manager).GetSkill(ctx, connect.NewRequest(&skills.GetSkillRequest{Id: "device-control"}))
	if err != nil || skill.Msg.GetSkill().GetId() != "device-control" || skill.Msg.GetSkill().GetContent() == "" {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("device skill unavailable"))
	}
	request := &agent.StartAgentRequest{Goal: "select_visible_control", DeviceId: id, Actor: "portal", SkillAvailable: true, ExpectSelected: label, AiSource: "local", MaxIterations: 1, MaxDurationMs: 20000, PlanningMode: "direct", ObservationPreference: "semantic-only"}
	result, err := deviceCall(ctx, request, h.agents.StartAgent)
	if err != nil {
		return nil, err
	}
	fields := result.GetAgent().GetFields()
	if fields["DeviceID"].GetStringValue() != id {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("unverified device"))
	}
	verified := fields["State"].GetStringValue() == "completed" && fields["goal_verified"].GetBoolValue() && !fields["dry_run"].GetBoolValue()
	summary, _ := structpb.NewStruct(map[string]any{"device_id": id, "goal_verified": verified})
	return connect.NewResponse(&agent.StartAgentResponse{Agent: summary}), nil
}
