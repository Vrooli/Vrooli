package convert

import (
	reportspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/reports"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func EnhancedSystemReportToProto(r *models.EnhancedSystemReport) *reportspb.EnhancedSystemReport {
	if r == nil {
		return nil
	}
	pb := &reportspb.EnhancedSystemReport{
		ReportId:            r.ReportID,
		ReportType:          r.ReportType,
		GeneratedAt:         timestamppb.New(r.GeneratedAt),
		ActualDuration:      r.ActualDuration,
		DateRangeDisplay:    r.DateRangeDisplay,
		Recommendations:     r.Recommendations,
		Highlights:          r.Highlights,
		MetricsCount:        int32(r.MetricsCount),
		AlertsCount:         int32(r.AlertsCount),
		InvestigationsCount: int32(r.InvestigationsCount),
		HostResources:       hostResourceWindowToProto(r.HostResources),
	}
	pb.TimeRange = &reportspb.ReportTimeRange{
		StartTime: timestamppb.New(r.TimeRange.StartTime),
		EndTime:   timestamppb.New(r.TimeRange.EndTime),
	}
	pb.ExecutiveSummary = &reportspb.EnhancedExecutiveSummary{
		OverallHealth:   r.ExecutiveSummary.OverallHealth,
		KeyFindings:     r.ExecutiveSummary.KeyFindings,
		TimeDescription: r.ExecutiveSummary.TimeDescription,
		MetricsAnalyzed: int32(r.ExecutiveSummary.MetricsAnalyzed),
	}
	pb.Performance = &reportspb.PerformanceAnalysis{
		Cpu:       metricStatsToProto(r.Performance.CPU),
		Memory:    metricStatsToProto(r.Performance.Memory),
		TimeRange: r.Performance.TimeRange,
	}
	pb.OwnerResources = &reportspb.OwnerResourceReport{
		WindowStart:              timestamppb.New(r.OwnerResources.WindowStart),
		WindowEnd:                timestamppb.New(r.OwnerResources.WindowEnd),
		SampleCoverageStart:      timestamppb.New(r.OwnerResources.SampleCoverageStart),
		SampleCoverageEnd:        timestamppb.New(r.OwnerResources.SampleCoverageEnd),
		SwapCoverageStart:        timestamppb.New(r.OwnerResources.SwapCoverageStart),
		SwapCoverageEnd:          timestamppb.New(r.OwnerResources.SwapCoverageEnd),
		Complete:                 boolPtr(r.OwnerResources.Complete),
		AttributionComplete:      boolPtr(r.OwnerResources.AttributionComplete),
		SwapCoverageComplete:     boolPtr(r.OwnerResources.SwapCoverageComplete),
		ReturnedProcessGroups:    int32(r.OwnerResources.ReturnedProcessGroups),
		SwapMeasuredSamples:      int64Ptr(r.OwnerResources.SwapMeasuredSamples),
		SwapUnknownSamples:       int64Ptr(r.OwnerResources.SwapUnknownSamples),
		OwnerCount:               int32(r.OwnerResources.OwnerCount),
		OwnersTruncated:          boolPtr(r.OwnerResources.OwnersTruncated),
		InventoryHint:            r.OwnerResources.InventoryHint,
		SelectionMethod:          r.OwnerResources.SelectionMethod,
		RankingAttributionPolicy: r.OwnerResources.RankingAttributionPolicy,
		Owners:                   make([]*reportspb.OwnerResourceSummary, 0, len(r.OwnerResources.Owners)),
	}
	for _, owner := range r.OwnerResources.Owners {
		pb.OwnerResources.Owners = append(pb.OwnerResources.Owners, ownerResourceToProto(owner))
	}
	toList := func(src []models.OwnerResourceSummary) []*reportspb.OwnerResourceSummary {
		out := make([]*reportspb.OwnerResourceSummary, 0, len(src))
		for _, x := range src {
			out = append(out, ownerResourceToProto(x))
		}
		return out
	}
	rankings := r.OwnerResources.Rankings
	pb.OwnerResources.Rankings = &reportspb.OwnerResourceRankings{CoreHours: toList(rankings.CoreHours), RssGib: toList(rankings.RSSGiB), SwapGib: toList(rankings.SwapGiB), CoreHoursProcessGroups: int32(rankings.CoreHoursProcessGroups), RssProcessGroups: int32(rankings.RSSProcessGroups), SwapProcessGroups: int32(rankings.SwapProcessGroups), CoreHoursCapped: rankings.CoreHoursCapped, RssCapped: rankings.RSSCapped, SwapCapped: rankings.SwapCapped, SelectedProcessGroups: int32(rankings.SelectedProcessGroups)}
	b := r.OwnerResources.UnknownOwnerBreakdown
	pb.OwnerResources.UnknownOwnerBreakdown = &reportspb.UnattributedBreakdown{RecentCutoff: timestamppb.New(b.RecentCutoff), RecentGroups: int32Ptr(int32(b.RecentGroups)), RecentSamples: int64Ptr(b.RecentSamples), RecentCoreHours: float64Ptr(b.RecentCoreHours), RecentRssGibProcessSum: float64Ptr(b.RecentRSSGiB), RecentSwapGibProcessSum: float64Ptr(b.RecentSwapGiB), OlderGroups: int32Ptr(int32(b.OlderGroups)), OlderSamples: int64Ptr(b.OlderSamples), OlderCoreHours: float64Ptr(b.OlderCoreHours), OlderRssGibProcessSum: float64Ptr(b.OlderRSSGiB), OlderSwapGibProcessSum: float64Ptr(b.OlderSwapGiB)}
	v := r.CurrentVRAM
	pb.CurrentVram = &reportspb.CurrentVRAMSnapshot{Status: v.Status, ObservedAt: timestamppb.New(v.ObservedAt), SensingAvailable: v.SensingAvailable, Warnings: v.Warnings, Interpretation: v.Interpretation}
	for _, d := range v.Devices {
		pb.CurrentVram.Devices = append(pb.CurrentVram.Devices, &reportspb.CurrentVRAMDevice{Index: int32(d.Index), Name: d.Name, TotalBytes: d.TotalBytes, UsedBytes: d.UsedBytes, FreeBytes: d.FreeBytes, ClaimedBytes: d.ClaimedBytes})
	}
	for _, c := range v.Claims {
		pb.CurrentVram.Claims = append(pb.CurrentVram.Claims, &reportspb.CurrentVRAMClaim{OwnerKind: c.OwnerKind, OwnerId: c.OwnerID, AmountBytes: c.AmountBytes, GpuIndex: int32(c.GPUIndex), GpuIndexKnown: c.GPUIndexKnown, Status: c.Status, ActivityState: c.ActivityState})
	}
	if len(r.Trends) > 0 {
		pb.Trends = make([]*reportspb.Trend, len(r.Trends))
		for i, t := range r.Trends {
			pb.Trends[i] = &reportspb.Trend{
				Name:          t.Name,
				Direction:     t.Direction,
				Change:        t.Change,
				ChangePercent: t.ChangePercent,
			}
		}
	}
	return pb
}

func ownerResourceToProto(owner models.OwnerResourceSummary) *reportspb.OwnerResourceSummary {
	out := &reportspb.OwnerResourceSummary{
		Owner:                     owner.Owner,
		ProcessGroups:             int32(owner.ProcessGroups),
		Samples:                   owner.Samples,
		SwapMeasuredSamples:       int64Ptr(owner.SwapMeasuredSamples),
		SwapUnknownSamples:        int64Ptr(owner.SwapUnknownSamples),
		CpuMetricState:            owner.CPUMetricState,
		RssMetricState:            owner.RSSMetricState,
		SwapMetricState:           owner.SwapMetricState,
		HistoricalVramMetricState: owner.HistoricalVRAMMetricState,
	}
	if owner.CPUMetricState == "measured" {
		v := owner.CoreHours
		out.CoreHours = &v
	}
	if owner.RSSMetricState == "measured" {
		v := owner.MeanRSSGiBProcessSum
		out.MeanRssGibProcessSum = &v
	}
	if owner.SwapMetricState == "measured" || owner.SwapMetricState == "partial" {
		v := owner.MeanSwapGiBProcessSum
		out.MeanSwapGibProcessSum = &v
	}
	if owner.HistoricalVRAMMetricState == "measured" {
		v := owner.PeakSingleProcessVRAMGiB
		out.PeakSingleProcessVramGib = &v
	}
	return out
}

func hostResourceWindowToProto(h models.HostResourceWindow) *reportspb.HostResourceWindow {
	out := &reportspb.HostResourceWindow{Status: h.Status, SampleCount: int32(h.SampleCount), CompatibleWithReportWindow: h.CompatibleWithReportWindow, MemoryStatus: h.MemoryStatus, SwapStatus: h.SwapStatus, SwapTrend: h.SwapTrend}
	if h.MemoryStatus == "measured" || h.MemoryStatus == "partial" {
		out.TotalRamStartGib = float64Ptr(h.TotalRAMStartGiB)
		out.TotalRamEndGib = float64Ptr(h.TotalRAMEndGiB)
		out.AvailableRamStartGib = float64Ptr(h.AvailableRAMStartGiB)
		out.AvailableRamEndGib = float64Ptr(h.AvailableRAMEndGiB)
		out.AvailableRamMinGib = float64Ptr(h.AvailableRAMMinGiB)
		out.AvailableRamMaxGib = float64Ptr(h.AvailableRAMMaxGiB)
		out.AvailableRamChangeGib = float64Ptr(h.AvailableRAMChangeGiB)
	}
	if h.SwapStatus == "measured" || h.SwapStatus == "partial" {
		out.SwapTotalStartGib = float64Ptr(h.SwapTotalStartGiB)
		out.SwapTotalEndGib = float64Ptr(h.SwapTotalEndGiB)
		out.SwapUsedStartGib = float64Ptr(h.SwapUsedStartGiB)
		out.SwapUsedEndGib = float64Ptr(h.SwapUsedEndGiB)
		out.SwapUsedMinGib = float64Ptr(h.SwapUsedMinGiB)
		out.SwapUsedMaxGib = float64Ptr(h.SwapUsedMaxGiB)
		out.SwapUsedChangeGib = float64Ptr(h.SwapUsedChangeGiB)
	}
	if !h.CoverageStart.IsZero() {
		out.CoverageStart = timestamppb.New(h.CoverageStart)
	}
	if !h.CoverageEnd.IsZero() {
		out.CoverageEnd = timestamppb.New(h.CoverageEnd)
	}
	return out
}

func float64Ptr(v float64) *float64 { return &v }

func int32Ptr(v int32) *int32 { return &v }

func int64Ptr(v int64) *int64 { return &v }

func boolPtr(v bool) *bool { return &v }

func EnhancedSystemReportsToProto(rs []*models.EnhancedSystemReport) []*reportspb.EnhancedSystemReport {
	result := make([]*reportspb.EnhancedSystemReport, len(rs))
	for i, r := range rs {
		result[i] = EnhancedSystemReportToProto(r)
	}
	return result
}

func metricStatsToProto(ms models.MetricStats) *reportspb.MetricStats {
	return &reportspb.MetricStats{
		Average:   ms.Average,
		Min:       ms.Min,
		Max:       ms.Max,
		StdDev:    ms.StdDev,
		PeakValue: ms.PeakValue,
		PeakTime:  timestamppb.New(ms.PeakTime),
		MinTime:   timestamppb.New(ms.MinTime),
	}
}
