package control

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidguest"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// IsolatedAndroid owns a single guest launched by the SDK. Its control pipe
// is a lifetime handle, separate from the authenticated workspace input lease.
type IsolatedAndroid struct {
	Service *Service
	Target  DeviceTarget
	Done    <-chan struct{}
	Close   func() error
	// Plan is the machine-derived launch decision the guest runtime used, so a
	// caller can record why these flags were chosen.
	Plan substrate.LaunchPlan
	// adapter is the guest's bound workspace adapter, used when a node attaches
	// the guest to its primary service as a per-device strategy override.
	adapter strategy.Strategy
	// recordBinding persists an agent-run assignment for a routed guest so the
	// exact turn can be restored after a control-plane restart (D-078).
	recordBinding func(context.Context, DeviceTargetRunBinding) error
}

// RecordAgentBinding persists the exact fixed agent turn for a routed guest.
// Local guests and Studio guests have no reversible binding and ignore this.
func (g *IsolatedAndroid) RecordAgentBinding(ctx context.Context, binding DeviceTargetRunBinding) error {
	if g == nil || g.recordBinding == nil {
		return nil
	}
	return g.recordBinding(ctx, binding)
}

// RetireIdle atomically fences new input and replay leases before closure.
// Existing effects or an in-progress handoff must finish first.
func (g *IsolatedAndroid) RetireIdle() error {
	s := g.Service
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	turn := s.deviceTargetTurnLocked(g.Target.ID)
	if _, busy := s.controllingSessionLocked(g.Target.ID, time.Now()); busy || turn.transferring {
		return ErrDeviceTargetBusy
	}
	turn.transferring = true
	return nil
}

// StartIsolatedAndroid deliberately accepts no existing AVD name or target
// selector. The SDK chooses a fresh private home and reports verified boot.
func StartIsolatedAndroid(ctx context.Context, owner string) (*IsolatedAndroid, error) {
	// The guest runtime is a substrate Provider. This function owns the control
	// plane around it (a private ADB server, scoped inventory and teardown) and
	// never names the resource process, so a second backend for the same
	// substrate can replace the provider without touching this code.
	provider := androidguest.New()
	guest, err := provider.Launch(ctx, substrate.GuestRequest{Kind: androidguest.Kind()})
	if err != nil {
		if errors.Is(err, androidguest.ErrBusy) {
			return nil, ErrAndroidEmulatorBusy
		}
		return nil, ErrAndroidEmulatorUnavailable
	}
	plan := substrate.LaunchPlan{}
	if guest.Plan != nil {
		plan = *guest.Plan
	}
	log.Printf("isolated android guest plan: kind=%s accel=%s gpu=%s cores=%d memory_mb=%d", plan.Kind, plan.Accel, plan.GPU, plan.Cores, plan.MemoryMB)
	done := guest.Done
	stop := sync.OnceValue(func() error {
		if err := guest.Close(context.Background()); err != nil {
			return ErrAndroidEmulatorUnavailable
		}
		return nil
	})
	boot := AndroidEmulatorBoot{Profile: guest.Profile, Serial: guest.Serial}
	serverPort := guest.Metadata["server_port"]
	home := guest.Metadata["home"]
	port, portErr := strconv.ParseUint(serverPort, 10, 16)
	if portErr != nil || port <= 1024 || port == 5037 || !filepath.IsAbs(home) || filepath.Base(home) != boot.Profile ||
		!androidProfileID.MatchString(boot.Profile) || !strings.HasPrefix(boot.Profile, "agent-avd-") || !androidEmulatorSerial.MatchString(boot.Serial) {
		_ = stop()
		return nil, ErrAndroidEmulatorUnavailable
	}
	// The private server and in-memory inventory are scoped to this run.
	// No user profile, persisted pairing or owner evidence database is shared.
	adapter := androidadb.NewIsolatedGuest(serverPort, home, boot.Serial)
	service := New(registry.New(adapter))
	// This private ADB server and all its forwards die with the guest.
	service.isolatedAndroid = true
	service.fileRoots = filerouting.New(storage.Paths{DataDir: home})
	readyCtx, cancelReady := context.WithCancel(ctx)
	defer cancelReady()
	go func() {
		select {
		case <-done:
			cancelReady()
		case <-readyCtx.Done():
		}
	}()
	target, err := service.readyAndroidEmulator(readyCtx, owner, boot)
	if err != nil || target.Kind != "emulator" || !identity.IsAndroidAVD(target.ID) || target.Driver != "idle" || !target.CanObserve || !target.CanControl {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = service.QuiesceObservers(shutdown)
		adapter.CloseGuestDisplay()
		_ = stop()
		return nil, ErrAndroidEmulatorUnavailable
	}
	// A guest can run longer than the normal route freshness window.
	// Its private inventory has no operator viewer polling to renew it.
	inventory, stopInventory := context.WithCancel(context.Background())
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		ticker := time.NewTicker(currentRouteObservationMaxAge / 2)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-inventory.Done():
				return
			case <-ticker.C:
				_, _ = service.DiscoverDevices(inventory, "android", "")
			}
		}
	}()
	closeGuest := sync.OnceValue(func() error {
		stopInventory()
		<-drained
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := service.QuiesceObservers(shutdown)
		adapter.CloseGuestDisplay()
		if stopErr := stop(); stopErr != nil {
			return stopErr
		}
		return err
	})
	return &IsolatedAndroid{Service: service, Target: target, Done: done, Close: closeGuest, Plan: plan, adapter: adapter}, nil
}
