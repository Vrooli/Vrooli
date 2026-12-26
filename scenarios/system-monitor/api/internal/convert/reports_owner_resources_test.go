package convert

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestEnhancedSystemReportToProtoIncludesOwnerResources(t *testing.T) {
	start := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	report := &models.EnhancedSystemReport{
		OwnerResources: models.OwnerResourceReport{
			WindowStart:           start,
			WindowEnd:             start.Add(7 * 24 * time.Hour),
			SampleCoverageStart:   start.Add(time.Second),
			SampleCoverageEnd:     start.Add(7*24*time.Hour - time.Second),
			Complete:              true,
			AttributionComplete:   false,
			ReturnedProcessGroups: 2,
			Owners: []models.OwnerResourceSummary{{
				Owner:                    "scenario-a",
				ProcessGroups:            1,
				Samples:                  20,
				CoreHours:                1.5,
				MeanRSSGiBProcessSum:     2.25,
				MeanSwapGiBProcessSum:    0.5,
				PeakSingleProcessVRAMGiB: 1.25,
				CPUMetricState:           "measured", RSSMetricState: "measured", SwapMetricState: "measured", HistoricalVRAMMetricState: "measured",
			}, {Owner: "idle-owner", CPUMetricState: "measured", RSSMetricState: "measured", SwapMetricState: "measured", HistoricalVRAMMetricState: "not_observed_in_process_timeline"}},
			Rankings:              models.OwnerResourceRankings{CoreHours: []models.OwnerResourceSummary{{Owner: "cpu", CoreHours: 4}}, RSSGiB: []models.OwnerResourceSummary{{Owner: "ram", MeanRSSGiBProcessSum: 5}}, SwapGiB: []models.OwnerResourceSummary{{Owner: "swap", MeanSwapGiBProcessSum: 6}}, CoreHoursProcessGroups: 31, RSSProcessGroups: 32, SwapProcessGroups: 33, SelectedProcessGroups: 29, RSSCapped: true},
			UnknownOwnerBreakdown: models.UnattributedBreakdown{RecentCutoff: start, RecentGroups: 2, OlderGroups: 3},
		},
		CurrentVRAM:   models.CurrentVRAMSnapshot{Status: "measured", ObservedAt: start, SensingAvailable: true, Interpretation: "observed use and free are separate from claim reservations", Devices: []models.CurrentVRAMDevice{{Index: 0, Name: "gpu", UsedBytes: new(int64(10)), FreeBytes: new(int64(0)), ClaimedBytes: new(int64(40))}}, Claims: []models.CurrentVRAMClaim{{OwnerID: "model-a", AmountBytes: 40}}},
		HostResources: models.HostResourceWindow{Status: "measured", CoverageStart: start, CoverageEnd: start.Add(time.Hour), SampleCount: 99, CompatibleWithReportWindow: true, MemoryStatus: "measured", AvailableRAMStartGiB: 12, AvailableRAMEndGiB: 10, SwapStatus: "measured", SwapTotalEndGiB: 32, SwapUsedStartGiB: 2, SwapUsedEndGiB: 4, SwapTrend: "increasing"},
	}

	got := EnhancedSystemReportToProto(report).GetOwnerResources()
	if got == nil || !got.GetComplete() || got.GetAttributionComplete() || got.GetReturnedProcessGroups() != 2 {
		t.Fatalf("owner-resource report completeness = %+v", got)
	}
	if !got.GetWindowStart().AsTime().Equal(start) || len(got.GetOwners()) != 2 {
		t.Fatalf("owner-resource window/rows = %+v", got)
	}
	if !got.GetSampleCoverageStart().AsTime().Equal(start.Add(time.Second)) || !got.GetSampleCoverageEnd().AsTime().Equal(start.Add(7*24*time.Hour-time.Second)) {
		t.Fatalf("owner-resource sample coverage = [%s, %s]", got.GetSampleCoverageStart().AsTime(), got.GetSampleCoverageEnd().AsTime())
	}
	owner := got.GetOwners()[0]
	if owner.GetOwner() != "scenario-a" || owner.GetCoreHours() != 1.5 || owner.GetMeanRssGibProcessSum() != 2.25 || owner.GetMeanSwapGibProcessSum() != .5 || owner.GetPeakSingleProcessVramGib() != 1.25 {
		t.Fatalf("owner-resource summary = %+v", owner)
	}
	if got.GetRankings().GetCoreHours()[0].GetOwner() != "cpu" || got.GetRankings().GetRssGib()[0].GetOwner() != "ram" || got.GetRankings().GetSwapGib()[0].GetOwner() != "swap" || got.GetUnknownOwnerBreakdown().GetRecentGroups() != 2 || got.GetUnknownOwnerBreakdown().GetOlderGroups() != 3 {
		t.Fatalf("ranking or unknown split = %+v", got)
	}
	if got.GetRankings().GetCoreHoursProcessGroups() != 31 || got.GetRankings().GetRssProcessGroups() != 32 || got.GetRankings().GetSwapProcessGroups() != 33 || got.GetRankings().GetSelectedProcessGroups() != 29 || !got.GetRankings().GetRssCapped() {
		t.Fatalf("ranking source coverage = %+v", got.GetRankings())
	}
	if reportPB := EnhancedSystemReportToProto(report); reportPB.GetCurrentVram().GetDevices()[0].GetUsedBytes() != 10 || reportPB.CurrentVram.Devices[0].TotalBytes != nil || reportPB.CurrentVram.Devices[0].FreeBytes == nil || reportPB.GetCurrentVram().GetClaims()[0].GetAmountBytes() != 40 || reportPB.GetCurrentVram().GetInterpretation() == "" {
		t.Fatalf("VRAM observations/claims not preserved: %+v", reportPB.GetCurrentVram())
	}
	pbReport := EnhancedSystemReportToProto(report)
	if pbReport.GetHostResources().GetSampleCount() != 99 || !pbReport.GetHostResources().GetCompatibleWithReportWindow() || pbReport.GetHostResources().GetSwapUsedEndGib() != 4 {
		t.Fatalf("host whole-system window lost: %+v", pbReport.GetHostResources())
	}
	if pbReport.GetOwnerResources().GetOwners()[1].MeanSwapGibProcessSum == nil || *pbReport.GetOwnerResources().GetOwners()[1].MeanSwapGibProcessSum != 0 {
		t.Fatalf("measured zero swap must remain present: %+v", pbReport.GetOwnerResources().GetOwners()[1])
	}
	encoded, err := protojson.Marshal(pbReport)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{`"meanSwapGibProcessSum":0`, `"swapUnknownSamples":"0"`, `"recentGroups":2`, `"recentSamples":"0"`, `"attributionComplete":false`, `"ownersTruncated":false`, `"interpretation":"observed use and free are separate from claim reservations"`} {
		if !strings.Contains(string(encoded), expected) {
			t.Fatalf("protojson omits explicit default state %s: %s", expected, encoded)
		}
	}
	if !strings.Contains(string(encoded), `"meanSwapGibProcessSum":0`) {
		t.Fatalf("protojson omits measured zero: %s", encoded)
	}
}

func TestEnhancedSystemReportToProtoIncludesSignalAndAlertEvidence(t *testing.T) {
	at := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	resolved := at.Add(time.Minute)
	proto := EnhancedSystemReportToProto(&models.EnhancedSystemReport{
		AlertsCount: 1, ActiveAlertsCount: 0,
		Warnings: []string{"History is sampled across the report window."},
		SignalCoverage: []models.ReportSignalCoverage{{
			Signal: "cpu_usage", Units: "percent", TotalSamples: 5, MeasuredSamples: 4,
			UnavailableSamples: 1, InvalidMeasuredSamples: 1,
			StateCounts: map[string]int{"measured": 4, "invalid_measured": 1}, Sources: []string{"linux/proc-stat"},
			FirstObservedAt: &at, LastObservedAt: &resolved, TimestampFallbackSamples: 2,
		}, {
			Signal: "network_interface.eth0.receive_packets_per_second", Units: "packets/second", TotalSamples: 5, MeasuredSamples: 3,
			UnavailableSamples: 2, StateCounts: map[string]int{"measured": 3, "not_yet_sampled": 2}, Sources: []string{"linux /proc/net/dev interface row"},
			FirstObservedAt: &at, LastObservedAt: &resolved,
		}},
		Alerts: []models.ReportAlertEvidence{{
			ID: "cpu-incident", Type: "condition", Severity: "warning", Message: "CPU high",
			MetricName: "cpu_usage_percent", MetricValue: 97, Timestamp: at, ResolvedAt: &resolved,
			ObservationSource: "linux/proc-stat", ObservationUnits: "percent", ObservationCycleID: "cycle-7", ObservationAt: &at,
			Details: map[string]interface{}{"signal_evidence": map[string]interface{}{"psi": map[string]interface{}{"status": "measured", "value": 7.5, "provenance": "linux/psi"}}},
		}},
	})
	coverage := proto.GetSignalCoverage()
	if len(proto.GetWarnings()) != 1 || proto.GetWarnings()[0] != "History is sampled across the report window." {
		t.Fatalf("report warnings protobuf = %v", proto.GetWarnings())
	}
	if len(coverage) != 2 || coverage[0].GetSignal() != "cpu_usage" || coverage[0].GetMeasuredSamples() != 4 || coverage[0].GetStateCounts()["invalid_measured"] != 1 || coverage[0].GetSources()[0] != "linux/proc-stat" || coverage[0].GetTimestampFallbackSamples() != 2 {
		t.Fatalf("signal coverage protobuf = %+v", coverage)
	}
	if coverage[1].GetSignal() != "network_interface.eth0.receive_packets_per_second" || coverage[1].GetUnits() != "packets/second" || coverage[1].GetStateCounts()["not_yet_sampled"] != 2 || coverage[1].GetSources()[0] != "linux /proc/net/dev interface row" || coverage[1].GetLastObservedAt() == nil {
		t.Fatalf("per-interface report signal evidence was lost: %+v", coverage[1])
	}
	alerts := proto.GetAlerts()
	if len(alerts) != 1 || alerts[0].GetObservationSource() != "linux/proc-stat" || alerts[0].GetObservationCycleId() != "cycle-7" || alerts[0].GetObservationUnits() != "percent" || alerts[0].GetResolvedAt() == nil || proto.GetActiveAlertsCount() != 0 {
		t.Fatalf("alert evidence protobuf = %+v; active count = %d", alerts, proto.GetActiveAlertsCount())
	}
	var details map[string]interface{}
	if err := json.Unmarshal([]byte(alerts[0].GetDetailsJson()), &details); err != nil {
		t.Fatalf("decode alert details JSON %q: %v", alerts[0].GetDetailsJson(), err)
	}
	signal := details["signal_evidence"].(map[string]interface{})["psi"].(map[string]interface{})
	if signal["status"] != "measured" || signal["value"] != 7.5 || signal["provenance"] != "linux/psi" {
		t.Fatalf("protobuf omitted detailed alert evidence: %v", details)
	}
}

func TestUnattributedBreakdownExposesZeroRecentRows(t *testing.T) {
	proto := EnhancedSystemReportToProto(&models.EnhancedSystemReport{OwnerResources: models.OwnerResourceReport{UnknownOwnerBreakdown: models.UnattributedBreakdown{RecentCutoff: time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)}}})
	encoded, err := protojson.Marshal(proto)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{`"recentGroups":0`, `"recentSamples":"0"`, `"recentCoreHours":0`, `"recentRssGibProcessSum":0`, `"recentSwapGibProcessSum":0`} {
		if !strings.Contains(string(encoded), expected) {
			t.Fatalf("protojson omits zero recent-owner evidence %s: %s", expected, encoded)
		}
	}
}

func TestUnavailableHostFieldsRemainAbsent(t *testing.T) {
	got := EnhancedSystemReportToProto(&models.EnhancedSystemReport{HostResources: models.HostResourceWindow{Status: "unavailable", MemoryStatus: "unavailable", SwapStatus: "unavailable"}}).GetHostResources()
	if got.GetMemoryStatus() != "unavailable" || got.GetSwapStatus() != "unavailable" || got.TotalRamStartGib != nil || got.AvailableRamStartGib != nil || got.SwapTotalStartGib != nil || got.SwapUsedStartGib != nil {
		t.Fatalf("unavailable host data must carry states without fabricated numeric zeros: %+v", got)
	}
}
