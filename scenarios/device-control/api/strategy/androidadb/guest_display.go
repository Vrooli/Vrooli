package androidadb

import (
	"bufio"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// One private control pipe owns the guest lifetime and a separate,
// single-viewer video process. No power, lock or geometry result is cached.
type guestDisplay struct {
	mu       sync.Mutex
	wire     *workspaceInputWire
	video    *workspaceInputWire
	watching bool
	reader   *bufio.Reader
	retry    time.Time
	closed   bool
}

func (a *Adapter) verifiedGuest() *guestConnection {
	r, ok := a.runner.(avdRunner)
	if !ok {
		return nil
	}
	g := runnerGuest(r.Runner)
	if g == nil {
		return nil
	}
	pin := g.bound.Load()
	if pin == nil || pin.identity != r.identity || r.pinnedTransport != "" && pin.transport != r.pinnedTransport {
		return nil
	}
	return g
}

func (a *Adapter) pinnedGuest() *guestConnection {
	r, ok := a.runner.(avdRunner)
	if !ok || r.pinnedTransport == "" {
		return nil
	}
	return a.verifiedGuest()
}

func (a *Adapter) CloseGuestDisplay() {
	if g := runnerGuest(a.runner); g != nil {
		g.display.mu.Lock()
		defer g.display.mu.Unlock()
		g.display.closed = true
		g.display.disconnect()
	}
}

func (d *guestDisplay) disconnect() {
	if d.video != nil {
		_ = d.video.Close()
		d.video, d.watching = nil, false
	}
	if d.wire != nil {
		_ = d.wire.Close()
	}
	d.wire, d.reader = nil, nil
	d.retry = time.Now().Add(workspaceInputRetry)
}

// A bounded reply must be consumed even if this viewer disconnects. Otherwise
// a subsequent request could receive the previous display state.
func (d *guestDisplay) exchange(ctx context.Context, command []byte, budget time.Duration) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	timer := time.AfterFunc(budget, d.wire.cancel)
	defer timer.Stop()
	if len(command) > 0 {
		n, err := d.wire.Write(command)
		if err != nil || n != len(command) {
			return "", ErrWorkspaceDisplayUnavailable
		}
	}
	reply, err := d.reader.ReadSlice('\n')
	if err != nil || len(reply) > 64 {
		return "", ErrWorkspaceDisplayUnavailable
	}
	return string(reply[:len(reply)-1]), ctx.Err()
}

func (d *guestDisplay) read(ctx context.Context, a *Adapter) (WorkspaceDisplay, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || ctx.Err() != nil || time.Now().Before(d.retry) {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}
	if d.wire == nil {
		wire, err := a.openWorkspaceHelper(ctx, guestControl)
		if err != nil {
			d.disconnect()
			return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
		}
		d.wire, d.reader = wire, bufio.NewReaderSize(wire, 64)
		if hello, err := d.exchange(ctx, nil, 3*time.Second); err != nil || hello != "GUEST 1" {
			d.disconnect()
			return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
		}
		d.prepareVideo(a)
	}
	reply, err := d.exchange(ctx, []byte{'?'}, time.Second)
	if err != nil {
		if ctx.Err() == nil {
			d.disconnect()
		}
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}
	display, err := parseGuestDisplay(reply)
	if errors.Is(err, ErrWorkspaceDisplayUnavailable) {
		d.disconnect()
	}
	return display, err
}

func parseGuestDisplay(reply string) (WorkspaceDisplay, error) {
	if reply == "LOCKED" {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnready
	}
	fields := strings.Split(reply, " ")
	if len(fields) != 4 || fields[0] != "ON" || len(fields[3]) != 1 || fields[3][0] < '0' || fields[3][0] > '3' {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}
	w, e1 := strconv.ParseUint(fields[1], 10, 16)
	h, e2 := strconv.ParseUint(fields[2], 10, 16)
	if e1 != nil || e2 != nil || w == 0 || h == 0 || w > 16384 || h > 16384 || w*h > 64<<20 {
		return WorkspaceDisplay{}, ErrWorkspaceDisplayUnavailable
	}
	return WorkspaceDisplay{Width: int(w), Height: int(h), Rotation: fields[3]}, nil
}

// Bit positions are the eight digital controls in GuestDisplay.KEYS.
var guestButtons = []string{"DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT", "DPAD_CENTER", "BACK", "HOME", "MENU"}

func (a *Adapter) ControllerProfile() strategy.ControllerProfile {
	if a.verifiedGuest() == nil {
		return strategy.ControllerProfile{}
	}
	profile := strategy.ControllerProfile{SimultaneousButtons: true, MaxSimultaneousButtons: len(guestButtons)}
	for _, key := range guestButtons {
		profile.Buttons = append(profile.Buttons, strategy.ControllerButtonProfile{Name: key})
	}
	return profile
}

func (a *Adapter) SetControllerState(ctx context.Context, state strategy.ControllerState) error {
	unsupported := &strategy.UnsupportedCapabilityError{Capability: strategy.CapControllerState, Operation: "guest controller"}
	if a.verifiedGuest() == nil || len(state.Axes) != 0 || len(state.Buttons) > len(guestButtons) {
		return unsupported
	}
	var mask byte
	for _, button := range state.Buttons {
		i := slices.Index(guestButtons, button)
		if i < 0 || mask&(1<<i) != 0 {
			return unsupported
		}
		mask |= 1 << i
	}
	scoped, err := a.ForWorkspaceOperation(ctx)
	if err != nil {
		return err
	}
	g := scoped.pinnedGuest()
	if g == nil {
		return unsupported
	}
	d := &g.display
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.wire == nil {
		return ErrWorkspaceDisplayUnavailable
	}
	reply, err := d.exchange(ctx, []byte{'K', mask}, 2*time.Second)
	if err != nil {
		return err
	}
	if reply == "LOCKED" {
		return ErrWorkspaceDisplayUnready
	}
	if reply != "OK" {
		d.disconnect()
		return ErrWorkspaceDisplayUnavailable
	}
	return nil
}

// A successful adb input probe only proves discrete key events. A stateful
// controller requires the private guest bridge and a first fresh display.
func (a *Adapter) controllerCapability(ctx context.Context) strategy.Capability {
	profile := a.ControllerProfile()
	if len(profile.Buttons) == 0 {
		return unsupportedControllerStateCapability()
	}
	scoped, err := a.ForWorkspaceOperation(ctx)
	if err != nil {
		return unsupportedControllerStateCapability()
	}
	guest := scoped.pinnedGuest()
	if guest == nil {
		return unsupportedControllerStateCapability()
	}
	if _, err := guest.display.read(ctx, scoped); err != nil {
		return unsupportedControllerStateCapability()
	}
	cap := strategy.ProbeCapability(strategy.CapControllerState, true, "", "", "verified private Android controller pipe")
	cap.ControllerProfile = &profile
	return cap
}
