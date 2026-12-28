// Package computers is the command line view of every computer.
package computers

import (
	"compute-manager/cli/domains/proof"

	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
)

type handlers struct {
	client  computersconnect.ComputersServiceClient
	pairing pairingconnect.PairingServiceClient
}

// Register builds the computers command group from the manifest.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := proof.NewConnectHTTPClient(core)
	h := &handlers{
		client:  computersconnect.NewComputersServiceClient(httpClient, baseURL),
		pairing: pairingconnect.NewPairingServiceClient(httpClient, baseURL),
	}
	return cliapp.LoadFromManifestPrimitives(manifest, "computers", map[string]cliapp.PrimitiveHandler{
		"ComputersService.ListComputers":  cliapp.ProtoList(h.listCall, h.listReport),
		"ComputersService.GetComputer":    cliapp.ProtoOperational(h.getCall, h.getReport),
		"ComputersService.UpdateComputer": cliapp.ProtoMutation(h.renameCall, h.renameReport),
		"ComputersService.SetUpComputer":  cliapp.ProtoMutation(h.setUpCall, h.setUpReport),
		"ComputersService.RemoveComputer": cliapp.ProtoMutation(h.removeCall, h.removeReport),
		"mark":                            cliapp.ProtoMutation(h.markCall, h.markReport),
		"stay":                            cliapp.ProtoMutation(h.stayCall, h.stayReport),
		"connect":                         cliapp.ProtoMutation(h.codeCall, h.codeReport),
		"waiting":                         cliapp.ProtoList(h.waitingCall, h.waitingReport),
		"approve":                         cliapp.ProtoMutation(h.approveCall, h.approveReport),
		"refuse":                          cliapp.ProtoMutation(h.refuseCall, h.refuseReport),
	})
}

func (h *handlers) listCall(cliapp.OperationContext) (*computersv1.ListComputersResponse, error) {
	response, err := h.client.ListComputers(context.Background(), connect.NewRequest(&computersv1.ListComputersRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list computers", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) listReport(_ cliapp.OperationContext, response *computersv1.ListComputersResponse) cliapp.ListReport {
	results := []string{}
	for _, c := range response.GetComputers() {
		results = append(results, line(c))
	}
	summary := []string{fmt.Sprintf("%d computer(s).", len(results))}
	return cliapp.ListReport{Summary: append(summary, problems(response.GetProblems())...), ResultsHeading: "Computers", Results: results}
}

func (h *handlers) getCall(ctx cliapp.OperationContext) (*computersv1.GetComputerResponse, error) {
	response, err := h.client.GetComputer(context.Background(), connect.NewRequest(&computersv1.GetComputerRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get computer", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) getReport(_ cliapp.OperationContext, response *computersv1.GetComputerResponse) cliapp.OperationalReport {
	c := response.GetComputer()
	status := []string{line(c), marks(c), fmt.Sprintf("%d reading(s) in the last hour.", len(response.GetHistory()))}
	if !c.GetTasksKnown() {
		status = append(status, "tasks not known")
	}
	for _, t := range c.GetTasks() {
		status = append(status, "task "+t.GetTitle()+" · "+t.GetState())
	}
	return cliapp.OperationalReport{Status: append(status, problems(response.GetProblems())...)}
}

func (h *handlers) renameCall(ctx cliapp.OperationContext) (*computersv1.UpdateComputerResponse, error) {
	name := ctx.Positional("name")
	response, err := h.client.UpdateComputer(context.Background(), connect.NewRequest(&computersv1.UpdateComputerRequest{Id: ctx.Positional("id"), Name: &name}))
	if err != nil {
		return nil, cliapp.WrapAPIError("rename computer", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) renameReport(_ cliapp.OperationContext, response *computersv1.UpdateComputerResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"Renamed."}, Changes: []string{line(response.GetComputer())}}
}

// update changes what a person chose for one computer.
func (h *handlers) update(request *computersv1.UpdateComputerRequest, what string) (*computersv1.UpdateComputerResponse, error) {
	response, err := h.client.UpdateComputer(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError(what, err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) markCall(ctx cliapp.OperationContext) (*computersv1.UpdateComputerResponse, error) {
	request := &computersv1.UpdateComputerRequest{Id: ctx.Positional("id")}
	for flag, field := range map[string]**bool{
		"never-suggest": &request.NeverSuggest, "never-run-tasks": &request.NeverRunTasks, "agents": &request.AgentsAllowed,
	} {
		switch value := ctx.Flag(flag); value {
		case "on", "off":
			on := value == "on"
			*field = &on
		case "":
		default:
			return nil, fmt.Errorf("--%s is on or off", flag)
		}
	}
	if request.NeverSuggest == nil && request.NeverRunTasks == nil && request.AgentsAllowed == nil {
		return nil, errors.New("give --never-suggest, --never-run-tasks or --agents, each on or off")
	}
	return h.update(request, "mark computer")
}

func (h *handlers) markReport(_ cliapp.OperationContext, response *computersv1.UpdateComputerResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{marks(response.GetComputer())}, Changes: []string{line(response.GetComputer())}}
}

func (h *handlers) stayCall(ctx cliapp.OperationContext) (*computersv1.UpdateComputerResponse, error) {
	after := false
	return h.update(&computersv1.UpdateComputerRequest{Id: ctx.Positional("id"), RemoveAfterTasks: &after}, "keep computer")
}

func (h *handlers) stayReport(_ cliapp.OperationContext, response *computersv1.UpdateComputerResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{"It stays."}, Changes: []string{line(response.GetComputer())}}
}

// removeCall forgets a computer now, or once its running tasks are done.
func (h *handlers) removeCall(ctx cliapp.OperationContext) (*computersv1.RemoveComputerResponse, error) {
	id := ctx.Positional("id")
	if ctx.BoolFlag("after-tasks") {
		after := true
		if _, err := h.update(&computersv1.UpdateComputerRequest{Id: id, RemoveAfterTasks: &after}, "remove computer"); err != nil {
			return nil, err
		}
		return &computersv1.RemoveComputerResponse{}, nil
	}
	response, err := h.client.RemoveComputer(context.Background(), connect.NewRequest(&computersv1.RemoveComputerRequest{Id: id}))
	if err != nil {
		return nil, cliapp.WrapAPIError("remove computer", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) removeReport(ctx cliapp.OperationContext, _ *computersv1.RemoveComputerResponse) cliapp.MutationReport {
	if ctx.BoolFlag("after-tasks") {
		return cliapp.MutationReport{Result: []string{ctx.Positional("id") + " leaves the list once its running tasks are done. Keep it after all with: compute-manager computers stay " + ctx.Positional("id")}}
	}
	return cliapp.MutationReport{Result: []string{"Removed " + ctx.Positional("id") + "."}}
}

// marks says what a person chose for one computer.
func marks(c *computersv1.Computer) string {
	p, say := c.GetPreferences(), map[bool]string{true: "on", false: "off"}
	return fmt.Sprintf("never suggest %s · never run tasks %s · agents may use it %s", say[p.GetNeverSuggest()], say[p.GetNeverRunTasks()], say[p.GetAgentsAllowed()])
}

func (h *handlers) setUpCall(ctx cliapp.OperationContext) (*computersv1.SetUpComputerResponse, error) {
	response, err := h.client.SetUpComputer(context.Background(), connect.NewRequest(&computersv1.SetUpComputerRequest{Id: ctx.Positional("id"), What: ctx.Positional("what")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("set up computer", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) setUpReport(_ cliapp.OperationContext, response *computersv1.SetUpComputerResponse) cliapp.MutationReport {
	setup := response.GetComputer().GetSetup()
	if setup == nil {
		return cliapp.MutationReport{Result: []string{"Done."}}
	}
	result := []string{strings.TrimSpace(setup.GetState() + " " + setup.GetReason())}
	if setup.GetOpenUrl() != "" {
		result = append(result, "Finish it at "+setup.GetOpenUrl())
	}
	return cliapp.MutationReport{Result: result}
}

// line says one computer. A value that was not read is left out, not shown as
// zero.
func line(c *computersv1.Computer) string {
	parts := []string{c.GetId(), c.GetName(), strings.ToLower(strings.TrimPrefix(c.GetState().String(), "COMPUTER_STATE_"))}
	if r := c.GetReading(); r != nil {
		if r.CpuPercent != nil {
			parts = append(parts, fmt.Sprintf("processor %.0f%%", r.GetCpuPercent()))
		}
		if r.MemoryUsedBytes != nil {
			parts = append(parts, fmt.Sprintf("memory %.1f GB", float64(r.GetMemoryUsedBytes())/1e9))
		}
	}
	if p := c.GetRental().GetProviderName(); p != "" {
		parts = append(parts, p)
	}
	return strings.Join(parts, " · ")
}

func problems(list []*computersv1.SourceProblem) []string {
	var out []string
	for _, p := range list {
		out = append(out, p.GetSource()+" "+p.GetReason())
	}
	return out
}
