package work

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	"google.golang.org/protobuf/encoding/protojson"
)

func (h *handlers) getPrerequisites(op cliapp.OperationContext) (*v.WorkPrerequisitesView, error) {
	response, err := h.client.GetWorkPrerequisites(context.Background(), connect.NewRequest(&v.GetWorkPrerequisitesRequest{WorkItemId: op.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read prerequisites", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) setPrerequisites(op cliapp.OperationContext) (*v.WorkPrerequisitesView, error) {
	revision, err := strconv.ParseInt(op.Flag("revision"), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("revision must be an integer: %w", err)
	}
	var raw []json.RawMessage
	if err := json.Unmarshal([]byte(op.Flag("prerequisites-json")), &raw); err != nil || raw == nil {
		return nil, fmt.Errorf("prerequisites-json must be a JSON array")
	}
	in := &v.SetWorkPrerequisitesRequest{WorkItemId: op.Positional("id"), ExpectedRevision: revision, IdempotencyKey: op.Flag("idempotency-key")}
	for _, entry := range raw {
		next := &v.WorkPrerequisite{}
		if err := protojson.Unmarshal(entry, next); err != nil {
			return nil, fmt.Errorf("invalid prerequisite: %w", err)
		}
		in.Prerequisites = append(in.Prerequisites, next)
	}
	response, err := h.client.SetWorkPrerequisites(context.Background(), connect.NewRequest(in))
	if err != nil {
		return nil, cliapp.WrapAPIError("replace prerequisites", err, nil)
	}
	return response.Msg, nil
}

func prerequisiteRows(view *v.WorkPrerequisitesView) []string {
	out := make([]string, 0, len(view.Prerequisites))
	for _, row := range view.Prerequisites {
		edge := row.Dependency
		name := edge.GetWorkItemId()
		if wait := edge.GetPassiveWait(); wait != nil {
			name = wait.Label + " (passive wait)"
		}
		if row.ReleasedAt != "" {
			out = append(out, fmt.Sprintf("%s — %s; release %s", name, row.State, row.ReleasedAt))
		} else {
			out = append(out, fmt.Sprintf("%s — %s", name, row.State))
		}
	}
	return out
}

func (h *handlers) prerequisitesReport(_ cliapp.OperationContext, view *v.WorkPrerequisitesView) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Prerequisites revision %d.", view.Revision)}, ResultsHeading: "Prerequisites", Results: prerequisiteRows(view)}
}

func (h *handlers) setPrerequisitesReport(_ cliapp.OperationContext, view *v.WorkPrerequisitesView) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Saved prerequisites revision %d.", view.Revision)}, Changes: prerequisiteRows(view)}
}
