package androidadb

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// parseAppInventory reads the code path and derives the standard per-application
// data directory, ignoring malformed or duplicate lines.
func TestParseAppInventoryReadsAPKPathAndDataDir(t *testing.T) {
	output := strings.Join([]string{
		"package:/data/app/~~abc==/com.example.app-def==/base.apk=com.example.app",
		"package:/system/priv-app/Settings/Settings.apk=com.android.settings",
		"package:/data/app/x=com.other",
		"garbage",
		"package:/data/app/dup=com.example.app",
	}, "\n")
	apps, truncated := parseAppInventory(output)
	require.False(t, truncated)
	require.Len(t, apps, 3)

	byPackage := map[string]strategy.AppStorage{}
	for _, app := range apps {
		byPackage[app.Package] = app
	}
	require.Equal(t, "/data/app/~~abc==/com.example.app-def==/base.apk", byPackage["com.example.app"].APKPath)
	require.Equal(t, "/data/data/com.example.app", byPackage["com.example.app"].DataDir)
	require.Equal(t, "/system/priv-app/Settings/Settings.apk", byPackage["com.android.settings"].APKPath)
	require.Equal(t, "/data/data/com.android.settings", byPackage["com.android.settings"].DataDir)
}

func TestParseAppInventoryRejectsInvalidPackages(t *testing.T) {
	apps, _ := parseAppInventory("package:/x=not-a-package\npackage:=missing-package\npackage:/x=com.ok.app")
	require.Len(t, apps, 1)
	require.Equal(t, "com.ok.app", apps[0].Package)
}

// parsePackageSet reads the system-package probe into a set.
func TestParsePackageSet(t *testing.T) {
	set := parsePackageSet("package:com.android.settings\npackage:com.android.systemui\njunk")
	require.True(t, set["com.android.settings"])
	require.True(t, set["com.android.systemui"])
	require.False(t, set["junk"])
}
