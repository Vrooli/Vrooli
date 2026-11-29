package control

import (
	"context"
	"time"

	"device-control/strategy"
	"device-control/strategy/androidadb"
)

// WatchDeviceTargetFrames discovers the same current provider route as the
// still frame endpoint. A screen lock or display change ends this feed so its
// viewer can establish fresh geometry. Observation does not acquire a lease.
func (s *Service) WatchDeviceTargetFrames(ctx context.Context, id string, publish func(strategy.Frame)) error {
	record, err := s.deviceTarget(id)
	if err != nil {
		return err
	}
	provider, route := s.deviceTargetAdapter(record, false)
	adapter, ok := provider.(*androidadb.Adapter)
	if !ok {
		return ErrDeviceTargetUnavailable
	}

	startCtx, cancelStart := context.WithTimeout(ctx, deviceTargetIOTimeout)
	adapter, err = adapter.ForWorkspaceOperation(startCtx)
	if err != nil {
		cancelStart()
		return ErrDeviceTargetUnavailable
	}
	tv := wirelessTVTarget(record, route)
	display, err := readNativeDeviceTargetDisplay(startCtx, adapter, tv)
	cancelStart()
	if err != nil || display.Width > deviceTargetPixelLimit/display.Height {
		return ErrDeviceTargetUnavailable
	}

	streamCtx, cancel := context.WithCancel(ctx)
	samples := make(chan strategy.Frame, 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = adapter.CaptureWorkspaceLive(streamCtx, display, tv, func(frame strategy.Frame) {
			select {
			case <-samples:
			default:
			}
			samples <- frame
		})
	}()
	defer func() {
		cancel()
		<-stopped
	}()

	const idleProbeInterval = 500 * time.Millisecond
	guard := func() bool {
		current, err := s.deviceTarget(id)
		if err != nil {
			return false
		}
		provider, currentRoute := s.deviceTargetAdapter(current, false)
		if provider == nil || currentRoute != route {
			return false
		}
		checkCtx, cancelCheck := context.WithTimeout(ctx, deviceTargetIOTimeout)
		defer cancelCheck()
		now, err := readNativeDeviceTargetDisplay(checkCtx, adapter, tv)
		return err == nil && now == display
	}
	idle := time.NewTimer(idleProbeInterval)
	firstFrame := time.NewTimer(8 * time.Second)
	defer idle.Stop()
	defer firstFrame.Stop()

	for {
		select {
		case <-stopped:
			return ErrDeviceTargetUnavailable
		case <-ctx.Done():
			return ctx.Err()
		case <-firstFrame.C:
			return ErrDeviceTargetUnavailable
		case <-idle.C:
			if !guard() {
				return ErrDeviceTargetUnavailable
			}
			idle.Reset(idleProbeInterval)
		case frame := <-samples:
			if !guard() {
				return ErrDeviceTargetUnavailable
			}
			idle.Reset(idleProbeInterval)
			if time.Since(frame.Timestamp) <= idleProbeInterval {
				firstFrame.Stop()
				publish(frame)
			}
		}
	}
}
