package control

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Relock is when a device this workspace unlocked is locked again. A device
// found locked is left locked: once no picture of it is being watched and no
// control turn holds it for Grace, its screen is turned off. A device that was
// already unlocked is never touched.
type Relock struct {
	Interval time.Duration // time between checks
	Grace    time.Duration // how long nobody must be using the device
}

// DefaultRelock rides out a page reload or a short switch to another tab.
var DefaultRelock = Relock{Interval: 5 * time.Second, Grace: 45 * time.Second}

// ParseRelock reads the one setting. Locking again is the default.
func ParseRelock(raw string) (Relock, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "true":
		return DefaultRelock, nil
	case "false":
		return Relock{}, nil
	}
	return Relock{}, errors.New("DEVICE_CONTROL_RELOCK_ON_LEAVE must be true or false")
}

// lockDebts records the devices this workspace unlocked and who is still
// using them. It is memory only: after a restart a device keeps to its own
// screen timeout.
type lockDebts struct {
	mu       sync.Mutex
	owed     map[string]lockDebt
	watching map[string]int
}

type lockDebt struct {
	owner string
	used  time.Time
	// left is set when the viewer said it was leaving while the device was
	// still held. The lock then follows the release without the grace period.
	left bool
}

func (d *lockDebts) owe(id, owner string, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.owed == nil {
		d.owed = map[string]lockDebt{}
	}
	d.owed[id] = lockDebt{owner: owner, used: now}
}

func (d *lockDebts) owes(id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, owed := d.owed[id]
	return owed
}

func (d *lockDebts) settle(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.owed, id)
}

// use marks one moment of use, such as a single frame read.
func (d *lockDebts) use(id string, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if debt, owed := d.owed[id]; owed {
		debt.used, debt.left = now, false
		d.owed[id] = debt
	}
}

// leave asks for the lock as soon as the device is free.
func (d *lockDebts) leave(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if debt, owed := d.owed[id]; owed {
		debt.left = true
		d.owed[id] = debt
	}
}

// watch marks the device as in use until the returned function is called.
func (d *lockDebts) watch(id string) func() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.watching == nil {
		d.watching = map[string]int{}
	}
	d.watching[id]++
	if debt, owed := d.owed[id]; owed {
		debt.left = false // Someone is looking again.
		d.owed[id] = debt
	}
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.watching[id]--; d.watching[id] <= 0 {
			delete(d.watching, id)
		}
		if debt, owed := d.owed[id]; owed {
			debt.used = time.Now()
			d.owed[id] = debt
		}
	}
}

// due lists the debts nobody has used for the grace period. A device with a
// watcher or a control turn counts as used now.
func (d *lockDebts) due(now time.Time, grace time.Duration, held func(string) bool) map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	due := map[string]string{}
	for id, debt := range d.owed {
		if d.watching[id] > 0 || held(id) {
			debt.used = now
			d.owed[id] = debt
		} else if debt.left || now.Sub(debt.used) >= grace {
			due[id] = debt.owner
		}
	}
	return due
}

// LockDeviceTarget turns the screen off, which locks a device that has a lock.
// With restore it acts only on a device this workspace unlocked, so leaving a
// device that was found unlocked changes nothing.
func (s *Service) LockDeviceTarget(ctx context.Context, id, owner string, restore bool) (DeviceTarget, error) {
	record, err := s.deviceTarget(id)
	if err != nil {
		return DeviceTarget{}, err
	}
	if !s.canPrepareDeviceTarget(ctx, record, owner) {
		return DeviceTarget{}, ErrDeviceTargetPrepareForbidden
	}
	if !restore || s.locks.owes(id) {
		_, err := s.prepareDeviceTargetScreen(ctx, id, owner, "sleep")
		switch {
		case err == nil:
			s.locks.settle(id)
		case restore && errors.Is(err, ErrDeviceTargetBusy):
			// A closing page releases its turn and asks to restore in the
			// same moment. The lock follows that release.
			s.locks.leave(id)
		default:
			return DeviceTarget{}, err
		}
	}
	return s.GetDeviceTarget(ctx, id, owner)
}

// RestoreLocks runs until ctx ends.
func (s *Service) RestoreLocks(ctx context.Context, policy Relock) {
	if policy.Interval <= 0 {
		return
	}
	ticker := time.NewTicker(policy.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.restoreLocks(ctx, policy, now)
		}
	}
}

func (s *Service) restoreLocks(ctx context.Context, policy Relock, now time.Time) {
	if s.targetDiscovery.stopped() {
		return // draining for maintenance or shutdown
	}
	held := func(id string) bool {
		s.sessionMu.Lock()
		defer s.sessionMu.Unlock()
		_, found := s.controllingSessionLocked(id, now)
		return found
	}
	for id, owner := range s.locks.due(now, policy.Grace, held) {
		attempt, cancel := context.WithTimeout(WithWorkspacePrepareOwner(ctx, owner), deviceTargetPrepareTimeout)
		_, err := s.LockDeviceTarget(attempt, id, owner, true)
		cancel()
		// A device someone just took stays owed. One that is gone, or that
		// this owner may no longer prepare, keeps to its own screen timeout.
		if err != nil && !errors.Is(err, ErrDeviceTargetBusy) {
			s.locks.settle(id)
		}
	}
}

// lockOwed reports the debt on a target that is awake and open.
func (s *Service) lockOwed(id string, state strategy.DeviceState) bool {
	if state.LockState == "locked" {
		// Its owner locked it on the device. Nothing is left to restore.
		s.locks.settle(id)
		return false
	}
	return s.locks.owes(id)
}
