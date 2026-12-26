package costs

import (
	"compute-manager/cli/domains/proof"

	"context"
	"fmt"
	"strings"

	"compute-manager/cli/internal/amount"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	costsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs"
	costsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs/costs_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

type handlers struct {
	client costsconnect.CostsServiceClient
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := proof.NewConnectHTTPClient(core)
	h := &handlers{client: costsconnect.NewCostsServiceClient(httpClient, baseURL)}
	return cliapp.LoadFromManifestPrimitives(manifest, "costs", map[string]cliapp.PrimitiveHandler{
		"CostsService.GetMonth": cliapp.ProtoOperational(h.month, monthReport),
	})
}

func (h *handlers) month(ctx cliapp.OperationContext) (*costsv1.GetMonthResponse, error) {
	response, err := h.client.GetMonth(context.Background(), connect.NewRequest(&costsv1.GetMonthRequest{Month: ctx.Flag("month")}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

var bases = map[sharedv1.Basis]string{
	sharedv1.Basis_BASIS_OUR_COUNT:      "our count",
	sharedv1.Basis_BASIS_PROVIDER_USAGE: "the provider's usage",
	sharedv1.Basis_BASIS_INVOICE:        "the provider's bill",
}

func monthReport(_ cliapp.OperationContext, m *costsv1.GetMonthResponse) cliapp.OperationalReport {
	if m.GetNothingConnected() {
		return cliapp.OperationalReport{Status: []string{"Nothing to pay for yet. Connect an account to see what you already rent."}}
	}
	out := []string{fmt.Sprintf("%s: %s so far, %s by month end if nothing changes. Before tax.", m.GetMonth(), amount.Text(m.GetSoFar()), amount.Text(m.GetLikely()))}
	if m.GetUnused() != nil {
		out = append(out, amount.Text(m.GetUnused())+" went on time nobody used.")
	}
	if m.GetConverted() {
		out = append(out, "Other currencies are converted at each day's rate.")
	}
	for _, apart := range m.GetApart() {
		out = append(out, "Not in the total, because no exchange rate is known: "+amount.Text(apart)+".")
	}
	if m.GetCheckedThrough() != "" {
		out = append(out, "Checked against the providers' own figures up to "+m.GetCheckedThrough()+".")
	}
	for _, p := range m.GetProblems() {
		out = append(out, p.GetSource()+" is not current: "+p.GetReason())
	}
	for _, row := range m.GetRows() {
		out = append(out, strings.Join([]string{row.GetName(), strings.ReplaceAll(row.GetState(), "_", " "), amount.Text(row.GetSoFar()), bases[row.GetBasis()]}, " · "))
	}
	for _, s := range m.GetSavings() {
		out = append(out, "Could save "+amount.Text(s.GetMonthly())+" a month: "+saving(s))
	}
	for _, k := range m.GetKeep() {
		out = append(out, fmt.Sprintf("Keep %s. You pay %s a month and the same one costs %s today.", k.GetName(), amount.Text(k.GetPays()), amount.Text(k.GetToday())))
	}
	return cliapp.OperationalReport{Status: out}
}

func saving(s *costsv1.Saving) string {
	switch s.GetKind() {
	case "unused_computer":
		return "nobody uses " + s.GetSubjectName() + "."
	case "leftover":
		return s.GetSubjectName() + " is left over and still charged."
	case "smaller":
		return "a smaller computer would do for " + s.GetSubjectName() + "."
	}
	return s.GetSubjectName()
}
