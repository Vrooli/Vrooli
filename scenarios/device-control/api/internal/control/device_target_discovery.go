package control

import (
	"context"
	"log"
	"sync"
	"time"

	"device-control/strategy"
)

const deviceTargetDiscoveryCooldown = 5 * time.Second

type deviceTargetDiscovery struct {
	mu           sync.Mutex
	done         chan struct{}
	cancel       context.CancelFunc
	lastFinished time.Time
	closed       bool
}

// DeviceTargetSnapshot returns retained inventory immediately and reports
// whether the provider is reconciling it. The workspace can poll the snapshot
// while discovery is pending without creating another transport scan.
func (s *Service) DeviceTargetSnapshot(ctx context.Context, owner string) ([]DeviceTarget, bool) {
	pending := s.startDeviceTargetDiscovery(ctx)
	return s.listDeviceTargets(owner, false), pending
}

func (s *Service) startDeviceTargetDiscovery(ctx context.Context) bool {
	adapter, _ := s.registry.Get("android-adb")
	if _, canEnumerate := adapter.(strategy.Enumerator); !canEnumerate {
		return false
	}

	discovery := &s.targetDiscovery
	discovery.mu.Lock()
	defer discovery.mu.Unlock()
	if discovery.done != nil {
		return true
	}
	if discovery.closed || ctx.Err() != nil || time.Since(discovery.lastFinished) < deviceTargetDiscoveryCooldown {
		return false
	}

	// A completed HTTP request releases its context. The service owns this
	// refresh until the inventory deadline or lifecycle quiescence.
	discoveryCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	discovery.done, discovery.cancel = done, cancel
	go func() {
		defer func() {
			if recover() != nil {
				log.Print("Android workspace inventory refresh panicked")
			}
			cancel()
			discovery.mu.Lock()
			defer discovery.mu.Unlock()
			discovery.lastFinished = time.Now()
			discovery.done, discovery.cancel = nil, nil
			close(done)
		}()
		_, _ = s.refreshDevices(discoveryCtx)
	}()
	return true
}

func (d *deviceTargetDiscovery) stop() <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	if d.cancel != nil {
		d.cancel()
	}
	return d.done
}

func (d *deviceTargetDiscovery) active() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.done != nil
}
