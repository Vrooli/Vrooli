// Package usbonboarding answers one question for the Android onboarding
// ladder: is Android hardware visible on this host's USB bus, and is the link
// stable? It is a presence check over the host's own tools (lsusb,
// system_profiler, PowerShell PnP), never an inference from the operating-system
// name, and it distinguishes a disconnected or charge-only cable from an adb
// authorization problem. adb remains the authority for serial, authorization
// and device state.
package usbonboarding

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/vrooli/platform-go/substrate"
)

// Status values reported by one bus inspection.
const (
	Present       = "available"
	Absent        = "unavailable"
	CannotInspect = "cannot-inspect"
)

// Inspection is the bounded result of a USB bus check: whether Android hardware
// is visible, the reason, and, for a stability sample, how many times the link
// changed state.
type Inspection struct {
	Status    string
	Reason    string
	FlapCount int
}

// Inspect runs one bus check for the given host operating system.
func Inspect(host substrate.HostOS) Inspection {
	return inspectorFor(host).Inspect()
}

// Sample takes a short bounded series of inspections and reports link flaps, so
// an intermittent cable is named before a flow runs against it.
func Sample(host substrate.HostOS) Inspection {
	const sampleCount = 3
	first := inspectorFor(host).Inspect()
	if first.Status == CannotInspect {
		return first
	}
	previousPresent := first.Status == Present
	flaps := 0
	for i := 1; i < sampleCount; i++ {
		current := inspectorFor(host).Inspect()
		if current.Status == CannotInspect {
			return current
		}
		present := current.Status == Present
		if present != previousPresent {
			flaps++
		}
		previousPresent = present
		first = current
	}
	first.FlapCount = flaps
	if flaps > 0 {
		first.Reason = fmt.Sprintf("Android USB link is intermittent (%d flap(s) observed); replace the cable before running a flow.", flaps)
	} else if first.Status == Present {
		first.Reason += " Link stability sample passed; flap_count=0."
	}
	return first
}

// The command seams are package variables so every platform branch can be
// proven from one host without shelling out.
var (
	execLookPath          = func(name string) (string, error) { return exec.LookPath(name) }
	usbBusCommand         = func() ([]byte, error) { return exec.Command("lsusb").Output() }
	systemProfilerCommand = func() ([]byte, error) { return exec.Command("system_profiler", "SPUSBDataType").Output() }
	windowsUSBCommand     = func() ([]byte, error) {
		return exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "Get-PnpDevice -Class USB | Format-List -Property InstanceId,Status,Class").Output()
	}
)

type inspector interface {
	Inspect() Inspection
}

func inspectorFor(host substrate.HostOS) inspector {
	switch host {
	case substrate.MacOS:
		return darwinUSBInspector{}
	case substrate.Windows:
		return windowsUSBInspector{}
	case substrate.Linux:
		return linuxUSBInspector{}
	default:
		return unknownUSBInspector{host: host}
	}
}

type linuxUSBInspector struct{}

func (linuxUSBInspector) Inspect() Inspection {
	if _, err := execLookPath("lsusb"); err != nil {
		return Inspection{Status: CannotInspect, Reason: "USB bus inspection is unavailable on Linux; install usbutils so the host can inspect Android hardware."}
	}
	out, err := usbBusCommand()
	if err != nil {
		return Inspection{Status: CannotInspect, Reason: "USB bus inspection failed on Linux; verify host permissions and install usbutils."}
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 6 {
			vendor := strings.ToLower(strings.SplitN(fields[5], ":", 2)[0]) + ":"
			if androidUSBVendorIDs[vendor] {
				return Inspection{Status: Present, Reason: "Android hardware is visible on the Linux USB bus; waiting for adb authorization."}
			}
		}
	}
	return Inspection{Status: Absent, Reason: "No Android device is visible on the Linux USB bus; check for a data-capable cable and File Transfer USB mode."}
}

type darwinUSBInspector struct{}

func (darwinUSBInspector) Inspect() Inspection {
	if _, err := execLookPath("system_profiler"); err != nil {
		return Inspection{Status: CannotInspect, Reason: "USB bus inspection is unavailable on macOS; use the built-in system_profiler command."}
	}
	out, err := systemProfilerCommand()
	if err != nil {
		return Inspection{Status: CannotInspect, Reason: "macOS system_profiler could not inspect the USB bus; check host permissions."}
	}
	if containsAndroidUSBVendor(string(out)) {
		return Inspection{Status: Present, Reason: "Android hardware is visible through macOS system_profiler; waiting for adb authorization."}
	}
	return Inspection{Status: Absent, Reason: "No Android device is visible in macOS system_profiler; check the data cable and USB mode."}
}

type windowsUSBInspector struct{}

func (windowsUSBInspector) Inspect() Inspection {
	if _, err := execLookPath("powershell"); err != nil {
		return cannotInspect("USB bus inspection is unavailable on Windows; use PowerShell PnP device enumeration.")
	}
	out, err := windowsUSBCommand()
	if err != nil {
		return cannotInspect("Windows PnP USB enumeration failed; check device-manager permissions.")
	}
	if containsAndroidUSBVendor(string(out)) || strings.Contains(strings.ToLower(string(out)), "android") {
		return Inspection{Status: Present, Reason: "Android hardware is visible through Windows PnP enumeration; waiting for adb authorization."}
	}
	return Inspection{Status: Absent, Reason: "No Android device is visible in Windows PnP enumeration; check the data cable and USB mode."}
}

type unknownUSBInspector struct{ host substrate.HostOS }

func (u unknownUSBInspector) Inspect() Inspection {
	return cannotInspect(fmt.Sprintf("USB bus inspection is not implemented for host OS %q.", u.host))
}

func cannotInspect(reason string) Inspection {
	return Inspection{Status: CannotInspect, Reason: reason}
}

func containsAndroidUSBVendor(output string) bool {
	lower := strings.ToLower(output)
	for vendor := range androidUSBVendorIDs {
		if strings.Contains(lower, strings.TrimSuffix(vendor, ":")) {
			return true
		}
	}
	return false
}

// Vendor ids cover the common Android manufacturers. They are a discovery hint,
// not an authorization: adb is the authority for serial and authorization.
var androidUSBVendorIDs = map[string]bool{
	"04e8:": true, // Samsung
	"05c6:": true, // Qualcomm
	"0bb4:": true, // HTC
	"0e8d:": true, // MediaTek
	"12d1:": true, // Huawei
	"1782:": true, // Spreadtrum
	"18d1:": true, // Google
	"19d2:": true, // ZTE
	"22b8:": true, // Motorola
	"2717:": true, // Xiaomi
	"2a45:": true, // Meizu
	"2a70:": true, // OnePlus
	"2d95:": true, // Vivo
}
