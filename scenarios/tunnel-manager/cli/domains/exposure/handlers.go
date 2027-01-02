package exposure

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	exposurev1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/cli-core/cliapp"
)

type handlers struct {
	core   *cliapp.ScenarioApp
	client exposureconnect.ExposureServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{
		core:   core,
		client: exposureconnect.NewExposureServiceClient(httpClient, baseURL),
	}
}

func (h *handlers) exposeCall(ctx cliapp.OperationContext) (*exposurev1.ExposeResponse, error) {
	req := &exposurev1.ExposeRequest{
		Scenario:    ctx.Positional("scenario"),
		RequestedBy: ctx.Flag("requested-by"),
	}
	timing, err := parseTiming(ctx)
	if err != nil {
		return nil, err
	}
	req.TtlSeconds, req.ExpiresAt, req.UntilStopped = timing.seconds, timing.end, timing.indefinite
	req.LocalOwnerId = strings.TrimSpace(ctx.Flag("local-owner-id"))
	resp, err := h.client.Expose(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("expose scenario", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no expose response")
	}
	return resp.Msg, nil
}

func (h *handlers) exposeReport(ctx cliapp.OperationContext, message *exposurev1.ExposeResponse) cliapp.MutationReport {
	scenario := ctx.Positional("scenario")
	result := fmt.Sprintf("Configured access for %s at %s.", scenario, message.PublicUrl)
	changes := []string{
		formatLease(message.Lease),
	}
	if message.LocalPort != 0 {
		changes = append(changes, fmt.Sprintf("Local port: %d (the fixed UI port used by the tunnel).", message.LocalPort))
	}
	if message.PortAssigned {
		changes = append(changes, "Assigned a fixed UI port (the scenario previously declared a range in service.json).")
		result += " Scenario cycled to bind the new port."
	}
	next := []string{
		fmt.Sprintf("`exposure check %s` — check registered exposure", scenario),
		fmt.Sprintf("`exposure unexpose %s` — stop access", scenario),
		"`config credentials-status --verify` — if the URL is unreachable, re-check DNS scope",
	}
	if message.PortAssigned {
		next = append([]string{fmt.Sprintf("`vrooli scenario status %s` — verify it is now on the pinned port", scenario)}, next...)
	}
	return cliapp.MutationReport{
		Result:      []string{result},
		Changes:     changes,
		NextCommand: next,
	}
}

type timing struct {
	seconds    int64
	end        *timestamppb.Timestamp
	indefinite bool
}

func parseTiming(ctx cliapp.OperationContext) (timing, error) {
	var result timing
	chosen := ""
	for _, flag := range []string{"ttl", "ttl-seconds", "expires-at", "until-stopped"} {
		if !ctx.FlagProvided(flag) {
			continue
		}
		if chosen != "" {
			return timing{}, fmt.Errorf("choose only one of --ttl, --ttl-seconds, --expires-at or --until-stopped")
		}
		chosen = flag
	}
	switch chosen {
	case "ttl":
		d, err := time.ParseDuration(strings.TrimSpace(ctx.Flag(chosen)))
		if err != nil || d <= 0 || d%time.Second != 0 {
			return timing{}, fmt.Errorf("--ttl requires a positive duration in whole seconds, such as 30m or 2h")
		}
		result.seconds = int64(d / time.Second)
	case "ttl-seconds":
		n, err := strconv.ParseInt(strings.TrimSpace(ctx.Flag(chosen)), 10, 64)
		if err != nil || n < 1 || n > int64((1<<63-1)/time.Second) {
			return timing{}, fmt.Errorf("--ttl-seconds requires a positive number of seconds within duration limits")
		}
		result.seconds = n
	case "expires-at":
		end, err := time.Parse(time.RFC3339, strings.TrimSpace(ctx.Flag(chosen)))
		if err != nil || !end.After(time.Now()) || timestamppb.New(end).CheckValid() != nil {
			return timing{}, fmt.Errorf("--expires-at requires a future RFC 3339 timestamp with a time zone")
		}
		result.end = timestamppb.New(end)
	case "until-stopped":
		result.indefinite = ctx.BoolFlag(chosen)
	}
	return result, nil
}

func (h *handlers) localCall(ctx cliapp.OperationContext) (*exposurev1.CheckLocalAppResponse, error) {
	port, err := strconv.ParseUint(ctx.Positional("port"), 10, 16)
	if err != nil || port == 0 {
		return nil, fmt.Errorf("port must be between 1 and 65535")
	}
	resp, err := h.client.CheckLocalApp(context.Background(), connect.NewRequest(&exposurev1.CheckLocalAppRequest{Port: int32(port)}))
	if err != nil {
		return nil, cliapp.WrapAPIError("check local app", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.OwnerId == "" {
		return nil, fmt.Errorf("server did not identify the listener")
	}
	return resp.Msg, nil
}

func (h *handlers) localReport(ctx cliapp.OperationContext, msg *exposurev1.CheckLocalAppResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("127.0.0.1:%s returned HTTP %d.", ctx.Positional("port"), msg.Status)}, ResultsHeading: "Listener owner ID", Results: []string{msg.OwnerId}, RetrievalHints: []string{"Use --local-owner-id with exposure expose for this saved app. Repeat the check if the process changes."}}
}

// unexpose retracts a scenario's exposure by name — a thin alias over the
// ExposureService.Unexpose RPC (the server finds the active lease and revokes
// it, retracting ingress and the TM-created DNS record). No business logic
// lives here: the lookup-and-revoke is server-side.
func (h *handlers) unexposeCall(ctx cliapp.OperationContext) (*exposurev1.UnexposeResponse, error) {
	scenario := strings.TrimSpace(ctx.Positional("scenario"))
	if scenario == "" {
		return nil, fmt.Errorf("scenario is required")
	}
	resp, err := h.client.Unexpose(context.Background(), connect.NewRequest(&exposurev1.UnexposeRequest{Scenario: scenario}))
	if err != nil {
		return nil, cliapp.WrapAPIError("unexpose scenario", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no unexpose response")
	}
	return resp.Msg, nil
}

func (h *handlers) unexposeReport(ctx cliapp.OperationContext, message *exposurev1.UnexposeResponse) cliapp.MutationReport {
	scenario := ctx.Positional("scenario")
	msg := fmt.Sprintf("Withdrew access for %s (lease %s).", scenario, message.LeaseId)
	if !message.Retracted {
		msg = fmt.Sprintf("Lease %s for %s is closed. No route was retracted.", message.LeaseId, scenario)
	}
	return cliapp.MutationReport{Result: []string{msg}}
}

func (h *handlers) extendCall(ctx cliapp.OperationContext) (*exposurev1.ExtendLeaseResponse, error) {
	req := &exposurev1.ExtendLeaseRequest{LeaseId: ctx.Positional("lease_id")}
	timing, err := parseTiming(ctx)
	if err != nil {
		return nil, err
	}
	req.TtlSeconds, req.ExpiresAt, req.UntilStopped = timing.seconds, timing.end, timing.indefinite
	resp, err := h.client.ExtendLease(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("extend lease", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Lease == nil {
		return nil, fmt.Errorf("server returned no lease")
	}
	return resp.Msg, nil
}

func (h *handlers) extendReport(_ cliapp.OperationContext, message *exposurev1.ExtendLeaseResponse) cliapp.MutationReport {
	return cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Updated lease %s.", message.Lease.Id)},
		Changes: []string{formatLease(message.Lease)},
	}
}

func (h *handlers) revokeCall(ctx cliapp.OperationContext) (*exposurev1.RevokeLeaseResponse, error) {
	id := ctx.Positional("lease_id")
	resp, err := h.client.RevokeLease(context.Background(), connect.NewRequest(&exposurev1.RevokeLeaseRequest{LeaseId: id}))
	if err != nil {
		return nil, cliapp.WrapAPIError("revoke lease", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no revoke response")
	}
	return resp.Msg, nil
}

func (h *handlers) revokeReport(ctx cliapp.OperationContext, message *exposurev1.RevokeLeaseResponse) cliapp.MutationReport {
	id := ctx.Positional("lease_id")
	msg := fmt.Sprintf("Withdrew access for lease %s.", id)
	if !message.Retracted {
		msg = fmt.Sprintf("Lease %s is closed. No route was retracted.", id)
	}
	return cliapp.MutationReport{Result: []string{msg}}
}

func (h *handlers) leasesCall(ctx cliapp.OperationContext) (*exposurev1.ListLeasesResponse, error) {
	status, err := leaseStatusFlag(ctx.Flag("status"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.ListLeases(context.Background(), connect.NewRequest(&exposurev1.ListLeasesRequest{Status: status}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list leases", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no leases response")
	}
	return resp.Msg, nil
}

func (h *handlers) leasesReport(_ cliapp.OperationContext, msg *exposurev1.ListLeasesResponse) cliapp.ListReport {
	results := make([]string, 0, len(msg.Leases))
	for _, l := range msg.Leases {
		results = append(results, formatLease(l))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Found %d lease(s).", len(msg.Leases))},
		ResultsHeading: "Leases",
		Results:        results,
	}
}

func (h *handlers) listCall(_ cliapp.OperationContext) (*exposurev1.ListExposuresResponse, error) {
	resp, err := h.client.ListExposures(context.Background(), connect.NewRequest(&exposurev1.ListExposuresRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list exposures", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no exposures response")
	}
	return resp.Msg, nil
}

func (h *handlers) listReport(_ cliapp.OperationContext, msg *exposurev1.ListExposuresResponse) cliapp.ListReport {
	results := make([]string, 0, len(msg.Exposures))
	for _, e := range msg.Exposures {
		results = append(results, formatExposure(e))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Found %d exposure(s).", len(msg.Exposures))},
		ResultsHeading: "Exposures",
		Results:        results,
	}
}

func (h *handlers) checkCall(ctx cliapp.OperationContext) (*exposurev1.IsExposedResponse, error) {
	scenario := ctx.Positional("scenario")
	resp, err := h.client.IsExposed(context.Background(), connect.NewRequest(&exposurev1.IsExposedRequest{Scenario: scenario}))
	if err != nil {
		return nil, cliapp.WrapAPIError("check exposure", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no exposure status")
	}
	return resp.Msg, nil
}

func (h *handlers) checkReport(ctx cliapp.OperationContext, msg *exposurev1.IsExposedResponse) cliapp.ListReport {
	scenario := ctx.Positional("scenario")
	line := fmt.Sprintf("%s is NOT exposed.", scenario)
	if msg.Exposed {
		line = fmt.Sprintf("%s is exposed at %s.", scenario, msg.PublicUrl)
	}
	return cliapp.ListReport{
		Summary:        []string{line},
		ResultsHeading: "Exposure",
		Results:        []string{line},
	}
}

func (h *handlers) reconcileCall(_ cliapp.OperationContext) (*exposurev1.ReconcileResponse, error) {
	resp, err := h.client.Reconcile(context.Background(), connect.NewRequest(&exposurev1.ReconcileRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("reconcile exposure", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("server returned no reconcile response")
	}
	return resp.Msg, nil
}

func (h *handlers) reconcileReport(_ cliapp.OperationContext, msg *exposurev1.ReconcileResponse) cliapp.MutationReport {
	return cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Completed %d lease withdrawal(s).", msg.LeasesReaped)},
	}
}

func leaseStatusFlag(v string) (exposurev1.LeaseStatus, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return exposurev1.LeaseStatus_LEASE_STATUS_UNSPECIFIED, nil
	case "active":
		return exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE, nil
	case "closing":
		return exposurev1.LeaseStatus_LEASE_STATUS_CLOSING, nil
	case "expired":
		return exposurev1.LeaseStatus_LEASE_STATUS_EXPIRED, nil
	case "revoked":
		return exposurev1.LeaseStatus_LEASE_STATUS_REVOKED, nil
	default:
		return exposurev1.LeaseStatus_LEASE_STATUS_UNSPECIFIED, fmt.Errorf("unknown status %q (use active, closing, expired, or revoked)", v)
	}
}

func formatLease(l *exposurev1.Lease) string {
	if l == nil {
		return "(nil)"
	}
	status := strings.ToLower(strings.TrimPrefix(l.Status.String(), "LEASE_STATUS_"))
	expires := "deadline unavailable"
	if l.UntilStopped {
		expires = "until stopped"
	} else if l.ExpiresAt != nil {
		expires = "expires " + l.ExpiresAt.AsTime().Format(time.RFC3339)
	}
	return fmt.Sprintf("%s — %s [%s, %s, extended %d, id=%s]",
		l.Scenario, l.RequestedBy, status, expires, l.ExtendedCount, l.Id)
}

func formatExposure(e *exposurev1.Exposure) string {
	if e == nil {
		return "(nil)"
	}
	state := "enabled"
	if !e.Enabled {
		state = "disabled"
	}
	if e.Lease != nil {
		state += ", " + formatLease(e.Lease)
	}
	return fmt.Sprintf("%s — %s :%d [%s, %s]", e.Scenario, e.PublicUrl, e.LocalPort, e.Tier, state)
}
