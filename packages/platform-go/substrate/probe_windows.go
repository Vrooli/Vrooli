package substrate

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var getCapability = windows.NewLazySystemDLL("WinHvPlatform.dll").NewProc("WHvGetCapability")

func hypervisorPresent() bool {
	if getCapability.Find() != nil {
		return false
	}
	// WHvCapabilityCodeHypervisorPresent returns a Win32 BOOL.
	const hypervisorPresentCode = 0
	var present, written uint32
	result, _, _ := getCapability.Call(hypervisorPresentCode, uintptr(unsafe.Pointer(&present)), unsafe.Sizeof(present), uintptr(unsafe.Pointer(&written)))
	return result == 0 && written == uint32(unsafe.Sizeof(present)) && present != 0
}

func appendPlatform(observations []Observation) []Observation {
	return append(observations, Observation{string(WindowsWHPX), "Windows Hypervisor Platform", hypervisorPresent()})
}
