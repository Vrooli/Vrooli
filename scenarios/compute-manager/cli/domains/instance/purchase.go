package instance

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func selection(ctx cliapp.OperationContext, preview bool) (*v1.RequestInstanceRequest, error) {
	flag := func(name string) string { return strings.TrimSpace(ctx.Flag(name)) }
	s := &v1.RequestInstanceRequest{IdempotencyKey: flag("idempotency-key"), Provider: flag("provider"), Region: flag("region"), Size: flag("size"), Image: flag("image")}
	if !preview {
		s.ReviewDigest = flag("review-digest")
	}
	cloud := preview || s.ReviewDigest != "" || strings.EqualFold(s.Provider, "hetzner") || strings.EqualFold(s.Provider, "digitalocean")
	if raw := flag("lifetime-seconds"); raw != "" || cloud {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || (cloud && n <= 0) {
			return nil, fmt.Errorf("--lifetime-seconds must be a positive whole number for cloud rentals")
		}
		s.LifetimeSeconds = n
	}
	if cloud {
		for _, name := range []string{"idempotency-key", "provider", "region", "size", "image"} {
			if flag(name) == "" {
				return nil, fmt.Errorf("--%s is required for cloud rentals", name)
			}
		}
		if !preview && s.ReviewDigest == "" {
			return nil, fmt.Errorf("run instance preview with these flags and review the cost before supplying --review-digest")
		}
	}
	return s, nil
}

func (h *handlers) previewCall(ctx cliapp.OperationContext) (*v1.PreviewInstanceResponse, error) {
	s, err := selection(ctx, true)
	if err != nil {
		return nil, err
	}
	r, err := h.client.PreviewInstance(context.Background(), connect.NewRequest(&v1.PreviewInstanceRequest{Selection: s}))
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}

func monthlyPrice(currency string, n int64) string {
	switch currency {
	case "USD", "EUR":
		return fmt.Sprintf("%s %d.%02d", currency, n/100, n%100)
	}
	return fmt.Sprintf("%d %s minor units", n, currency)
}

func (h *handlers) previewReport(_ cliapp.OperationContext, p *v1.PreviewInstanceResponse) cliapp.OperationalReport {
	now := time.Now().UTC()
	validLifetime := p.LifetimeSeconds > 0 && p.LifetimeSeconds <= math.MaxInt64/int64(time.Second)
	withinLimit := p.WithinCap && p.CapMonthlyMinor > 0 && p.TotalMinorPerMonth >= 0 && p.TotalMinorPerMonth <= p.CapMonthlyMinor &&
		p.ServerMinorPerMonth >= 0 && p.Ipv4MinorPerMonth >= 0 && p.TotalMinorPerMonth-p.ServerMinorPerMonth == p.Ipv4MinorPerMonth
	money := func(n int64) string { return monthlyPrice(p.Currency, n) }
	report := cliapp.OperationalReport{Status: []string{
		fmt.Sprintf("%s · %s · %s · %s · %d seconds", p.Provider, p.Region, p.Size, p.Image, p.LifetimeSeconds),
		fmt.Sprintf("Provider estimate per month (%s) · server %s + IPv4 %s = %s", p.TaxBasis, money(p.ServerMinorPerMonth), money(p.Ipv4MinorPerMonth), money(p.TotalMinorPerMonth)),
		fmt.Sprintf("Monthly rate cap %s · within cap %t", money(p.CapMonthlyMinor), withinLimit),
		"No order placed. Charges can continue until the provider releases the instance.",
	}}
	if p.PayerReference != "" {
		report.Status = append(report.Status, "Subscription account reference "+p.PayerReference)
	}
	if validLifetime {
		report.Status = append(report.Status,
			fmt.Sprintf("Subscription hold if ordered: %d compute minutes. The catalogue does not provide a run total.", (p.LifetimeSeconds+59)/60),
			"Estimated cleanup if ordered now "+now.Add(time.Duration(p.LifetimeSeconds)*time.Second).Format(time.RFC3339),
			"Taxes, extra traffic and optional services can change the bill.")
	}
	if p.ObservedAt.IsValid() {
		report.Status = append(report.Status, fmt.Sprintf("Price observed %s · %s %s", p.ObservedAt.AsTime().Format(time.RFC3339), p.SourceUrl, p.SourceVersion))
	}
	if p.ExpiresAt.IsValid() {
		report.Status = append(report.Status, "Review expires "+p.ExpiresAt.AsTime().Format(time.RFC3339))
	}
	if !p.PurchaseReady || !validLifetime || !withinLimit || p.ReviewDigest == "" || !p.ExpiresAt.IsValid() || !p.ExpiresAt.AsTime().After(now) {
		report.Status = append(report.Status, strings.TrimSpace("Purchase unavailable. "+p.UnavailableReason))
	} else {
		report.NextSteps = []string{"If you approve, run instance request before expiry with the same flags and retry key plus --review-digest " + p.ReviewDigest}
	}
	return report
}

func (h *handlers) requestCall(ctx cliapp.OperationContext) (*v1.RequestInstanceResponse, error) {
	s, err := selection(ctx, false)
	if err != nil {
		return nil, err
	}
	r, err := h.client.RequestInstance(context.Background(), connect.NewRequest(s))
	if err != nil && s.ReviewDigest != "" && connect.CodeOf(err) != connect.CodeAborted {
		return nil, fmt.Errorf("check instance spend-receipt with the original key %q before submitting another order: %w", s.IdempotencyKey, err)
	}
	if err != nil {
		return nil, err
	}
	return r.Msg, nil
}
func (h *handlers) requestReport(_ cliapp.OperationContext, r *v1.RequestInstanceResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Requested compute instance %s.", r.Instance.Id)}}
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
