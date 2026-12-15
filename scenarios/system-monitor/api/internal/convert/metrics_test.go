package convert

import (
	"testing"
	"time"

	metricspb "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/metrics"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/collectors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestMetricsResponseToProtoPreservesMeasuredZeroAndUnavailableState(t *testing.T) {
	response := MetricsResponseToProto(&models.MetricsResponse{
		CPUState:  models.MetricState{Status: "measured", Value: 0, FreshnessBudgetSeconds: 20},
		GPUState:  models.MetricState{Status: "unsupported", Reason: "no GPU present"},
		Timestamp: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC),
	})

	if measured, ok := response.GetCpu().GetState().(*metricspb.MetricValue_Measured); !ok || measured.Measured != 0 {
		t.Fatalf("CPU state = %T %#v, want measured zero", response.GetCpu().GetState(), response.GetCpu().GetState())
	}
	if got := response.GetCpu().GetFreshnessBudgetSeconds(); got != 20 {
		t.Fatalf("CPU freshness budget = %v, want 20 seconds", got)
	}
	if unsupported, ok := response.GetGpu().GetState().(*metricspb.MetricValue_UnsupportedReason); !ok || unsupported.UnsupportedReason != "no GPU present" {
		t.Fatalf("GPU state = %T %#v, want unsupported reason", response.GetGpu().GetState(), response.GetGpu().GetState())
	}
}

func TestInfrastructureQueueMetricStatesSurviveProtoConversion(t *testing.T) {
	input := &models.InfrastructureMonitorData{MessageQueues: models.MessageQueueInfo{
		RedisPubSub: models.RedisPubSubInfo{
			SubscribersState: models.MetricState{Status: "unsupported", Reason: "Redis is not collected", Units: "count"},
			ChannelsState:    models.MetricState{Status: "measured", Value: 0, Provenance: "redis INFO", Units: "count"},
		},
	}}
	got := InfrastructureMonitorDataToProto(input).GetMessageQueues().GetRedisPubsub()
	if state, ok := got.GetSubscribersState().GetState().(*metricspb.MetricValue_UnsupportedReason); !ok || state.UnsupportedReason != "Redis is not collected" {
		t.Fatalf("unsupported subscriber state = %T %v", got.GetSubscribersState().GetState(), got.GetSubscribersState().GetState())
	}
	if state, ok := got.GetChannelsState().GetState().(*metricspb.MetricValue_Measured); !ok || state.Measured != 0 {
		t.Fatalf("measured zero channel state = %T %v", got.GetChannelsState().GetState(), got.GetChannelsState().GetState())
	}
}

func TestDiskCapacityFreshnessBudgetsSurviveProtoConversion(t *testing.T) {
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	response := DiskDetailResponseToProto(&models.DiskDetailResponse{
		Timestamp: at,
		Partitions: []models.DiskPartitionInfo{{
			MountPoint: "/data", Status: "measured", UsePercent: 70, Provenance: "native statfs",
			ObservedAt: at, FreshnessBudgetSeconds: 60,
		}},
	})
	if got := response.GetPartitions()[0].GetFreshnessBudgetSeconds(); got != 60 {
		t.Fatalf("volume freshness budget = %v, want 60 seconds", got)
	}
	detailed := DetailedMetricsToProto(&models.DetailedMetrics{MemoryDetails: models.MemoryMetrics{
		DiskUsage: models.DiskInfo{Status: "measured", Provenance: "native statfs", ObservedAt: at, FreshnessBudgetSeconds: 60},
	}})
	if got := detailed.GetMemoryDetails().GetDiskUsage().GetFreshnessBudgetSeconds(); got != 60 {
		t.Fatalf("disk summary freshness budget = %v, want 60 seconds", got)
	}
}

func TestMetricsTimelineToProtoPreservesProcessSnapshotWitnesses(t *testing.T) {
	at := time.Date(2026, 12, 8, 15, 50, 3, 0, time.UTC)
	response := MetricsTimelineResponseToProto(&models.MetricsTimelineResponse{Samples: []models.MetricTimelineSample{{
		Timestamp:          at.Add(-3 * time.Second),
		ProcessTotalCount:  models.MetricState{Status: "measured", Value: 9, Units: "processes", Provenance: collectors.ProcessSignalSource, CycleID: "process-cycle", ObservedAt: at},
		ProcessZombieCount: models.MetricState{Status: "unsupported", Reason: "state unavailable", Units: "processes", Provenance: collectors.ProcessSignalSource, CycleID: "process-cycle", ObservedAt: at},
	}}})
	if len(response.GetSamples()) != 1 {
		t.Fatalf("timeline samples=%d", len(response.GetSamples()))
	}
	sample := response.GetSamples()[0]
	gotTotal := sample.GetProcessTotalCount()
	if measured, ok := gotTotal.GetState().(*metricspb.MetricValue_Measured); !ok || measured.Measured != 9 || gotTotal.GetUnits() != "processes" || gotTotal.GetProvenance() != collectors.ProcessSignalSource || gotTotal.GetCycleId() != "process-cycle" || gotTotal.GetObservedAt().AsTime() != at {
		t.Fatalf("process count witness lost in proto: %+v", gotTotal)
	}
	gotZombie := sample.GetProcessZombieCount()
	if unsupported, ok := gotZombie.GetState().(*metricspb.MetricValue_UnsupportedReason); !ok || unsupported.UnsupportedReason != "state unavailable" || gotZombie.GetMeasured() != 0 {
		t.Fatalf("unsupported process zero promoted: %+v", gotZombie)
	}
}

func TestCompatibilityScalarsDoNotBecomeMeasuredWithoutState(t *testing.T) {
	current := MetricsResponseToProto(&models.MetricsResponse{CPUUsage: 0, MemoryUsage: 0, TCPConnections: 0})
	for name, value := range map[string]*metricspb.MetricValue{
		"cpu":         current.GetCpu(),
		"memory":      current.GetMemory(),
		"connections": current.GetConnections(),
	} {
		if state, ok := value.GetState().(*metricspb.MetricValue_NotYetSampledReason); !ok || state.NotYetSampledReason == "" {
			t.Errorf("%s compatibility zero became healthy evidence: %v", name, value)
		}
	}

	detailed := DetailedMetricsToProto(&models.DetailedMetrics{MemoryDetails: models.MemoryMetrics{Usage: 0}})
	if state, ok := detailed.GetMemoryDetails().GetUsageState().GetState().(*metricspb.MetricValue_NotYetSampledReason); !ok || state.NotYetSampledReason == "" {
		t.Fatalf("detailed memory compatibility zero became measured: %v", detailed.GetMemoryDetails().GetUsageState())
	}
}

func TestDetailedMemoryMetricsToProtoPreservesUsageState(t *testing.T) {
	when := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		state  models.MetricState
		verify func(*testing.T, *metricspb.MetricValue)
	}{
		{
			name:  "measured zero",
			state: models.MetricState{Status: "measured", Value: 0, Units: "percent", Provenance: "linux/proc/meminfo", ObservedAt: when},
			verify: func(t *testing.T, value *metricspb.MetricValue) {
				measured, ok := value.GetState().(*metricspb.MetricValue_Measured)
				if !ok || measured.Measured != 0 || value.GetUnits() != "percent" || value.GetProvenance() != "linux/proc/meminfo" || value.GetObservedAt() == nil {
					t.Fatalf("memory usage state = %v, want measured zero with evidence", value)
				}
			},
		},
		{
			name:  "unsupported",
			state: models.MetricState{Status: "unsupported", Reason: "native memory API unavailable", Provenance: "platform backend"},
			verify: func(t *testing.T, value *metricspb.MetricValue) {
				unsupported, ok := value.GetState().(*metricspb.MetricValue_UnsupportedReason)
				if !ok || unsupported.UnsupportedReason != "native memory API unavailable" {
					t.Fatalf("memory usage state = %v, want unsupported reason", value)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := DetailedMetricsToProto(&models.DetailedMetrics{Timestamp: when, MemoryDetails: models.MemoryMetrics{Usage: 0, UsageState: tc.state}})
			tc.verify(t, response.GetMemoryDetails().GetUsageState())
		})
	}
}

func TestDetailedGPUProtoPreservesMeasuredZeroAndStaleStates(t *testing.T) {
	at := time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)
	got := DetailedMetricsToProto(&models.DetailedMetrics{Timestamp: at, GPUDetails: &models.GPUMetrics{
		Summary:          models.GPUSummary{AverageUtilizationPercent: 0, AverageTemperatureC: 0},
		UtilizationState: models.MetricState{Status: "measured", Value: 0, Units: "percent", Provenance: "hostinventory/nvidia_gpu", ObservedAt: at},
		TemperatureState: models.MetricState{Status: "measured", Value: 0, Units: "celsius", Provenance: "hostinventory/nvidia_gpu", ObservedAt: at},
		MemoryUsedState:  models.MetricState{Status: "measured", Value: 0, Units: "megabytes", Provenance: "hostinventory/nvidia_gpu", ObservedAt: at},
		MemoryTotalState: models.MetricState{Status: "measured", Value: 0, Units: "megabytes", Provenance: "hostinventory/nvidia_gpu", ObservedAt: at},
	}}).GetGpuDetails()
	for name, value := range map[string]*metricspb.MetricValue{"utilization": got.GetUtilizationState(), "temperature": got.GetTemperatureState(), "memory used": got.GetMemoryUsedState(), "memory total": got.GetMemoryTotalState()} {
		measured, ok := value.GetState().(*metricspb.MetricValue_Measured)
		if !ok || measured.Measured != 0 || value.GetProvenance() != "hostinventory/nvidia_gpu" || value.GetObservedAt() == nil {
			t.Errorf("%s GPU state = %v; want measured zero with source time", name, value)
		}
	}
	stale := DetailedMetricsToProto(&models.DetailedMetrics{GPUDetails: &models.GPUMetrics{
		UtilizationState: models.MetricState{Status: "stale", Reason: "cached GPU inventory expired", Units: "percent", Provenance: "hostinventory/nvidia_gpu", ObservedAt: at},
	}}).GetGpuDetails().GetUtilizationState()
	if _, ok := stale.GetState().(*metricspb.MetricValue_StaleReason); !ok || stale.GetStaleReason() != "cached GPU inventory expired" {
		t.Fatalf("stale GPU value was published as measured: %v", stale)
	}
}

func TestDetailedNetworkMetricsProtoPreservesBandwidthObservationStates(t *testing.T) {
	at := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)
	got := DetailedMetricsToProto(&models.DetailedMetrics{Timestamp: at, NetworkDetails: models.NetworkMetrics{
		BandwidthIn:  models.MetricState{Status: "not_yet_sampled", Reason: "waiting for baseline", Units: "Mbps", Provenance: "linux procfs", ObservedAt: at},
		BandwidthOut: models.MetricState{Status: "measured", Value: 0, Units: "Mbps", Provenance: "linux procfs", ObservedAt: at},
	}}).GetNetworkDetails()
	if got.GetBandwidthIn().GetNotYetSampledReason() != "waiting for baseline" || got.GetBandwidthIn().GetUnits() != "Mbps" || got.GetBandwidthIn().GetProvenance() != "linux procfs" {
		t.Errorf("pending ingress evidence lost: %v", got.GetBandwidthIn())
	}
	if value, ok := got.GetBandwidthOut().GetState().(*metricspb.MetricValue_Measured); !ok || value.Measured != 0 || got.GetBandwidthOut().GetObservedAt() == nil {
		t.Errorf("measured zero egress evidence lost: %v", got.GetBandwidthOut())
	}
}

func TestNetworkInterfaceProtoPreservesPacketRateEvidence(t *testing.T) {
	at := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	got := DetailedMetricsToProto(&models.DetailedMetrics{NetworkDetails: models.NetworkMetrics{Interfaces: []models.NetworkInterface{{
		Name:                     "eth0",
		ReceivePacketsPerSecond:  models.MetricState{Status: "measured", Value: 12.5, Units: "packets/second", Provenance: "linux /proc/net/dev interface row", ObservedAt: at},
		TransmitPacketsPerSecond: models.MetricState{Status: "not_yet_sampled", Reason: "waiting for baseline", Units: "packets/second", Provenance: "linux /proc/net/dev interface row", ObservedAt: at},
	}}}}).GetNetworkDetails().GetInterfaces()[0]
	if value, ok := got.GetReceivePacketsPerSecond().GetState().(*metricspb.MetricValue_Measured); !ok || value.Measured != 12.5 || got.GetReceivePacketsPerSecond().GetUnits() != "packets/second" || got.GetReceivePacketsPerSecond().GetProvenance() == "" || got.GetReceivePacketsPerSecond().GetObservedAt() == nil {
		t.Fatalf("measured packet rate evidence lost: %v", got.GetReceivePacketsPerSecond())
	}
	if got.GetTransmitPacketsPerSecond().GetNotYetSampledReason() != "waiting for baseline" || got.GetTransmitPacketsPerSecond().GetUnits() != "packets/second" {
		t.Fatalf("pending packet rate was converted to a value: %v", got.GetTransmitPacketsPerSecond())
	}
}

func TestDetailedNetworkMetricsProtoPreservesPortUsageEvidence(t *testing.T) {
	at := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	got := DetailedMetricsToProto(&models.DetailedMetrics{NetworkDetails: models.NetworkMetrics{
		PortUsage: models.PortUsageInfo{Status: "unsupported", Reason: "capacity semantics are not available", Provenance: "linux procfs", ObservedAt: at},
	}}).GetNetworkDetails().GetPortUsage()
	if got.GetStatus() != "unsupported" || got.GetReason() != "capacity semantics are not available" || got.GetProvenance() != "linux procfs" || got.GetObservedAt() == nil || !got.GetObservedAt().AsTime().Equal(at) {
		t.Fatalf("port usage evidence = %v", got)
	}
	if got.GetUsed() != 0 || got.GetTotal() != 0 {
		t.Fatalf("unsupported port usage retained fabricated values: %v", got)
	}
}

func TestMemoryPressureProtoPreservesStaleSignalEvidence(t *testing.T) {
	at := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)
	reading := MemoryPressureToProto(&models.MemoryPressure{
		Level: collectors.MemoryPressureUnknown, LevelSource: "system-monitor/pressure",
		LevelReason: "memory-pressure reading is stale", ObservedAt: at,
		Signals: map[string]models.MetricState{
			collectors.SignalPSIFullAvg60: {Status: "stale", Value: 0, Reason: "last observation exceeded freshness limit", Units: "percent", Provenance: "linux /proc/pressure/memory", ObservedAt: at, FreshnessSeconds: 21, FreshnessBudgetSeconds: 20},
		},
	})
	if reading.Level != collectors.MemoryPressureUnknown || reading.GetObservedAt() == nil {
		t.Fatalf("pressure verdict = %+v, want unknown with original observation time", reading)
	}
	state := reading.Signals[collectors.SignalPSIFullAvg60]
	stale, ok := state.GetState().(*metricspb.MetricValue_StaleReason)
	if !ok || stale.StaleReason != "last observation exceeded freshness limit" || state.GetFreshnessSeconds() != 21 || state.GetFreshnessBudgetSeconds() != 20 || state.GetUnits() != "percent" || state.GetProvenance() != "linux /proc/pressure/memory" {
		t.Fatalf("stale pressure signal = %v, want stale reason, source, unit, age and budget", state)
	}
}

func TestNetworkBandwidthProtoSurvivesCurrentAndTimelineProjection(t *testing.T) {
	at := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC)
	measured := models.MetricState{Status: "measured", Value: 0, Units: "Mbps", Provenance: "linux procfs", CycleID: "net-cycle", ObservedAt: at}
	pending := models.MetricState{Status: "not_yet_sampled", Reason: "waiting for baseline", Units: "Mbps", Provenance: "linux procfs", CycleID: "net-cycle", ObservedAt: at}
	current := MetricsResponseToProto(&models.MetricsResponse{Timestamp: at, NetworkBandwidthIn: measured, NetworkBandwidthOut: pending})
	timeline := MetricsTimelineResponseToProto(&models.MetricsTimelineResponse{Samples: []models.MetricTimelineSample{{Timestamp: at, NetworkBandwidthIn: measured, NetworkBandwidthOut: pending}}}).GetSamples()[0]
	if value, ok := current.GetNetworkBandwidthIn().GetState().(*metricspb.MetricValue_Measured); !ok || value.Measured != 0 {
		t.Errorf("current measured zero lost: %v", current.GetNetworkBandwidthIn())
	}
	if current.GetNetworkBandwidthOut().GetNotYetSampledReason() != "waiting for baseline" {
		t.Errorf("current pending state lost: %v", current.GetNetworkBandwidthOut())
	}
	if value, ok := timeline.GetNetworkBandwidthIn().GetState().(*metricspb.MetricValue_Measured); !ok || value.Measured != 0 || timeline.GetNetworkBandwidthOut().GetNotYetSampledReason() != "waiting for baseline" {
		t.Fatalf("timeline bandwidth states lost: %v / %v", timeline.GetNetworkBandwidthIn(), timeline.GetNetworkBandwidthOut())
	}
}

func TestNetworkInterfaceProtoSurvivesTimelineProjection(t *testing.T) {
	at := time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC)
	iface := models.NetworkInterface{
		Name:                     "eth0",
		ReceivePacketsPerSecond:  models.MetricState{Status: "measured", Value: 4.5, Units: "packets/second", Provenance: "linux /proc/net/dev interface row", CycleID: "network-cycle", ObservedAt: at},
		TransmitPacketsPerSecond: models.MetricState{Status: "not_yet_sampled", Reason: "waiting for baseline", Units: "packets/second", Provenance: "linux /proc/net/dev interface row", CycleID: "network-cycle", ObservedAt: at},
	}
	got := MetricsTimelineResponseToProto(&models.MetricsTimelineResponse{Samples: []models.MetricTimelineSample{{Timestamp: at, NetworkInterfaces: []models.NetworkInterface{iface}}}}).GetSamples()[0].GetNetworkInterfaces()[0]
	if got.GetName() != "eth0" {
		t.Fatalf("interface identity = %q", got.GetName())
	}
	if value, ok := got.GetReceivePacketsPerSecond().GetState().(*metricspb.MetricValue_Measured); !ok || value.Measured != 4.5 || got.GetReceivePacketsPerSecond().GetProvenance() != iface.ReceivePacketsPerSecond.Provenance || got.GetReceivePacketsPerSecond().GetObservedAt() == nil {
		t.Fatalf("historical packet rate evidence lost: %v", got.GetReceivePacketsPerSecond())
	}
	if got.GetTransmitPacketsPerSecond().GetNotYetSampledReason() != "waiting for baseline" || got.GetTransmitPacketsPerSecond().GetUnits() != "packets/second" {
		t.Fatalf("pending historical packet rate changed state: %v", got.GetTransmitPacketsPerSecond())
	}
}

func TestDetailedMetricsProtoPreservesFilesystemAvailableBytes(t *testing.T) {
	available := int64(250)
	when := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	got := DetailedMetricsToProto(&models.DetailedMetrics{MemoryDetails: models.MemoryMetrics{
		DiskUsage: models.DiskInfo{Used: 700, Total: 1000, Percent: 70, Available: &available, Status: "measured", Provenance: "native statfs", ObservedAt: when},
	}})
	disk := got.GetMemoryDetails().GetDiskUsage()
	if disk.GetAvailable() != 250 {
		t.Fatalf("available bytes = %d, want native available value 250", disk.GetAvailable())
	}
	if disk.GetStatus() != "measured" || disk.GetProvenance() != "native statfs" || disk.GetObservedAt() == nil || !disk.GetObservedAt().AsTime().Equal(when) {
		t.Fatalf("disk observation metadata lost: %+v", disk)
	}
}

func TestDetailedMetricsProtoKeepsUnavailableFilesystemSpaceAbsent(t *testing.T) {
	got := DetailedMetricsToProto(&models.DetailedMetrics{MemoryDetails: models.MemoryMetrics{
		DiskUsage: models.DiskInfo{Used: 700, Total: 1000, Percent: 70},
	}})
	if got.GetMemoryDetails().GetDiskUsage().Available != nil {
		t.Fatalf("missing available bytes became %d", got.GetMemoryDetails().GetDiskUsage().GetAvailable())
	}
}

func TestKernelMemoryProtoPreservesStatesAcrossCurrentDetailAndTimeline(t *testing.T) {
	when := time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)
	kernel := &models.KernelMemoryMetrics{
		SlabBytes:          models.MetricState{Status: "measured", Value: 0, Units: "bytes", ObservedAt: when},
		ReclaimableBytes:   models.MetricState{Status: "unsupported", Reason: "missing kernel field"},
		UnreclaimableBytes: models.MetricState{Status: "failed", Reason: "snapshot failure"},
		HostTotalBytes:     models.MetricState{Status: "not_yet_sampled", Reason: "old sample"},
	}
	got := []*metricspb.KernelMemoryMetrics{
		MetricsResponseToProto(&models.MetricsResponse{Timestamp: when, KernelMemory: kernel}).GetKernelMemory(),
		DetailedMetricsToProto(&models.DetailedMetrics{Timestamp: when, MemoryDetails: models.MemoryMetrics{KernelMemory: kernel}}).GetMemoryDetails().GetKernelMemory(),
		MetricsTimelineResponseToProto(&models.MetricsTimelineResponse{Samples: []models.MetricTimelineSample{{Timestamp: when, KernelMemory: kernel}}}).GetSamples()[0].GetKernelMemory(),
	}
	for i, value := range got {
		if _, ok := value.GetSlabBytes().GetState().(*metricspb.MetricValue_Measured); !ok {
			t.Fatalf("projection%d lost measured zero: %v", i, value)
		}
		if value.GetReclaimableBytes().GetUnsupportedReason() != "missing kernel field" || value.GetUnreclaimableBytes().GetFailedError() != "snapshot failure" || value.GetHostTotalBytes().GetNotYetSampledReason() != "old sample" {
			t.Fatalf("projection%d lost unavailable states: %v", i, value)
		}
	}
}

func TestTimelineResponsePreservesExactWindow(t *testing.T) {
	start := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	got := MetricsTimelineResponseToProto(&models.MetricsTimelineResponse{WindowStart: start, WindowEnd: end, WindowSeconds: 3600})
	if !got.GetWindowStart().AsTime().Equal(start) || !got.GetWindowEnd().AsTime().Equal(end) {
		t.Fatalf("window lost: %v – %v", got.GetWindowStart(), got.GetWindowEnd())
	}
	if empty := MetricsTimelineResponseToProto(&models.MetricsTimelineResponse{}); empty.GetWindowStart() != nil || empty.GetWindowEnd() != nil {
		t.Fatal("missing bounds must remain absent")
	}
}

func TestTimelineGPUDistinguishesAbsentObservationFromMeasuredZero(t *testing.T) {
	when := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	zero := 0.0
	got := MetricsTimelineResponseToProto(&models.MetricsTimelineResponse{Samples: []models.MetricTimelineSample{
		{Timestamp: when},
		{Timestamp: when, GPUUsage: &zero, GPUState: models.MetricState{Status: "measured", Value: 0, ObservedAt: when}},
		{Timestamp: when, GPUState: models.MetricState{Status: "failed", Reason: "probe failed"}},
	}}).GetSamples()
	if got[0].Gpu != nil {
		t.Fatalf("absent GPU observation became %v", got[0].Gpu)
	}
	if _, ok := got[1].GetGpu().GetState().(*metricspb.MetricValue_Measured); !ok || got[1].GetGpu().GetMeasured() != 0 {
		t.Fatalf("measured zero lost: %v", got[1].Gpu)
	}
	if got[2].GetGpu().GetFailedError() != "probe failed" {
		t.Fatalf("failure lost: %v", got[2].Gpu)
	}
}

func TestTimelineDiskPreservesMeasuredValueAndFailure(t *testing.T) {
	when := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	got := MetricsTimelineResponseToProto(&models.MetricsTimelineResponse{Samples: []models.MetricTimelineSample{
		{Timestamp: when},
		{Timestamp: when, DiskUsage: 63.5, DiskUsageState: models.MetricState{Status: "measured", Value: 63.5, ObservedAt: when, Units: "percent"}},
		{Timestamp: when, DiskUsageState: models.MetricState{Status: "failed", Reason: "statfs unavailable"}},
	}}).GetSamples()
	if got[0].GetDiskUsage() != nil {
		t.Fatalf("absent disk observation became %v", got[0].GetDiskUsage())
	}
	if _, ok := got[1].GetDiskUsage().GetState().(*metricspb.MetricValue_Measured); !ok || got[1].GetDiskUsage().GetMeasured() != 63.5 {
		t.Fatalf("measured disk usage lost: %v", got[1].GetDiskUsage())
	}
	if got[2].GetDiskUsage().GetFailedError() != "statfs unavailable" {
		t.Fatalf("disk failure lost: %v", got[2].GetDiskUsage())
	}
}

func TestTimelineDiskIOPreservesMeasuredZeroAndTypedGaps(t *testing.T) {
	when := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	got := MetricsTimelineResponseToProto(&models.MetricsTimelineResponse{Samples: []models.MetricTimelineSample{
		{Timestamp: when},
		{Timestamp: when, DiskReadRateState: models.MetricState{Status: "measured", Value: 0, ObservedAt: when, Units: "MB/s"}},
		{Timestamp: when, DiskWriteRateState: models.MetricState{Status: "failed", Reason: "disk counters reset", ObservedAt: when, Units: "MB/s"}},
		{Timestamp: when, DiskReadRateState: models.MetricState{Status: "unsupported", Reason: "physical disk counters unavailable", ObservedAt: when, Units: "MB/s"}},
	}}).GetSamples()
	if got[0].GetDiskReadRate() != nil || got[0].GetDiskWriteRate() != nil {
		t.Fatalf("missing rates became observations: read=%v write=%v", got[0].GetDiskReadRate(), got[0].GetDiskWriteRate())
	}
	if measured, ok := got[1].GetDiskReadRate().GetState().(*metricspb.MetricValue_Measured); !ok || measured.Measured != 0 {
		t.Fatalf("measured zero lost: %v", got[1].GetDiskReadRate())
	}
	if got[2].GetDiskWriteRate().GetFailedError() != "disk counters reset" {
		t.Fatalf("failed interval lost: %v", got[2].GetDiskWriteRate())
	}
	if got[3].GetDiskReadRate().GetUnsupportedReason() != "physical disk counters unavailable" {
		t.Fatalf("unsupported platform lost: %v", got[3].GetDiskReadRate())
	}
}

func TestProcessMonitorProjectionKeepsMissingHealthDistinctFromMeasuredZero(t *testing.T) {
	missing := ProcessMonitorDataToProto(&models.ProcessMonitorData{})
	if missing.GetProcessHealth() != nil {
		t.Fatalf("missing health was fabricated: %v", missing.GetProcessHealth())
	}

	measured := ProcessMonitorDataToProto(&models.ProcessMonitorData{
		ProcessHealth: &models.ProcessHealthInfo{
			ZombieCount:            models.MetricState{Status: "measured", Value: 0, Units: "processes"},
			LeakCandidateCount:     models.MetricState{Status: "unsupported", Reason: "detector unavailable", Units: "processes"},
			TotalProcessCount:      models.MetricState{Status: "measured", Value: 0, Units: "processes"},
			HighThreadProcessCount: models.MetricState{Status: "measured", Value: 0, Units: "processes"},
		},
	})
	count := measured.GetProcessHealth().GetZombieCount()
	if value, ok := count.GetState().(*metricspb.MetricValue_Measured); !ok || value.Measured != 0 {
		t.Fatalf("measured zero was lost: %v", count)
	}
	if count.GetUnits() != "processes" {
		t.Fatalf("zombie count unit = %q, want processes", count.GetUnits())
	}
	if measuredTotal, ok := measured.GetProcessHealth().GetTotalProcessCount().GetState().(*metricspb.MetricValue_Measured); !ok || measuredTotal.Measured != 0 {
		t.Fatalf("measured zero process total was lost: %v", measured.GetProcessHealth().GetTotalProcessCount())
	}
	if measured.GetProcessHealth().GetTotalProcessCount().GetUnits() != "processes" {
		t.Fatalf("total process count unit = %q, want processes", measured.GetProcessHealth().GetTotalProcessCount().GetUnits())
	}
	if got := measured.GetProcessHealth().GetLeakCandidateCount().GetUnsupportedReason(); got != "detector unavailable" {
		t.Fatalf("unsupported leak detection was hidden as an empty list: %q", got)
	}
	if got := measured.GetProcessHealth().GetLeakCandidateCount().GetUnits(); got != "processes" {
		t.Fatalf("unsupported leak candidate unit = %q, want processes", got)
	}
	if value, ok := measured.GetProcessHealth().GetHighThreadProcessCount().GetState().(*metricspb.MetricValue_Measured); !ok || value.Measured != 0 {
		t.Fatalf("measured zero high-thread count was lost: %v", measured.GetProcessHealth().GetHighThreadProcessCount())
	}
}

func TestStorageIORatesPreserveMeasuredZeroAndUnsupportedLegacy(t *testing.T) {
	at := time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)
	got := storageIOInfoToProto(models.StorageIOInfo{
		ReadRate:  models.MetricState{Status: "measured", Value: 0, ObservedAt: at, Units: "MB/s"},
		WriteRate: models.MetricState{Status: "failed", Reason: "disk counters unavailable"},
	})
	if value, ok := got.GetReadRate().GetState().(*metricspb.MetricValue_Measured); !ok || value.Measured != 0 || !got.GetReadRate().GetObservedAt().AsTime().Equal(at) {
		t.Fatalf("measured zero lost: %v", got.GetReadRate())
	}
	if got.GetWriteRate().GetFailedError() != "disk counters unavailable" {
		t.Fatalf("failure lost: %v", got.GetWriteRate())
	}
	legacy := storageIOInfoToProto(models.StorageIOInfo{ReadMBPerSec: 15, WriteMBPerSec: 8})
	if legacy.GetReadRate().GetUnsupportedReason() == "" || legacy.GetWriteRate().GetUnsupportedReason() == "" {
		t.Fatalf("legacy scalars were treated as measured: %v", legacy)
	}
	if legacy.GetReadMbPerSec() != 0 || legacy.GetWriteMbPerSec() != 0 {
		t.Fatalf("unsupported legacy throughput scalars were retained: %v", legacy)
	}
}

func TestStorageIOUnsupportedScalarsStayUnavailable(t *testing.T) {
	got := storageIOInfoToProto(models.StorageIOInfo{
		QueueDepthState: models.MetricState{Status: "unsupported", Reason: "Disk queue depth is not collected", Units: "requests"},
		IOWaitState:     models.MetricState{Status: "unsupported", Reason: "Disk I/O wait is not collected", Units: "%"},
	})
	if got.GetDiskQueueDepthState().GetUnsupportedReason() != "Disk queue depth is not collected" {
		t.Fatalf("queue depth state = %v", got.GetDiskQueueDepthState())
	}
	if got.GetIoWaitState().GetUnsupportedReason() != "Disk I/O wait is not collected" {
		t.Fatalf("I/O wait state = %v", got.GetIoWaitState())
	}
}

func TestStorageIOLegacyScalarsAreNotProjectedAsMeasurements(t *testing.T) {
	got := storageIOInfoToProto(models.StorageIOInfo{DiskQueueDepth: 0.2, IOWaitPercent: 2.5})
	if got.GetDiskQueueDepthState().GetUnsupportedReason() == "" {
		t.Fatalf("legacy queue-depth scalar became a measurement: %v", got.GetDiskQueueDepthState())
	}
	if got.GetIoWaitState().GetUnsupportedReason() == "" {
		t.Fatalf("legacy I/O-wait scalar became a measurement: %v", got.GetIoWaitState())
	}
	if got.GetDiskQueueDepth() != 0 || got.GetIoWaitPercent() != 0 {
		t.Fatalf("unsupported compatibility fields retained placeholder values: %v", got)
	}
}
