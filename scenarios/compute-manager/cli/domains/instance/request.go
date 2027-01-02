package instance

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func (h *handlers) requestCall(ctx cliapp.OperationContext) (*v1.RequestInstanceResponse, error) {
	flag := func(name string) string { return strings.TrimSpace(ctx.Flag(name)) }
	request := &v1.RequestInstanceRequest{IdempotencyKey: flag("idempotency-key"), Provider: flag("provider"), Region: flag("region"), Size: flag("size"), Image: flag("image")}
	if raw := flag("lifetime-seconds"); raw != "" {
		seconds, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || seconds <= 0 {
			return nil, fmt.Errorf("--lifetime-seconds must be a positive whole number")
		}
		request.LifetimeSeconds = seconds
	}
	r, err := h.client.RequestInstance(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}

func (h *handlers) requestReport(_ cliapp.OperationContext, r *v1.RequestInstanceResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Requested compute instance %s.", r.Instance.Id)}}
}

func monthlyPrice(currency string, n int64) string {
	switch currency {
	case "USD", "EUR":
		return fmt.Sprintf("%s %d.%02d", currency, n/100, n%100)
	}
	return fmt.Sprintf("%d %s minor units", n, currency)
}

func (h *handlers) spendCall(ctx cliapp.OperationContext) (*v1.GetSpendReceiptResponse, error) {
	key := strings.TrimSpace(ctx.Positional("key"))
	if key == "" {
		return nil, fmt.Errorf("original request key is required")
	}
	response, err := h.client.GetSpendReceipt(context.Background(), connect.NewRequest(&v1.GetSpendReceiptRequest{IdempotencyKey: key}))
	if err != nil {
		return nil, err
	}
	if response.Msg.GetReceipt().GetIdempotencyKey() != key {
		return nil, fmt.Errorf("spend receipt does not match original request key")
	}
	return response.Msg, nil
}

func (h *handlers) spendReport(_ cliapp.OperationContext, response *v1.GetSpendReceiptResponse) cliapp.OperationalReport {
	r := response.Receipt
	lines := []string{fmt.Sprintf("%s · %s · %s", r.Provider, r.Region, r.Size), "Request " + r.RequestState + " · quote " + r.QuoteState}
	if r.PayerReference != "" {
		lines = append(lines, "Reviewed subscription account "+r.PayerReference)
	}
	if r.InstanceId != "" {
		lines = append(lines, "Instance "+r.InstanceId)
	}
	if r.AdmissionDecision != "" {
		lines = append(lines, "Admission "+r.AdmissionDecision)
	}
	if r.ObservedAt.IsValid() && r.SourceVersion != "" && r.Currency != "" && r.TotalMinorPerMonth >= 0 {
		lines = append(lines, "Reviewed monthly estimate "+monthlyPrice(r.Currency, r.TotalMinorPerMonth)+" · "+r.TaxBasis)
	} else {
		lines = append(lines, "Monthly estimate unavailable")
	}
	for _, reason := range []string{r.QuoteReason, r.AdmissionReason} {
		if reason != "" {
			lines = append(lines, reason)
		}
	}
	if r.RequestState != "fulfilled" && r.RequestState != "refused" && r.RequestState != "abandoned" {
		lines = append(lines, "Outcome unresolved. Keep the original key and check inventory before another purchase.")
	}
	return cliapp.OperationalReport{Status: lines}
}
