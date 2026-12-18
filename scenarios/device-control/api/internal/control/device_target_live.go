package control

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
)

// WatchDeviceTargetH264Pictures creates a fresh encoder for each
// call; callers must not join an existing stream without keyframe recovery.
// A stale picture ends the stream because dropping inter-predicted pictures
// and continuing would corrupt subsequent decoding.
func (s *Service) WatchDeviceTargetH264Pictures(ctx context.Context, id string, publish func(androidadb.WorkspaceH264Picture) error) error {
	if publish == nil {
		return ErrDeviceTargetUnavailable
	}
	record, err := s.deviceTarget(id)
	if err != nil {
		return err
	}
	defer s.locks.watch(id)() // A watched picture is use of the device.
	binding := attachmentOf(record)
	if err := s.checkAttachment(ctx, id, binding); err != nil {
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
	if err != nil || display.Width < 1 || display.Height < 1 || display.Width > deviceTargetPixelLimit/display.Height {
		return ErrDeviceTargetUnavailable
	}
	guard := func() bool {
		current, err := s.deviceTarget(id)
		if err != nil || attachmentOf(current) != binding || (binding.ID != "" && s.checkAttachment(ctx, id, binding) != nil) {
			return false
		}
		provider, currentRoute := s.deviceTargetAdapter(current, false)
		if provider == nil || currentRoute != route {
			return false
		}
		checkCtx, cancel := context.WithTimeout(ctx, deviceTargetIOTimeout)
		defer cancel()
		observed, err := readNativeDeviceTargetDisplay(checkCtx, adapter, tv)
		return err == nil && observed == display
	}
	return guardWorkspaceH264(ctx, func(captureCtx context.Context, deliver func(androidadb.WorkspaceH264Picture) error) error {
		return adapter.CaptureWorkspaceH264Pictures(captureCtx, display, deliver)
	}, guard, publish)
}

func guardWorkspaceH264(ctx context.Context, capture func(context.Context, func(androidadb.WorkspaceH264Picture) error) error, guard func() bool, publish func(androidadb.WorkspaceH264Picture) error) error {
	streamCtx, cancel := context.WithCancel(ctx)
	pictures := make(chan androidadb.WorkspaceH264Picture, 24)
	var queuedBytes atomic.Int64
	done := make(chan struct{})
	var captureErr error
	go func() {
		captureErr = capture(streamCtx, func(picture androidadb.WorkspaceH264Picture) error {
			size := int64(len(picture.AnnexB))
			if size == 0 || queuedBytes.Add(size) > 16<<20 {
				queuedBytes.Add(-size)
				return fmt.Errorf("%w: encoded picture queue byte limit", ErrDeviceTargetUnavailable)
			}
			select {
			case <-streamCtx.Done():
				queuedBytes.Add(-size)
				return streamCtx.Err()
			case pictures <- picture:
				return nil
			default:
				queuedBytes.Add(-size)
				return fmt.Errorf("%w: encoded picture queue full", ErrDeviceTargetUnavailable) // Never discard a predicted picture.
			}
		})
		close(pictures)
		close(done)
	}()
	defer func() { cancel(); <-done }()
	started := false
	// A motionless launcher can produce no pictures for minutes. Revalidate
	// the display before signaling liveness. A heartbeat cannot start a
	// stream or substitute for a missing first keyframe.
	const idleInterval = 5 * time.Second
	idle := time.NewTimer(idleInterval)
	defer idle.Stop()
	for {
		var first androidadb.WorkspaceH264Picture
		var ok bool
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-idle.C:
			ready := guard()
			if err := ctx.Err(); err != nil {
				return err
			}
			if !ready {
				return ErrDeviceTargetUnavailable
			}
			if started {
				if err := publish(androidadb.WorkspaceH264Picture{Heartbeat: true}); err != nil {
					return err
				}
			}
			idle.Reset(idleInterval)
			continue
		case first, ok = <-pictures:
			if !ok {
				<-done
				return captureErr
			}
		}
		idle.Reset(idleInterval)
		queuedBytes.Add(-int64(len(first.AnnexB)))
		batch := []androidadb.WorkspaceH264Picture{first}
		for len(batch) < 8 {
			select {
			case picture, open := <-pictures:
				if !open {
					goto check
				}
				queuedBytes.Add(-int64(len(picture.AnnexB)))
				batch = append(batch, picture)
			default:
				goto check
			}
		}
	check:
		for i, picture := range batch {
			if len(picture.AnnexB) == 0 || picture.ReceivedAt.IsZero() || (!started && i == 0 && !picture.Keyframe) {
				return ErrDeviceTargetUnavailable
			}
		}
		ready := guard()
		if err := ctx.Err(); err != nil {
			return err
		}
		if !ready {
			return fmt.Errorf("%w: display guard refused", ErrDeviceTargetUnavailable)
		}
		for _, picture := range batch {
			if err := ctx.Err(); err != nil {
				return err
			}
			if time.Since(picture.ReceivedAt) > 500*time.Millisecond {
				return fmt.Errorf("%w: encoded picture became stale", ErrDeviceTargetUnavailable)
			}
			if err := publish(picture); err != nil {
				return err
			}
			started = true
		}
	}
}

// WatchDeviceTargetFrames discovers the same current provider route as the
// still frame endpoint. A screen lock or display change ends this feed so its
// viewer can establish fresh geometry. Observation does not acquire a lease.
func (s *Service) WatchDeviceTargetFrames(ctx context.Context, id string, publish func(strategy.Frame)) error {
	record, err := s.deviceTarget(id)
	if err != nil {
		return err
	}
	defer s.locks.watch(id)() // A watched picture is use of the device.
	binding := attachmentOf(record)
	if err := s.checkAttachment(ctx, id, binding); err != nil {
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
		if err != nil || attachmentOf(current) != binding || (binding.ID != "" && s.checkAttachment(ctx, id, binding) != nil) {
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
