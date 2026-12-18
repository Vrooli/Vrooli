package control

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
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
	cmd := exec.Command("resource-android-sdk", "avd-session", "--json")
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, ErrAndroidEmulatorUnavailable
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		_ = input.Close()
		return nil, ErrAndroidEmulatorUnavailable
	}
	if err := cmd.Start(); err != nil {
		_ = input.Close()
		_ = output.Close()
		return nil, ErrAndroidEmulatorUnavailable
	}
	type receipt struct {
		AndroidEmulatorBoot
		ServerPort string `json:"server_port"`
		Home       string `json:"home"`
	}
	ready := make(chan receipt, 1)
	done := make(chan struct{})
	var exitErr error
	go func() {
		defer close(done)
		var boot receipt
		if json.NewDecoder(io.LimitReader(output, 4096)).Decode(&boot) == nil {
			ready <- boot
		}
		exitErr = cmd.Wait()
	}()
	stop := sync.OnceValue(func() error {
		_ = input.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Signal(os.Interrupt)
			<-done
		}
		if exitErr != nil {
			return ErrAndroidEmulatorUnavailable
		}
		return nil
	})
	select {
	case boot := <-ready:
		port, err := strconv.ParseUint(boot.ServerPort, 10, 16)
		if err != nil || port <= 1024 || port == 5037 || !filepath.IsAbs(boot.Home) || filepath.Base(boot.Home) != boot.Profile ||
			!androidProfileID.MatchString(boot.Profile) || !strings.HasPrefix(boot.Profile, "agent-avd-") || !androidEmulatorSerial.MatchString(boot.Serial) {
			break
		}
		// The private server and in-memory inventory are scoped to this run.
		// No user profile, persisted pairing or owner evidence database is shared.
		adapter := androidadb.NewIsolatedGuest(boot.ServerPort, boot.Home, boot.Serial)
		service := New(registry.New(adapter))
		// This private ADB server and all its forwards die with the guest.
		service.isolatedAndroid = true
		service.fileRoots = filerouting.New(storage.Paths{DataDir: boot.Home})
		readyCtx, cancelReady := context.WithCancel(ctx)
		defer cancelReady()
		go func() {
			select {
			case <-done:
				cancelReady()
			case <-readyCtx.Done():
			}
		}()
		target, err := service.readyAndroidEmulator(readyCtx, owner, boot.AndroidEmulatorBoot)
		if err != nil || target.Kind != "emulator" || !identity.IsAndroidAVD(target.ID) || target.Driver != "idle" || !target.CanObserve || !target.CanControl {
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = service.QuiesceObservers(shutdown)
			adapter.CloseGuestDisplay()
			break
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
		return &IsolatedAndroid{Service: service, Target: target, Done: done, Close: closeGuest}, nil
	case <-done:
		if exit, ok := exitErr.(*exec.ExitError); ok && exit.ExitCode() == 4 {
			_ = stop()
			return nil, ErrAndroidEmulatorBusy
		}
	case <-ctx.Done():
	}
	_ = stop()
	return nil, ErrAndroidEmulatorUnavailable
}
