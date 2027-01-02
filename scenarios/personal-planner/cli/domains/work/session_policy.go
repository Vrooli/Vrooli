package work

import (
	"context"
	"fmt"
	"strconv"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	workv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/work"
	"google.golang.org/protobuf/encoding/protojson"
)

func (h *handlers) getSessionPolicy(op cliapp.OperationContext) (*workv1.WorkSessionPolicyView, error) {
	response, err := h.client.GetWorkSessionPolicy(context.Background(), connect.NewRequest(&workv1.GetWorkSessionPolicyRequest{WorkItemId: op.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read session policy", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) setSessionPolicy(op cliapp.OperationContext) (*workv1.WorkSessionPolicyView, error) {
	revision, err := strconv.ParseInt(op.Flag("revision"), 10, 64)
	if err != nil || revision < 0 {
		return nil, fmt.Errorf("revision must be a nonnegative integer")
	}
	clear, policyJSON := op.BoolFlag("clear"), op.Flag("policy-json")
	if clear == (policyJSON != "") {
		return nil, fmt.Errorf("choose either --policy-json or --clear")
	}
	request := &workv1.SetWorkSessionPolicyRequest{WorkItemId: op.Positional("id"), ExpectedRevision: &revision}
	if clear {
		request.Change = &workv1.SetWorkSessionPolicyRequest_Clear{Clear: true}
	} else {
		policy := &workv1.SessionPolicy{}
		if err := protojson.Unmarshal([]byte(policyJSON), policy); err != nil {
			return nil, fmt.Errorf("invalid policy-json: %w", err)
		}
		request.Change = &workv1.SetWorkSessionPolicyRequest_Policy{Policy: policy}
	}
	response, err := h.client.SetWorkSessionPolicy(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("update session policy", err, nil)
	}
	return response.Msg, nil
}

func sessionPolicyRows(view *workv1.WorkSessionPolicyView) []string {
	if view.Policy == nil {
		return []string{"No saved session policy."}
	}
	policy := view.Policy
	maximum := "No maximum continuous effort"
	if policy.MaximumMinutes > 0 {
		maximum = fmt.Sprintf("Maximum continuous effort: %d minutes", policy.MaximumMinutes)
	}
	return []string{
		fmt.Sprintf("Minimum and preferred sessions: %d and %d minutes", policy.MinimumMinutes, policy.PreferredMinutes),
		maximum,
		fmt.Sprintf("Setup per session: %d minutes", policy.SetupMinutes),
		fmt.Sprintf("Split work: %t", policy.AllowSplit),
		fmt.Sprintf("Allow shorter final chunk: %t", policy.AllowShortFinal),
	}
}

func (h *handlers) sessionPolicyReport(_ cliapp.OperationContext, view *workv1.WorkSessionPolicyView) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Session policy revision %d.", view.Revision)}, ResultsHeading: "Session policy", Results: sessionPolicyRows(view)}
}

func (h *handlers) setSessionPolicyReport(_ cliapp.OperationContext, view *workv1.WorkSessionPolicyView) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Updated session policy at revision %d.", view.Revision)}, Changes: sessionPolicyRows(view)}
}
