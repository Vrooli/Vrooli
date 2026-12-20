package control

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	portalTVLauncherPackage = "com.vrooli.portal.tv.home"
	portalTVHomeService     = "com.vrooli.portal.tv.HomeOverrideService"
	portalTVHomeDeepLink    = "vrooli-portal://home?action="
)

var (
	ErrPortalLauncherUnavailable    = errors.New("Portal TV launcher management requires an Android TV connection with app lifecycle support")
	ErrPortalLauncherNotInstalled   = errors.New("Portal TV launcher is not installed on this TV")
	ErrPortalLauncherNoFallbackHome = errors.New("no other Home app is available to restore on this TV")
	ErrPortalLauncherAction         = errors.New("portal TV launcher action is invalid")
	ErrPortalLauncherActionFailed   = errors.New("the TV did not apply the launcher change. Make sure the TV is unlocked with its screen on, then try again.")
)

type PortalLauncherOverride struct {
	Requested       bool   `json:"requested"`
	Allowed         bool   `json:"allowed"`
	Connected       bool   `json:"connected"`
	Foreground      bool   `json:"foreground"`
	PauseReason     string `json:"pause_reason,omitempty"`
	LastEvent       string `json:"last_event,omitempty"`
	LastEventAtMS   int64  `json:"last_event_at_ms,omitempty"`
	PreviousHome    string `json:"previous_home,omitempty"`
	StockHome       string `json:"last_stock_class,omitempty"`
	LastFailureAtMS int64  `json:"last_failure_at_ms,omitempty"`
	RetryAtMS       int64  `json:"retry_at_ms,omitempty"`
}

type PortalLauncherCrash struct {
	Reason      string `json:"reason,omitempty"`
	TimestampMS int64  `json:"timestamp_ms,omitempty"`
	CrashClass  string `json:"crash_class,omitempty"`
	CrashAtMS   int64  `json:"crash_at_ms,omitempty"`
}

// PortalLauncherBoot carries the TV app's own boot-time protection evidence:
// the Android boot count the Home override last routed on, the boot count its
// service connected on, and whether the boot broadcast was observed. It lets an
// operator tell whether the Home button protection actually survived a reboot.
type PortalLauncherBoot struct {
	RouteAttemptedBoot int64  `json:"route_attempted_boot,omitempty"`
	ConnectedBoot      int64  `json:"connected_boot,omitempty"`
	BroadcastBoot      int64  `json:"broadcast_boot,omitempty"`
	BroadcastState     string `json:"broadcast_state,omitempty"`
}

type PortalLauncherStatus struct {
	DeviceID           string                   `json:"device_id"`
	Detected           bool                     `json:"detected"`
	Installed          bool                     `json:"installed"`
	Package            string                   `json:"package,omitempty"`
	Version            string                   `json:"version,omitempty"`
	VersionCode        int64                    `json:"version_code,omitempty"`
	HomeComponent      string                   `json:"home_component,omitempty"`
	CurrentHomePackage string                   `json:"current_home_package,omitempty"`
	Selected           bool                     `json:"selected"`
	HomeCandidates     []strategy.HomeCandidate `json:"home_candidates,omitempty"`
	RoleHolders        []string                 `json:"role_holders,omitempty"`
	Override           *PortalLauncherOverride  `json:"override,omitempty"`
	Crash              *PortalLauncherCrash     `json:"crash,omitempty"`
	Boot               *PortalLauncherBoot      `json:"boot,omitempty"`
	// AppHealth, AppAlert and AppActive are the TV app's own honest launcher
	// report, so the control plane can agree with the device instead of
	// inferring a rosier state from the selected-Home role alone.
	AppHealth  string    `json:"app_health,omitempty"`
	AppAlert   bool      `json:"app_alert"`
	AppActive  bool      `json:"app_active"`
	Foreground bool      `json:"foreground"`
	Health     string    `json:"health"`
	Message    string    `json:"message"`
	Warning    string    `json:"warning,omitempty"`
	NextAction string    `json:"next_action,omitempty"`
	CanEnable  bool      `json:"can_enable"`
	CanDisable bool      `json:"can_disable"`
	CanRepair  bool      `json:"can_repair"`
	ObservedAt time.Time `json:"observed_at"`
}

func portalLauncherPackage(component string) bool {
	return strings.HasPrefix(component, portalTVLauncherPackage+"/")
}

func portalLauncherOverridePaused(override *PortalLauncherOverride) bool {
	return override != nil && strings.TrimSpace(override.PauseReason) != "" && override.PauseReason != "none"
}

func portalLauncherOverrideActive(override *PortalLauncherOverride) bool {
	return override != nil && override.Requested && override.Allowed && override.Connected && !portalLauncherOverridePaused(override)
}

func portalLauncherHealth(status *PortalLauncherStatus) {
	status.Health = "fallback"
	status.Message = "Google TV is the current Home app. Portal TV launcher is ready to set up."
	status.NextAction = "Make Portal TV the Home app."
	status.Warning = ""
	status.CanEnable = false
	status.CanDisable = false
	status.CanRepair = false
	if !status.Installed {
		status.Health = "missing"
		status.Message = "Portal TV launcher is not installed on this TV."
		status.NextAction = "Install the Portal TV launcher on this TV before managing it here."
		if status.Selected {
			status.CanDisable = true
			status.NextAction = "Restore Google TV as the default Home app."
		}
		return
	}
	override := status.Override
	if status.Selected {
		status.Health = "healthy"
		status.Message = "Portal TV is the active Home launcher."
		status.NextAction = ""
		status.CanDisable = true
		// Android's selected Home can still be reclaimed by Google TV, so the
		// Home override is the durable protection that keeps the Home button on
		// Portal. Say so plainly when it is not armed instead of implying the
		// TV is safe.
		switch {
		case override == nil:
			status.Warning = "Home button protection could not be confirmed. Press Repair launcher to keep the Home button on Portal TV."
			status.NextAction = "Repair the launcher to arm Home button protection."
			status.CanRepair = true
		case !override.Requested:
			status.Warning = "Home button protection is not armed. Press Repair launcher to keep the Home button on Portal TV."
			status.NextAction = "Repair the launcher to arm Home button protection."
			status.CanRepair = true
		case !override.Allowed:
			status.Warning = "The Home override permission is missing. Press Repair launcher to keep the Home button on Portal TV."
			status.NextAction = "Repair the launcher to enable Portal's Home override."
			status.CanRepair = true
		case !override.Connected:
			status.Warning = "The Home override service is disconnected. Press Repair launcher to reconnect it."
			status.NextAction = "Repair the launcher to reconnect Portal's Home override."
			status.CanRepair = true
		case portalLauncherOverridePaused(override):
			status.Warning = "The Home override is recovering after a failure. Press Repair launcher to resume it."
			status.NextAction = "Repair the launcher to resume Portal's Home override."
			status.CanRepair = true
		}
		portalLauncherAppWarning(status)
		if status.Crash != nil && recentLauncherCrash(status.Crash) {
			status.Warning = joinLauncherWarning(status.Warning, "Vrooli recovered after a crash. Check that Home still opens Portal normally.")
		}
		return
	}
	switch {
	case override == nil:
		status.CanEnable = true
		return
	case portalLauncherOverrideActive(override):
		status.Health = "override"
		status.Message = "Portal TV is active through the Home override."
		status.NextAction = ""
		status.CanDisable = true
	case override.Requested && !override.Allowed:
		status.Health = "permission_needed"
		status.Message = "Portal's Home override permission is missing, so Google TV remains active."
		status.NextAction = "Repair the launcher to enable Portal's Home override."
		status.CanRepair = true
		status.CanDisable = true
	case override.Requested && !override.Connected:
		status.Health = "disconnected"
		status.Message = "Portal's Home override service is disconnected, so Google TV remains active."
		status.NextAction = "Repair the launcher to reconnect Portal's Home override."
		status.CanRepair = true
		status.CanDisable = true
	case portalLauncherOverridePaused(override):
		status.Health = "paused"
		status.Message = "Portal's Home override paused after a failure, so Google TV remains active."
		status.NextAction = "Repair the launcher to resume Portal's Home override."
		status.CanRepair = true
		status.CanDisable = true
	default:
		status.CanEnable = true
	}
	portalLauncherAppWarning(status)
	if portalLauncherOverridePaused(override) {
		status.Warning = joinLauncherWarning(status.Warning, "Home override paused: "+override.PauseReason)
	}
	if status.Health == "override" && portalLauncherRoleHeld(status) {
		// Some OEM builds hold the Home role for Portal while still resolving
		// Home to Google TV. Say so plainly so the brief flash is not mistaken
		// for a working selected-Home route.
		status.Warning = joinLauncherWarning(status.Warning, "This TV still resolves Home to Google TV even though Portal holds the Home role, so Home-button protection redirects to Portal after a brief delay.")
	}
	if status.Crash != nil && recentLauncherCrash(status.Crash) {
		status.Warning = joinLauncherWarning(status.Warning, "Vrooli recovered after a crash. Repair the launcher if Home does not open Portal.")
	}
	if status.Health == "override" && status.Crash != nil && recentLauncherCrash(status.Crash) {
		status.Warning = joinLauncherWarning(status.Warning, "Vrooli recovered after a crash and is still routing Home to Portal.")
	}
}

// portalLauncherRoleHeld reports whether the TV names Portal as a Home-role
// holder. A role holder can still differ from the effective Home on OEM builds.
func portalLauncherRoleHeld(status *PortalLauncherStatus) bool {
	for _, holder := range status.RoleHolders {
		if holder == portalTVLauncherPackage {
			return true
		}
	}
	return false
}

// portalLauncherAppWarning surfaces the TV app's own honest alert so a broken
// protection is visible in the control plane even when the selected-Home role
// still resolves to Portal.
func portalLauncherAppWarning(status *PortalLauncherStatus) {
	if !status.AppAlert {
		return
	}
	message := "The TV reports the Home button protection needs attention."
	switch status.AppHealth {
	case "fallback", "permission_needed":
		message = "The TV reports the Home button protection is off. Press Repair launcher to restore it."
	case "disconnected":
		message = "The TV reports the Home button protection is disconnected. Press Repair launcher to reconnect it."
	case "paused":
		message = "The TV reports the Home button protection is recovering after a failure. Press Repair launcher to resume it."
	}
	status.Warning = joinLauncherWarning(status.Warning, message)
	if status.NextAction == "" {
		status.NextAction = "Repair the launcher to restore Home button protection."
	}
	status.CanRepair = true
}

func joinLauncherWarning(existing, next string) string {
	if existing == "" {
		return next
	}
	return existing + " " + next
}

// portalLauncherBoot reads the TV app's boot-protection evidence. A missing
// boot count is the app's own "-1" sentinel for "not observed on this boot".
func portalLauncherBoot(values map[string]string) *PortalLauncherBoot {
	boot := &PortalLauncherBoot{BroadcastState: values["home.broadcast_state"]}
	found := false
	for _, field := range []struct {
		key    string
		target *int64
	}{
		{"home.boot_seen", &boot.RouteAttemptedBoot},
		{"home.connected_boot", &boot.ConnectedBoot},
		{"home.broadcast_boot", &boot.BroadcastBoot},
	} {
		value := values[field.key]
		if value == "" || value == "-1" {
			continue
		}
		if _, err := fmt.Sscanf(value, "%d", field.target); err == nil {
			found = true
		}
	}
	if boot.BroadcastState == "" && !found {
		return nil
	}
	return boot
}

func recentLauncherCrash(crash *PortalLauncherCrash) bool {
	if crash == nil || (crash.Reason != "crash" && crash.Reason != "native_crash" && crash.Reason != "anr") {
		return false
	}
	at := crash.CrashAtMS
	if at <= 0 {
		at = crash.TimestampMS
	}
	return at > 0 && time.Since(time.UnixMilli(at)) < 7*24*time.Hour
}

func portalLauncherActionError(err error) error {
	if err == nil {
		return nil
	}
	if errors.As(err, new(*strategy.UnsupportedCapabilityError)) || errors.As(err, new(*strategy.AvailabilityError)) {
		return ErrPortalLauncherUnavailable
	}
	if errors.Is(err, ErrPortalLauncherNotInstalled) || errors.Is(err, ErrPortalLauncherNoFallbackHome) || errors.Is(err, ErrPortalLauncherAction) || errors.Is(err, ErrPortalLauncherActionFailed) {
		return err
	}
	return ErrPortalLauncherActionFailed
}

// PortalLauncherStatus reads launcher state under an observation session so
// polling never occupies the operator's exclusive input lease or hides the phone
// and TV remote controls while the query runs.
func (s *Service) PortalLauncherStatus(ctx context.Context, deviceID, actor string) (PortalLauncherStatus, error) {
	lease, err := s.AcquireObservationContext(ctx, deviceID, firstNonEmpty(actor, "portal-launcher"), 45*time.Second)
	if err != nil {
		return PortalLauncherStatus{}, err
	}
	defer func() { _, _ = s.ReleaseContext(ctx, lease.ID) }()
	target, err := s.resolveWorkspaceLifecycleTarget(ctx, deviceID, lease.LeaseToken, "package-state")
	if err != nil {
		if errors.As(err, new(*strategy.UnsupportedCapabilityError)) || errors.As(err, new(*strategy.AvailabilityError)) {
			return PortalLauncherStatus{}, ErrPortalLauncherUnavailable
		}
		return PortalLauncherStatus{}, err
	}
	return s.readPortalLauncherWithTarget(ctx, deviceID, lease.LeaseToken, lease.Actor, target)
}

// ActOnPortalLauncher uses a non-exclusive observation session for the same
// reason: launcher management must work while the operator is actively using
// the TV remote or touch controls instead of failing with control_busy.
func (s *Service) ActOnPortalLauncher(ctx context.Context, deviceID, action, actor string) (PortalLauncherStatus, error) {
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "enable" && action != "disable" && action != "repair" {
		return PortalLauncherStatus{}, ErrPortalLauncherAction
	}
	lease, err := s.AcquireObservationContext(ctx, deviceID, firstNonEmpty(actor, "portal-launcher"), 2*time.Minute)
	if err != nil {
		return PortalLauncherStatus{}, err
	}
	defer func() { _, _ = s.ReleaseContext(ctx, lease.ID) }()
	// Home changes and accessibility configuration require an unlocked, on-screen TV.
	target, err := s.resolveWorkspaceLifecycleTarget(ctx, deviceID, lease.LeaseToken, "home-set")
	if err != nil {
		return PortalLauncherStatus{}, portalLauncherActionError(err)
	}
	status, err := s.readPortalLauncherWithTarget(ctx, deviceID, lease.LeaseToken, lease.Actor, target)
	if err != nil {
		return PortalLauncherStatus{}, err
	}
	lifecycle := func(request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
		response, callErr := s.runLifecycle(ctx, target, AppLifecycleOperation{Actor: lease.Actor, LeaseToken: lease.LeaseToken, Confirmed: true, AppLifecycleRequest: request})
		return response.Result, callErr
	}
	switch action {
	case "enable", "repair":
		if !status.Installed || status.Package == "" {
			return status, ErrPortalLauncherNotInstalled
		}
		// Arm the Home button override first, while the stock Home is still
		// effective, so the TV records the previous Home and can route the Home
		// button back to Portal even if Google TV reclaims the selected Home
		// role later. This is the durable protection the operator is missing.
		var overrideErr error
		if !portalLauncherOverrideActive(status.Override) {
			overrideErr = s.activatePortalLauncherOverride(ctx, target, lifecycle, status.Package)
			if overrideErr == nil {
				s.waitPortalLauncherConnected(ctx, lifecycle, 4*time.Second)
			}
		}
		// Also make Portal the selected Home so Home routes to it even without
		// the override service. Never block on this: the override is the
		// protection, and some TVs ignore the Home selection.
		if !status.Selected && status.HomeComponent != "" {
			_, _ = lifecycle(strategy.AppLifecycleRequest{Operation: "home-set", Package: status.Package, Value: status.HomeComponent})
		}
		final, readErr := s.readPortalLauncherWithTarget(ctx, deviceID, lease.LeaseToken, lease.Actor, target)
		if readErr != nil {
			return status, portalLauncherActionError(readErr)
		}
		// Success means the TV actually routes Home to Portal, by either route.
		if final.Selected || portalLauncherOverrideActive(final.Override) {
			return final, nil
		}
		if overrideErr != nil {
			return final, portalLauncherActionError(overrideErr)
		}
		return final, ErrPortalLauncherActionFailed
	case "disable":
		if status.Selected {
			fallback := portalLauncherFallbackPackage(status)
			if fallback == "" {
				return status, ErrPortalLauncherNoFallbackHome
			}
			if status.HomeComponent == "" {
				return status, ErrPortalLauncherActionFailed
			}
			if _, err := lifecycle(strategy.AppLifecycleRequest{Operation: "home-set", Package: fallback, Value: status.HomeComponent}); err != nil {
				return status, portalLauncherActionError(err)
			}
		}
		if status.Override != nil && (status.Override.Requested || status.Override.Connected || status.Override.Allowed) && status.Package != "" {
			if _, err := lifecycle(strategy.AppLifecycleRequest{Operation: "deep-link", Package: status.Package, Value: portalTVHomeDeepLink + "pause"}); err != nil {
				return status, portalLauncherActionError(err)
			}
		}
		return s.readPortalLauncherWithTarget(ctx, deviceID, lease.LeaseToken, lease.Actor, target)
	}
	return status, nil
}

// activatePortalLauncherOverride enables Portal's bounded Home override on the
// TV. The accessibility configuration is written through the typed ADB
// lifecycle operation, preserving existing services, and the app's own resume
// deep link records the stock Home and starts routing once the service binds.
func (s *Service) activatePortalLauncherOverride(ctx context.Context, target lifecycleTarget, lifecycle func(strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error), packageName string) error {
	if packageName == "" {
		return ErrPortalLauncherNotInstalled
	}
	if _, err := lifecycle(strategy.AppLifecycleRequest{Operation: "accessibility-enable", Package: packageName, Value: portalTVHomeService}); err != nil {
		return err
	}
	s.waitPortalLauncherService(ctx, lifecycle, 2*time.Second)
	if _, err := lifecycle(strategy.AppLifecycleRequest{Operation: "deep-link", Package: packageName, Value: portalTVHomeDeepLink + "resume"}); err != nil {
		return err
	}
	_ = target
	return nil
}

func (s *Service) waitPortalLauncherService(ctx context.Context, lifecycle func(strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error), timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for {
		if result, err := lifecycle(strategy.AppLifecycleRequest{Operation: "app-status", Package: portalTVLauncherPackage}); err == nil {
			if result.ApplicationStatus["home.connected"] == "true" {
				return
			}
		}
		if time.Now().After(deadline) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (s *Service) waitPortalLauncherConnected(ctx context.Context, lifecycle func(strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error), timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for {
		if result, err := lifecycle(strategy.AppLifecycleRequest{Operation: "app-status", Package: portalTVLauncherPackage}); err == nil {
			values := result.ApplicationStatus
			if values["home.requested"] == "true" && values["home.allowed"] == "true" && values["home.connected"] == "true" {
				return
			}
		}
		if time.Now().After(deadline) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func portalLauncherFallbackPackage(status PortalLauncherStatus) string {
	for _, candidate := range status.HomeCandidates {
		pkg, _, ok := strings.Cut(candidate.Component, "/")
		if !ok || pkg == "" || portalLauncherPackage(candidate.Component) {
			continue
		}
		if pkg == "com.google.android.apps.tv.launcherx" {
			return pkg
		}
	}
	if status.Override != nil {
		if pkg, _, ok := strings.Cut(status.Override.PreviousHome, "/"); ok && pkg != "" && !portalLauncherPackage(status.Override.PreviousHome) {
			return pkg
		}
	}
	for _, candidate := range status.HomeCandidates {
		pkg, _, ok := strings.Cut(candidate.Component, "/")
		if !ok || pkg == "" || portalLauncherPackage(candidate.Component) {
			continue
		}
		if candidate.EnabledSetting == nil || *candidate.EnabledSetting != 3 && *candidate.EnabledSetting != 4 {
			return pkg
		}
	}
	return ""
}

func (s *Service) readPortalLauncher(ctx context.Context, deviceID, leaseToken, actor string) (PortalLauncherStatus, lifecycleTarget, error) {
	target, err := s.resolveWorkspaceLifecycleTarget(ctx, deviceID, leaseToken, "package-state")
	if err != nil {
		if errors.As(err, new(*strategy.UnsupportedCapabilityError)) || errors.As(err, new(*strategy.AvailabilityError)) {
			return PortalLauncherStatus{DeviceID: deviceID, Detected: true}, lifecycleTarget{}, ErrPortalLauncherUnavailable
		}
		return PortalLauncherStatus{DeviceID: deviceID, Detected: true}, lifecycleTarget{}, err
	}
	status, err := s.readPortalLauncherWithTarget(ctx, deviceID, leaseToken, actor, target)
	return status, target, err
}

func (s *Service) readPortalLauncherWithTarget(ctx context.Context, deviceID, leaseToken, actor string, target lifecycleTarget) (PortalLauncherStatus, error) {
	status := PortalLauncherStatus{DeviceID: deviceID, Detected: true, ObservedAt: time.Now().UTC()}
	read := func(request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
		response, callErr := s.runLifecycle(ctx, target, AppLifecycleOperation{Actor: actor, LeaseToken: leaseToken, Confirmed: false, AppLifecycleRequest: request})
		return response.Result, callErr
	}
	state, stateErr := read(strategy.AppLifecycleRequest{Operation: "package-state", Package: portalTVLauncherPackage})
	if stateErr == nil && state.Installed {
		status.Installed = true
		status.Package = portalTVLauncherPackage
		status.Version = state.Version
		status.VersionCode = state.VersionCode
	}
	homePackage := status.Package
	if homePackage == "" {
		homePackage = portalTVLauncherPackage
	}
	home, homeErr := read(strategy.AppLifecycleRequest{Operation: "home-state", Package: homePackage})
	if homeErr == nil {
		status.HomeComponent = home.HomeComponent
		status.HomeCandidates = home.HomeCandidates
		if home.HomeRoleHolders != nil {
			status.RoleHolders = append([]string(nil), (*home.HomeRoleHolders)...)
		}
	}
	status.CurrentHomePackage, _, _ = strings.Cut(status.HomeComponent, "/")
	// The effective Home resolution is authoritative. This TV can list Portal
	// in the Home role while still opening Google TV for the Home intent.
	status.Selected = portalLauncherPackage(status.HomeComponent)
	if status.Installed {
		app, appErr := read(strategy.AppLifecycleRequest{Operation: "app-status", Package: status.Package})
		if appErr == nil && len(app.ApplicationStatus) > 0 {
			values := app.ApplicationStatus
			override := &PortalLauncherOverride{
				Requested:    values["home.requested"] == "true",
				Allowed:      values["home.allowed"] == "true",
				Connected:    values["home.connected"] == "true",
				Foreground:   values["home.foreground"] == "true" || values["launcher.foreground"] == "true",
				PauseReason:  values["home.pause_reason"],
				LastEvent:    values["home.last_event"],
				PreviousHome: values["home.previous"],
				StockHome:    values["home.last_stock_class"],
			}
			if value := values["home.last_event_time_ms"]; value != "" && value != "0" {
				_, _ = fmt.Sscanf(value, "%d", &override.LastEventAtMS)
			}
			if value := values["home.last_failure_at_ms"]; value != "" && value != "0" {
				_, _ = fmt.Sscanf(value, "%d", &override.LastFailureAtMS)
			}
			if value := values["home.retry_at_ms"]; value != "" && value != "0" {
				_, _ = fmt.Sscanf(value, "%d", &override.RetryAtMS)
			}
			status.Override = override
			// The TV app resolves its own Home and reports an honest launcher
			// health. Trust it over the shell-only read so the control plane
			// cannot claim Home is safe while the device says otherwise.
			if value, ok := values["home.selected"]; ok {
				status.Selected = value == "true"
			}
			status.AppActive = values["home.active"] == "true"
			status.AppHealth = values["home.health"]
			status.AppAlert = values["home.alert"] == "true"
			status.Foreground = values["home.foreground"] == "true" || values["launcher.foreground"] == "true"
			status.Boot = portalLauncherBoot(values)
			if reason := values["process.exit.history_reason"]; reason != "" && reason != "unknown" {
				crash := &PortalLauncherCrash{Reason: reason, CrashClass: values["process.crash.class"]}
				if value := values["process.exit.history_timestamp_ms"]; value != "" && value != "0" {
					_, _ = fmt.Sscanf(value, "%d", &crash.TimestampMS)
				}
				if value := values["process.crash.at_ms"]; value != "" && value != "0" {
					_, _ = fmt.Sscanf(value, "%d", &crash.CrashAtMS)
				}
				status.Crash = crash
			}
		}
	}
	portalLauncherHealth(&status)
	status.ObservedAt = time.Now().UTC()
	return status, nil
}
