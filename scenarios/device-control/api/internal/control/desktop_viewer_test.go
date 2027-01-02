package control

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

// Retirement may advance to the next stream before a waiter reacquires mu.
// Admission belongs after the last retirement, with the mutex still held.
func TestDesktopOpenWaitsThroughSuccessiveRetirements(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &DesktopViewer{retiring: make(chan struct{})}
		opened := make(chan error, 1)
		go func() {
			err := d.lockForOpen(t.Context())
			if err == nil {
				d.mu.Unlock()
			}
			opened <- err
		}()
		for i := 0; i < 2; i++ {
			synctest.Wait()
			select {
			case err := <-opened:
				t.Fatalf("admission during retirement %d: %v", i, err)
			default:
			}
			d.mu.Lock()
			close(d.retiring)
			d.retiring = make(chan struct{})
			d.mu.Unlock()
		}
		synctest.Wait()
		d.mu.Lock()
		close(d.retiring)
		d.retiring = nil
		d.mu.Unlock()
		if err := <-opened; err != nil {
			t.Fatal(err)
		}
	})
}

func TestDesktopOpenCanCancelDuringRetirement(t *testing.T) {
	d := &DesktopViewer{retiring: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := d.lockForOpen(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled open = %v", err)
	}
	if !d.mu.TryLock() {
		t.Fatal("cancelled open kept the viewer locked")
	}
	d.mu.Unlock()
}
