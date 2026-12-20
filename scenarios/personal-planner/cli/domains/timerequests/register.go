// Package timerequests is the owner's CLI for apps' time requests: which apps
// may ask for time and how each is placed, and where their requests stand.
// Apps file requests with their own token (api-core timerequests); the owner
// answers waiting requests with `inbox triage`.
package timerequests

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests"
	c "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests/requests_v1connect"
)

const GroupName = "time-requests"

type handlers struct{ client c.TimeRequestServiceClient }

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := handlers{client: c.NewTimeRequestServiceClient(cliapp.NewRelativeConnectHTTPClient(core), "")}
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, map[string]cliapp.PrimitiveHandler{
		"TimeRequestService.ListRequestApps":     cliapp.ProtoList(h.apps, appsReport),
		"TimeRequestService.SetRequestAppPolicy": cliapp.ProtoMutation(h.setPolicy, policyReport),
		"TimeRequestService.ListTimeRequests":    cliapp.ProtoList(h.list, listReport),
		"TimeRequestService.GetTimeRequest":      cliapp.ProtoList(h.show, showReport),
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("time-requests: load from manifest: %w", err)
	}
	return group, nil
}

func (h handlers) apps(cliapp.OperationContext) (*v.ListRequestAppsResponse, error) {
	resp, err := h.client.ListRequestApps(context.Background(), connect.NewRequest(&v.ListRequestAppsRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list apps", err, nil)
	}
	return resp.Msg, nil
}

func appsReport(_ cliapp.OperationContext, msg *v.ListRequestAppsResponse) cliapp.ListReport {
	results := make([]string, 0, len(msg.GetApps()))
	for _, app := range msg.GetApps() {
		if !app.GetRequestsTime() {
			continue
		}
		results = append(results, fmt.Sprintf("%s (%s): %s, %d open", app.GetDisplayName(), app.GetId(), policyName(app.GetEffectivePolicy()), app.GetOpenRequests()))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d app(s) can ask for your time.", len(results))}, ResultsHeading: "Apps", Results: results,
		RetrievalHints: []string{"`time-requests set-policy <app-id> --policy ask` — ask me first for that app"}}
}

// policies are the owner's choices by CLI name; "default" returns the app to
// its registered default.
var policies = map[string]v.AppPolicy{
	"auto": v.AppPolicy_APP_POLICY_AUTO, "ask": v.AppPolicy_APP_POLICY_ASK, "off": v.AppPolicy_APP_POLICY_OFF,
	"default": v.AppPolicy_APP_POLICY_UNSPECIFIED,
}

func policyName(policy v.AppPolicy) string {
	for name, value := range policies {
		if value == policy && name != "default" {
			return name
		}
	}
	return "default"
}

func (h handlers) setPolicy(op cliapp.OperationContext) (*v.SetRequestAppPolicyResponse, error) {
	policy, ok := policies[strings.ToLower(op.Flag("policy"))]
	if !ok {
		return nil, fmt.Errorf("policy must be auto, ask, off or default")
	}
	resp, err := h.client.SetRequestAppPolicy(context.Background(), connect.NewRequest(&v.SetRequestAppPolicyRequest{AppId: op.Positional("app-id"), Policy: policy}))
	if err != nil {
		return nil, cliapp.WrapAPIError("set the app's policy", err, nil)
	}
	return resp.Msg, nil
}

func policyReport(_ cliapp.OperationContext, msg *v.SetRequestAppPolicyResponse) cliapp.MutationReport {
	app := msg.GetApp()
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("%s: %s.", app.GetDisplayName(), policyName(app.GetEffectivePolicy()))}}
}

func (h handlers) list(op cliapp.OperationContext) (*v.ListTimeRequestsResponse, error) {
	var since int64
	if raw := op.Flag("since-revision"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			return nil, fmt.Errorf("since-revision must be a revision number")
		}
		since = parsed
	}
	resp, err := h.client.ListTimeRequests(context.Background(), connect.NewRequest(&v.ListTimeRequestsRequest{AppId: op.Flag("app-id"), SinceRevision: since}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list the app's requests", err, nil)
	}
	return resp.Msg, nil
}

func listReport(_ cliapp.OperationContext, msg *v.ListTimeRequestsResponse) cliapp.ListReport {
	results := make([]string, 0, len(msg.GetRequests()))
	for _, request := range msg.GetRequests() {
		results = append(results, describe(request))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d request(s); revision %d.", len(results), msg.GetRevision())},
		ResultsHeading: "Requests", Results: results, ListShaped: true, ResultCount: len(results)}
}

func (h handlers) show(op cliapp.OperationContext) (*v.GetTimeRequestResponse, error) {
	resp, err := h.client.GetTimeRequest(context.Background(), connect.NewRequest(&v.GetTimeRequestRequest{
		ExternalId: op.Positional("external-id"), AppId: op.Flag("app-id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("show the request", err, nil)
	}
	return resp.Msg, nil
}

func showReport(_ cliapp.OperationContext, msg *v.GetTimeRequestResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{describe(msg.GetRequest())}}
}

// describe is one request in a line: title, state, and where it went.
func describe(request *v.TimeRequestView) string {
	state := strings.ToLower(strings.TrimPrefix(request.GetState().String(), "TIME_REQUEST_STATE_"))
	line := fmt.Sprintf("%s [%s] %s, %d min", request.GetExternalId(), state, request.GetTitle(), request.GetMinutes())
	for _, block := range request.GetPlacements() {
		line += fmt.Sprintf("; %s %02d:%02d", block.GetLocalDate(), block.GetStartMinute()/60, block.GetStartMinute()%60)
	}
	if reason := request.GetUnfitReason(); reason != "" {
		line += " (" + reason + ")"
	}
	return line
}
