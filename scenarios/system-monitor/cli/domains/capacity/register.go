package capacity

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	capacitypb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	capacityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"

	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"system-monitor/cli/internal/support"
)

// Register exposes the capacity governance commands. They are read-only over the
// platform claim ledger (overview/claims/reconcile/policy get) plus a single
// policy mutation (policy set). Claim mutation flows through `vrooli capacity`,
// never this scenario CLI.
func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	h := newHandlers(core)
	return cliapp.SubcommandGroup{
		Name:        "capacity",
		Description: "Inspect the host capacity claim ledger and tune policy levers",
		NeedsAPI:    true,
		Subcommands: []cliapp.Command{
			{Name: "check", Description: "Preview local batch fit without claiming capacity", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "duration-minutes", Description: "Estimate later windows for a run of 1–1440 minutes"}, {Name: "cpu-millis", Description: "Required millicores (1000 per core)"}, {Name: "memory-mib", Description: "Required RAM in MiB"}, {Name: "gpu-index", Description: "Optional GPU device index"}, {Name: "gpu-memory-mib", Description: "Required VRAM in MiB when selecting a GPU"}}}, RunCtx: h.check},
			{Name: "overview", Description: "Show per-GPU contention and the active claim table", RunCtx: h.overview},
			{Name: "claims", Description: "List capacity claims (--owner, --active)", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "owner", Description: "Filter to a single owner id"}, {Name: "active", Description: "Only show active claims", Bool: true}}}, RunCtx: h.claims},
			{Name: "reconcile", Description: "Classify observed GPU consumers against the ledger", RunCtx: h.reconcile},
			{Name: "policy", Description: "Show or set capacity policy levers (get|set)", Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "action", Description: "get or set"}, {Name: "key", Description: "Policy lever key"}, {Name: "value", Description: "Policy lever value"}}}, RunCtx: h.policy},
		},
	}
}

type handlers struct {
	client capacityconnect.CapacityServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{
		client: capacityconnect.NewCapacityServiceClient(httpClient, baseURL),
	}
}

func (h *handlers) overview(ctx cliapp.RunContext) error {
	resp, err := h.client.GetCapacityOverview(context.Background(), connect.NewRequest(&capacitypb.GetCapacityOverviewRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("get capacity overview", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no capacity overview")
	}

	gpuGroups := make([]cliapp.TriageGroup, 0, len(resp.Msg.GetGpus()))
	for _, g := range resp.Msg.GetGpus() {
		gpuGroups = append(gpuGroups, cliapp.TriageGroup{
			Heading: fmt.Sprintf("GPU %d (%s)", g.GetIndex(), support.FormatMaybeString(g.GetName(), "unknown")),
			Items:   gpuReadings(g),
		})
	}
	if len(gpuGroups) == 0 {
		gpuGroups = append(gpuGroups, cliapp.TriageGroup{Heading: "GPUs", Items: []string{"(no GPUs detected)"}})
	}
	gpuGroups = append(gpuGroups, cliapp.TriageGroup{Heading: "Active claims", Items: claimLines(resp.Msg.GetClaims())})

	status := []string{
		fmt.Sprintf("%d active claim(s) across %d GPU(s).", len(resp.Msg.GetClaims()), len(resp.Msg.GetGpus())),
		fmt.Sprintf("Capacity sensing: %s", support.BoolString(resp.Msg.GetSensingAvailable(), "available", "unavailable")),
	}
	for _, warn := range resp.Msg.GetWarnings() {
		status = append(status, "⚠ "+warn)
	}

	return renderProtoOperational(ctx, resp.Msg, cliapp.OperationalReport{
		Status: status,
		Triage: gpuGroups,
		NextSteps: []string{
			"system-monitor capacity reconcile",
			"system-monitor capacity claims --active",
			"system-monitor capacity policy get",
		},
	})
}

func (h *handlers) claims(ctx cliapp.RunContext) error {
	resp, err := h.client.ListCapacityClaims(context.Background(), connect.NewRequest(&capacitypb.ListCapacityClaimsRequest{
		OwnerId:    strings.TrimSpace(ctx.Flag("owner")),
		ActiveOnly: ctx.BoolFlag("active"),
	}))
	if err != nil {
		return cliapp.WrapAPIError("list capacity claims", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no capacity claims")
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d claim(s).", len(resp.Msg.GetClaims()))},
		ResultsHeading: "Claims",
		Results:        claimLines(resp.Msg.GetClaims()),
		RetrievalHints: []string{"system-monitor capacity overview", "system-monitor capacity reconcile"},
	})
}

func (h *handlers) reconcile(ctx cliapp.RunContext) error {
	resp, err := h.client.ReconcileCapacity(context.Background(), connect.NewRequest(&capacitypb.ReconcileCapacityRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("reconcile capacity", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no capacity reconciliation")
	}

	lines := make([]string, 0, len(resp.Msg.GetFindings()))
	warnCount := 0
	for _, f := range resp.Msg.GetFindings() {
		marker := " "
		if f.GetSeverity() == "warn" {
			marker = "⚠"
			warnCount++
		}
		lines = append(lines, fmt.Sprintf("%s [%s] %s", marker, strings.ToUpper(f.GetClass()), f.GetMessage()))
	}
	if len(lines) == 0 {
		lines = append(lines, "No GPU consumers above the tracking threshold.")
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d finding(s), %d warning(s).", len(resp.Msg.GetFindings()), warnCount)},
		ResultsHeading: "Reconciliation",
		Results:        lines,
		RetrievalHints: []string{"system-monitor capacity claims --active", "system-monitor capacity policy get"},
	})
}

func (h *handlers) policy(ctx cliapp.RunContext) error {
	action := strings.TrimSpace(ctx.Positional("action"))
	switch action {
	case "get", "":
		return h.policyGet(ctx)
	case "set":
		return h.policySet(ctx)
	default:
		return fmt.Errorf("usage: system-monitor capacity policy <get|set>")
	}
}

func (h *handlers) policyGet(ctx cliapp.RunContext) error {
	resp, err := h.client.GetCapacityPolicy(context.Background(), connect.NewRequest(&capacitypb.GetCapacityPolicyRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("get capacity policy", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no capacity policy")
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d policy lever(s).", len(resp.Msg.GetLevers()))},
		ResultsHeading: "Policy",
		Results:        leverLines(resp.Msg.GetLevers()),
		RetrievalHints: []string{"system-monitor capacity policy set <key> <value>"},
	})
}

func (h *handlers) policySet(ctx cliapp.RunContext) error {
	key, value := strings.TrimSpace(ctx.Positional("key")), strings.TrimSpace(ctx.Positional("value"))
	if key == "" || value == "" {
		return fmt.Errorf("usage: system-monitor capacity policy set <key> <value>")
	}

	resp, err := h.client.SetCapacityPolicy(context.Background(), connect.NewRequest(&capacitypb.SetCapacityPolicyRequest{Key: key, Value: value}))
	if err != nil {
		return cliapp.WrapAPIError("set capacity policy", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no updated capacity policy")
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Set %s = %s.", key, value)},
		Changes:     leverLines(resp.Msg.GetLevers()),
		NextCommand: []string{"system-monitor capacity policy get", "system-monitor capacity overview"},
	})
}

func renderProtoOperational(ctx cliapp.RunContext, payload proto.Message, report cliapp.OperationalReport) error {
	if ctx.JSON() {
		return cliapp.PrintProtoJSON(ctx.Stdout(), payload)
	}
	return ctx.RenderOperational(report)
}

func claimLines(claims []*capacitypb.CapacityClaim) []string {
	if len(claims) == 0 {
		return []string{"(no claims)"}
	}
	lines := make([]string, 0, len(claims))
	for _, c := range claims {
		protectedMark := ""
		if c.GetProtected() {
			protectedMark = " 🛡"
		}
		lines = append(lines, fmt.Sprintf("%s/%s  %s  %s  prio=%s  activity=%s  %s%s",
			c.GetOwnerKind(), c.GetOwnerId(), c.GetResourceKind(), c.GetStatus(),
			c.GetPriorityTier(), c.GetActivityState(), formatBytes(c.GetAmountBytes()), protectedMark))
	}
	return lines
}

func leverLines(levers []*capacitypb.PolicyLever) []string {
	lines := make([]string, 0, len(levers))
	for _, l := range levers {
		lines = append(lines, fmt.Sprintf("%s = %s", l.GetKey(), l.GetValue()))
	}
	if len(lines) == 0 {
		return []string{"(no policy levers)"}
	}
	return lines
}

func gpuReadings(g *capacitypb.GpuCapacity) []string {
	amount := func(n *int64) string {
		if n == nil {
			return "unavailable"
		}
		return formatBytes(*n)
	}
	util := "unavailable"
	if g.MemoryUtilizationPercent != nil {
		util = fmt.Sprintf("%.1f%%", *g.MemoryUtilizationPercent)
	}
	return []string{"Total: " + amount(g.TotalBytes), "Measured: " + amount(g.UsedBytes), "Free: " + amount(g.FreeBytes), "Reserved: " + amount(g.ClaimedBytes), "Memory utilization: " + util}
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

func jobDemand(flag func(string) string) (*capacitypb.CheckJobFitRequest, error) {
	req := &capacitypb.CheckJobFitRequest{}
	for _, field := range []struct {
		name string
		dst  *int32
	}{
		{"duration-minutes", &req.DurationMinutes}, {"cpu-millis", &req.CpuMillis}, {"memory-mib", &req.MemoryMib}, {"gpu-memory-mib", &req.GpuMemoryMib}, {"gpu-index", nil},
	} {
		raw := flag(field.name)
		if raw == "" && (strings.HasPrefix(field.name, "gpu-") || field.name == "duration-minutes") {
			continue
		}
		value, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || value < 0 || (value == 0 && field.dst != nil) {
			return nil, fmt.Errorf("invalid or missing --%s (use whole units)", field.name)
		}
		if field.dst == nil {
			req.GpuIndex = proto.Int32(int32(value))
		} else {
			*field.dst = int32(value)
		}
	}
	if req.DurationMinutes > 1440 {
		return nil, fmt.Errorf("--duration-minutes cannot exceed 1440")
	}
	if (req.GpuIndex != nil) != (req.GpuMemoryMib > 0) {
		return nil, fmt.Errorf("provide --gpu-index and --gpu-memory-mib together")
	}
	return req, nil
}

func (h *handlers) check(ctx cliapp.RunContext) error {
	req, err := jobDemand(ctx.Flag)
	if err != nil {
		return err
	}
	resp, err := h.client.CheckJobFit(context.Background(), connect.NewRequest(req))
	if err != nil {
		return err
	}
	lines := []string{fmt.Sprintf("Local batch fit at %s: %t (no reservation)", resp.Msg.ObservedAt, resp.Msg.Fits)}
	for _, d := range resp.Msg.Decisions {
		lines = append(lines, strings.TrimSpace(fmt.Sprintf("%s: %s %s", d.ResourceKind, d.Verdict, d.Reason)))
		lines = append(lines, d.Warnings...)
	}
	hints := []string{"Recheck live capacity before starting. No reservation is made."}
	if req.DurationMinutes > 0 {
		summary := resp.Msg.ForecastWarning
		if summary == "" {
			summary = "No later window with enough forecast room."
			for _, w := range resp.Msg.Windows {
				if w.Outlook == "room" {
					summary = fmt.Sprintf("First forecast match: %s to %s", w.Start, w.End)
					break
				}
				if w.Outlook == "unknown" {
					summary = "Incomplete history. No later match confirmed."
				}
			}
		}
		lines = append(lines, summary)
		hints = append(hints, "Use --json for each hourly start and limiting or missing pools.")
	}
	return cliapp.RenderProtoListWithJSONOptions(ctx, resp.Msg, cliapp.ListReport{Summary: lines[:1], ResultsHeading: "Capacity decisions", Results: lines[1:], RetrievalHints: hints}, protojson.MarshalOptions{UseProtoNames: true, Indent: "  ", EmitDefaultValues: true})
}
