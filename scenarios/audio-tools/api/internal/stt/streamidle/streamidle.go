package streamidle

import (
	"context"
	"time"
)

const DefaultTimeout = 30 * time.Second

// StreamIdleTimer is the injectable timer contract used by Connect stream
// idle detection.
type Timer interface {
	C() <-chan time.Time
	Reset(time.Duration)
	Stop()
}

type wallTimer struct{ timer *time.Timer }

func NewWallTimer(timeout time.Duration) Timer {
	return &wallTimer{timer: time.NewTimer(timeout)}
}

func (t *wallTimer) C() <-chan time.Time { return t.timer.C }
func (t *wallTimer) Stop()               { t.timer.Stop() }
func (t *wallTimer) Reset(d time.Duration) {
	if !t.timer.Stop() {
		select {
		case <-t.timer.C:
		default:
		}
	}
	t.timer.Reset(d)
}

type Watch struct {
	expired chan struct{}
	stopped chan struct{}
}

func (w Watch) Stopped() <-chan struct{} { return w.stopped }

func (w Watch) Expired() <-chan struct{} { return w.expired }

func (w Watch) TimedOut() bool {
	select {
	case <-w.expired:
		return true
	default:
		return false
	}
}

// watchStreamIdle bounds a stage's time without progress. Its caller can join
// the watcher before switching stages so an old timer cannot cancel new work.
func WatchStreamIdle(ctx context.Context, timer Timer, timeout time.Duration, activity <-chan struct{}, inputDone <-chan struct{}, onExpire func()) Watch {
	watch := Watch{expired: make(chan struct{}), stopped: make(chan struct{})}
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

func Signal(activity chan<- struct{}) {
	select {
	case activity <- struct{}{}:
	default:
	}
}
