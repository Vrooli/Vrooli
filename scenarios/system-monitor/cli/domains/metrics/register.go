package metrics

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	devicegraphconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/devicegraph/devicegraphconnect"
	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	metricsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics/metricsconnect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/cli-core/cliapp"

	"system-monitor/cli/internal/support"
)

func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	h := newHandlers(core)
	return cliapp.SubcommandGroup{
		Name:        "metrics",
		Description: "Inspect current, detailed, historical, process, and infrastructure metrics",
		NeedsAPI:    true,
		Subcommands: []cliapp.Command{
			{Name: "current", Description: "Get the current metrics snapshot", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "fresh", Description: "Collect a fresh metrics snapshot", Bool: true}}}, RunCtx: h.current},
			{Name: "detailed", Description: "Get detailed system metrics", RunCtx: h.detailed},
			{Name: "storage", Description: "Read mounted volume usage or explicitly scan a mount", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
				{Name: "mount", Description: "Mounted path (defaults to the system root)"},
				{Name: "scan-depth", Description: "Scan directories to depth 1–4 instead of reading volume usage only"},
				{Name: "include-files", Bool: true, Description: "Also search the full mount for files over 50 MiB (requires --scan-depth)"},
			}}, RunCtx: h.storage},
			{Name: "network-diagnostic", Description: "Run a bounded on-demand network ownership and endpoint snapshot", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "top", Description: "Maximum owners/endpoints", Default: "10"}, {Name: "timeout", Description: "Maximum diagnostic duration (e.g. 2s)", Default: "2s"}}}, RunCtx: h.networkDiagnostic},
			{Name: "processes", Description: "Get process monitoring metrics", RunCtx: h.processes},
			{Name: "process-timeline", Description: "Top process consumers over a window, grouped by source scenario", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "window", Description: "Window duration (e.g. 5m, 1h) or bare seconds", Default: "5m"}, {Name: "start-utc", Description: "Inclusive RFC3339 start (requires --end-utc, omit --window)"}, {Name: "end-utc", Description: "Exclusive RFC3339 end (maximum span 24h)"}, {Name: "owner", Description: "Filter to a single owner/scenario"}, {Name: "top", Description: "Maximum ranked consumers to return", Default: "20"}, {Name: "rank", Description: "Rank by cpu, cpu_seconds, rss, swap, or gpu", Default: "cpu"}}}, RunCtx: h.processTimeline},
			{Name: "infrastructure", Description: "Get infrastructure pool and queue metrics", RunCtx: h.infrastructure},
			{Name: "devices", Description: "Show the graded hardware device graph: every enumerated device with its per-rung observability state", RunCtx: h.devices},
			{Name: "timeline", Description: "Get recent metrics history", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "window", Description: "Timeline window in seconds", Default: "120"}, {Name: "interval", Description: "Sample interval in seconds", Default: "5"}}}, RunCtx: h.timeline},
		},
	}
}

type handlers struct {
	client metricsconnect.MetricsServiceClient
	// deviceGraph is a second client because the device graph is its own
	// service: it is a topology read on a 30s cache, not a metrics sample.
	deviceGraph devicegraphconnect.DeviceGraphServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{
		client:      metricsconnect.NewMetricsServiceClient(httpClient, baseURL),
		deviceGraph: devicegraphconnect.NewDeviceGraphServiceClient(httpClient, baseURL),
	}
}

func (h *handlers) current(ctx cliapp.RunContext) error {
	resp, err := h.client.GetCurrentMetrics(context.Background(), connect.NewRequest(&metricspb.GetCurrentMetricsRequest{
		Fresh: ctx.BoolFlag("fresh"),
	}))
	if err != nil {
		return cliapp.WrapAPIError("get current metrics", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetMetrics() == nil {
		return fmt.Errorf("server returned no current metrics")
	}

	response := resp.Msg.GetMetrics()
	report := cliapp.ListReport{
		Summary: append([]string{
			fmt.Sprintf("Snapshot time: %s", support.FormatTimestamp(response.GetTimestamp())),
		}, currentMetricLines(response)...),
		ResultsHeading: "Key Signals",
		Results: []string{
			cpuMemoryDeltaLine(response),
			fmt.Sprintf("Fresh collection requested: %s", support.BoolString(ctx.BoolFlag("fresh"), "yes", "no")),
		},
		RetrievalHints: []string{
			"system-monitor metrics detailed",
			"system-monitor metrics timeline --window 300",
			"system-monitor alerts",
		},
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, report)
}

func currentMetricLines(response *metricspb.MetricsResponse) []string {
	return []string{
		"CPU usage: " + support.MetricStateSummary(response.GetCpu()),
		"Memory usage: " + support.MetricStateSummary(response.GetMemory()),
		"TCP connections: " + support.MetricStateSummary(response.GetConnections()),
		"GPU usage: " + support.MetricStateSummary(response.GetGpu()),
		"Disk usage: " + support.MetricStateSummary(response.GetDisk()),
		fmt.Sprintf("Swap traffic: %s", support.MetricStateSummary(response.GetSwapTraffic())),
		fmt.Sprintf("Major faults: %s", support.MetricStateSummary(response.GetMajorFaults())),
		fmt.Sprintf("Fragmentation index: %s", support.MetricStateSummary(response.GetFragmentationIndex())),
	}
}

func cpuMemoryDeltaLine(response *metricspb.MetricsResponse) string {
	if cpu, cpuOK := measuredMetricValue(response.GetCpu()); cpuOK {
		if memory, memoryOK := measuredMetricValue(response.GetMemory()); memoryOK && response.GetCpu().GetUnits() == "percent" && response.GetMemory().GetUnits() == "percent" {
			return fmt.Sprintf("CPU minus memory: %.1f percentage points", cpu-memory)
		}
	}
	return "CPU versus memory: unavailable because both readings are not measured in comparable units"
}

func (h *handlers) detailed(ctx cliapp.RunContext) error {
	resp, err := h.client.GetDetailedMetrics(context.Background(), connect.NewRequest(&metricspb.GetDetailedMetricsRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("get detailed metrics", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetMetrics() == nil {
		return fmt.Errorf("server returned no detailed metrics")
	}

	response := resp.Msg.GetMetrics()
	results := []string{
		"CPU usage: " + support.MetricStateSummary(response.GetCpuDetails().GetUsageState()),
		"Load average: " + support.MetricStateSummary(response.GetCpuDetails().GetLoadAverageState()),
		"Memory usage: " + support.MetricStateSummary(response.GetMemoryDetails().GetUsageState()),
		fmt.Sprintf("Top CPU processes: %s", processNames(response.GetCpuDetails().GetTopProcesses())),
		fmt.Sprintf("Top memory processes: %s", processNames(response.GetMemoryDetails().GetTopProcesses())),
		fmt.Sprintf("Top paging processes: %s", processNames(response.GetMemoryDetails().GetTopPagingProcesses())),
		fmt.Sprintf("Swap traffic: %s", support.MetricStateSummary(response.GetMemoryDetails().GetPaging().GetSwapTrafficPagesPerSecond())),
		fmt.Sprintf("Major faults: %s", support.MetricStateSummary(response.GetMemoryDetails().GetPaging().GetMajorFaultsPerSecond())),
		fmt.Sprintf("Fragmentation max free order: %s", support.MetricStateSummary(response.GetMemoryDetails().GetFragmentation().GetMaxFreeOrder())),
		fmt.Sprintf("Network bandwidth: in %.2f Mbps / out %.2f Mbps", response.GetNetworkDetails().GetNetworkStats().GetBandwidthInMbps(), response.GetNetworkDetails().GetNetworkStats().GetBandwidthOutMbps()),
		fmt.Sprintf("File descriptors: %d / %d (%.1f%%)", response.GetSystemDetails().GetFileDescriptors().GetUsed(), response.GetSystemDetails().GetFileDescriptors().GetMax(), response.GetSystemDetails().GetFileDescriptors().GetPercent()),
	}
	if gpu := response.GetGpuDetails(); gpu != nil {
		results = append(results,
			fmt.Sprintf("GPU devices: %d", gpu.GetSummary().GetDeviceCount()),
			fmt.Sprintf("GPU memory used: %.1f MB / %.1f MB", gpu.GetSummary().GetUsedMemoryMb(), gpu.GetSummary().GetTotalMemoryMb()),
		)
	}
	if deps := response.GetSystemDetails().GetServiceDependencies(); len(deps) > 0 {
		results = append(results, "Dependencies: "+serviceHealthSummary(deps))
	}

	report := cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Detailed metrics collected at %s", support.FormatTimestamp(response.GetTimestamp())),
		},
		ResultsHeading: "System Detail",
		Results:        results,
		RetrievalHints: []string{"system-monitor metrics processes", "system-monitor metrics infrastructure", "system-monitor metrics timeline --window 300"},
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, report)
}

func (h *handlers) networkDiagnostic(ctx cliapp.RunContext) error {
	top := 10
	if raw := ctx.Flag("top"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			return fmt.Errorf("top must be between 1 and 100")
		}
		top = parsed
	}
	timeout := 2 * time.Second
	if raw := ctx.Flag("timeout"); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 || parsed > 10*time.Second {
			return fmt.Errorf("timeout must be positive and at most 10s")
		}
		timeout = parsed
	}
	resp, err := h.client.GetNetworkDiagnostic(context.Background(), connect.NewRequest(&metricspb.GetNetworkDiagnosticRequest{TopN: int32(top), MaxDurationMs: int32(timeout.Milliseconds())}))
	if err != nil {
		return cliapp.WrapAPIError("get network diagnostic", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetSnapshot() == nil {
		return fmt.Errorf("server returned no network diagnostic snapshot")
	}
	snapshot := resp.Msg.GetSnapshot()
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Network diagnostic: %d inventory connections, %dms", snapshot.GetInventoryConnections(), snapshot.GetDurationMs())},
		ResultsHeading: "Bounded network evidence",
		Results:        []string{fmt.Sprintf("Owners: %d; endpoints: %d; truncated: %t", len(snapshot.GetOwnership().GetOwners()), len(snapshot.GetEndpoints()), snapshot.GetTruncated()), fmt.Sprintf("Attribution coverage: %.1f%%", snapshot.GetOwnership().GetAttributionCoveragePercent())},
		RetrievalHints: []string{"system-monitor metrics detailed", "system-monitor metrics network-diagnostic --top 10 --timeout 2s"},
	})
}

func (h *handlers) processes(ctx cliapp.RunContext) error {
	resp, err := h.client.GetProcessMonitor(context.Background(), connect.NewRequest(&metricspb.GetProcessMonitorRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("get process metrics", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetData() == nil {
		return fmt.Errorf("server returned no process metrics")
	}

	response := resp.Msg.GetData()
	report := cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Snapshot time: %s", support.FormatTimestamp(response.GetTimestamp())),
			fmt.Sprintf("Zombie processes: %d", len(response.GetProcessHealth().GetZombieProcesses())),
			fmt.Sprintf("High-thread processes: %d", len(response.GetProcessHealth().GetHighThreadCount())),
			fmt.Sprintf("Leak candidates: %d", len(response.GetProcessHealth().GetLeakCandidates())),
		},
		ResultsHeading: "Process Matrix",
		Results:        processRows(response.GetResourceMatrix()),
		RetrievalHints: []string{"system-monitor metrics current", "system-monitor investigations trigger --note \"review abnormal processes\""},
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, report)
}

func (h *handlers) infrastructure(ctx cliapp.RunContext) error {
	resp, err := h.client.GetInfrastructureMonitor(context.Background(), connect.NewRequest(&metricspb.GetInfrastructureMonitorRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("get infrastructure metrics", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetData() == nil {
		return fmt.Errorf("server returned no infrastructure metrics")
	}

	response := resp.Msg.GetData()
	results := append(poolRows("DB", response.GetDatabasePools()), poolRows("HTTP", response.GetHttpClientPools())...)
	results = append(results, fmt.Sprintf("Storage IO: read %.2f MB/s, write %.2f MB/s, disk queue depth %.2f, io wait %.2f%%", response.GetStorageIo().GetReadMbPerSec(), response.GetStorageIo().GetWriteMbPerSec(), response.GetStorageIo().GetDiskQueueDepth(), response.GetStorageIo().GetIoWaitPercent()))

	report := cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Snapshot time: %s", support.FormatTimestamp(response.GetTimestamp())),
			fmt.Sprintf("Database pools: %d", len(response.GetDatabasePools())),
			fmt.Sprintf("HTTP client pools: %d", len(response.GetHttpClientPools())),
			fmt.Sprintf("Redis subscribers: %d", response.GetMessageQueues().GetRedisPubsub().GetSubscribers()),
			fmt.Sprintf("Background jobs pending: %d", response.GetMessageQueues().GetBackgroundJobs().GetPending()),
		},
		ResultsHeading: "Infrastructure State",
		Results:        results,
		RetrievalHints: []string{"system-monitor status", "system-monitor metrics detailed"},
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, report)
}

func (h *handlers) timeline(ctx cliapp.RunContext) error {
	window, err := positiveIntFlag(ctx, "window")
	if err != nil {
		return err
	}
	interval, err := positiveIntFlag(ctx, "interval")
	if err != nil {
		return err
	}

	resp, err := h.client.GetMetricsTimeline(context.Background(), connect.NewRequest(&metricspb.GetMetricsTimelineRequest{
		WindowSeconds:         protoInt32(window),
		SampleIntervalSeconds: protoInt32(interval),
	}))
	if err != nil {
		return cliapp.WrapAPIError("get metrics timeline", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetTimeline() == nil {
		return fmt.Errorf("server returned no metrics timeline")
	}

	response := resp.Msg.GetTimeline()
	report := cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Window: %ds", response.GetWindowSeconds()),
			fmt.Sprintf("Sample interval: %ds", response.GetSampleIntervalSeconds()),
			fmt.Sprintf("Samples: %d", len(response.GetSamples())),
		},
		ResultsHeading: "Recent Samples",
		Results:        timelineRows(response.GetSamples()),
		RetrievalHints: []string{"system-monitor watch", "system-monitor metrics current --fresh"},
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, report)
}

func processInterval(ctx cliapp.RunContext) (*metricspb.GetProcessTimelineRequest, error) {
	if ctx.FlagProvided("start-utc") || ctx.FlagProvided("end-utc") {
		start, errStart := time.Parse(time.RFC3339Nano, ctx.Flag("start-utc"))
		end, errEnd := time.Parse(time.RFC3339Nano, ctx.Flag("end-utc"))
		if ctx.FlagProvided("window") || errStart != nil || errEnd != nil || start.IsZero() || !end.After(start) || end.Sub(start) > 24*time.Hour {
			return nil, fmt.Errorf("use --start-utc and --end-utc together for a positive RFC3339 interval up to 24 hours, without --window")
		}
		return &metricspb.GetProcessTimelineRequest{StartUtc: timestamppb.New(start), EndUtc: timestamppb.New(end)}, nil
	}
	seconds, err := windowSecondsFlag(ctx, "window")
	if err != nil {
		return nil, err
	}
	return &metricspb.GetProcessTimelineRequest{WindowSeconds: protoInt32(seconds)}, nil
}

func (h *handlers) processTimeline(ctx cliapp.RunContext) error {
	req, err := processInterval(ctx)
	if err != nil {
		return err
	}
	top, err := positiveIntFlag(ctx, "top")
	if err != nil {
		return err
	}
	owner := strings.TrimSpace(ctx.Flag("owner"))
	rank := strings.TrimSpace(ctx.Flag("rank"))
	if rank == "" {
		rank = "cpu"
	}

	req.Owner, req.Top, req.Rank = owner, protoInt32(top), rank
	resp, err := h.client.GetProcessTimeline(context.Background(), connect.NewRequest(req))
	if err != nil {
		return cliapp.WrapAPIError("get process timeline", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetTimeline() == nil {
		return fmt.Errorf("server returned no process timeline")
	}

	response := resp.Msg.GetTimeline()
	if req.StartUtc != nil && (response.StartUtc == nil || response.EndUtc == nil ||
		!response.StartUtc.AsTime().Equal(req.StartUtc.AsTime()) || !response.EndUtc.AsTime().Equal(req.EndUtc.AsTime()) || response.Rank != rank) {
		return fmt.Errorf("server did not confirm the requested historical interval and ranking")
	}
	report := cliapp.ListReport{
		Summary: []string{
			fmt.Sprintf("Window: %ds", response.GetWindowSeconds()),
			fmt.Sprintf("Rank: %s", response.GetRank()),
			fmt.Sprintf("Owner filter: %s", ownerFilterLabel(response.GetOwner())),
			fmt.Sprintf("Ranked consumers: %d", response.GetCount()),
			fmt.Sprintf("Covered range: %s to %s", support.FormatTimestamp(response.GetCoveredStart()), support.FormatTimestamp(response.GetCoveredEnd())),
		},
		ResultsHeading: "Top Consumers by Scenario",
		Results:        processTimelineRows(response.GetEntries()),
		RetrievalHints: []string{
			"system-monitor metrics process-timeline --window 1h --json",
			"system-monitor metrics process-timeline --owner security-health --rank cpu_seconds",
		},
	}
	if req.StartUtc != nil {
		report.Summary = append(report.Summary, fmt.Sprintf("Requested UTC interval: [%s, %s)", req.StartUtc.AsTime().Format(time.RFC3339Nano), req.EndUtc.AsTime().Format(time.RFC3339Nano)))
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, report)
}

func ownerFilterLabel(owner string) string {
	if strings.TrimSpace(owner) == "" {
		return "all owners"
	}
	return owner
}

func processTimelineRows(entries []*metricspb.ProcessTimelineEntry) []string {
	if len(entries) == 0 {
		return []string{"No process samples in the requested window yet."}
	}
	rows := make([]string, 0, len(entries))
	for _, e := range entries {
		if e == nil {
			continue
		}
		pid := "aggregated"
		if !e.GetAggregated() && e.GetPid() > 0 {
			pid = fmt.Sprintf("pid=%d", e.GetPid())
		}
		rows = append(rows, fmt.Sprintf("%s %s cpu=%s max_cpu=%s cpu_seconds=%.3f rss=%.1fMB mean_swap=%.1fMB swap_samples=%d measured/%d unknown samples=%d (%s)",
			e.GetOwner(), e.GetComm(), support.FormatPercent(e.GetCpuPct()), support.FormatPercent(e.GetMaxCpuPct()), e.GetCpuSeconds(), float64(e.GetRssKb())/1024, float64(e.GetSwapKb())/1024, e.GetSwapMeasuredSamples(), e.GetSwapUnknownSamples(), e.GetSampleCount(), pid))
	}
	return rows
}

func protoInt32(value int) *int32 {
	converted := int32(value)
	return &converted
}

func positiveIntFlag(ctx cliapp.RunContext, name string) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(ctx.Flag(name)))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("--%s must be a positive integer", name)
	}
	return value, nil
}

func windowSecondsFlag(ctx cliapp.RunContext, name string) (int, error) {
	raw := strings.TrimSpace(ctx.Flag(name))
	if raw == "" {
		raw = "5m"
	}
	if seconds, err := strconv.Atoi(raw); err == nil {
		if seconds <= 0 {
			return 0, fmt.Errorf("--%s must be greater than 0", name)
		}
		return seconds, nil
	}
	duration, err := time.ParseDuration(raw)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("--%s must be a positive duration or seconds value", name)
	}
	return int(duration.Seconds()), nil
}

func floatList(values []float64) string {
	if len(values) == 0 {
		return "n/a"
	}
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, fmt.Sprintf("%.2f", value))
	}
	return strings.Join(parts, ", ")
}

func processNames(processes []*metricspb.ProcessInfo) string {
	if len(processes) == 0 {
		return "none"
	}
	limit := len(processes)
	if limit > 5 {
		limit = 5
	}
	names := make([]string, 0, limit)
	for _, process := range processes[:limit] {
		names = append(names, fmt.Sprintf("%s(pid=%d)", process.GetName(), process.GetPid()))
	}
	return strings.Join(names, ", ")
}

func serviceHealthSummary(services []*metricspb.ServiceHealth) string {
	if len(services) == 0 {
		return "none"
	}
	items := make([]string, 0, len(services))
	for _, service := range services {
		items = append(items, fmt.Sprintf("%s=%s", service.GetName(), service.GetStatus()))
	}
	sort.Strings(items)
	return strings.Join(items, ", ")
}

func processRows(processes []*metricspb.ProcessInfo) []string {
	if len(processes) == 0 {
		return []string{"No process entries were returned."}
	}
	limit := len(processes)
	if limit > 8 {
		limit = 8
	}
	rows := make([]string, 0, limit)
	for _, process := range processes[:limit] {
		rows = append(rows, fmt.Sprintf("%s (pid=%d) cpu=%s memory=%.1fMB threads=%d connections=%d status=%s", process.GetName(), process.GetPid(), support.FormatPercent(process.GetCpuPercent()), process.GetMemoryMb(), process.GetThreads(), process.GetConnections(), process.GetStatus()))
	}
	return rows
}

func poolRows(prefix string, pools []*metricspb.ConnectionPool) []string {
	if len(pools) == 0 {
		return []string{fmt.Sprintf("%s pools: none", prefix)}
	}
	rows := make([]string, 0, len(pools))
	for _, pool := range pools {
		rows = append(rows, fmt.Sprintf("%s pool %s active=%d idle=%d max=%d waiting=%d healthy=%t leakRisk=%s", prefix, pool.GetName(), pool.GetActive(), pool.GetIdle(), pool.GetMaxSize(), pool.GetWaiting(), pool.GetHealthy(), pool.GetLeakRisk()))
	}
	return rows
}

func timelineRows(samples []*metricspb.MetricTimelineSample) []string {
	if len(samples) == 0 {
		return []string{"No timeline samples were returned."}
	}
	limit := len(samples)
	if limit > 10 {
		limit = 10
	}
	start := len(samples) - limit
	rows := make([]string, 0, limit)
	for _, sample := range samples[start:] {
		rows = append(rows, fmt.Sprintf("%s cpu=%s memory=%s tcp=%s gpu=%s swapTraffic=%s majorFaults=%s fragmentation=%s", support.FormatTimestamp(sample.GetTimestamp()), support.MetricStateSummary(sample.GetCpu()), support.MetricStateSummary(sample.GetMemory()), support.MetricStateSummary(sample.GetConnections()), support.MetricStateSummary(sample.GetGpu()), support.MetricStateSummary(sample.GetSwapTraffic()), support.MetricStateSummary(sample.GetMajorFaults()), support.MetricStateSummary(sample.GetFragmentationIndex())))
	}
	return rows
}

func measuredMetricValue(value *metricspb.MetricValue) (float64, bool) {
	measured, ok := value.GetState().(*metricspb.MetricValue_Measured)
	if !ok || math.IsNaN(measured.Measured) || math.IsInf(measured.Measured, 0) {
		return 0, false
	}
	return measured.Measured, true
}
