package control

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/framebundle"
)

const (
	routedFrameTTL             = 30 * time.Second
	routedFrameDefaultBatchMS  = int64(1500)
	routedFrameMinBatchMS      = int64(100)
	routedFrameMaxBatchMS      = int64(8000)
	routedFrameMaxCount        = framebundle.MaxFrames
	routedFrameStartupGrace    = 3 * time.Second
	routedFrameOperationMargin = 8 * time.Second
)

// RoutedFrameBatch is the node-side owner for a dispatched workspace frame
// request. It resolves the control plane's cross-node device selector, admits
// the lease the control plane holds (locally or through Bridge), and captures a
// bounded batch of frames using the node's normal workspace capture path
// (D-069). count=1 is a still observation; count>1 follows the live display and
// falls back to one still frame if the screen is idle for the whole window.
func (s *Service) RoutedFrameBatch(ctx context.Context, selector, actor, leaseToken string, count int, max time.Duration) ([]strategy.Frame, error) {
	if count == 0 {
		count = 1
	}
	if count < 1 || count > routedFrameMaxCount {
		return nil, fmt.Errorf("frame count must be between 1 and %d", routedFrameMaxCount)
	}
	if max <= 0 {
		max = time.Duration(routedFrameDefaultBatchMS) * time.Millisecond
	}
	if max < time.Duration(routedFrameMinBatchMS)*time.Millisecond || max > time.Duration(routedFrameMaxBatchMS)*time.Millisecond {
		return nil, fmt.Errorf("frame batch window must be between %dms and %dms", routedFrameMinBatchMS, routedFrameMaxBatchMS)
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "routed-frame"
	}
	resolved, err := s.resolveDeviceID(strings.TrimSpace(selector))
	if err != nil {
		return nil, err
	}
	record, found := s.devices.Get(resolved)
	if !found || !localAndroidTarget(record) {
		return nil, ErrDeviceTargetUnknown
	}
	if s.remoteOperationTarget(resolved) {
		return nil, fmt.Errorf("device %q is not local to this node", resolved)
	}
	session, release, _, err := s.sessionForRoutedObservation(ctx, resolved, actor, leaseToken, routedFrameTTL)
	if err != nil {
		return nil, err
	}
	defer release()
	opCtx, finish, err := s.registerSessionOperation(ctx, session, resolved, max+routedFrameOperationMargin)
	if err != nil {
		return nil, err
	}
	defer finish()
	if count == 1 {
		frame, err := s.ObserveDeviceTarget(opCtx, resolved)
		if err != nil {
			return nil, err
		}
		return []strategy.Frame{frame}, nil
	}
	return s.captureRoutedFrameBatch(opCtx, resolved, count, max)
}

func (s *Service) captureRoutedFrameBatch(ctx context.Context, id string, count int, max time.Duration) ([]strategy.Frame, error) {
	batchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopTimer := make(chan struct{})
	// The window bounds a batch even when the display stays motionless; the
	// still-frame fallback below then returns the current image once.
	go func() {
		timer := time.NewTimer(max)
		defer timer.Stop()
		select {
		case <-stopTimer:
		case <-timer.C:
			cancel()
		}
	}()
	defer close(stopTimer)

	frames := make([]strategy.Frame, 0, count)
	var mu sync.Mutex
	publish := func(frame strategy.Frame) {
		copied := frame
		copied.Bytes = append([]byte(nil), frame.Bytes...)
		mu.Lock()
		frames = append(frames, copied)
		reached := len(frames) >= count
		mu.Unlock()
		if reached {
			cancel()
		}
	}
	startupCtx, cancelStartup := context.WithTimeout(batchCtx, max+routedFrameStartupGrace)
	defer cancelStartup()
	watchErr := s.WatchDeviceTargetFrames(startupCtx, id, publish)
	mu.Lock()
	got := append([]strategy.Frame(nil), frames...)
	mu.Unlock()
	if len(got) > 0 {
		if len(got) > count {
			got = got[:count]
		}
		return got, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// A motionless display can omit live frames for the whole window. Return
	// the current still frame so the viewer stays current without waiting for
	// app activity.
	frame, stillErr := s.ObserveDeviceTarget(ctx, id)
	if stillErr != nil {
		if watchErr != nil {
			return nil, watchErr
		}
		return nil, stillErr
	}
	return []strategy.Frame{frame}, nil
}
