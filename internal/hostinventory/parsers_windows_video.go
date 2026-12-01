package hostinventory

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseWindowsVideoControllers builds device records from the key=value blocks
// wmic emits for win32_VideoController. Identity is the PNP device instance
// ID, which the PnP manager derives from bus topology and which therefore does
// not depend on enumeration order.
func ParseWindowsVideoControllers(input string) []Device {
	var devices []Device
	current := map[string]string{}
	flush := func() {
		defer func() { current = map[string]string{} }()
		id := strings.TrimSpace(current["PNPDeviceID"])
		if id == "" {
			return
		}
		devices = append(devices, Device{
			ID:            "pnp:" + strings.ToUpper(id),
			Class:         DeviceClassGraphics,
			Vendor:        strings.TrimSpace(current["AdapterCompatibility"]),
			Model:         strings.TrimSpace(current["Name"]),
			DriverVersion: strings.TrimSpace(current["DriverVersion"]),
			DiscoveredBy:  "windows-pnp-device-tree",
		})
	}
	for _, raw := range strings.Split(input, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			flush()
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key = strings.TrimSpace(key)
		if _, repeated := current[key]; repeated {
			flush()
		}
		current[key] = value
	}
	flush()
	return devices
}

func ParseUintBytes(input string) (uint64, error) {
	value, err := strconv.ParseUint(strings.TrimSpace(input), 10, 64)
	if err != nil {
		return 0, err
	}
	return value, nil
}

func DockerInfoHasNvidiaRuntime(input string) bool {
	lower := strings.ToLower(input)
	return strings.Contains(lower, "nvidia")
}

func parseNvidiaDetailedGPURecord(record []string) (*GPU, []string) {
	var warnings []string
	trim := func(index int) string { return strings.TrimSpace(record[index]) }

	index, err := strconv.Atoi(trim(0))
	if err != nil {
		return nil, []string{fmt.Sprintf("invalid nvidia gpu index: %v", err)}
	}
	totalMB, err := parseNvidiaUintMB(trim(parsersParameterK))
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("invalid nvidia gpu memory total: %v", err))
	}
	usedMB, err := parseNvidiaUintMB(trim(parsersParameterL))
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("invalid nvidia gpu memory used: %v", err))
	}

	return &GPU{
		Index:                    index,
		Name:                     trim(1),
		UUID:                     trim(parsersParameterG),
		DriverVersion:            trim(parsersParameterH),
		UtilizationPercent:       parseNvidiaFloat(trim(parsersParameterI)),
		MemoryUtilizationPercent: parseNvidiaFloat(trim(parsersParameterJ)),
		VRAMBytes:                totalMB * 1024 * parsersParameterB,
		VRAMUsedBytes:            usedMB * 1024 * parsersParameterB,
		TemperatureC:             parseNvidiaOptionalFloat(trim(parsersParameterM)),
		FanSpeedPercent:          parseNvidiaOptionalFloat(trim(parsersParameterN)),
		PowerDrawW:               parseNvidiaOptionalFloat(trim(parsersParameterA)),
		PowerLimitW:              parseNvidiaOptionalFloat(trim(parsersParameterC)),
		SMClockMHz:               parseNvidiaOptionalFloat(trim(parsersParameterD)),
		MemoryClockMHz:           parseNvidiaOptionalFloat(trim(parsersParameterE)),
		Source:                   "nvidia-smi",
	}, warnings
}

func parseNvidiaUintMB(input string) (uint64, error) {
	if input == "" || strings.EqualFold(input, "N/A") {
		return 0, nil
	}
	return strconv.ParseUint(input, 10, 64)
}

func parseNvidiaFloat(input string) float64 {
	if input == "" || strings.EqualFold(input, "N/A") {
		return 0
	}
	value, err := strconv.ParseFloat(input, 64)
	if err != nil {
		return 0
	}
	return value
}

func parseNvidiaOptionalFloat(input string) *float64 {
	if input == "" || strings.EqualFold(input, "N/A") {
		return nil
	}
	value, err := strconv.ParseFloat(input, 64)
	if err != nil {
		return nil
	}
	return &value
}
