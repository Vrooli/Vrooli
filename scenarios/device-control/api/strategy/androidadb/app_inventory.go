package androidadb

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	maxAppInventoryBytes    = 512 * 1024
	maxAppInventoryPackages = 2000
)

// InspectAppInventory reads the installed application inventory with fixed,
// read-only, bounded commands. It reports each package's code path and the
// platform's standard per-application data directory; it never reads private
// application data, and a package the platform ships is marked as a system app.
func (a *Adapter) InspectAppInventory(ctx context.Context) (strategy.AppInventory, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result := strategy.AppInventory{Unavailable: map[string]string{}}
	probe := func(field string, args ...string) string {
		var out []byte
		var err error
		if bounded, ok := a.runner.(boundedRunner); ok {
			out, err = bounded.RunBounded(ctx, "adb", maxAppInventoryBytes, a.args(args...)...)
		} else {
			out, err = a.runner.Run(ctx, "adb", a.args(args...)...)
		}
		if err != nil || len(out) > maxAppInventoryBytes {
			result.Unavailable[field] = "bounded read-only Android probe failed"
			return ""
		}
		return string(out)
	}

	apps, truncated := parseAppInventory(probe("installed_applications", "shell", "pm", "list", "packages", "-f"))
	result.Truncated = truncated
	system := parsePackageSet(probe("system_applications", "shell", "pm", "list", "packages", "-s"))
	for i := range apps {
		apps[i].System = system[apps[i].Package]
	}
	result.Apps = apps
	result.ObservedAt = time.Now().UTC()
	if len(result.Unavailable) == 0 {
		result.Unavailable = nil
	}
	if len(apps) == 0 {
		return result, fmt.Errorf("Android application inventory could not establish any installed package")
	}
	return result, nil
}

// parseAppInventory parses `pm list packages -f` lines of the form
// `package:<apk path>=<package name>`. The APK path may itself contain `=`, so
// the split is on the last `=`.
func parseAppInventory(output string) ([]strategy.AppStorage, bool) {
	apps := make([]strategy.AppStorage, 0, 64)
	seen := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(line, "package:")
		if !ok {
			continue
		}
		separator := strings.LastIndex(rest, "=")
		if separator <= 0 {
			continue
		}
		apkPath, packageName := strings.TrimSpace(rest[:separator]), strings.TrimSpace(rest[separator+1:])
		if !packageLine.MatchString("package:"+packageName) || seen[packageName] {
			continue
		}
		if len(apps) == maxAppInventoryPackages {
			return apps, true
		}
		seen[packageName] = true
		apps = append(apps, strategy.AppStorage{
			Package: packageName,
			APKPath: apkPath,
			// The platform's standard per-application data directory. Its
			// contents are never read here.
			DataDir: "/data/data/" + packageName,
		})
	}
	return apps, false
}

// parsePackageSet parses `pm list packages -s` / `-3` lines into a set.
func parsePackageSet(output string) map[string]bool {
	set := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		name, ok := strings.CutPrefix(strings.TrimSpace(line), "package:")
		name = strings.TrimSpace(name)
		if ok && packageLine.MatchString("package:"+name) {
			set[name] = true
		}
	}
	return set
}
