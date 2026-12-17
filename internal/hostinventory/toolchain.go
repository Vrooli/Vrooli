package hostinventory

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/hostreqspec"
)

const (
	toolchainParameterA = 2
	toolchainParameterB = 3
	toolchainParameterC = 4
)

// Mobile delivery ramps need to know which build and device toolchains a host
// actually has before they can claim a target. Detection of host state belongs
// to the control plane, so the facts are collected here and projected through
// the normal inventory snapshot rather than being declared by a node, asserted
// by a scenario, or inferred from the operating-system name.
//
// Every probe here is capability-shaped: it reports what was observed and, when
// a tool is absent, leaves the entry present-but-false so a consumer can tell
// "probed and missing" apart from "never probed".

// Toolchain probe status keys published in Snapshot.ProbeStatuses.
const (
	ProbeAppleToolchain   = "apple_toolchain"
	ProbeAndroidToolchain = "android_toolchain"
)

// Runtime tool names published in Snapshot.RuntimeTools. These are stable
// identifiers consumers may match on; they are deliberately the executable
// names so a reader can reproduce the probe by hand.
const (
	ToolXcodebuild = "xcodebuild"
	ToolXcrun      = "xcrun"
	ToolSimctl     = "simctl"
	ToolADB        = "adb"
	ToolEmulator   = "emulator"
	ToolSDKManager = "sdkmanager"
	ToolAVDManager = "avdmanager"
	ToolKVM        = "kvm"
	ToolNode       = "node"
	ToolElectron   = "electron"
)

var xcodeVersionPattern = regexp.MustCompile(`Xcode\s+([0-9]+(?:\.[0-9]+)*)`)

// simulatorRuntimePattern matches the runtime identifiers simctl reports, e.g.
// "com.apple.CoreSimulator.SimRuntime.iOS-26-1".
var simulatorRuntimePattern = regexp.MustCompile(`^com\.apple\.CoreSimulator\.SimRuntime\.(iOS|watchOS|tvOS|xrOS)-([0-9]+(?:-[0-9]+)*)$`)

// collectAppleToolchain records the Apple build toolchain on darwin hosts.
//
// It never runs on a non-darwin host: an Apple toolchain is categorically
// absent elsewhere, and recording an empty probe there would misrepresent a
// terminal fact as a missing measurement.
func (c Collector) collectAppleToolchain(ctx context.Context, snap *Snapshot, observedAt time.Time) {
	if hostreqspec.PlatformFromGOOS(snap.OS) != hostreqspec.PlatformMacOS {
		return
	}

	xcodebuildPath, xcodebuildErr := c.Commands.LookPath(ToolXcodebuild)
	snap.RuntimeTools[ToolXcodebuild] = Tool{Present: xcodebuildErr == nil, Path: xcodebuildPath}
	xcrunPath, xcrunErr := c.Commands.LookPath(ToolXcrun)
	snap.RuntimeTools[ToolXcrun] = Tool{Present: xcrunErr == nil, Path: xcrunPath}

	if xcodebuildErr != nil {
		snap.ProbeStatuses[ProbeAppleToolchain] = "tool_not_present"
		return
	}

	if out, err := c.Commands.Run(ctx, ToolXcodebuild, "-version"); err != nil {
		// A present-but-unusable xcodebuild is the common "license not
		// accepted" or "command line tools only" state. Report it rather than
		// letting a version-less tool read as a working toolchain.
		snap.RuntimeTools[ToolXcodebuild] = Tool{Present: false, Path: xcodebuildPath}
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("xcodebuild -version: %v", err))
		snap.ProbeStatuses[ProbeAppleToolchain] = "failed"
		return
	} else if version := ParseXcodeVersion(string(out)); version != "" {
		snap.RuntimeTools[ToolXcodebuild] = Tool{Present: true, Path: xcodebuildPath, Version: version}
		snap.FieldProvenance["runtime_tools.xcodebuild.version"] = Provenance{
			SourceKind: SourceKindCommand,
			Source:     ToolXcodebuild,
			ObservedAt: observedAt,
			Confidence: "high",
			Command:    "xcodebuild -version",
		}
	}

	c.collectSimulatorRuntimes(ctx, snap, observedAt, xcrunErr == nil)
	snap.ProbeStatuses[ProbeAppleToolchain] = "ok"
}

// collectSimulatorRuntimes records installed simulator runtimes. On Intel hosts
// the universal architecture variant must be fetched explicitly, so an empty
// runtime list is a real and actionable observation rather than an error.
func (c Collector) collectSimulatorRuntimes(ctx context.Context, snap *Snapshot, observedAt time.Time, xcrunPresent bool) {
	if !xcrunPresent {
		snap.RuntimeTools[ToolSimctl] = Tool{Present: false}
		return
	}
	out, err := c.Commands.Run(ctx, ToolXcrun, "simctl", "list", "runtimes", "--json")
	if err != nil {
		snap.RuntimeTools[ToolSimctl] = Tool{Present: false}
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("xcrun simctl list runtimes --json: %v", err))
		return
	}
	runtimes, err := ParseSimulatorRuntimes(string(out))
	if err != nil {
		snap.RuntimeTools[ToolSimctl] = Tool{Present: false}
		snap.Warnings = append(snap.Warnings, fmt.Sprintf("invalid simctl runtime inventory: %v", err))
		return
	}
	snap.RuntimeTools[ToolSimctl] = Tool{Present: true, Version: strings.Join(runtimes, ",")}
	snap.FieldProvenance["runtime_tools.simctl"] = Provenance{
		SourceKind: SourceKindCommand,
		Source:     ToolXcrun,
		ObservedAt: observedAt,
		Confidence: "high",
		Command:    "xcrun simctl list runtimes --json",
	}
}

// collectAndroidToolchain records the Android SDK tooling and hardware
// acceleration state. Unlike the Apple toolchain this is not OS-terminal —
// Android tooling runs on linux, darwin, and windows alike — so the probe runs
// everywhere and reports absence rather than skipping.
func (c Collector) collectAndroidToolchain(ctx context.Context, snap *Snapshot, observedAt time.Time) {
	found := 0
	for _, tool := range []string{ToolADB, ToolEmulator, ToolSDKManager, ToolAVDManager} {
		path, err := c.Commands.LookPath(tool)
		snap.RuntimeTools[tool] = Tool{Present: err == nil, Path: path}
		if err == nil {
			found++
		}
	}

	// Hardware acceleration is what separates a usable emulator from one that
	// renders too slowly to produce video evidence, so it is probed as a
	// first-class fact rather than assumed from the presence of the emulator.
	c.collectKVM(snap, observedAt)

	switch {
	case found == 0:
		snap.ProbeStatuses[ProbeAndroidToolchain] = "tool_not_present"
	case found < toolchainParameterC:
		snap.ProbeStatuses[ProbeAndroidToolchain] = "partial"
	default:
		snap.ProbeStatuses[ProbeAndroidToolchain] = "ok"
	}
	_ = ctx
}

// collectDesktopToolchain records the runtime used to launch packaged desktop
// applications. The probe is deliberately cross-platform and reports present
// tools with versions so delivery-ramp classification can make an evidence-
// based decision instead of inferring capability from the OS name.
func (c Collector) collectDesktopToolchain(ctx context.Context, snap *Snapshot, observedAt time.Time) {
	found := 0
	for _, tool := range []string{ToolNode, ToolElectron} {
		path, err := c.Commands.LookPath(tool)
		fact := Tool{Present: err == nil, Path: path}
		if err == nil {
			found++
			if out, versionErr := c.Commands.Run(ctx, tool, "--version"); versionErr == nil {
				fact.Version = strings.TrimSpace(string(out))
			}
		}
		snap.RuntimeTools[tool] = fact
		if fact.Version != "" {
			snap.FieldProvenance["runtime_tools."+tool+".version"] = Provenance{SourceKind: SourceKindCommand, Source: tool, ObservedAt: observedAt, Confidence: "high", Command: tool + " --version"}
		}
	}
	if found == 0 {
		snap.ProbeStatuses["desktop_toolchain"] = "tool_not_present"
	} else if found < 2 {
		snap.ProbeStatuses["desktop_toolchain"] = "partial"
	} else {
		snap.ProbeStatuses["desktop_toolchain"] = "ok"
	}
}

// collectKVM reports whether this host can hardware-accelerate an Android
// emulator. Presence of the device node is not sufficient — the invoking user
// must be able to open it read-write — so the probe records effective access.
func (c Collector) collectKVM(snap *Snapshot, observedAt time.Time) {
	if snap.OS != string(hostreqspec.PlatformLinux) {
		// macOS and Windows accelerate through their own hypervisors; absence
		// of /dev/kvm there is not a finding.
		return
	}
	const devKVM = "/dev/kvm"
	writable := false
	if handle, err := os.OpenFile(devKVM, os.O_RDWR, 0); err == nil {
		writable = true
		_ = handle.Close()
	}
	snap.RuntimeTools[ToolKVM] = Tool{Present: writable, Path: pathIfPresent(devKVM, writable)}
	snap.FieldProvenance["runtime_tools.kvm"] = Provenance{
		SourceKind: SourceKindFile,
		Source:     devKVM,
		ObservedAt: observedAt,
		Confidence: "high",
		File:       devKVM,
	}
}

func pathIfPresent(path string, present bool) string {
	if present {
		return path
	}
	return ""
}

// ParseXcodeVersion extracts the marketing version from `xcodebuild -version`.
// It returns an empty string when the output carries no recognisable version so
// the caller reports an unknown version rather than inventing one.
func ParseXcodeVersion(output string) string {
	match := xcodeVersionPattern.FindStringSubmatch(output)
	if len(match) < toolchainParameterA {
		return ""
	}
	return match[1]
}

// ParseSimulatorRuntimes normalizes available simctl runtimes for the host facts wire format.
func ParseSimulatorRuntimes(output string) ([]string, error) {
	var list struct {
		Runtimes []struct {
			Identifier  string
			IsAvailable bool
		}
	}
	if err := json.Unmarshal([]byte(output), &list); err != nil {
		return nil, err
	}
	if list.Runtimes == nil {
		return nil, fmt.Errorf("missing runtimes array")
	}
	seen := make(map[string]struct{})
	var runtimes []string
	for _, r := range list.Runtimes {
		if !r.IsAvailable {
			continue
		}
		match := simulatorRuntimePattern.FindStringSubmatch(r.Identifier)
		if len(match) < toolchainParameterB {
			continue
		}
		runtime := match[1] + " " + strings.ReplaceAll(match[2], "-", ".")
		if _, duplicate := seen[runtime]; duplicate {
			continue
		}
		seen[runtime] = struct{}{}
		runtimes = append(runtimes, runtime)
	}
	slices.Sort(runtimes)
	return runtimes, nil
}
