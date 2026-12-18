package control

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"regexp"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/google/uuid"
)

var (
	ErrAndroidEmulatorUnknown     = errors.New("Android emulator profile not found")
	ErrAndroidEmulatorBusy        = errors.New("another Android emulator is starting or stopping")
	ErrAndroidEmulatorUnavailable = errors.New("Android emulator could not be started or discovered")
	androidProfileID              = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,79}$`)
	androidEmulatorSerial         = regexp.MustCompile(`^emulator-[0-9]{4}$`)
)

type AndroidEmulatorProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type AndroidEmulatorBoot struct {
	Profile string `json:"profile"`
	Serial  string `json:"serial"`
}

// AndroidEmulators uses the Android SDK resource's lifecycle contract.
type AndroidEmulators struct{}

// GuestUnavailable inspects prerequisites without starting ADB or listing
// any configured Android profiles. Only known reason codes leave the API.
func (AndroidEmulators) GuestUnavailable(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	var response struct {
		Available bool   `json:"available"`
		Reason    string `json:"reason"`
	}
	if androidSDKCommand(ctx, "", &response, "avd-session", "--check", "--json") == nil {
		if response.Available && response.Reason == "" {
			return ""
		}
		switch response.Reason {
		case "android_image_unavailable",
			"android_kvm_unavailable", "android_whpx_unavailable", "android_hvf_unavailable",
			"android_host_substrate_unavailable", "android_guest_runtime_unimplemented":
			return response.Reason
		}
	}
	return "android_sdk_unavailable"
}

func (AndroidEmulators) List(ctx context.Context) ([]AndroidEmulatorProfile, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var response struct {
		Emulators []AndroidEmulatorProfile `json:"emulators"`
	}
	if err := androidSDKCommand(ctx, "", &response, "avd-list", "--json"); err != nil {
		return nil, err
	}
	if response.Emulators == nil {
		return nil, ErrAndroidEmulatorUnavailable
	}
	for _, profile := range response.Emulators {
		if !androidProfileID.MatchString(profile.ID) || profile.Name == "" {
			return nil, ErrAndroidEmulatorUnavailable
		}
	}
	return response.Emulators, nil
}

func (AndroidEmulators) Start(ctx context.Context, profile string) (AndroidEmulatorBoot, error) {
	if !androidProfileID.MatchString(profile) {
		return AndroidEmulatorBoot{}, ErrAndroidEmulatorUnknown
	}
	ctx, cancel := context.WithTimeout(ctx, 127*time.Second)
	defer cancel()
	var boot AndroidEmulatorBoot
	if err := androidSDKCommand(ctx, profile, &boot, "avd-start", "--json", "--timeout=120s"); err != nil {
		return AndroidEmulatorBoot{}, err
	}
	if boot.Profile != profile || !androidEmulatorSerial.MatchString(boot.Serial) {
		return AndroidEmulatorBoot{}, ErrAndroidEmulatorUnavailable
	}
	return boot, nil
}

func androidSDKCommand(ctx context.Context, profile string, result any, args ...string) error {
	cmd := exec.CommandContext(ctx, "resource-android-sdk", args...)
	cmd.Env = append(os.Environ(), "AVD_NAME="+profile)
	// A graceful cancellation lets the resource reap an emulator that has
	// not established readiness when the upstream request is canceled.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 4 * time.Second
	data, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			switch exit.ExitCode() {
			case 3:
				return ErrAndroidEmulatorUnknown
			case 4:
				return ErrAndroidEmulatorBusy
			}
			log.Printf("Android SDK %s failed: exit=%d canceled=%t", args[0], exit.ExitCode(), ctx.Err() != nil)
		} else {
			log.Printf("Android SDK %s could not execute: %v", args[0], err)
		}
		return ErrAndroidEmulatorUnavailable
	}
	if err := json.Unmarshal(data, result); err != nil {
		return ErrAndroidEmulatorUnavailable
	}
	return nil
}

// StartAndroidEmulator records the authenticated request and resolves the
// provider boot receipt to the normal Device Control inventory.
func (s *Service) StartAndroidEmulator(ctx context.Context, owner, profile string, start func(context.Context, string) (AndroidEmulatorBoot, error)) (target DeviceTarget, err error) {
	if !androidProfileID.MatchString(profile) {
		return DeviceTarget{}, ErrAndroidEmulatorUnknown
	}
	defer func() {
		outcome := "success"
		if err != nil {
			outcome = "failed"
		}

		s.journal.Append(ctx, Audit{
			ID: uuid.NewString(), Actor: deviceTargetActorPrefix + owner, DeviceID: target.ID,
			Verb: "device-target-start-emulator", Outcome: outcome, CreatedAt: time.Now().UTC(),
			Interactive: true, RedactionVerified: true, Details: map[string]string{"profile": profile},
		})
	}()

	boot, err := start(ctx, profile)
	if err != nil {
		return DeviceTarget{}, err
	}
	return s.readyAndroidEmulator(ctx, owner, boot)
}

// readyAndroidEmulator projects the current inventoried emulator at the
// resource's verified boot endpoint. A previously seen profile or serial alone
// must never make a different or offline target appear ready.
func (s *Service) readyAndroidEmulator(ctx context.Context, owner string, boot AndroidEmulatorBoot) (DeviceTarget, error) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		inventory, _ := s.refreshInventory(ctx, inventoryScan{scope: "android", adbEndpoint: boot.Serial})
		for _, device := range inventory {
			if device.Kind != "emulator" || device.Endpoint != boot.Serial || device.Model != boot.Profile {
				continue
			}
			target, err := s.GetDeviceTarget(ctx, device.ID, owner)
			if err == nil && target.Availability == "ready" && ctx.Err() == nil {
				return s.resumeAndroidEmulator(ctx, target, owner)
			}
		}
		select {
		case <-ctx.Done():
			return DeviceTarget{}, ErrAndroidEmulatorUnavailable
		case <-tick.C:
		}
	}
}

// resumeAndroidEmulator wakes an explicitly selected guest without migrating
// or acquiring the user's lasting workspace control. Android itself handles
// non-credential dismissal and continues to enforce secure keyguards.
func (s *Service) resumeAndroidEmulator(ctx context.Context, target DeviceTarget, owner string) (DeviceTarget, error) {
	state := strategy.DeviceState{ScreenState: target.ScreenState, LockState: target.LockState}
	if target.Availability != "ready" || target.Driver != "idle" ||
		!knownDeviceTargetScreen(state) || deviceTargetScreenReady(state) {
		return target, nil
	}
	if err := s.prepareAndroidEmulator(ctx, target.ID, owner); errors.Is(err, ErrDeviceTargetBusy) {
		// A concurrent claim preserves its exclusive drive.
		return s.GetDeviceTarget(ctx, target.ID, owner)
	} else if err != nil {
		log.Printf("Android emulator screen recovery did not verify an awake, unlocked guest")
	}
	return s.GetDeviceTarget(ctx, target.ID, owner)
}

func (s *Service) prepareAndroidEmulator(ctx context.Context, id, owner string) (err error) {
	lease, err := s.acquireSession(ctx, id, deviceTargetPrepareActorPrefix+owner, deviceTargetTTL, false)
	if err != nil {
		return err
	}
	defer func() {

		if _, releaseErr := s.ReleaseContext(ctx, lease.ID); releaseErr != nil {
			err = ErrDeviceTargetUnavailable
		}
	}()
	opCtx, finish, err := s.registerSessionOperation(ctx, lease, id, 10*time.Second)
	if err != nil {
		return err
	}
	defer finish()
	record, err := s.deviceTarget(id)
	if err != nil || deviceFromRecord(record).Kind != "emulator" {
		return ErrDeviceTargetUnknown
	}
	adapter, route := s.deviceTargetAdapter(record, true)
	if _, ok := adapter.(strategy.ScreenController); !ok {
		return ErrDeviceTargetUnavailable
	}
	if _, ok := adapter.(strategy.StateReader); !ok {
		return ErrDeviceTargetUnavailable
	}
	_, err = s.applyScreenOperation(opCtx, ScreenRequest{}, ScreenResult{
		DeviceID: id, Operation: "ready", Status: "unavailable", Transport: route,
	}, lease, adapter, true)
	return err
}
