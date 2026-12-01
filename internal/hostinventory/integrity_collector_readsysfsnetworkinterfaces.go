package hostinventory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

func readSysfsNetworkInterfaces(files IntegrityFileSystem, device *DeviceInfo) error {
	interfaces, err := files.ReadDir(filepath.Join(device.SysPath, "net"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			device.Readiness.InterfaceState = DeviceReadinessAbsent
			device.Readiness.InterfaceReason = "no network interface is exposed for this enumerated network controller"
			return nil
		}
		device.Readiness.InterfaceState = DeviceReadinessUnknown
		device.Readiness.InterfaceReason = "network interface enumeration failed: " + err.Error()
		return err
	}
	for _, entry := range interfaces {
		name := entry.Name()
		device.Readiness.InterfaceNames = append(device.Readiness.InterfaceNames, name)
		status, statusErr := files.ReadFile(filepath.Join(device.SysPath, "net", name, "operstate"))
		if device.Readiness.InterfaceStatus == nil {
			device.Readiness.InterfaceStatus = make(map[string]string, len(interfaces))
		}
		if statusErr != nil {
			device.Readiness.InterfaceStatus[name] = DeviceReadinessUnknown
		} else {
			device.Readiness.InterfaceStatus[name] = strings.ToLower(strings.TrimSpace(string(status)))
		}
	}
	slices.Sort(device.Readiness.InterfaceNames)
	if len(device.Readiness.InterfaceNames) == 0 {
		device.Readiness.InterfaceState = DeviceReadinessAbsent
		device.Readiness.InterfaceReason = "network interface directory is readable and empty"
		return nil
	}
	device.Readiness.InterfaceState = DeviceReadinessInitialized
	allDown, allLowerLayerDown := true, true
	for _, status := range device.Readiness.InterfaceStatus {
		allDown = allDown && status == "down"
		allLowerLayerDown = allLowerLayerDown && status == "lowerlayerdown"
	}
	switch {
	case allDown:
		device.Readiness.InterfaceState = DeviceReadinessDisabled
		device.Readiness.InterfaceReason = "all exposed interfaces report operstate=down; the specific cause and radio state are not established"
	case allLowerLayerDown:
		device.Readiness.InterfaceState = DeviceReadinessDisconnected
		device.Readiness.InterfaceReason = "all exposed interfaces report operstate=lowerlayerdown; the specific cause is not established"
	default:
		device.Readiness.InterfaceReason = "an OS network interface is initialized; link, radio and peer function are not verified"
	}
	return nil
}

func readSysfsUSBFields(c *IntegrityDefaultCollector, device *DeviceInfo) error {
	read := func(name string) (string, error) {
		data, err := c.files.ReadFile(filepath.Join(device.SysPath, name))
		if err != nil {
			return "", fmt.Errorf("read %s: %w", name, err)
		}
		value := strings.TrimSpace(string(data))
		if value == "" {
			return "", fmt.Errorf("read %s: attribute is empty", name)
		}
		return value, nil
	}
	var readErr error
	vendor, err := read("idVendor")
	readErr = errors.Join(readErr, err)
	device.VendorID = strings.TrimPrefix(strings.ToLower(vendor), "0x")
	product, err := read("idProduct")
	readErr = errors.Join(readErr, err)
	device.DeviceID = strings.TrimPrefix(strings.ToLower(product), "0x")
	device.VendorName, _ = read("manufacturer") // Optional human-readable metadata.
	device.DeviceName, _ = read("product")      // Optional human-readable metadata.
	device.Modalias, _ = read("modalias")       // Optional for stable USB identity.
	if device.DeviceName == "" {
		device.DeviceName = device.DeviceID
	}
	if device.VendorName == "" {
		device.VendorName = device.VendorID
	}
	device.Class = "usb device"
	return readErr
}

func pciClassName(code string) string {
	if len(code) < 2 {
		return "pci device"
	}
	switch code[:2] {
	case "01":
		return "storage controller"
	case "02":
		return "network controller"
	case "03":
		return "display controller"
	case "04":
		return "multimedia controller"
	case "0c":
		return "serial bus controller"
	default:
		return "pci device"
	}
}

func collectIntegrityRuntimes(ctx context.Context, c *IntegrityDefaultCollector) []RuntimeToolInfo {
	var tools []RuntimeToolInfo
	for _, spec := range []struct {
		name string
		args []string
	}{{"podman", []string{"version", "--format", "{{.Server.Version}}"}}, {"docker", []string{"version", "--format", "{{.Server.Version}}"}}, {"nvidia-smi", []string{"--query-gpu=driver_version", "--format=csv,noheader"}}} {
		path, err := c.commands.LookPath(spec.name)
		tool := RuntimeToolInfo{Name: spec.name, Path: path}
		if err != nil {
			tool.Error = "not found"
		} else if out, runErr := c.commands.Run(ctx, spec.name, spec.args...); runErr != nil {
			tool.Error = truncateIntegrity(string(out)+" "+runErr.Error(), integrityCollectorParameterB)
		} else {
			tool.Callable = true
			tool.Version = truncateIntegrity(string(out), integrityCollectorParameterB)
		}
		tools = append(tools, tool)
	}
	return tools
}

//nolint:gocyclo // integrity collection merges package-manager, kernel, and verification state outcomes.
func collectIntegrityPackages(ctx context.Context, c *IntegrityDefaultCollector, runningKernel string) PackageState {
	if _, err := c.commands.LookPath("dpkg"); err == nil {
		state := PackageState{Manager: "dpkg"}
		out, err := c.commands.Run(ctx, "dpkg-query", "-W", "-f=${db:Status-Abbrev} ${Package} ${Version}\n", "linux-image*", "linux-modules*", "nvidia-*", "amdgpu*", "mesa-*")
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) < integrityCollectorParameterA {
				continue
			}
			status, name := fields[0], fields[1]
			version := ""
			if len(fields) > integrityCollectorParameterA {
				version = fields[2]
			}
			if strings.HasPrefix(status, "ii") {
				state.Installed = append(state.Installed, name)
				state.InstalledPackages = append(state.InstalledPackages, PackageInfo{Name: name, Version: version, Status: status})
			} else if strings.TrimSpace(status) != "" && !strings.HasPrefix(status, "rc") {
				state.BrokenOrHeld = append(state.BrokenOrHeld, strings.TrimSpace(line))
			}
		}
		if err != nil && len(state.Installed) == 0 {
			state.BrokenOrHeld = append(state.BrokenOrHeld, "dpkg-query failed: "+err.Error())
		}
		if holds, holdErr := c.commands.Run(ctx, "apt-mark", "showhold"); holdErr == nil {
			for _, line := range strings.Split(string(holds), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					state.BrokenOrHeld = append(state.BrokenOrHeld, "held: "+line)
				}
			}
		}
		state.Kernel = buildIntegrityKernelPackageState(state.Installed, state.BrokenOrHeld, runningKernel)
		return state
	}
	if _, err := c.commands.LookPath("rpm"); err == nil {
		state := PackageState{Manager: "rpm"}
		if out, runErr := c.commands.Run(ctx, "rpm", "-qa", "kernel*", "kmod*", "akmod*", "nvidia*", "mesa*"); runErr == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					state.Installed = append(state.Installed, line)
				}
			}
		}
		state.Kernel = buildIntegrityKernelPackageState(state.Installed, nil, runningKernel)
		return state
	}
	if _, err := c.commands.LookPath("pacman"); err == nil {
		state := PackageState{Manager: "pacman"}
		if out, runErr := c.commands.Run(ctx, "pacman", "-Q"); runErr == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if strings.Contains(line, string(hostreqspec.PlatformLinux)) || strings.Contains(line, "nvidia") || strings.Contains(line, "mesa") {
					state.Installed = append(state.Installed, strings.TrimSpace(line))
				}
			}
		}
		if out, runErr := c.commands.Run(ctx, "pacman", "-Qu"); runErr == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					state.PendingUpgrades = append(state.PendingUpgrades, line)
				}
			}
		}
		state.Kernel = buildIntegrityKernelPackageState(state.Installed, state.BrokenOrHeld, runningKernel)
		return state
	}
	return PackageState{}
}

func enrichIntegrityDrivers(ctx context.Context, c *IntegrityDefaultCollector, inv *HostInventory) {
	if inv == nil || inv.Packages.Manager != "dpkg" || inv.Kernel.Release == "" || !integrityHasNVIDIAEvidence(*inv) {
		return
	}
	driver := DriverPackageState{Vendor: "nvidia", VendorID: "10de", Applicability: "needs_corroboration", LoadedModules: integrityFilterModules(inv.Kernel.LoadedModules, []string{"nvidia", "nouveau"})}
	driverPackage := ""
	for _, pkg := range inv.Packages.InstalledPackages {
		if !hostreqkit.IsNvidiaDriverPackage(pkg.Name) {
			continue
		}
		if driverPackage == "" {
			driverPackage = pkg.Name
		}
		driver.Series, driver.Flavor = hostreqkit.NvidiaDriverPackageIdentity(pkg.Name)
		driver.InstalledPackages = append(driver.InstalledPackages, pkg)
	}
	if driver.Series == "" {
		driver.Applicability = "unsupported"
		inv.Packages.Drivers = append(inv.Packages.Drivers, driver)
		return
	}
	driver.ExpectedModulePackage, _ = hostreqkit.DeriveNvidiaModulePackage(driverPackage, inv.Kernel.Release)
	for _, pkg := range inv.Packages.InstalledPackages {
		if pkg.Name == driver.ExpectedModulePackage {
			driver.ExpectedPackageInstalled = true
			driver.InstalledPackages = append(driver.InstalledPackages, pkg)
			break
		}
	}
	if driver.ExpectedPackageInstalled {
		driver.Applicability = "applicable"
	} else {
		driver.MissingModulePackage = driver.ExpectedModulePackage
		driver.Applicability = "applicable"
		candidate := PackageCandidate{Name: driver.ExpectedModulePackage, Source: "apt-cache policy"}
		if _, err := c.commands.LookPath("apt-cache"); err != nil {
			candidate.Error = err.Error()
		} else if out, err := c.commands.Run(ctx, "apt-cache", "policy", driver.ExpectedModulePackage); err != nil {
			candidate.Error = truncateIntegrity(string(out)+" "+err.Error(), integrityCollectorParameterB)
		} else {
			for _, line := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "Candidate:") {
					version := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "Candidate:"))
					if version != "" && version != "(none)" {
						candidate.Version, candidate.Available = version, true
					}
				}
			}
		}
		driver.Candidate = &candidate
	}
	inv.Packages.Drivers = append(inv.Packages.Drivers, driver)
}

func integrityHasNVIDIAEvidence(inv HostInventory) bool {
	for _, device := range inv.Devices {
		if strings.Contains(strings.ToLower(device.VendorName+" "+device.DeviceName), "nvidia") || strings.EqualFold(device.VendorID, "10de") {
			return true
		}
	}
	for _, tool := range inv.Runtimes {
		if tool.Name == ToolNvidiaSMI && tool.Path != "" {
			return true
		}
	}
	for _, module := range inv.Kernel.LoadedModules {
		if strings.HasPrefix(module, "nvidia") || module == "nouveau" {
			return true
		}
	}
	return false
}

func integrityFilterModules(modules, prefixes []string) []string {
	var filtered []string
	for _, module := range modules {
		for _, prefix := range prefixes {
			if strings.HasPrefix(module, prefix) {
				filtered = append(filtered, module)
				break
			}
		}
	}
	slices.Sort(filtered)
	return filtered
}

var integrityKernelRE = regexp.MustCompile(`\d+\.\d+\.\d+[-._A-Za-z0-9]*`)

func buildIntegrityKernelPackageState(installed, held []string, running string) KernelPackageState {
	state := KernelPackageState{RunningKernel: running, HeldOrBlocked: held}
	if running == "" {
		return state
	}
	for _, pkg := range installed {
		if strings.Contains(pkg, running) {
			state.InstalledMatching = append(state.InstalledMatching, pkg)
			continue
		}
		if integrityKernelRE.MatchString(pkg) {
			state.InstalledOtherKernel = append(state.InstalledOtherKernel, pkg)
		}
	}
	for _, expected := range []string{"linux-image-" + running, "linux-modules-" + running} {
		if !slices.Contains(installed, expected) {
			state.MissingMatching = append(state.MissingMatching, expected)
		}
	}
	return state
}

func collectIntegritySecureBoot(ctx context.Context, c *IntegrityDefaultCollector) SecureBootState {
	state := SecureBootState{Source: "mokutil --sb-state"}
	if _, err := c.commands.LookPath("mokutil"); err != nil {
		state.Error = err.Error()
		return state
	}
	state.Supported = true
	out, err := c.commands.Run(ctx, "mokutil", "--sb-state")
	if err != nil {
		state.Error = truncateIntegrity(string(out)+" "+err.Error(), integrityCollectorParameterB)
		return state
	}
	state.Enabled = strings.Contains(strings.ToLower(string(out)), "secureboot enabled")
	return state
}

func collectIntegrityCrashEvidence(c *IntegrityDefaultCollector) CrashEvidenceProbeState {
	var state CrashEvidenceProbeState
	if _, err := c.files.ReadDir("/sys/fs/pstore"); err == nil {
		state.PstoreSupported, state.PstoreReadable = true, true
	} else {
		state.PstoreError = err.Error()
		state.PstoreSupported = !errors.Is(err, os.ErrNotExist)
	}
	if _, err := c.files.ReadDir("/var/lib/vrooli/host-observability/pstore"); err == nil {
		state.PstoreExportReadable = true
	} else {
		state.PstoreExportError = err.Error()
	}
	state.PstoreCoverageGap = state.PstoreSupported && !state.PstoreReadable && !state.PstoreExportReadable
	if path, err := c.commands.LookPath("ras-mc-ctl"); err == nil {
		state.RasdaemonPresent, state.RasdaemonPath = true, path
	}
	return state
}

func collectIntegritySignals(ctx context.Context) []HostSignal {
	result, err := platformgo.ReadHostLogs(platformgo.HostLogOptions{Arguments: integrityJournalArgs()})
	return parseIntegritySignals(result.Raw, err)
}

func integrityJournalArgs() []string {
	return []string{"--no-pager", "-k", "--since", "24 hours ago", "-p", "0..4", "-n", "50", "-r"}
}

func parseIntegritySignals(raw []byte, err error) []HostSignal {
	if err != nil {
		return []HostSignal{{Source: "journal", Severity: "warning", Category: "probe_error", Message: truncateIntegrity(err.Error(), integrityCollectorParameterB)}}
	}
	var signals []HostSignal
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		category := integritySignalCategory(line)
		if category == "" {
			continue
		}
		signals = append(signals, HostSignal{Source: "journal", Severity: "warning", Category: category, Message: truncateIntegrity(line, integrityCollectorParameterC)})
	}
	return signals
}

func integritySignalCategory(message string) string {
	lower := strings.ToLower(message)
	if missingFirmwareMessage(lower) {
		return "firmware_missing"
	}
	for _, pair := range []struct{ needle, category string }{
		{"machine check", "machine_check"},
		{"mce", "machine_check"},
		{"reset", "device_reset"},
		{"timeout", "device_timeout"},
		{"i/o error", "io_error"},
		{"corrupt", "filesystem_corruption"},
		{"xid", "device_runtime"},
		{"aer", "bus_error"},
		{"pcie", "bus_error"},
		{"gpu", "display_or_accelerator"},
		{"drm", "display_or_accelerator"},
		{"amdgpu", "display_or_accelerator"},
		{"nvidia", "display_or_accelerator"},
	} {
		if strings.Contains(lower, pair.needle) {
			return pair.category
		}
	}
	return ""
}

func missingFirmwareMessage(lower string) bool {
	if !strings.Contains(lower, "firmware") {
		return false
	}
	return strings.Contains(lower, "failed with error -2") ||
		strings.Contains(lower, "no such file or directory") ||
		strings.Contains(lower, "firmware") && strings.Contains(lower, "not found")
}

func applyMissingFirmwareEvidence(devices []DeviceInfo, signals []HostSignal) {
	for i := range devices {
		address := strings.ToLower(strings.TrimSpace(devices[i].Address))
		if address == "" {
			continue
		}
		for _, signal := range signals {
			if signal.Category != "firmware_missing" || !containsDeviceAddress(signal.Message, address) {
				continue
			}
			devices[i].Readiness.FirmwareState = DeviceReadinessMissing
			devices[i].Readiness.FirmwareReason = "kernel log reports a missing firmware file for this device: " + truncateIntegrity(signal.Message, integrityCollectorParameterC)
			break
		}
	}
}

func containsDeviceAddress(message, address string) bool {
	lowerMessage := strings.ToLower(message)
	for offset := 0; offset < len(lowerMessage); {
		index := strings.Index(lowerMessage[offset:], address)
		if index < 0 {
			return false
		}
		index += offset
		end := index + len(address)
		leftOK := index == 0 || !isAddressCharacter(lowerMessage[index-1])
		rightOK := end == len(lowerMessage) || !isAddressCharacter(lowerMessage[end])
		if leftOK && rightOK {
			return true
		}
		offset = index + 1
	}
	return false
}

func isAddressCharacter(char byte) bool {
	return char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '_' || char == '-' || char == '.'
}

func integrityResetReasons(signals []HostSignal) []ResetReason {
	var reasons []ResetReason
	for _, signal := range signals {
		if signal.Category != "device_reset" {
			continue
		}
		reasons = append(reasons, ResetReason{Source: signal.Source, RawMessage: signal.Message, Category: signal.Category, Criticality: "warning"})
	}
	return reasons
}

func integrityProbeForSignals(signals []HostSignal) IntegrityProbeState {
	if len(signals) == 1 && signals[0].Category == "probe_error" {
		return IntegrityProbeDegraded
	}
	return IntegrityProbeOK
}

func truncateIntegrity(value string, max int) string {
	value = strings.TrimSpace(value)
	if len(value) <= max {
		return value
	}
	return value[:max] + "...[truncated]"
}
