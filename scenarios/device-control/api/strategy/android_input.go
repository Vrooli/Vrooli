package strategy

import (
	"regexp"
	"strings"
)

var adbKey = regexp.MustCompile("^[A-Za-z0-9_]{1,96}$")

func ValidAndroidKey(key string) bool { return adbKey.MatchString(key) }

var rotations = map[string]string{"portrait": "0", "landscape": "1", "180": "2", "reverse-portrait": "2", "270": "3", "reverse-landscape": "3"}

func AndroidRotation(value string) (string, bool) {
	rotation, ok := rotations[strings.ToLower(strings.TrimSpace(value))]
	return rotation, ok
}

// AndroidSettingsAction limits agent, saved flow and ADB routes to the same settings screens.
func AndroidSettingsAction(route string) (string, bool) {
	switch strings.TrimSpace(route) {
	case "wifi", "network":
		return "android.settings.WIFI_SETTINGS", true
	case "display":
		return "android.settings.DISPLAY_SETTINGS", true
	case "accessibility":
		return "android.settings.ACCESSIBILITY_SETTINGS", true
	case "sound":
		return "android.settings.SOUND_SETTINGS", true
	case "battery":
		return "android.settings.BATTERY_SAVER_SETTINGS", true
	case "storage":
		return "android.settings.INTERNAL_STORAGE_SETTINGS", true
	case "apps":
		return "android.settings.APPLICATION_SETTINGS", true
	case "security":
		return "android.settings.SECURITY_SETTINGS", true
	case "location":
		return "android.settings.LOCATION_SOURCE_SETTINGS", true
	case "about":
		return "android.settings.DEVICE_INFO_SETTINGS", true
	default:
		return "", false
	}
}
