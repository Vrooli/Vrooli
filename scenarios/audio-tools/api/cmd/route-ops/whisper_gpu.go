package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"audio-tools/internal/catalog"
	"audio-tools/internal/routejobs"
	"audio-tools/internal/routes"
	"github.com/vrooli/vrooli/packages/capacity"
)

// GPUObservation reports one post-inference residency sample, not a peak.
type GPUObservation struct {
	device        capacity.GPUIdentity
	UUID          string `json:"uuid"`
	PID           int    `json:"pid"`
	ReservedBytes int64  `json:"reserved_bytes"`
	UsedBytes     int64  `json:"used_bytes"`
}

func measureWhisper(model catalog.Model, server whisperRuntime, path string, fixture speechFixture, platform, condition string) (result routeMeasurement, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	switch condition {
	case "cpu":
		return probeWhisper(ctx, model, server, path, fixture, platform, condition, nil)
	case "gpu":
		route := routes.New(model).ForCondition(condition)
		work := routejobs.WorkFor(route, fmt.Sprintf("measure-%d", time.Now().UnixNano()))
		scope, err := capacity.AcquireScoped(ctx, work)
		if err != nil {
			return result, err
		}
		defer func() { err = errors.Join(err, scope.Release(context.Background())) }()
		lease, ok := scope.Lease().(capacity.GPULease)
		if !ok || lease.Identity().UUID == "" {
			return result, errors.New("no device identity on GPU lease")
		}
		gpu := &GPUObservation{device: lease.Identity(), UUID: lease.Identity().UUID, ReservedBytes: work.Demand.VRAMBytes}
		result, err = probeWhisper(scope.Context(), model, server, path, fixture, platform, condition, gpu)
		return result, errors.Join(err, scope.Lost(), scope.Context().Err())
	default:
		return result, fmt.Errorf("unsupported Whisper condition %q (want cpu or gpu)", condition)
	}
}

func (g *GPUObservation) observe(ctx context.Context, pid int, weightBytes int64) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	used, err := g.device.ProcessBytes(ctx, pid)
	if err != nil {
		return err
	}
	if used < uint64(weightBytes) || used > uint64(g.ReservedBytes) {
		return fmt.Errorf("Whisper pid %d GPU residency %d bytes outside weight and lease bounds [%d, %d]", pid, used, weightBytes, g.ReservedBytes)
	}
	g.PID, g.UsedBytes = pid, int64(used)
	return nil
}
