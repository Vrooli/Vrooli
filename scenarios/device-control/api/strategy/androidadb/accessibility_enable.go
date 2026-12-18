package androidadb

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// accessibilityEnable adds one exact already-installed accessibility service
// to the user's configured list while preserving every other entry. It never
// disables services and never accepts raw preference keys or shell commands.
func (a *Adapter) accessibilityEnable(ctx context.Context, request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
	result := strategy.AppLifecycleResult{Operation: "accessibility-enable", Package: request.Package, Status: strategy.StatusUnavailable}
	component := canonicalHome(request.Package + "/" + request.Value)
	if component == "" || request.Permission != "" {
		return result, fmt.Errorf("accessibility-enable requires one service class in value")
	}
	user, err := a.currentAndroidUser(ctx)
	if err != nil {
		return result, err
	}
	result.AndroidUser = user
	read := func(key string) (string, error) {
		out, err := a.runner.Run(ctx, "adb", a.args("shell", "settings", "--user", user, "get", "secure", key)...)
		if err != nil || len(out) > 64*1024 {
			return "", fmt.Errorf("accessibility configuration is unavailable")
		}
		return strings.TrimSpace(string(out)), nil
	}
	master, err := read("accessibility_enabled")
	if err != nil || (master != "0" && master != "1") {
		return result, fmt.Errorf("accessibility enabled state is unknown")
	}
	list, err := read("enabled_accessibility_services")
	if err != nil {
		return result, err
	}
	entries := []string{}
	configured := false
	if list != "" && list != "null" {
		for _, entry := range strings.Split(list, ":") {
			observed := canonicalHome(entry)
			if observed == "" {
				return result, fmt.Errorf("accessibility service configuration is unrecognized")
			}
			entries = append(entries, observed)
			configured = configured || observed == component
		}
	}
	if !configured {
		entries = append(entries, component)
	}
	if !configured || master != "1" {
		currentUser, err := a.currentAndroidUser(ctx)
		if err != nil || currentUser != user {
			return result, fmt.Errorf("Android user changed before accessibility configuration")
		}
		if !configured {
			if _, err := a.runner.Run(ctx, "adb", a.args("shell", "settings", "--user", user, "put", "secure", "enabled_accessibility_services", strings.Join(entries, ":"))...); err != nil {
				return result, fmt.Errorf("accessibility service list was not updated: %w", err)
			}
		}
		if master != "1" {
			if _, err := a.runner.Run(ctx, "adb", a.args("shell", "settings", "--user", user, "put", "secure", "accessibility_enabled", "1")...); err != nil {
				return result, fmt.Errorf("accessibility was not enabled: %w", err)
			}
		}
	}
	verifiedMaster, err := read("accessibility_enabled")
	if err != nil || verifiedMaster != "1" {
		return result, fmt.Errorf("accessibility enable did not read back")
	}
	verifiedList, err := read("enabled_accessibility_services")
	if err != nil || verifiedList == "" || verifiedList == "null" {
		return result, fmt.Errorf("accessibility service list did not read back")
	}
	verifiedConfigured := false
	for _, entry := range strings.Split(verifiedList, ":") {
		observed := canonicalHome(entry)
		if observed == "" {
			return result, fmt.Errorf("accessibility service configuration is unrecognized")
		}
		verifiedConfigured = verifiedConfigured || observed == component
	}
	if !verifiedConfigured {
		return result, fmt.Errorf("accessibility service enable did not read back")
	}
	enabled := true
	result.ServiceComponent = component
	result.ServiceConfigured = &enabled
	result.ServiceEnabled = &enabled
	result.Status = strategy.StatusAvailable
	result.Outcome = "accessibility_enabled"
	result.Reason = "accessibility service configured; runtime binding is verified separately"
	result.ObservedAt = time.Now().UTC()
	return result, nil
}
