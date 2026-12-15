package services

// DOC: docs/concepts/ARCHITECTURE.md#reporting

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/reports"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

// ReportService handles report generation and analysis
type ReportService struct {
	config            *config.Config
	repo              repository.Repository
	clock             Clock
	currentVRAMSource interface {
		Overview(context.Context) (CapacityOverview, error)
	}
}

// WithCurrentVRAMSource adds a live capacity snapshot to generated reports.
func WithCurrentVRAMSource(source interface {
	Overview(context.Context) (CapacityOverview, error)
}) ReportOption {
	return func(s *ReportService) { s.currentVRAMSource = source }
}

// ReportOption configures a ReportService.
type ReportOption func(*ReportService)

// WithReportClock sets the clock used by the report service.
func WithReportClock(c Clock) ReportOption {
	return func(s *ReportService) { s.clock = c }
}

// NewReportService creates a new report service
func NewReportService(cfg *config.Config, repo repository.Repository, opts ...ReportOption) *ReportService {
	s := &ReportService{
		config: cfg,
		repo:   repo,
		clock:  RealClock{},
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// GenerateReport creates comprehensive daily or weekly reports based on historical data
func (s *ReportService) GenerateReport(ctx context.Context, reportType string) (*models.EnhancedSystemReport, error) {
	reportID := fmt.Sprintf("report_%s_%d", reportType, s.clock.Now().Unix())

	// Determine time range based on report type
	timeRange, err := s.calculateTimeRange(ctx, reportType)
	if err != nil {
		return nil, apierrors.Internal("Unable to determine report time range", err)
	}

	// Gather historical metrics from repository
	historicalMetrics, err := s.gatherHistoricalMetrics(ctx, timeRange)
	if err != nil {
		return nil, apierrors.Internal("Unable to gather metrics for report generation", err)
	}

	var warnings []string
	warnings = append(warnings, "Metric history is represented by at most 1,000 time-bucket samples across the report window; brief excursions between sampled points may be absent. Alert records are listed separately when available.")

	// Get recent investigations for context
	investigations, err := s.repo.ListInvestigations(ctx, repository.InvestigationFilter{
		TimeRange: timeRange,
		Limit:     50,
	})
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("Investigation data unavailable: %v", err))
		investigations = []*models.Investigation{}
	}
	var staleInvestigations int
	investigations, staleInvestigations = investigationsInRange(investigations, timeRange)
	if len(investigations) > 10 {
		investigations = investigations[len(investigations)-10:]
	}
	if staleInvestigations > 0 {
		warnings = append(warnings, fmt.Sprintf("Ignored %d investigation rows outside the report window", staleInvestigations))
	}

	// Get alerts from the time period
	alertsAvailable := true
	alerts, err := s.repo.ListAlerts(ctx, repository.AlertFilter{
		TimeRange: timeRange,
		Limit:     50,
	})
	if err != nil {
		alertsAvailable = false
		warnings = append(warnings, fmt.Sprintf("Alert data unavailable: %v", err))
		alerts = []*models.Alert{}
	}
	alertEvidence := reportAlertEvidence(alerts)
	activeAlertCount := 0
	for _, alert := range alerts {
		if alert != nil && alert.Type == ConditionAlertType && alert.ResolvedAt == nil {
			activeAlertCount++
		}
	}

	ownerResources, ownerResourceErr := s.ownerResourceReport(ctx, timeRange)
	if ownerResourceErr != nil {
		warnings = append(warnings, fmt.Sprintf("Owner resource data unavailable: %v", ownerResourceErr))
	}
	hostResources, hostResourceErr := s.hostResourceWindow(ctx, timeRange)
	if hostResourceErr != nil {
		warnings = append(warnings, fmt.Sprintf("Host RAM/swap history unavailable: %v", hostResourceErr))
	}

	// Analyze the data
	executiveSummary := s.generateExecutiveSummary(historicalMetrics, investigations, alerts, reportType)
	if !alertsAvailable && executiveSummary.OverallHealth == "healthy" {
		executiveSummary.OverallHealth = "partial"
		executiveSummary.KeyFindings = append(executiveSummary.KeyFindings, "Alert history is unavailable, so this report cannot confirm that no alert conditions occurred.")
	}
	if len(historicalMetrics) > 0 {
		executiveSummary.KeyFindings = append(executiveSummary.KeyFindings, healthBasis(executiveSummary.OverallHealth, historicalMetrics, activeAlertCount, timeRange))
	}
	performanceAnalysis := s.analyzePerformance(historicalMetrics, timeRange)
	trends := s.analyzeTrends(historicalMetrics)
	recommendations := s.generateRecommendations(performanceAnalysis, trends, alerts)
	if ownerResourceErr == nil {
		recommendations = append(recommendations, ownerResourceFollowUps(ownerResources)...)
		recommendations = append(recommendations, ownerRankRecommendations(ownerResources.Rankings)...)
	}
	recommendations = append(recommendations, hostResourceRecommendations(hostResources)...)
	highlights := s.generateHighlights(historicalMetrics, investigations, alerts, reportType)

	// Calculate actual duration and date range display
	duration := timeRange.EndTime.Sub(timeRange.StartTime)
	actualDuration := formatDuration(duration)
	dateRangeDisplay := fmt.Sprintf("%s to %s",
		timeRange.StartTime.Format("January 2, 2006 3:04 PM MST"),
		timeRange.EndTime.Format("January 2, 2006 3:04 PM MST"))

	currentVRAM := models.CurrentVRAMSnapshot{Status: "unavailable", ObservedAt: s.clock.Now(), Interpretation: "Used is measured on the device. Free is broker headroom after accounting for reservations. Reservations can overlap measured use."}
	if s.currentVRAMSource != nil {
		if overview, err := s.currentVRAMSource.Overview(ctx); err != nil {
			currentVRAM.Warnings = []string{err.Error()}
		} else {
			currentVRAM.SensingAvailable, currentVRAM.Warnings = overview.SensingAvailable, overview.Warnings
			currentVRAM.Status = "measured"
			if !overview.SensingAvailable {
				currentVRAM.Status = "partial"
			}
			for _, gpu := range overview.GPUs {
				if gpu.TotalBytes == nil || gpu.UsedBytes == nil || gpu.FreeBytes == nil || gpu.ClaimedBytes == nil {
					currentVRAM.Status = "partial"
				}
				currentVRAM.Devices = append(currentVRAM.Devices, models.CurrentVRAMDevice{Index: gpu.Index, Name: gpu.Name, TotalBytes: gpu.TotalBytes, UsedBytes: gpu.UsedBytes, FreeBytes: gpu.FreeBytes, ClaimedBytes: gpu.ClaimedBytes})
			}
			for _, claim := range overview.Claims {
				if claim.ResourceKind != "vram" {
					continue
				}
				item := models.CurrentVRAMClaim{OwnerKind: claim.OwnerKind, OwnerID: claim.OwnerID, AmountBytes: claim.AmountBytes, Status: claim.Status, ActivityState: claim.ActivityState}
				if claim.GPUIndex != nil {
					item.GPUIndex, item.GPUIndexKnown = *claim.GPUIndex, true
				}
				currentVRAM.Claims = append(currentVRAM.Claims, item)
			}
		}
	}
	report := &models.EnhancedSystemReport{
		ReportID:            reportID,
		ReportType:          reportType,
		GeneratedAt:         s.clock.Now(),
		TimeRange:           models.TimeRange{StartTime: timeRange.StartTime, EndTime: timeRange.EndTime},
		ActualDuration:      actualDuration,
		DateRangeDisplay:    dateRangeDisplay,
		ExecutiveSummary:    executiveSummary,
		Performance:         performanceAnalysis,
		Trends:              trends,
		Recommendations:     recommendations,
		Highlights:          highlights,
		MetricsCount:        len(historicalMetrics),
		AlertsCount:         len(alertEvidence),
		ActiveAlertsCount:   activeAlertCount,
		InvestigationsCount: len(investigations),
		Warnings:            warnings,
		OwnerResources:      ownerResources,
		CurrentVRAM:         currentVRAM,
		HostResources:       hostResources,
		SignalCoverage:      reportSignalCoverage(historicalMetrics),
		Alerts:              alertEvidence,
	}

	// Store the report
	err = s.repo.SaveEnhancedReport(ctx, report)
	if err != nil {
		return nil, apierrors.Internal("Report was generated but could not be saved", err)
	}

	return report, nil
}

// ownerResourceFollowUps turns incomplete accounting into bounded, runnable
// next steps. It deliberately does not describe sampled process sums as host
// swap or reclaimed bytes.
func ownerResourceFollowUps(report models.OwnerResourceReport) []string {
	if report.SwapCoverageComplete && report.AttributionComplete {
		return nil
	}
	actions := make([]string, 0, 2)
	if !report.SwapCoverageComplete {
		actions = append(actions, fmt.Sprintf(
			"Swap coverage is partial (%d measured samples, %d unknown). These process-group readings are not a host-wide swap total. Collect a fresh 15-minute window with `system-monitor metrics process-timeline --window 15m --rank swap --top 100`; preserve the measured/unknown counts and compare the coverage timestamps before making reclaim decisions.",
			report.SwapMeasuredSamples, report.SwapUnknownSamples,
		))
	}
	if !report.AttributionComplete {
		b := report.UnknownOwnerBreakdown
		unknownGroups := b.RecentGroups + b.OlderGroups
		actions = append(actions, fmt.Sprintf(
			"Owner attribution is incomplete across this retained report window (%d unknown owner groups: %d last seen in the final 15 minutes, %d older). These groups are excluded from named-owner rankings and reported separately. Historical samples keep the owner label captured at collection time and may predate current host-identity rules. Inspect a fresh tail with `system-monitor metrics process-timeline --window 15m --owner unknown --rank swap --top 100`; repair the resolver only if current user, app, service, or agent processes still appear unknown. Preserve legacy rows and do not assign their bytes to a scenario by inference.",
			unknownGroups, b.RecentGroups, b.OlderGroups,
		))
	}
	return actions
}

func ownerRankRecommendations(rankings models.OwnerResourceRankings) []string {
	var out []string
	if len(rankings.CoreHours) > 0 {
		x := rankings.CoreHours[0]
		out = append(out, fmt.Sprintf("Review CPU allocation for %s: %.2f core-hours in the selected process groups. Inspect `system-monitor metrics process-timeline --window 7d --owner %s --rank cpu --top 20`; this is accumulated CPU time, not a host-wide utilization percentage.", x.Owner, x.CoreHours, x.Owner))
	}
	if len(rankings.RSSGiB) > 0 {
		x := rankings.RSSGiB[0]
		out = append(out, fmt.Sprintf("Review resident memory for %s: %.2f GiB mean process-group sum. Inspect `system-monitor metrics process-timeline --window 15m --owner %s --rank rss --top 20` before considering an owner-side change; this is not simultaneous host RSS.", x.Owner, x.MeanRSSGiBProcessSum, x.Owner))
	}
	if len(rankings.SwapGiB) > 0 {
		x := rankings.SwapGiB[0]
		out = append(out, fmt.Sprintf("Review swap for %s: %.2f GiB mean process-group sum across measured rows. Inspect `system-monitor metrics process-timeline --window 15m --owner %s --rank swap --top 20` and preserve measured/unknown coverage before changing the owner.", x.Owner, x.MeanSwapGiBProcessSum, x.Owner))
	}
	return out
}

func investigationsInRange(rows []*models.Investigation, r repository.TimeRange) ([]*models.Investigation, int) {
	kept := make([]*models.Investigation, 0, len(rows))
	stale := 0
	for _, row := range rows {
		if row == nil || row.StartTime.IsZero() || row.StartTime.After(r.EndTime) || (row.EndTime != nil && row.EndTime.Before(r.StartTime)) {
			stale++
			continue
		}
		kept = append(kept, row)
	}
	return kept, stale
}

func healthBasis(health string, metrics []*models.MetricsResponse, alerts int, r repository.TimeRange) string {
	var cpu, mem float64
	var nc, nm int
	for _, m := range metrics {
		if reportSignalValid(m.CPUState, m, "percent", 0, 100) {
			cpu += m.CPUState.Value
			nc++
		}
		if reportSignalValid(m.MemoryState, m, "percent", 0, 100) {
			mem += m.MemoryState.Value
			nm++
		}
	}
	if nc > 0 {
		cpu /= float64(nc)
	}
	if nm > 0 {
		mem /= float64(nm)
	}
	cause := "no report threshold was crossed"
	if nc < len(metrics) || nm < len(metrics) {
		cause = fmt.Sprintf("incomplete metric coverage (CPU %d/%d, memory %d/%d measured)", nc, len(metrics), nm, len(metrics))
	}
	if alerts > 10 || cpu > 95 || mem > 95 {
		cause = "critical threshold: more than 10 active alerts, average CPU above 95%, or average memory above 95%"
	} else if alerts > 5 || cpu > 80 || mem > 85 {
		cause = "warning threshold: more than 5 active alerts, average CPU above 80%, or average memory above 85%"
	}
	return fmt.Sprintf("Health label %q for window ending %s: %s; observed averages were CPU %.1f%% (%d/%d measured), memory %.1f%% (%d/%d measured) (%d alerts in the report window). This report-level label summarizes these thresholds and does not set individual alert severity.", health, r.EndTime.Format(time.RFC3339), cause, cpu, nc, len(metrics), mem, nm, len(metrics), alerts)
}

const ownerResourceReportTop = repository.MaxProcessTimelineGroups

// Process sampling is configured at 20 seconds by default. Two minutes allows
// a few delayed cycles while still exposing a truncated weekly history.
const ownerResourceCoverageEdgeTolerance = 2 * time.Minute

func (s *ReportService) ownerResourceReport(ctx context.Context, timeRange repository.TimeRange) (models.OwnerResourceReport, error) {
	report := models.OwnerResourceReport{
		WindowStart: timeRange.StartTime, WindowEnd: timeRange.EndTime, Owners: []models.OwnerResourceSummary{},
		SelectionMethod:          "union of the report window's top-5,000 CPU-seconds, RSS, and swap process-group queries",
		RankingAttributionPolicy: "unknown-owner groups are excluded from named-owner rankings and are reported separately in unknown_owner_breakdown",
		InventoryHint:            "Full per-owner process timeline is queryable with `system-monitor metrics process-timeline --window 168h --owner <owner> --rank <cpu_seconds|rss|swap> --top 5000`; each query remains capped.",
	}
	queryRows := make(map[string][]repository.ProcessTimelineEntry, 3)
	ranks := []string{"cpu_seconds", "rss", "swap"}
	queryRows, err := s.repo.QueryProcessTimelineRanks(ctx, repository.ProcessTimelineQuery{Start: timeRange.StartTime, End: timeRange.EndTime.Add(time.Nanosecond), Top: ownerResourceReportTop}, ranks)
	if err != nil {
		return report, fmt.Errorf("query owner ranking union: %w", err)
	}
	selected := make(map[string]repository.ProcessTimelineEntry)
	for _, rank := range []string{"cpu_seconds", "rss", "swap"} {
		for _, row := range queryRows[rank] {
			if row.Owner == "" {
				row.Owner = "unknown"
			}
			key := row.Owner + "\x00" + row.Comm
			if previous, ok := selected[key]; ok {
				if row.FirstSeen.Before(previous.FirstSeen) {
					previous.FirstSeen = row.FirstSeen
				}
				if row.LastSeen.After(previous.LastSeen) {
					previous.LastSeen = row.LastSeen
				}
				selected[key] = previous
			} else {
				selected[key] = row
			}
		}
	}
	entries := make([]repository.ProcessTimelineEntry, 0, len(selected))
	for _, row := range selected {
		entries = append(entries, row)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Owner != entries[j].Owner {
			return entries[i].Owner < entries[j].Owner
		}
		return entries[i].Comm < entries[j].Comm
	})
	report.ReturnedProcessGroups = len(entries)
	if len(entries) > 0 {
		report.SampleCoverageStart = entries[0].FirstSeen
		report.SampleCoverageEnd = entries[0].LastSeen
		for _, entry := range entries[1:] {
			if !entry.FirstSeen.IsZero() && (report.SampleCoverageStart.IsZero() || entry.FirstSeen.Before(report.SampleCoverageStart)) {
				report.SampleCoverageStart = entry.FirstSeen
			}
			if entry.LastSeen.After(report.SampleCoverageEnd) {
				report.SampleCoverageEnd = entry.LastSeen
			}
		}
	}
	coverageComplete := !report.SampleCoverageStart.IsZero() && !report.SampleCoverageEnd.IsZero() &&
		!report.SampleCoverageStart.After(timeRange.StartTime.Add(ownerResourceCoverageEdgeTolerance)) &&
		!report.SampleCoverageEnd.Before(timeRange.EndTime.Add(-ownerResourceCoverageEdgeTolerance))
	report.Complete = len(entries) > 0 && len(queryRows["cpu_seconds"]) < ownerResourceReportTop && len(queryRows["rss"]) < ownerResourceReportTop && len(queryRows["swap"]) < ownerResourceReportTop && coverageComplete
	report.AttributionComplete = len(entries) > 0
	report.SwapCoverageComplete = len(entries) > 0
	byOwner := make(map[string]*models.OwnerResourceSummary)
	unknownCutoff := timeRange.EndTime.Add(-15 * time.Minute)
	for _, entry := range entries {
		owner := entry.Owner
		if owner == "" {
			owner = "unknown"
		}
		if owner == "unknown" {
			report.AttributionComplete = false
			b := &report.UnknownOwnerBreakdown
			recent := !entry.LastSeen.Before(unknownCutoff)
			if recent {
				b.RecentGroups++
				b.RecentSamples += entry.SampleCount
				b.RecentCoreHours += entry.CPUSeconds / 3600
				b.RecentRSSGiB += float64(entry.RSSKB) / 1024 / 1024
				b.RecentSwapGiB += float64(entry.SwapKB) / 1024 / 1024
			} else {
				b.OlderGroups++
				b.OlderSamples += entry.SampleCount
				b.OlderCoreHours += entry.CPUSeconds / 3600
				b.OlderRSSGiB += float64(entry.RSSKB) / 1024 / 1024
				b.OlderSwapGiB += float64(entry.SwapKB) / 1024 / 1024
			}
		}
		summary := byOwner[owner]
		if summary == nil {
			summary = &models.OwnerResourceSummary{Owner: owner}
			byOwner[owner] = summary
		}
		summary.ProcessGroups++
		summary.Samples += entry.SampleCount
		summary.SwapMeasuredSamples += entry.SwapMeasuredSamples
		summary.SwapUnknownSamples += entry.SwapUnknownSamples
		summary.CoreHours += entry.CPUSeconds / 3600
		summary.MeanRSSGiBProcessSum += float64(entry.RSSKB) / 1024 / 1024
		summary.MeanSwapGiBProcessSum += float64(entry.SwapKB) / 1024 / 1024
		report.SwapMeasuredSamples += entry.SwapMeasuredSamples
		report.SwapUnknownSamples += entry.SwapUnknownSamples
		if entry.SwapMeasuredSamples > 0 {
			if report.SwapCoverageStart.IsZero() || entry.SwapCoverageStart.Before(report.SwapCoverageStart) {
				report.SwapCoverageStart = entry.SwapCoverageStart
			}
			if entry.SwapCoverageEnd.After(report.SwapCoverageEnd) {
				report.SwapCoverageEnd = entry.SwapCoverageEnd
			}
		}
		if entry.SwapUnknownSamples > 0 || entry.SwapMeasuredSamples == 0 {
			report.SwapCoverageComplete = false
		}
		vramGiB := entry.GPUVRAMMB / 1024
		if vramGiB > summary.PeakSingleProcessVRAMGiB {
			summary.PeakSingleProcessVRAMGiB = vramGiB
		}
	}
	report.UnknownOwnerBreakdown.RecentCutoff = unknownCutoff
	ownerRows := make([]models.OwnerResourceSummary, 0, len(byOwner))
	for _, summary := range byOwner {
		if summary.Samples > 0 {
			summary.CPUMetricState, summary.RSSMetricState = "measured", "measured"
		} else {
			summary.CPUMetricState, summary.RSSMetricState = "unavailable", "unavailable"
		}
		if summary.SwapMeasuredSamples == 0 {
			summary.SwapMetricState = "unavailable"
		} else if summary.SwapUnknownSamples > 0 {
			summary.SwapMetricState = "partial"
		} else {
			summary.SwapMetricState = "measured"
		}
		if summary.PeakSingleProcessVRAMGiB > 0 {
			summary.HistoricalVRAMMetricState = "measured"
		} else {
			summary.HistoricalVRAMMetricState = "not_observed_in_process_timeline"
		}
		if summary.Owner != "unknown" {
			ownerRows = append(ownerRows, *summary)
		}
	}
	report.SwapCoverageComplete = report.SwapCoverageComplete && report.SwapMeasuredSamples > 0 &&
		!report.SwapCoverageStart.IsZero() && !report.SwapCoverageEnd.IsZero() &&
		!report.SwapCoverageStart.After(timeRange.StartTime.Add(ownerResourceCoverageEdgeTolerance)) &&
		!report.SwapCoverageEnd.Before(timeRange.EndTime.Add(-ownerResourceCoverageEdgeTolerance))
	report.Rankings = models.OwnerResourceRankings{
		CoreHours: rankOwnerSummaries(ownerRows, "cpu"), RSSGiB: rankOwnerSummaries(ownerRows, "rss"), SwapGiB: rankOwnerSummaries(ownerRows, "swap"),
		CoreHoursProcessGroups: len(queryRows["cpu_seconds"]), RSSProcessGroups: len(queryRows["rss"]), SwapProcessGroups: len(queryRows["swap"]),
		SelectedProcessGroups: len(ownerRows),
		CoreHoursCapped:       len(queryRows["cpu_seconds"]) >= ownerResourceReportTop, RSSCapped: len(queryRows["rss"]) >= ownerResourceReportTop, SwapCapped: len(queryRows["swap"]) >= ownerResourceReportTop,
	}
	report.OwnerCount = len(ownerRows)
	report.Owners = rankOwnerSummaries(ownerRows, "cpu")
	report.OwnersTruncated = report.OwnerCount > len(report.Owners)
	return report, nil
}

func (s *ReportService) hostResourceWindow(ctx context.Context, r repository.TimeRange) (models.HostResourceWindow, error) {
	window := models.HostResourceWindow{Status: "unavailable", MemoryStatus: "unavailable", SwapStatus: "unavailable"}
	keys := []string{"total", "available", "swap.total", "swap.used"}
	series := make([]map[time.Time]float64, len(keys))
	buckets := reportTimeBuckets(r, repository.DefaultMetricsLimit)
	pointsByKey, err := s.repo.GetHistoricalMetricFields(ctx, "memory", keys, r, buckets)
	if err != nil {
		return window, fmt.Errorf("read host memory window: %w", err)
	}
	for i, key := range keys {
		points := pointsByKey[key]
		series[i] = make(map[time.Time]float64, len(points))
		for _, p := range points {
			series[i][p.Timestamp] = p.Value
		}
	}
	type sample struct {
		at                                    time.Time
		total, available, swapTotal, swapUsed float64
	}
	samples := make([]sample, 0, len(series[0]))
	for at, total := range series[0] {
		available, ok1 := series[1][at]
		swapTotal, ok2 := series[2][at]
		swapUsed, ok3 := series[3][at]
		if ok1 && ok2 && ok3 && total > 0 && swapTotal >= 0 {
			samples = append(samples, sample{at, total, available, swapTotal, swapUsed})
		}
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].at.Before(samples[j].at) })
	if len(samples) == 0 {
		return window, nil
	}
	window.Sampled = len(buckets) > 0
	const gib = float64(1 << 30)
	first, last := samples[0], samples[len(samples)-1]
	window.CoverageStart, window.CoverageEnd, window.SampleCount = first.at, last.at, len(samples)
	window.TotalRAMStartGiB, window.TotalRAMEndGiB = first.total/gib, last.total/gib
	window.AvailableRAMStartGiB, window.AvailableRAMEndGiB = first.available/gib, last.available/gib
	window.AvailableRAMMinGiB, window.AvailableRAMMaxGiB = first.available/gib, first.available/gib
	window.SwapTotalStartGiB, window.SwapTotalEndGiB = first.swapTotal/gib, last.swapTotal/gib
	window.SwapUsedStartGiB, window.SwapUsedEndGiB = first.swapUsed/gib, last.swapUsed/gib
	window.SwapUsedMinGiB, window.SwapUsedMaxGiB = first.swapUsed/gib, first.swapUsed/gib
	for _, x := range samples[1:] {
		a := x.available / gib
		sw := x.swapUsed / gib
		if a < window.AvailableRAMMinGiB {
			window.AvailableRAMMinGiB = a
		}
		if a > window.AvailableRAMMaxGiB {
			window.AvailableRAMMaxGiB = a
		}
		if sw < window.SwapUsedMinGiB {
			window.SwapUsedMinGiB = sw
		}
		if sw > window.SwapUsedMaxGiB {
			window.SwapUsedMaxGiB = sw
		}
	}
	window.AvailableRAMChangeGiB = window.AvailableRAMEndGiB - window.AvailableRAMStartGiB
	window.SwapUsedChangeGiB = window.SwapUsedEndGiB - window.SwapUsedStartGiB
	window.MemoryStatus, window.SwapStatus = "measured", "measured"
	window.CompatibleWithReportWindow = !first.at.After(r.StartTime.Add(ownerResourceCoverageEdgeTolerance)) && !last.at.Before(r.EndTime.Add(-ownerResourceCoverageEdgeTolerance))
	window.Status = "partial"
	if window.CompatibleWithReportWindow {
		window.Status = "measured"
	}
	switch {
	case window.SwapUsedChangeGiB > 0.10:
		window.SwapTrend = "increasing"
	case window.SwapUsedChangeGiB < -0.10:
		window.SwapTrend = "decreasing"
	default:
		window.SwapTrend = "flat"
	}
	return window, nil
}

func hostResourceRecommendations(host models.HostResourceWindow) []string {
	if host.Status == "unavailable" {
		return []string{"Host-wide RAM headroom and swap trend are unavailable in the retained compatible sample set; preserve this as unknown instead of substituting process-group sums."}
	}
	compatibility := "partial coverage"
	if host.CompatibleWithReportWindow {
		compatibility = "report-window compatible coverage"
	}
	extremaScope := ""
	if host.Sampled {
		extremaScope = " The minimum and maximum are from up to 1,000 time-bucket samples; brief excursions between sampled points may be absent."
	}
	return []string{
		fmt.Sprintf("Host RAM headroom: %.2f GiB available at the start and %.2f GiB at the end (change %+.2f GiB; sampled min %.2f GiB) over %s. These are whole-host samples and %s.%s Use owner rankings to target follow-up.", host.AvailableRAMStartGiB, host.AvailableRAMEndGiB, host.AvailableRAMChangeGiB, host.AvailableRAMMinGiB, host.CoverageStart.Format(time.RFC3339)+" to "+host.CoverageEnd.Format(time.RFC3339), compatibility, extremaScope),
		fmt.Sprintf("Host-wide swap: %.2f GiB used of %.2f GiB total at start, %.2f GiB of %.2f GiB at end; trend %s (%+.2f GiB). This is host swap usage, separate from per-owner process swap sums.", host.SwapUsedStartGiB, host.SwapTotalStartGiB, host.SwapUsedEndGiB, host.SwapTotalEndGiB, host.SwapTrend, host.SwapUsedChangeGiB),
	}
}

func rankOwnerSummaries(owners []models.OwnerResourceSummary, metric string) []models.OwnerResourceSummary {
	out := append([]models.OwnerResourceSummary(nil), owners...)
	sort.Slice(out, func(i, j int) bool {
		var a, b float64
		switch metric {
		case "cpu":
			a, b = out[i].CoreHours, out[j].CoreHours
		case "rss":
			a, b = out[i].MeanRSSGiBProcessSum, out[j].MeanRSSGiBProcessSum
		default:
			a, b = out[i].MeanSwapGiBProcessSum, out[j].MeanSwapGiBProcessSum
		}
		if a != b {
			return a > b
		}
		return out[i].Owner < out[j].Owner
	})
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

// calculateTimeRange determines the time range for the report
func (s *ReportService) calculateTimeRange(ctx context.Context, reportType string) (repository.TimeRange, error) {
	now := s.clock.Now()
	start := reportStart(now, reportType)
	// Clamp the requested window to the first retained sample when available.
	earliest, err := s.repo.GetEarliestMetricTime(ctx)
	if err != nil && ctx.Err() != nil {
		return repository.TimeRange{}, ctx.Err()
	}
	if err == nil && earliest.After(start) {
		start = earliest
	}
	return repository.TimeRange{StartTime: start, EndTime: now}, nil
}

func reportStart(now time.Time, reportType string) time.Time {
	if reportType == "weekly" {
		return now.AddDate(0, 0, -7)
	}
	return now.AddDate(0, 0, -1)
}

func reportObservationTime(state models.MetricState, metric *models.MetricsResponse) (time.Time, bool) {
	if !state.ObservedAt.IsZero() {
		return state.ObservedAt, false
	}
	if metric != nil && !metric.Timestamp.IsZero() {
		return metric.Timestamp, true
	}
	return time.Time{}, false
}

func reportSignalValid(state models.MetricState, metric *models.MetricsResponse, units string, minValue, maxValue float64) bool {
	observedAt, _ := reportObservationTime(state, metric)
	integerValue := units != "count" && units != "processes" || math.Trunc(state.Value) == state.Value
	return state.Status == "measured" && state.Provenance != "" && state.Units == units && !observedAt.IsZero() && integerValue &&
		!math.IsNaN(state.Value) && !math.IsInf(state.Value, 0) && state.Value >= minValue && state.Value <= maxValue
}

func reportSignalCoverage(metrics []*models.MetricsResponse) []models.ReportSignalCoverage {
	signals := []struct {
		name    string
		units   string
		min     float64
		max     float64
		integer bool
		state   func(*models.MetricsResponse) models.MetricState
	}{
		{name: "cpu_usage", units: "percent", max: 100, state: func(m *models.MetricsResponse) models.MetricState { return m.CPUState }},
		{name: "memory_usage", units: "percent", max: 100, state: func(m *models.MetricsResponse) models.MetricState { return m.MemoryState }},
		{name: "tcp_connections", units: "count", max: math.MaxFloat64, integer: true, state: func(m *models.MetricsResponse) models.MetricState { return m.ConnectionsState }},
		{name: "tcp_established_rate", units: "connections/second", min: -math.MaxFloat64, max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.NetworkEstablishedRate }},
		{name: "tcp_time_wait_rate", units: "connections/second", min: -math.MaxFloat64, max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.NetworkTimeWaitRate }},
		{name: "tcp_close_wait_rate", units: "connections/second", min: -math.MaxFloat64, max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.NetworkCloseWaitRate }},
		{name: "network_bandwidth_in", units: "Mbps", max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.NetworkBandwidthIn }},
		{name: "network_bandwidth_out", units: "Mbps", max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.NetworkBandwidthOut }},
		{name: "gpu_usage", units: "percent", max: 100, state: func(m *models.MetricsResponse) models.MetricState { return m.GPUState }},
		{name: "gpu_processes", units: "processes", max: math.MaxFloat64, integer: true, state: func(m *models.MetricsResponse) models.MetricState { return m.GPUProcessesState }},
		{name: "disk_usage", units: "percent", max: 100, state: func(m *models.MetricsResponse) models.MetricState { return m.DiskState }},
		{name: "disk_read_rate", units: "MB/s", max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.DiskReadRateState }},
		{name: "disk_write_rate", units: "MB/s", max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.DiskWriteRateState }},
		{name: "cpu_context_switches", units: "per second", max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.CPUContextSwitchesPerSecond }},
		{name: "cpu_interrupts", units: "per second", max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.CPUInterruptsPerSecond }},
		{name: "cpu_normalized_load_1", units: "load/core", max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.CPUNormalizedLoad1 }},
		{name: "cpu_normalized_load_5", units: "load/core", max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.CPUNormalizedLoad5 }},
		{name: "cpu_run_queue_depth", units: "processes", max: math.MaxFloat64, integer: true, state: func(m *models.MetricsResponse) models.MetricState { return m.CPURunQueueDepth }},
		{name: "cpu_stall_some_avg10", units: "percent", max: 100, state: func(m *models.MetricsResponse) models.MetricState { return m.CPUStallSomeAvg10 }},
		{name: "cpu_stall_full_avg10", units: "percent", max: 100, state: func(m *models.MetricsResponse) models.MetricState { return m.CPUStallFullAvg10 }},
		{name: "cpu_core_imbalance", units: "percentage points", max: 100, state: func(m *models.MetricsResponse) models.MetricState { return m.CPUCoreImbalanceIndex }},
		{name: "cpu_mode_iowait", units: "percent", max: 100, state: func(m *models.MetricsResponse) models.MetricState { return m.CPUModeIowait }},
		{name: "cpu_mode_steal", units: "percent", max: 100, state: func(m *models.MetricsResponse) models.MetricState { return m.CPUModeSteal }},
		{name: "swap_usage", units: "percent", max: 100, state: func(m *models.MetricsResponse) models.MetricState { return m.SwapState }},
		{name: "swap_traffic", units: "pages per second", max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.SwapTrafficState }},
		{name: "major_faults", units: "faults per second", max: math.MaxFloat64, state: func(m *models.MetricsResponse) models.MetricState { return m.MajorFaultsState }},
		{name: "fragmentation_index", units: "order", max: math.MaxFloat64, integer: true, state: func(m *models.MetricsResponse) models.MetricState { return m.FragmentationIndexState }},
		{name: "process_total_count", units: "processes", max: math.MaxFloat64, integer: true, state: func(m *models.MetricsResponse) models.MetricState { return m.ProcessTotalCount }},
		{name: "process_zombie_count", units: "processes", max: math.MaxFloat64, integer: true, state: func(m *models.MetricsResponse) models.MetricState { return m.ProcessZombieCount }},
		{name: "process_high_thread_count", units: "processes", max: math.MaxFloat64, integer: true, state: func(m *models.MetricsResponse) models.MetricState { return m.ProcessHighThreadCount }},
		{name: "process_leak_candidate_count", units: "processes", max: math.MaxFloat64, integer: true, state: func(m *models.MetricsResponse) models.MetricState { return m.ProcessLeakCandidateCount }},
	}
	interfaceNames := map[string]struct{}{}
	for _, metric := range metrics {
		if metric == nil {
			continue
		}
		for _, iface := range metric.NetworkInterfaces {
			if iface.Name != "" {
				interfaceNames[iface.Name] = struct{}{}
			}
		}
	}
	orderedInterfaces := make([]string, 0, len(interfaceNames))
	for name := range interfaceNames {
		orderedInterfaces = append(orderedInterfaces, name)
	}
	sort.Strings(orderedInterfaces)
	for _, interfaceName := range orderedInterfaces {
		for _, rate := range []struct{ field, units string }{
			{"receive_bytes_per_second", "bytes/second"}, {"transmit_bytes_per_second", "bytes/second"},
			{"receive_packets_per_second", "packets/second"}, {"transmit_packets_per_second", "packets/second"},
		} {
			name, field, units := interfaceName, rate.field, rate.units
			signals = append(signals, struct {
				name    string
				units   string
				min     float64
				max     float64
				integer bool
				state   func(*models.MetricsResponse) models.MetricState
			}{
				name: fmt.Sprintf("network_interface.%s.%s", name, field), units: units, max: math.MaxFloat64,
				state: func(metric *models.MetricsResponse) models.MetricState {
					if metric == nil {
						return models.MetricState{Status: "not_yet_sampled"}
					}
					for _, iface := range metric.NetworkInterfaces {
						if iface.Name != name {
							continue
						}
						switch field {
						case "receive_bytes_per_second":
							return iface.ReceiveBytesPerSecond
						case "transmit_bytes_per_second":
							return iface.TransmitBytesPerSecond
						case "receive_packets_per_second":
							return iface.ReceivePacketsPerSecond
						case "transmit_packets_per_second":
							return iface.TransmitPacketsPerSecond
						}
					}
					return models.MetricState{Status: "not_yet_sampled", Units: units, Reason: "interface was not present in this history sample"}
				},
			})
		}
	}
	result := make([]models.ReportSignalCoverage, 0, len(signals))
	for _, signal := range signals {
		coverage := models.ReportSignalCoverage{Signal: signal.name, Units: signal.units, TotalSamples: len(metrics), StateCounts: map[string]int{}}
		sources := map[string]struct{}{}
		for _, metric := range metrics {
			state := signal.state(metric)
			status := state.Status
			if status == "" {
				status = "not_yet_sampled"
			}
			valid := reportSignalValid(state, metric, signal.units, signal.min, signal.max)
			if valid && signal.integer && math.Trunc(state.Value) != state.Value {
				valid = false
			}
			if status == "measured" && !valid {
				status = "invalid_measured"
				coverage.InvalidMeasuredSamples++
			}
			coverage.StateCounts[status]++
			if !valid {
				continue
			}
			coverage.MeasuredSamples++
			if state.Provenance == "" {
				sources["unknown"] = struct{}{}
			} else {
				sources[state.Provenance] = struct{}{}
			}
			observedAt, fallback := reportObservationTime(state, metric)
			if fallback {
				coverage.TimestampFallbackSamples++
			}
			if coverage.FirstObservedAt == nil || observedAt.Before(*coverage.FirstObservedAt) {
				value := observedAt
				coverage.FirstObservedAt = &value
			}
			if coverage.LastObservedAt == nil || observedAt.After(*coverage.LastObservedAt) {
				value := observedAt
				coverage.LastObservedAt = &value
			}
		}
		coverage.UnavailableSamples = coverage.TotalSamples - coverage.MeasuredSamples
		for source := range sources {
			coverage.Sources = append(coverage.Sources, source)
		}
		sort.Strings(coverage.Sources)
		result = append(result, coverage)
	}
	return result
}

func reportAlertEvidence(alerts []*models.Alert) []models.ReportAlertEvidence {
	result := make([]models.ReportAlertEvidence, 0, len(alerts))
	for _, alert := range alerts {
		if alert == nil {
			continue
		}
		evidence := models.ReportAlertEvidence{
			ID: alert.ID, Type: alert.Type, Severity: alert.Severity, Message: alert.Message,
			MetricName: alert.MetricName, MetricValue: alert.MetricValue, Timestamp: alert.Timestamp,
			AckedAt: alert.AckedAt, ResolvedAt: alert.ResolvedAt,
		}
		if alert.Details != nil {
			evidence.Details = cloneJSONMap(alert.Details)
			evidence.ObservationSource, _ = alert.Details["observation_provenance"].(string)
			evidence.ObservationUnits, _ = alert.Details["observation_units"].(string)
			evidence.ObservationCycleID, _ = alert.Details["observation_cycle_id"].(string)
			if raw, ok := alert.Details["observation_observed_at"].(string); ok {
				if observedAt, err := time.Parse(time.RFC3339Nano, raw); err == nil {
					evidence.ObservationAt = &observedAt
				}
			}
		}
		result = append(result, evidence)
	}
	return result
}

func cloneJSONMap(input map[string]interface{}) map[string]interface{} {
	if input == nil {
		return nil
	}
	copy := make(map[string]interface{}, len(input))
	for key, value := range input {
		copy[key] = value
	}
	return copy
}

// gatherHistoricalMetrics retrieves all metrics within the time range
func (s *ReportService) gatherHistoricalMetrics(ctx context.Context, timeRange repository.TimeRange) ([]*models.MetricsResponse, error) {
	const reportSampleLimit = repository.DefaultMetricsLimit
	filter := repository.MetricsFilter{
		TimeRange:     timeRange,
		Limit:         reportSampleLimit,
		SampleBuckets: reportTimeBuckets(timeRange, reportSampleLimit),
	}

	return s.repo.GetMetrics(ctx, filter)
}

// reportTimeBuckets bounds report work while selecting observations across the
// whole requested interval instead of silently keeping only its newest tail.
func reportTimeBuckets(window repository.TimeRange, count int) []repository.TimeRange {
	duration := window.EndTime.Sub(window.StartTime)
	if count <= 0 || duration <= 0 || window.StartTime.IsZero() || window.EndTime.IsZero() {
		return nil
	}
	if count > repository.MaxMetricsLimit {
		count = repository.MaxMetricsLimit
	}
	buckets := make([]repository.TimeRange, 0, count)
	for i := 0; i < count; i++ {
		startOffset := time.Duration(int64(duration) * int64(i) / int64(count))
		endOffset := time.Duration(int64(duration) * int64(i+1) / int64(count))
		bucketStart := window.StartTime.Add(startOffset)
		if i == 0 {
			// Repository buckets are (start, end]; include a sample exactly at
			// the report's inclusive lower boundary.
			bucketStart = bucketStart.Add(-time.Nanosecond)
		}
		buckets = append(buckets, repository.TimeRange{
			StartTime: bucketStart,
			EndTime:   window.StartTime.Add(endOffset),
		})
	}
	return buckets
}

// generateExecutiveSummary creates a high-level summary of system health
func (s *ReportService) generateExecutiveSummary(metrics []*models.MetricsResponse, investigations []*models.Investigation, alerts []*models.Alert, reportType string) models.EnhancedExecutiveSummary {
	if len(metrics) == 0 {
		health := "unknown"
		activeAlerts := activeConditionAlertCount(alerts)
		if activeAlerts > 5 {
			health = "warning"
		}
		for _, alert := range alerts {
			if alert == nil || alert.Type != ConditionAlertType || alert.ResolvedAt != nil {
				continue
			}
			if alert.Severity == SeverityCritical {
				health = "critical"
			} else if health == "unknown" && activeAlerts > 0 {
				health = "warning"
			}
		}
		findings := []string{"No metrics data available for this time period"}
		if activeAlerts > 0 {
			findings = append(findings, fmt.Sprintf("%d alert conditions remain active", activeAlerts))
		}
		return models.EnhancedExecutiveSummary{
			OverallHealth: health,
			KeyFindings:   findings,
		}
	}

	// Calculate averages only from valid, timestamped observations. Missing or
	// malformed measurements must not silently contribute a healthy zero.
	var totalCPU, totalMemory, totalTCP float64
	var highCPUCount, highMemoryCount int
	var cpuCount, memoryCount, tcpCount int

	for _, metric := range metrics {
		if reportSignalValid(metric.CPUState, metric, "percent", 0, 100) {
			totalCPU += metric.CPUState.Value
			cpuCount++
		}
		if reportSignalValid(metric.MemoryState, metric, "percent", 0, 100) {
			totalMemory += metric.MemoryState.Value
			memoryCount++
		}
		if reportSignalValid(metric.ConnectionsState, metric, "count", 0, math.MaxFloat64) {
			totalTCP += metric.ConnectionsState.Value
			tcpCount++
		}

		if reportSignalValid(metric.CPUState, metric, "percent", 0, 100) && metric.CPUState.Value > 80 {
			highCPUCount++
		}
		if reportSignalValid(metric.MemoryState, metric, "percent", 0, 100) && metric.MemoryState.Value > 85 {
			highMemoryCount++
		}
	}

	avgCPU, avgMemory, avgTCP := 0.0, 0.0, 0.0
	if cpuCount > 0 {
		avgCPU = totalCPU / float64(cpuCount)
	}
	if memoryCount > 0 {
		avgMemory = totalMemory / float64(memoryCount)
	}
	if tcpCount > 0 {
		avgTCP = totalTCP / float64(tcpCount)
	}

	// Determine overall health. Missing evidence cannot be summarized as healthy.
	health := "unknown"
	if cpuCount+memoryCount+tcpCount > 0 {
		health = "healthy"
	}
	if health != "unknown" && (cpuCount < len(metrics) || memoryCount < len(metrics) || tcpCount < len(metrics)) {
		health = "partial"
	}
	activeAlerts := activeConditionAlertCount(alerts)
	if avgCPU > 80 || avgMemory > 85 || activeAlerts > 5 {
		health = "warning"
	}
	if avgCPU > 95 || avgMemory > 95 || activeAlerts > 10 {
		health = "critical"
	}
	for _, alert := range alerts {
		if alert == nil || alert.Type != ConditionAlertType || alert.ResolvedAt != nil {
			continue
		}
		if alert.Severity == SeverityCritical {
			health = "critical"
		} else if alert.Severity == SeverityWarning && health != "critical" {
			health = "warning"
		}
	}

	// Generate key findings
	findings := []string{fmt.Sprintf("Signal coverage: CPU %d/%d, memory %d/%d, TCP connections %d/%d measured samples", cpuCount, len(metrics), memoryCount, len(metrics), tcpCount, len(metrics))}
	if cpuCount > 0 {
		findings = append(findings, fmt.Sprintf("Average CPU usage: %.1f%%", avgCPU))
	}
	if memoryCount > 0 {
		findings = append(findings, fmt.Sprintf("Average memory usage: %.1f%%", avgMemory))
	}
	if tcpCount > 0 {
		findings = append(findings, fmt.Sprintf("Average TCP connections: %.0f", avgTCP))
	}

	if highCPUCount > 0 {
		findings = append(findings, fmt.Sprintf("High CPU usage detected %d times (>80%%)", highCPUCount))
	}
	if highMemoryCount > 0 {
		findings = append(findings, fmt.Sprintf("High memory usage detected %d times (>85%%)", highMemoryCount))
	}
	if len(investigations) > 0 {
		findings = append(findings, fmt.Sprintf("%d investigations conducted", len(investigations)))
	}
	if activeAlerts > 0 {
		findings = append(findings, fmt.Sprintf("%d alert conditions are currently active", activeAlerts))
	}

	timeDesc := "24 hours"
	if reportType == "weekly" {
		timeDesc = "7 days"
	}

	return models.EnhancedExecutiveSummary{
		OverallHealth:   health,
		KeyFindings:     findings,
		TimeDescription: timeDesc,
		MetricsAnalyzed: len(metrics),
	}
}

func activeConditionAlertCount(alerts []*models.Alert) int {
	count := 0
	for _, alert := range alerts {
		if alert != nil && alert.Type == ConditionAlertType && alert.ResolvedAt == nil {
			count++
		}
	}
	return count
}

// analyzePerformance provides detailed performance analysis
func (s *ReportService) analyzePerformance(metrics []*models.MetricsResponse, timeRange repository.TimeRange) models.PerformanceAnalysis {
	if len(metrics) == 0 {
		return models.PerformanceAnalysis{CPU: models.MetricStats{Status: "unavailable"}, Memory: models.MetricStats{Status: "unavailable"}}
	}

	// Calculate performance statistics with timestamps
	cpuMetrics := measuredCPU(metrics)
	memoryMetrics := measuredMemory(metrics)
	cpuStats := calculateStatsWithTime(cpuMetrics, func(m *models.MetricsResponse) float64 { return m.CPUState.Value })
	memoryStats := calculateStatsWithTime(memoryMetrics, func(m *models.MetricsResponse) float64 { return m.MemoryState.Value })

	cpuStatus := metricStatisticsStatus(len(cpuMetrics), len(metrics))
	memoryStatus := metricStatisticsStatus(len(memoryMetrics), len(metrics))
	return models.PerformanceAnalysis{
		CPU: models.MetricStats{
			Status:          cpuStatus,
			Samples:         len(cpuMetrics),
			ExpectedSamples: len(metrics),
			Average:         cpuStats.avg,
			Min:             cpuStats.min,
			Max:             cpuStats.max,
			StdDev:          cpuStats.stddev,
			PeakValue:       cpuStats.max,
			PeakTime:        cpuStats.maxTime,
			MinTime:         cpuStats.minTime,
		},
		Memory: models.MetricStats{
			Status:          memoryStatus,
			Samples:         len(memoryMetrics),
			ExpectedSamples: len(metrics),
			Average:         memoryStats.avg,
			Min:             memoryStats.min,
			Max:             memoryStats.max,
			StdDev:          memoryStats.stddev,
			PeakValue:       memoryStats.max,
			PeakTime:        memoryStats.maxTime,
			MinTime:         memoryStats.minTime,
		},
		TimeRange: fmt.Sprintf("%s to %s",
			timeRange.StartTime.Format("2006-01-02 15:04"),
			timeRange.EndTime.Format("2006-01-02 15:04")),
	}
}

func metricStatisticsStatus(samples, expected int) string {
	if samples == 0 {
		return "unavailable"
	}
	if samples < expected {
		return "partial"
	}
	return "measured"
}

type statsWithTime struct {
	avg, min, max, stddev float64
	minTime, maxTime      time.Time
}

func calculateStatsWithTime(metrics []*models.MetricsResponse, valueExtractor func(*models.MetricsResponse) float64) statsWithTime {
	if len(metrics) == 0 {
		return statsWithTime{}
	}

	// Extract values and calculate min, max with timestamps
	values := make([]float64, len(metrics))
	min, max := valueExtractor(metrics[0]), valueExtractor(metrics[0])
	minTime, maxTime := metrics[0].Timestamp, metrics[0].Timestamp
	var sum float64

	for i, m := range metrics {
		v := valueExtractor(m)
		values[i] = v
		sum += v

		if v < min {
			min = v
			minTime = m.Timestamp
		}
		if v > max {
			max = v
			maxTime = m.Timestamp
		}
	}

	avg := sum / float64(len(values))

	// Calculate sample standard deviation
	var varianceSum float64
	for _, v := range values {
		varianceSum += math.Pow(v-avg, 2)
	}
	// Use sample standard deviation formula (n-1) for better statistical accuracy
	var stddev float64
	if len(values) > 1 {
		stddev = math.Sqrt(varianceSum / float64(len(values)-1))
	} else {
		stddev = 0 // Single data point has no standard deviation
	}

	return statsWithTime{
		avg:     avg,
		min:     min,
		max:     max,
		stddev:  stddev,
		minTime: minTime,
		maxTime: maxTime,
	}
}

func measuredCPU(metrics []*models.MetricsResponse) []*models.MetricsResponse {
	return measuredMetric(metrics, func(m *models.MetricsResponse) bool { return reportSignalValid(m.CPUState, m, "percent", 0, 100) })
}

func measuredMemory(metrics []*models.MetricsResponse) []*models.MetricsResponse {
	return measuredMetric(metrics, func(m *models.MetricsResponse) bool { return reportSignalValid(m.MemoryState, m, "percent", 0, 100) })
}

func measuredConnections(metrics []*models.MetricsResponse) []*models.MetricsResponse {
	return measuredMetric(metrics, func(m *models.MetricsResponse) bool {
		return reportSignalValid(m.ConnectionsState, m, "count", 0, math.MaxFloat64)
	})
}

func measuredMetric(metrics []*models.MetricsResponse, keep func(*models.MetricsResponse) bool) []*models.MetricsResponse {
	result := make([]*models.MetricsResponse, 0, len(metrics))
	for _, metric := range metrics {
		if metric != nil && keep(metric) {
			result = append(result, metric)
		}
	}
	return result
}

// formatDuration formats a duration in a human-readable format
func formatDuration(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%.0f minutes", d.Minutes())
	} else if d < 24*time.Hour {
		hours := int(d.Hours())
		minutes := int(d.Minutes()) % 60
		if minutes > 0 {
			return fmt.Sprintf("%d hours, %d minutes", hours, minutes)
		}
		return fmt.Sprintf("%d hours", hours)
	} else {
		days := int(d.Hours() / 24)
		hours := int(d.Hours()) % 24
		if hours > 0 {
			return fmt.Sprintf("%d days, %d hours", days, hours)
		}
		return fmt.Sprintf("%d days", days)
	}
}

// analyzeTrends identifies trends in the metrics data
func (s *ReportService) analyzeTrends(metrics []*models.MetricsResponse) []models.Trend {
	if len(metrics) < 2 {
		return []models.Trend{}
	}

	// Sort metrics by timestamp
	sort.Slice(metrics, func(i, j int) bool {
		return metrics[i].Timestamp.Before(metrics[j].Timestamp)
	})

	trends := []models.Trend{}

	// Analyze CPU trend
	cpuTrend := analyzeTrend("CPU Usage", metrics, func(m *models.MetricsResponse) float64 { return m.CPUUsage })
	if cpuTrend.Direction != "stable" {
		trends = append(trends, cpuTrend)
	}

	// Analyze Memory trend
	memoryTrend := analyzeTrend("Memory Usage", metrics, func(m *models.MetricsResponse) float64 { return m.MemoryUsage })
	if memoryTrend.Direction != "stable" {
		trends = append(trends, memoryTrend)
	}

	return trends
}

func analyzeTrend(name string, metrics []*models.MetricsResponse, valueExtractor func(*models.MetricsResponse) float64) models.Trend {
	if len(metrics) < 2 {
		return models.Trend{Name: name, Direction: "stable"}
	}

	// Calculate average of first and last 10% of data points for more stable trend analysis
	n := len(metrics)
	tenth := n / 10
	if tenth < 1 {
		tenth = 1
	}

	// Calculate average of first 10% of data points
	var firstSum float64
	for i := 0; i < tenth; i++ {
		firstSum += valueExtractor(metrics[i])
	}
	firstAvg := firstSum / float64(tenth)

	// Calculate average of last 10% of data points
	var lastSum float64
	for i := n - tenth; i < n; i++ {
		lastSum += valueExtractor(metrics[i])
	}
	lastAvg := lastSum / float64(tenth)

	change := lastAvg - firstAvg

	// Calculate percentage change with protection against division by zero
	var changePercent float64
	if math.Abs(firstAvg) > 0.001 { // Avoid division by very small numbers
		changePercent = (change / math.Abs(firstAvg)) * 100
	} else if math.Abs(lastAvg) > 0.001 {
		// If first is near zero, calculate relative to last value instead
		changePercent = (change / math.Abs(lastAvg)) * 100
	} else {
		changePercent = 0 // Both values near zero
	}

	// Determine direction based on absolute change relative to average
	avgValue := (firstAvg + lastAvg) / 2
	direction := "stable"
	if avgValue > 0 {
		relativeChange := math.Abs(change) / avgValue
		if relativeChange > 0.1 { // 10% relative change threshold
			if change > 0 {
				direction = "increasing"
			} else {
				direction = "decreasing"
			}
		}
	} else if math.Abs(change) > 5 { // For zero-baseline metrics, use absolute threshold
		if change > 0 {
			direction = "increasing"
		} else {
			direction = "decreasing"
		}
	}

	return models.Trend{
		Name:          name,
		Direction:     direction,
		Change:        change,
		ChangePercent: changePercent,
	}
}

// generateRecommendations provides actionable recommendations
func (s *ReportService) generateRecommendations(performance models.PerformanceAnalysis, trends []models.Trend, alerts []*models.Alert) []string {
	recommendations := []string{}

	// Performance-based recommendations
	if performance.CPU.Average > 80 {
		recommendations = append(recommendations, "Consider scaling CPU resources or optimizing high-CPU processes")
	}
	if performance.Memory.Average > 85 {
		recommendations = append(recommendations, "Monitor memory usage closely and consider increasing available memory")
	}
	if performance.CPU.Max > 95 {
		recommendations = append(recommendations, "Investigate processes causing CPU spikes - check top CPU consumers")
	}
	if performance.Memory.Max > 95 {
		recommendations = append(recommendations, "Memory usage reached critical levels - review memory leaks or increase capacity")
	}

	// Trend-based recommendations
	for _, trend := range trends {
		if trend.Direction == "increasing" && trend.ChangePercent > 20 {
			recommendations = append(recommendations, fmt.Sprintf("%s is trending upward (+%.1f%%) - monitor closely", trend.Name, trend.ChangePercent))
		}
	}

	// Alert-based recommendations
	if len(alerts) > 10 {
		recommendations = append(recommendations, "High alert volume detected - review alert thresholds and investigate root causes")
	}
	if len(alerts) == 0 {
		recommendations = append(recommendations, "System appears stable with no active alerts")
	}

	if len(recommendations) == 0 {
		recommendations = append(recommendations, "System performance appears normal - continue regular monitoring")
	}

	return recommendations
}

// generateHighlights creates notable events and insights
func (s *ReportService) generateHighlights(metrics []*models.MetricsResponse, investigations []*models.Investigation, alerts []*models.Alert, reportType string) []string {
	highlights := []string{}

	if len(metrics) == 0 {
		highlights = append(highlights, "No metrics data collected during this period")
		return highlights
	}

	// Find peak resource usage
	var maxCPU, maxMemory float64
	var maxCPUTime, maxMemoryTime time.Time

	for _, metric := range metrics {
		if metric.CPUUsage > maxCPU {
			maxCPU = metric.CPUUsage
			maxCPUTime = metric.Timestamp
		}
		if metric.MemoryUsage > maxMemory {
			maxMemory = metric.MemoryUsage
			maxMemoryTime = metric.Timestamp
		}
	}

	// Add highlights for peak usage
	if maxCPU > 90 {
		highlights = append(highlights, fmt.Sprintf("Peak CPU usage: %.1f%% at %s", maxCPU, maxCPUTime.Format("Jan 02 15:04")))
	}
	if maxMemory > 90 {
		highlights = append(highlights, fmt.Sprintf("Peak memory usage: %.1f%% at %s", maxMemory, maxMemoryTime.Format("Jan 02 15:04")))
	}

	// Add investigation highlights
	for _, inv := range investigations {
		if inv.Status == models.StatusCompleted {
			highlights = append(highlights, fmt.Sprintf("Investigation %s completed: %s", inv.ID[:8], inv.Findings))
		}
	}

	// Add alert highlights (most recent)
	if len(alerts) > 0 {
		recentAlert := alerts[0] // Assuming alerts are ordered by recency
		highlights = append(highlights, fmt.Sprintf("Latest alert: %s (severity: %s)", recentAlert.Message, recentAlert.Severity))
	}

	// Time period summary
	timeDesc := "last 24 hours"
	if reportType == "weekly" {
		timeDesc = "last 7 days"
	}
	highlights = append(highlights, fmt.Sprintf("Analyzed %d metric data points over %s", len(metrics), timeDesc))

	return highlights
}

// ListReports retrieves all generated reports with summary information
func (s *ReportService) ListReports(ctx context.Context) ([]*models.EnhancedSystemReport, error) {
	// Get all enhanced reports from repository
	reports, err := s.repo.ListEnhancedReports(ctx)
	if err != nil {
		return nil, apierrors.Internal("Unable to retrieve reports", err)
	}

	// Sort by generation time (newest first)
	sort.Slice(reports, func(i, j int) bool {
		return reports[i].GeneratedAt.After(reports[j].GeneratedAt)
	})

	return reports, nil
}

// ListWeeklyScheduleRuns returns persisted receipts for the weekly report
// timer, independent of whether a report row was successfully generated.
func (s *ReportService) ListWeeklyScheduleRuns(ctx context.Context) ([]reports.ScheduleRun, error) {
	runs, err := s.repo.ListScheduleRuns(ctx, reports.WeeklyDetailedSchedule, 20)
	if err != nil {
		return nil, apierrors.Internal("Unable to retrieve scheduled report receipts", err)
	}
	return runs, nil
}

// GetReport retrieves a specific report by ID
func (s *ReportService) GetReport(ctx context.Context, reportID string) (*models.EnhancedSystemReport, error) {
	report, err := s.repo.GetEnhancedReport(ctx, reportID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, apierrors.NotFound("report", reportID)
		}
		return nil, apierrors.Internal("Unable to retrieve report", err)
	}
	return report, nil
}
