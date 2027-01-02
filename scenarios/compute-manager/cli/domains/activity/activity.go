// Package activity is the command line view of what needs a person and what
// happened.
package activity

import (
	"compute-manager/cli/domains/proof"

	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity"
	activityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity/activity_v1connect"
)

type handlers struct {
	client activityconnect.ActivityServiceClient
}

// Register builds the flat activity command from the manifest.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := proof.NewConnectHTTPClient(core)
	h := &handlers{client: activityconnect.NewActivityServiceClient(httpClient, baseURL)}
	return cliapp.LoadFromManifestPrimitives(manifest, "activity", map[string]cliapp.PrimitiveHandler{
		"ActivityService.ListActivity": cliapp.ProtoList(h.call, h.report),
		"ActivityService.GetNotices":   cliapp.ProtoOperational(h.noticesCall, h.noticesReport),
		"ActivityService.SetNotices":   cliapp.ProtoMutation(h.setNoticesCall, h.setNoticesReport),
	})
}

func (h *handlers) call(ctx cliapp.OperationContext) (*activityv1.ListActivityResponse, error) {
	request := &activityv1.ListActivityRequest{}
	if value := ctx.Flag("limit"); value != "" {
		limit, err := strconv.ParseInt(value, 10, 32)
		if err != nil || limit < 1 {
			return nil, fmt.Errorf("--limit is a number from 1 to 200")
		}
		request.Limit = int32(limit)
	}
	response, err := h.client.ListActivity(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("list activity", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) report(_ cliapp.OperationContext, response *activityv1.ListActivityResponse) cliapp.ListReport {
	results := []string{}
	for _, e := range response.GetNeedsYou() {
		results = append(results, "needs you · "+line(e))
	}
	for _, e := range response.GetHappened() {
		results = append(results, line(e))
	}
	summary := []string{fmt.Sprintf("%d thing(s) need you.", len(response.GetNeedsYou()))}
	for _, p := range response.GetProblems() {
		summary = append(summary, "not read: "+p.GetSource()+" ("+p.GetReason()+")")
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Activity", Results: results}
}

func (h *handlers) noticesCall(cliapp.OperationContext) (*activityv1.GetNoticesResponse, error) {
	response, err := h.client.GetNotices(context.Background(), connect.NewRequest(&activityv1.GetNoticesRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read the phone notices", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) noticesReport(_ cliapp.OperationContext, response *activityv1.GetNoticesResponse) cliapp.OperationalReport {
	return cliapp.OperationalReport{Status: notices(response.GetNotices())}
}

// setNoticesCall changes the choices that were given and leaves the others.
func (h *handlers) setNoticesCall(ctx cliapp.OperationContext) (*activityv1.SetNoticesResponse, error) {
	now, err := h.noticesCall(ctx)
	if err != nil {
		return nil, err
	}
	wanted, given := now.GetNotices(), 0
	if wanted == nil {
		wanted = &activityv1.Notices{}
	}
	for flag, choice := range map[string]*bool{"needs-you": &wanted.NeedsYou, "rental-ended": &wanted.RentalEnded, "savings": &wanted.Savings} {
		switch value := ctx.Flag(flag); value {
		case "on", "off":
			*choice, given = value == "on", given+1
		case "":
		default:
			return nil, fmt.Errorf("--%s is on or off", flag)
		}
	}
	if given == 0 {
		return nil, errors.New("give --needs-you, --rental-ended or --savings, each on or off")
	}
	response, err := h.client.SetNotices(context.Background(), connect.NewRequest(&activityv1.SetNoticesRequest{Notices: wanted}))
	if err != nil {
		return nil, cliapp.WrapAPIError("choose the phone notices", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) setNoticesReport(_ cliapp.OperationContext, response *activityv1.SetNoticesResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: notices(response.GetNotices())}
}

func notices(n *activityv1.Notices) []string {
	say := map[bool]string{true: "on", false: "off"}
	out := []string{
		"Something needs you: " + say[n.GetNeedsYou()],
		"A rental ended: " + say[n.GetRentalEnded()],
		"A way to save: " + say[n.GetSavings()],
	}
	if to := n.GetDestination(); to != "" {
		out = append(out, "Sent to "+to)
	}
	if why := n.GetUnavailableReason(); why != "" {
		out = append(out, "Cannot be sent: "+why)
	}
	return out
}

func line(e *activityv1.Entry) string {
	var parts []string
	if e.GetAt() != nil {
		parts = append(parts, e.GetAt().AsTime().UTC().Format(time.RFC3339))
	}
	for _, part := range []string{e.GetKind(), e.GetSubjectName(), e.GetDetail()} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, " · ")
}
