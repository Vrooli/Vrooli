// Package activity is the command line view of what needs a person and what
// happened.
package activity

import (
	"compute-manager/cli/domains/proof"

	"context"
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
