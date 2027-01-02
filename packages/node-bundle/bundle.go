// Package nodebundle is the single authority for the cross-platform Bridge
// node bundle contract: supported targets, release/installed filenames, and
// the freshness sidecar/manifest naming shared by release packaging, Bridge
// onboarding prebuilds, and the release installer.
package nodebundle

import (
	"fmt"

	nodestate "github.com/vrooli/platform-go/nodestate"
)

// FreshnessManifestSuffix is the suffix shared by executable freshness
// sidecars and the autoheal loop freshness manifest.
const FreshnessManifestSuffix = ".freshness.json"

// SidecarSuffix is appended to a released or installed executable to locate
// its paired freshness sidecar.
const SidecarSuffix = ".fp"

// WindowsCompanion is the installed name of the primary-screen companion in a
// private Bridge onboarding payload and in a signed Windows x64 managed
// runtime. Darwin builds its native artifact on the target.
const WindowsCompanion = "device-control-companion.exe"

// Target is one supported node bundle target, shared with the release matrix.
type Target struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

var targets = []Target{
	{OS: "linux", Arch: "amd64"},
	{OS: "linux", Arch: "arm64"},
	{OS: "darwin", Arch: "amd64"},
	{OS: "darwin", Arch: "arm64"},
	{OS: "windows", Arch: "amd64"},
	{OS: "windows", Arch: "arm64"},
}

// Targets returns the supported node bundle targets in stable order.
func Targets() []Target {
	return append([]Target(nil), targets...)
}

// Supported reports whether target is in the supported release/node matrix.
func Supported(target Target) bool {
	for _, candidate := range targets {
		if candidate == target {
			return true
		}
	}
	return false
}

func extension(goos string) string {
	if goos == "windows" {
		return ".exe"
	}
	return ""
}

// CLIAssetName returns the release asset name of the Vrooli CLI for target.
func CLIAssetName(target Target) string {
	return fmt.Sprintf("vrooli_%s_%s%s", target.OS, target.Arch, extension(target.OS))
}

// BridgeCLIAssetName returns the release asset name of the Bridge CLI for target.
func BridgeCLIAssetName(target Target) string {
	return fmt.Sprintf("vrooli-bridge-cli_%s_%s%s", target.OS, target.Arch, extension(target.OS))
}

// AgentAssetName returns the release asset name of the node agent for target.
func AgentAssetName(target Target) string {
	return fmt.Sprintf("vrooli-bridge-agent_%s_%s%s", target.OS, target.Arch, extension(target.OS))
}

// CompanionAssetName returns the release asset name of the Windows Desktop
// Companion carried by signed managed runtime metadata.
func CompanionAssetName(target Target) string {
	return fmt.Sprintf("device-control-companion_%s_%s%s", target.OS, target.Arch, extension(target.OS))
}

// WatchdogAssetName returns the release asset name of the emergency watchdog
// binary that the host safeguard publishes for target.
func WatchdogAssetName(target Target) string {
	return fmt.Sprintf("vrooli-watchdog_%s_%s%s", target.OS, target.Arch, extension(target.OS))
}

// AutohealLoopAssetName returns the release asset name of the autoheal loop
// binary for target.
func AutohealLoopAssetName(target Target) string {
	return fmt.Sprintf("vrooli-autoheal-loop_%s_%s%s", target.OS, target.Arch, extension(target.OS))
}

// AutohealLoopManifestAssetName returns the release asset name of the autoheal
// loop freshness manifest that accompanies its prebuilt binary.
func AutohealLoopManifestAssetName(target Target) string {
	return AutohealLoopAssetName(target) + FreshnessManifestSuffix
}

// RuntimeBinDir returns the canonical per-user directory where the Vrooli CLI
// and its node-bundle executables/support artifacts are installed.
func RuntimeBinDir(home string) string {
	return nodestate.RuntimeBinDir(home)
}

// Paths returns the CLI, Bridge CLI, and agent binary paths for one layout.
// Release layout uses versioned release asset names; local layout uses the
// installed executable names the node bootstrap and Bridge transport expect.
func Paths(target Target, releaseLayout bool) (string, string, string) {
	if releaseLayout {
		return CLIAssetName(target), BridgeCLIAssetName(target), AgentAssetName(target)
	}
	suffix := extension(target.OS)
	return "vrooli" + suffix, "vrooli-bridge" + suffix, "vrooli-bridge-agent" + suffix
}

// SupportPaths returns the watchdog, autoheal loop, and autoheal loop freshness
// manifest names for one layout.
func SupportPaths(target Target, releaseLayout bool) (string, string, string) {
	if releaseLayout {
		return WatchdogAssetName(target), AutohealLoopAssetName(target), AutohealLoopManifestAssetName(target)
	}
	suffix := extension(target.OS)
	loop := "vrooli-autoheal-loop" + suffix
	return "vrooli-watchdog" + suffix, loop, loop + FreshnessManifestSuffix
}
