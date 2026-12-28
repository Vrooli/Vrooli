package computers

// Connecting a computer a person already has. Bridge owns joining; the app
// passes these three calls on to it, with the owner's own proof.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
)

func (h *handlers) codeCall(cliapp.OperationContext) (*pairingv1.IssuePairingCodeResponse, error) {
	response, err := h.pairing.IssuePairingCode(context.Background(), connect.NewRequest(&pairingv1.IssuePairingCodeRequest{Short: true}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get a code", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) codeReport(_ cliapp.OperationContext, response *pairingv1.IssuePairingCodeResponse) cliapp.MutationReport {
	result := []string{"Code: " + response.GetCode()}
	if at := response.GetExpiresAt(); at != nil {
		result = append(result, "It works once, until "+at.AsTime().UTC().Format(time.RFC3339)+".")
	}
	return cliapp.MutationReport{
		Result:  result,
		Changes: []string{"Install Vrooli on the other computer, choose to join one you have, and type the code.", "Then compare its three words: compute-manager computers waiting"},
	}
}

func (h *handlers) waitingCall(cliapp.OperationContext) (*pairingv1.ListPairingRequestsResponse, error) {
	response, err := h.pairing.ListPairingRequests(context.Background(), connect.NewRequest(&pairingv1.ListPairingRequestsRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("see who asks to join", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) waitingReport(_ cliapp.OperationContext, response *pairingv1.ListPairingRequestsResponse) cliapp.ListReport {
	results := []string{}
	for _, r := range response.GetRequests() {
		line := r.GetId() + " · " + r.GetName() + " · words: " + strings.Join(r.GetConfirmationWords(), " ")
		if name := r.GetLooksLikeNodeName(); r.GetLooksLikeNodeId() != "" {
			line += " · looks like " + name + ", which was here before: say --same-as-before or --another"
		}
		results = append(results, line)
	}
	summary := []string{fmt.Sprintf("%d computer(s) ask to join.", len(results))}
	if len(results) > 0 {
		summary = append(summary, "Approve only if the words are the ones that computer shows.")
	}
	return cliapp.ListReport{Summary: summary, ResultsHeading: "Asking to join", Results: results}
}

// request is the one that waits under this id, with what may be granted.
func (h *handlers) request(ctx cliapp.OperationContext) (*pairingv1.PairingRequest, []*pairingv1.PermissionPreset, error) {
	list, err := h.waitingCall(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range list.GetRequests() {
		if r.GetId() == ctx.Positional("request") {
			return r, list.GetPresets(), nil
		}
	}
	return nil, nil, errors.New("no computer asks to join under that id")
}

func (h *handlers) approveCall(ctx cliapp.OperationContext) (*pairingv1.ApprovePairingResponse, error) {
	words := ctx.FlagValues("word")
	if len(words) == 0 {
		return nil, errors.New("give --word once for each word the other computer shows")
	}
	request, presets, err := h.request(ctx)
	if err != nil {
		return nil, err
	}
	same, another := ctx.BoolFlag("same-as-before"), ctx.BoolFlag("another")
	before := request.GetLooksLikeNodeId()
	switch {
	case same && another:
		return nil, errors.New("give --same-as-before or --another, not both")
	case same && before == "":
		return nil, errors.New("it does not look like a computer that was here before")
	case before != "" && !same && !another:
		return nil, fmt.Errorf("it looks like %s, which was here before: give --same-as-before or --another", request.GetLooksLikeNodeName())
	}
	if len(presets) == 0 {
		return nil, errors.New("Bridge did not say what a computer may be allowed")
	}
	// The first preset only looks, the last may do everything.
	preset := presets[len(presets)-1]
	if ctx.BoolFlag("only-look") {
		preset = presets[0]
	}
	approval := &pairingv1.ApprovePairingRequest{RequestId: request.GetId(), Approve: true, Scopes: preset.GetScopes(), ConfirmationWords: words}
	if same {
		approval.SameComputerAsNodeId = before
	}
	return h.answer(approval)
}

func (h *handlers) refuseCall(ctx cliapp.OperationContext) (*pairingv1.ApprovePairingResponse, error) {
	return h.answer(&pairingv1.ApprovePairingRequest{RequestId: ctx.Positional("request")})
}

func (h *handlers) answer(request *pairingv1.ApprovePairingRequest) (*pairingv1.ApprovePairingResponse, error) {
	response, err := h.pairing.ApprovePairing(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("answer the request to join", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) approveReport(_ cliapp.OperationContext, response *pairingv1.ApprovePairingResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Connected. It is node:" + response.GetNodeId() + "."}}
}

func (h *handlers) refuseReport(cliapp.OperationContext, *pairingv1.ApprovePairingResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Nothing was added."}}
}
