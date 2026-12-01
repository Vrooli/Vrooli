package stt

import (
	"context"
	"time"
)

const defaultStreamIdleTimeout = 30 * time.Second

// StreamIdleTimer is the injectable timer contract used by Connect stream
// idle detection.
type StreamIdleTimer interface {
	C() <-chan time.Time
	Reset(time.Duration)
	Stop()
}

type wallStreamIdleTimer struct{ timer *time.Timer }

func newWallStreamIdleTimer(timeout time.Duration) StreamIdleTimer {
	return &wallStreamIdleTimer{timer: time.NewTimer(timeout)}
}

func (t *wallStreamIdleTimer) C() <-chan time.Time { return t.timer.C }
func (t *wallStreamIdleTimer) Stop()               { t.timer.Stop() }
func (t *wallStreamIdleTimer) Reset(d time.Duration) {
	if !t.timer.Stop() {
		select {
		case <-t.timer.C:
		default:
		}
	}
	t.timer.Reset(d)
}

type streamIdleWatch struct {
	expired chan struct{}
	stopped chan struct{}
}

func (w streamIdleWatch) timedOut() bool {
	select {
	case <-w.expired:
		return true
	default:
		return false
	}
}

// watchStreamIdle bounds a stage's time without progress. Its caller can join
// the watcher before switching stages so an old timer cannot cancel new work.
func watchStreamIdle(ctx context.Context, timer StreamIdleTimer, timeout time.Duration, activity <-chan struct{}, inputDone <-chan struct{}, onExpire func()) streamIdleWatch {
	watch := streamIdleWatch{expired: make(chan struct{}), stopped: make(chan struct{})}
	go func() {
		defer close(watch.stopped)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-inputDone:
				return
			case <-activity:
				timer.Reset(timeout)
			case <-timer.C():
				// A deadline can become readable with a queued progress or
				// completion signal. Honor that signal before expiring.
				select {
				case <-ctx.Done():
					return
				case <-inputDone:
					return
				case <-activity:
					timer.Reset(timeout)
					continue
				default:
				}
				// Publish the reason before cancellation wakes the handler.
				close(watch.expired)
				onExpire()
				return
			}
		}
	}()
	return watch
}

func signalStreamActivity(activity chan<- struct{}) {
	select {
	case activity <- struct{}{}:
	default:
	}
}
