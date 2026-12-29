package hostcheck

import (
	"context"
	"runtime"
	"sync"
	"time"

	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

type ComputerFacts struct {
	Available            bool     `json:"available"`
	Reason               string   `json:"reason,omitempty"`
	CPUCount             *int     `json:"cpu_count,omitempty"`
	MemoryTotalBytes     *uint64  `json:"memory_total_bytes,omitempty"`
	MemoryAvailableBytes *uint64  `json:"memory_available_bytes,omitempty"`
	DiskFreeBytes        *uint64  `json:"disk_free_bytes,omitempty"`
	GPUs                 []string `json:"gpus,omitempty"`
	Platform             string   `json:"platform,omitempty"`
}

var (
	hostFactsMu       sync.Mutex
	cachedHostFacts   ComputerFacts
	cachedHostFactsAt time.Time
	Probe             = collectHostFacts
)

func collectHostFacts(ctx context.Context) (ComputerFacts, error) {
	snapshot, err := hostinventory.Collect(ctx)
	response := ComputerFacts{GPUs: []string{}, Platform: runtime.GOOS + "/" + runtime.GOARCH}
	if snapshot.CPU.Cores > 0 {
		value := snapshot.CPU.Cores
		response.CPUCount = &value
	}
	if snapshot.Memory.TotalBytes > 0 {
		value := snapshot.Memory.TotalBytes
		response.MemoryTotalBytes = &value
	}
	if snapshot.Memory.AvailableBytes > 0 {
		value := snapshot.Memory.AvailableBytes
		response.MemoryAvailableBytes = &value
	}
	for _, gpu := range snapshot.GPUs {
		if gpu.Name != "" {
			response.GPUs = append(response.GPUs, gpu.Name)
		}
	}
	response.DiskFreeBytes = availableStorage(ctx)
	response.Available = response.CPUCount != nil || response.MemoryTotalBytes != nil || response.DiskFreeBytes != nil || len(response.GPUs) > 0
	return response, err
}

// The install may use another volume. A new install may also have chosen
// its storage before creating the first files there.
func availableStorage(ctx context.Context) *uint64 {
	dir, err := installation.StateDir(ctx)
	if err != nil || dir == "" {
		return nil
	}
	free, err := retention.FreeSpace(dir)
	if err != nil || free < 0 {
		return nil
	}
	available := uint64(free)
	return &available
}

// Facts says what this computer has. It asks at most once a minute, and
// never waits longer than two seconds.
func Facts(ctx context.Context) ComputerFacts {
	hostFactsMu.Lock()
	if time.Since(cachedHostFactsAt) < time.Minute {
		response := cachedHostFacts
		hostFactsMu.Unlock()
		return response
	}
	probe := Probe
	hostFactsMu.Unlock()
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	result := make(chan struct {
		response ComputerFacts
		err      error
	}, 1)
	go func() {
		response, err := probe(probeCtx)
		result <- struct {
			response ComputerFacts
			err      error
		}{response, err}
	}()
	select {
	case outcome := <-result:
		response := outcome.response
		if outcome.err != nil && !response.Available {
			response.Reason = outcome.err.Error()
		}
		if response.Available {
			hostFactsMu.Lock()
			cachedHostFacts, cachedHostFactsAt = response, installation.Now()
			hostFactsMu.Unlock()
		}
		return response
	case <-probeCtx.Done():
		return ComputerFacts{Reason: "this computer did not answer within 2 seconds"}
	}
}
