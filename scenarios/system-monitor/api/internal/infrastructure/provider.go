package infrastructure

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

// Provider isolates infrastructure-level telemetry.
type Provider interface {
	GetInfrastructureMonitorData(ctx context.Context) (*models.InfrastructureMonitorData, error)
	CheckServiceDependencies() []models.ServiceHealth
}

// StaticProvider returns placeholder infrastructure data.
type StaticProvider struct{}

func NewStaticProvider() *StaticProvider {
	return &StaticProvider{}
}

func (p *StaticProvider) GetInfrastructureMonitorData(ctx context.Context) (*models.InfrastructureMonitorData, error) {
	result := &models.InfrastructureMonitorData{
		Timestamp: time.Now(),
	}

	result.DatabasePools = []models.ConnectionPool{
		{
			Name:     "postgres-main",
			Active:   8,
			Idle:     2,
			MaxSize:  10,
			Waiting:  0,
			Healthy:  true,
			LeakRisk: "low",
		},
	}

	result.HTTPClientPools = []models.ConnectionPool{
		{
			Name:     "scenario-api-1->ollama",
			Active:   3,
			Idle:     7,
			MaxSize:  10,
			Waiting:  0,
			Healthy:  true,
			LeakRisk: "low",
		},
	}

	result.MessageQueues = models.MessageQueueInfo{
		RedisPubSub: models.RedisPubSubInfo{
			Subscribers:      12,
			Channels:         5,
			SubscribersState: fixtureCount(12, "Redis pub/sub fixture"),
			ChannelsState:    fixtureCount(5, "Redis pub/sub fixture"),
		},
		BackgroundJobs: models.BackgroundJobsInfo{
			Pending:      3,
			Active:       1,
			Failed:       0,
			PendingState: fixtureCount(3, "background jobs fixture"),
			ActiveState:  fixtureCount(1, "background jobs fixture"),
			FailedState:  fixtureCount(0, "background jobs fixture"),
		},
	}

	result.StorageIO = models.StorageIOInfo{
		QueueDepthState: models.MetricState{Status: "unsupported", Reason: "Disk queue depth is not collected", Provenance: "system-monitor/infrastructure/storage_io", Units: "requests"},
		IOWaitState:     models.MetricState{Status: "unsupported", Reason: "Disk I/O wait is not collected", Provenance: "system-monitor/infrastructure/storage_io", Units: "%"},
	}

	return result, nil
}

func fixtureCount(value float64, source string) models.MetricState {
	return models.MetricState{Status: "measured", Value: value, Units: "count", Provenance: source, ObservedAt: time.Now(), FreshnessSeconds: 0, FreshnessBudgetSeconds: 30}
}

func (p *StaticProvider) CheckServiceDependencies() []models.ServiceHealth {
	return []models.ServiceHealth{
		{
			Name:      "postgres",
			Status:    "healthy",
			LatencyMs: 2.5,
			LastCheck: time.Now(),
			Endpoint:  "localhost:5432",
		},
		{
			Name:      "redis",
			Status:    "healthy",
			LatencyMs: 0.8,
			LastCheck: time.Now(),
			Endpoint:  "localhost:6379",
		},
		{
			Name:      "qdrant",
			Status:    "healthy",
			LatencyMs: 4.1,
			LastCheck: time.Now(),
			Endpoint:  "localhost:6333",
		},
		{
			Name:      "ollama",
			Status:    "healthy",
			LatencyMs: 15.2,
			LastCheck: time.Now(),
			Endpoint:  "localhost:11434",
		},
	}
}

// MeasuredProvider reports only observations backed by native host counters.
// Infrastructure integrations without collectors are intentionally absent.
type MeasuredProvider struct {
	mu         sync.Mutex
	read       func() (diskCounters, error)
	now        func() time.Time
	previous   *diskCounters
	previousAt time.Time
	lastRead   models.MetricState
	lastWrite  models.MetricState
	lastQueue  models.MetricState
}

type (
	diskCounter struct {
		readSectors, writeSectors, inFlight uint64
		queueKnown                          bool
	}
	diskCounters map[string]diskCounter
)

var errDiskUnsupported = errors.New("physical disk counters unavailable")

func NewMeasuredProvider() *MeasuredProvider {
	return &MeasuredProvider{read: readPhysicalDiskCounters, now: time.Now}
}

func (p *MeasuredProvider) GetInfrastructureMonitorData(ctx context.Context) (*models.InfrastructureMonitorData, error) {
	result := &models.InfrastructureMonitorData{MessageQueues: models.MessageQueueInfo{
		RedisPubSub: models.RedisPubSubInfo{
			SubscribersState: unavailableCount("Redis pub/sub is not collected"),
			ChannelsState:    unavailableCount("Redis pub/sub is not collected"),
		},
		BackgroundJobs: models.BackgroundJobsInfo{
			PendingState: unavailableCount("Background jobs are not collected"),
			ActiveState:  unavailableCount("Background jobs are not collected"),
			FailedState:  unavailableCount("Background jobs are not collected"),
		},
	}}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	// Concurrent readers share one observation instead of producing noisy
	// near-zero-duration rates from each other's requests.
	if p.previous != nil && !now.Before(p.previousAt) && now.Sub(p.previousAt) < time.Second {
		result.StorageIO.ReadRate, result.StorageIO.WriteRate = p.lastRead, p.lastWrite
		result.StorageIO.QueueDepthState = p.lastQueue
		result.StorageIO.ReadMBPerSec, result.StorageIO.WriteMBPerSec = p.lastRead.Value, p.lastWrite.Value
		result.StorageIO.DiskQueueDepth = p.lastQueue.Value
		return result, nil
	}
	counters, err := p.read()
	state := models.MetricState{Status: "not_yet_sampled", Reason: "A second disk counter sample is required", Provenance: diskCounterProvenance, Units: "MB/s", ObservedAt: now}
	read, write := state, state
	queue := models.MetricState{Status: "not_yet_sampled", Reason: "Disk queue depth is not yet sampled", Provenance: diskCounterProvenance, Units: "requests", ObservedAt: now}
	if err != nil {
		state.Status = "failed"
		if errors.Is(err, errDiskUnsupported) {
			state.Status = "unsupported"
		}
		state.Reason = err.Error()
		read, write = state, state
		queue.Status, queue.Reason = state.Status, err.Error()
		p.previous = nil
	} else if p.previous != nil && now.After(p.previousAt) {
		readDelta, writeDelta, valid := diskCounterDeltas(*p.previous, counters)
		if valid {
			seconds := now.Sub(p.previousAt).Seconds()
			read.Status, write.Status = "measured", "measured"
			read.Reason, write.Reason = "", ""
			read.Value = float64(readDelta) * 512 / seconds / 1_000_000
			write.Value = float64(writeDelta) * 512 / seconds / 1_000_000
			read.Provenance = fmt.Sprintf("%s, averaged over %.2f seconds", diskCounterProvenance, seconds)
			write.Provenance = read.Provenance
		} else {
			read.Reason, write.Reason = "Disk counters reset or inventory changed", "Disk counters reset or inventory changed"
		}
	}
	if err == nil {
		if inFlight, ok := diskQueueDepth(counters); ok {
			queue.Status, queue.Reason, queue.Value = "measured", "", inFlight
		} else if diskQueueUnavailableReason != "" {
			queue.Status, queue.Reason, queue.Value = "unsupported", diskQueueUnavailableReason, 0
		}
		p.previous = &counters
		p.previousAt = now
	}
	result.Timestamp = now
	result.StorageIO.ReadRate, result.StorageIO.WriteRate = read, write
	result.StorageIO.QueueDepthState = queue
	p.lastRead, p.lastWrite = read, write
	p.lastQueue = queue
	result.StorageIO.ReadMBPerSec, result.StorageIO.WriteMBPerSec = read.Value, write.Value
	result.StorageIO.DiskQueueDepth = queue.Value
	return result, nil
}

func unavailableCount(reason string) models.MetricState {
	return models.MetricState{Status: "unsupported", Reason: reason, Provenance: "system-monitor/infrastructure", Units: "count"}
}

// CheckServiceDependencies has no production probes configured. Returning no
// rows keeps unobserved dependencies from being represented as healthy.
func (p *MeasuredProvider) CheckServiceDependencies() []models.ServiceHealth { return nil }

func parsePhysicalDiskCounters(data string, names map[string]bool) (diskCounters, error) {
	result := diskCounters{}
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 12 || !names[fields[2]] {
			continue
		}
		read, err1 := strconv.ParseUint(fields[5], 10, 64)
		write, err2 := strconv.ParseUint(fields[9], 10, 64)
		inFlight, err3 := strconv.ParseUint(fields[11], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil {
			return diskCounters{}, fmt.Errorf("invalid disk counters for %s", fields[2])
		}
		result[fields[2]] = diskCounter{readSectors: read, writeSectors: write, inFlight: inFlight, queueKnown: true}
	}
	if len(result) != len(names) {
		return nil, errors.New("disk counter inventory incomplete")
	}

	return result, nil
}

func diskQueueDepth(counters diskCounters) (float64, bool) {
	if len(counters) == 0 {
		return 0, false
	}
	var total uint64
	for _, counter := range counters {
		if !counter.queueKnown {
			return 0, false
		}
		if ^uint64(0)-total < counter.inFlight {
			return 0, false
		}
		total += counter.inFlight
	}
	return float64(total), true
}

func diskCounterDeltas(previous, current diskCounters) (uint64, uint64, bool) {
	if len(previous) != len(current) || len(current) == 0 {
		return 0, 0, false
	}
	var readTotal, writeTotal uint64
	for name, next := range current {
		prior, ok := previous[name]
		if !ok || next.readSectors < prior.readSectors || next.writeSectors < prior.writeSectors {
			return 0, 0, false
		}
		read, write := next.readSectors-prior.readSectors, next.writeSectors-prior.writeSectors
		if ^uint64(0)-readTotal < read || ^uint64(0)-writeTotal < write {
			return 0, 0, false
		}
		readTotal += read
		writeTotal += write
	}
	return readTotal, writeTotal, true
}
