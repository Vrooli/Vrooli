package infrastructure

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestStorageIOCatalogMatchesMetricContract(t *testing.T) {
	contract, err := os.ReadFile("../../../docs/internal/METRIC_CONTRACT.md")
	if err != nil {
		t.Fatalf("read metric contract: %v", err)
	}
	text := string(contract)
	rows := map[string][]string{}
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "| `disk_") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(strings.ReplaceAll(cells[i], "`", ""))
		}
		rows[cells[0]] = cells
	}
	for _, signal := range StorageIOSignals() {
		row, ok := rows[signal.Key]
		if !ok {
			t.Errorf("metric contract does not declare %s", signal.Key)
			continue
		}
		want := []string{signal.Key, signal.Meaning, signal.Kind, signal.Unit, signal.Freshness, signal.Capability, signal.Linux, signal.Darwin, signal.Windows, signal.Unsupported}
		if len(row) != len(want) {
			t.Errorf("%s contract has %d fields, want %d", signal.Key, len(row), len(want))
			continue
		}
		for i := range want {
			if row[i] != want[i] {
				t.Errorf("%s contract field %d = %q, want %q", signal.Key, i, row[i], want[i])
			}
		}
		if signal.Linux == "" || signal.Darwin == "" || signal.Windows == "" || signal.Unsupported == "" {
			t.Errorf("%s must describe each native platform disposition", signal.Key)
		}
	}
}

func TestPhysicalDiskCounterParsingExcludesUnselectedAndRejectsPartial(t *testing.T) {
	data := "259 0 nvme0n1 10 0 100 0 20 0 200 0 2 0 0\n259 1 nvme0n1p1 10 0 999 0 20 0 999 0 8 0 0\n8 0 sda 10 0 50 0 20 0 25 0 1 0 0\n"
	got, err := parsePhysicalDiskCounters(data, map[string]bool{"nvme0n1": true, "sda": true})
	if err != nil || got["nvme0n1"].readSectors != 100 || got["sda"].writeSectors != 25 || got["nvme0n1"].inFlight != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := parsePhysicalDiskCounters(data, map[string]bool{"nvme0n1": true, "missing": true}); err == nil {
		t.Fatal("partial inventory accepted")
	}
}

func TestStaticProviderDoesNotInventStorageMeasurements(t *testing.T) {
	data, err := NewStaticProvider().GetInfrastructureMonitorData(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if data.StorageIO.DiskQueueDepth != 0 || data.StorageIO.IOWaitPercent != 0 || data.StorageIO.ReadMBPerSec != 0 || data.StorageIO.WriteMBPerSec != 0 {
		t.Fatalf("legacy storage scalars should be empty absent measurement: %+v", data.StorageIO)
	}
	if data.StorageIO.QueueDepthState.Status != "unsupported" || data.StorageIO.IOWaitState.Status != "unsupported" {
		t.Fatalf("uncollected signals must carry explicit unsupported state: %+v", data.StorageIO)
	}
}

func TestMeasuredProviderRequiresConsecutiveValidCounters(t *testing.T) {
	now := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	samples := []diskCounters{{"sda": {100, 200, 2, true}}, {"sda": {200, 400, 3, true}}, {"sda": {1, 2, 1, true}}, {"other": {3, 4, 0, true}}}
	p := NewMeasuredProvider()
	p.now = func() time.Time { return now }
	p.read = func() (diskCounters, error) { sample := samples[0]; samples = samples[1:]; return sample, nil }
	first, _ := p.GetInfrastructureMonitorData(context.Background())
	if first.StorageIO.ReadRate.Status != "not_yet_sampled" {
		t.Fatalf("first = %+v", first.StorageIO.ReadRate)
	}
	if first.StorageIO.QueueDepthState.Status != "measured" || first.StorageIO.DiskQueueDepth != 2 {
		t.Fatalf("first instantaneous queue depth = %+v", first.StorageIO)
	}
	now = now.Add(2 * time.Second)
	second, _ := p.GetInfrastructureMonitorData(context.Background())
	if second.StorageIO.ReadRate.Status != "measured" || second.StorageIO.ReadRate.Value != 0.0256 || second.StorageIO.WriteRate.Value != 0.0512 {
		t.Fatalf("second = %+v", second.StorageIO)
	}
	if second.StorageIO.QueueDepthState.Status != "measured" || second.StorageIO.DiskQueueDepth != 3 {
		t.Fatalf("second queue depth = %+v", second.StorageIO)
	}
	now = now.Add(time.Second)
	reset, _ := p.GetInfrastructureMonitorData(context.Background())
	if reset.StorageIO.ReadRate.Status != "not_yet_sampled" {
		t.Fatalf("reset = %+v", reset.StorageIO.ReadRate)
	}
	now = now.Add(time.Second)
	changed, _ := p.GetInfrastructureMonitorData(context.Background())
	if changed.StorageIO.ReadRate.Status != "not_yet_sampled" {
		t.Fatalf("inventory change = %+v", changed.StorageIO.ReadRate)
	}
	p.read = func() (diskCounters, error) { return diskCounters{}, errDiskUnsupported }
	now = now.Add(time.Second)
	unsupported, _ := p.GetInfrastructureMonitorData(context.Background())
	if unsupported.StorageIO.ReadRate.Status != "unsupported" {
		t.Fatalf("unsupported = %+v", unsupported.StorageIO.ReadRate)
	}
	p.read = func() (diskCounters, error) { return diskCounters{}, errors.New("permission denied") }
	failed, _ := p.GetInfrastructureMonitorData(context.Background())
	if failed.StorageIO.ReadRate.Status != "failed" {
		t.Fatalf("failed = %+v", failed.StorageIO.ReadRate)
	}
}

func TestMeasuredProviderDoesNotInventInfrastructureHealth(t *testing.T) {
	p := NewMeasuredProvider()
	p.now = func() time.Time { return time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC) }
	p.read = func() (diskCounters, error) { return diskCounters{"sda": {10, 20, 0, true}}, nil }
	data, err := p.GetInfrastructureMonitorData(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(data.DatabasePools) != 0 || len(data.HTTPClientPools) != 0 || data.MessageQueues.RedisPubSub.Subscribers != 0 || data.MessageQueues.RedisPubSub.Channels != 0 || data.MessageQueues.BackgroundJobs.Pending != 0 || data.MessageQueues.BackgroundJobs.Active != 0 || data.MessageQueues.BackgroundJobs.Failed != 0 {
		t.Fatalf("production provider returned unmeasured infrastructure values: %+v", data)
	}
	for name, state := range map[string]string{
		"subscribers": data.MessageQueues.RedisPubSub.SubscribersState.Status,
		"channels":    data.MessageQueues.RedisPubSub.ChannelsState.Status,
		"pending":     data.MessageQueues.BackgroundJobs.PendingState.Status,
		"active":      data.MessageQueues.BackgroundJobs.ActiveState.Status,
		"failed":      data.MessageQueues.BackgroundJobs.FailedState.Status,
	} {
		if state != "unsupported" {
			t.Errorf("%s state = %q, want unsupported", name, state)
		}
	}
	if got := p.CheckServiceDependencies(); len(got) != 0 {
		t.Fatalf("production provider returned unprobed dependency health: %+v", got)
	}
}

func TestMeasuredProviderSharesObservationAcrossRapidReaders(t *testing.T) {
	now := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	calls := 0
	p := NewMeasuredProvider()
	p.now = func() time.Time { return now }
	p.read = func() (diskCounters, error) {
		calls++
		return diskCounters{"sda": {uint64(calls * 100), uint64(calls * 200), uint64(calls), true}}, nil
	}
	first, _ := p.GetInfrastructureMonitorData(context.Background())
	now = now.Add(500 * time.Millisecond)
	rapid, _ := p.GetInfrastructureMonitorData(context.Background())
	if calls != 1 || rapid.StorageIO.ReadRate.Status != "not_yet_sampled" || !rapid.StorageIO.ReadRate.ObservedAt.Equal(first.StorageIO.ReadRate.ObservedAt) {
		t.Fatalf("rapid reader did not share observation: calls=%d result=%+v", calls, rapid.StorageIO)
	}
	now = now.Add(500 * time.Millisecond)
	measured, _ := p.GetInfrastructureMonitorData(context.Background())
	if calls != 2 || measured.StorageIO.ReadRate.Status != "measured" || measured.StorageIO.ReadRate.Value != 0.0512 {
		t.Fatalf("second observation = %+v, calls=%d", measured.StorageIO, calls)
	}
}

func TestDiskCounterDeltasRejectsIndividualResetHiddenByOtherDevice(t *testing.T) {
	previous := diskCounters{"a": {100, 100, 0, true}, "b": {100, 100, 0, true}}
	current := diskCounters{"a": {1, 1, 0, true}, "b": {500, 500, 0, true}}
	if _, _, ok := diskCounterDeltas(previous, current); ok {
		t.Fatal("individual reset was hidden by aggregate growth")
	}
}
