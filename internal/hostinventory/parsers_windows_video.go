package hostinventory

import (
	"fmt"
	"math"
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
	totalMB, totalStatus, totalErr := parseNvidiaUintMBState(trim(parsersParameterK))
	usedMB, usedStatus, usedErr := parseNvidiaUintMBState(trim(parsersParameterL))
	if totalErr != nil {
		warnings = append(warnings, fmt.Sprintf("invalid nvidia gpu memory total: %v", totalErr))
	}
	if usedErr != nil {
		warnings = append(warnings, fmt.Sprintf("invalid nvidia gpu memory used: %v", usedErr))
	}
	util, utilStatus, utilErr := parseNvidiaPercentState(trim(parsersParameterI))
	memUtil, memUtilStatus, memUtilErr := parseNvidiaPercentState(trim(parsersParameterJ))
	if utilErr != nil {
		warnings = append(warnings, fmt.Sprintf("invalid nvidia gpu utilization: %v", utilErr))
	}
	if memUtilErr != nil {
		warnings = append(warnings, fmt.Sprintf("invalid nvidia gpu memory utilization: %v", memUtilErr))
	}
	temperature, temperatureStatus, temperatureErr := parseNvidiaOptionalFloatState(trim(parsersParameterM), -273.15, 250)
	fan, fanStatus, fanErr := parseNvidiaOptionalFloatState(trim(parsersParameterN), 0, 100)
	power, powerStatus, powerErr := parseNvidiaOptionalFloatState(trim(parsersParameterA), 0, 100000)
	powerLimit, powerLimitStatus, powerLimitErr := parseNvidiaOptionalFloatState(trim(parsersParameterC), 0, 100000)
	smClock, smClockStatus, smClockErr := parseNvidiaOptionalFloatState(trim(parsersParameterD), 0, 100000)
	memoryClock, memoryClockStatus, memoryClockErr := parseNvidiaOptionalFloatState(trim(parsersParameterE), 0, 100000)
	for _, field := range []struct {
		name string
		err  error
	}{{"temperature", temperatureErr}, {"fan speed", fanErr}, {"power draw", powerErr}, {"power limit", powerLimitErr}, {"SM clock", smClockErr}, {"memory clock", memoryClockErr}} {
		if field.err != nil {
			warnings = append(warnings, fmt.Sprintf("invalid nvidia gpu %s: %v", field.name, field.err))
		}
	}

	return &GPU{
		Index:                    index,
		Name:                     trim(1),
		UUID:                     trim(parsersParameterG),
		DriverVersion:            trim(parsersParameterH),
		UtilizationPercent:       util,
		MemoryUtilizationPercent: memUtil,
		UtilizationStatus:        utilStatus, MemoryUtilizationStatus: memUtilStatus,
		VRAMTotalStatus: totalStatus, VRAMUsedStatus: usedStatus,
		TemperatureStatus: temperatureStatus, FanSpeedStatus: fanStatus,
		PowerDrawStatus: powerStatus, PowerLimitStatus: powerLimitStatus,
		SMClockStatus: smClockStatus, MemoryClockStatus: memoryClockStatus,
		VRAMBytes:     totalMB * 1024 * parsersParameterB,
		VRAMUsedBytes: usedMB * 1024 * parsersParameterB,
		TemperatureC:  temperature, FanSpeedPercent: fan, PowerDrawW: power,
		PowerLimitW: powerLimit, SMClockMHz: smClock, MemoryClockMHz: memoryClock,
		Source: "nvidia-smi",
	}, warnings
}

func parseNvidiaUintMB(input string) (uint64, error) {
	if input == "" || strings.EqualFold(input, "N/A") {
		return 0, nil
	}
	return strconv.ParseUint(input, 10, 64)
}

func parseNvidiaUintMBState(input string) (uint64, string, error) {
	if input == "" || strings.EqualFold(input, "N/A") {
		return 0, "unsupported", nil
	}
	value, err := strconv.ParseUint(input, 10, 64)
	if err != nil {
		return 0, "failed", err
	}
	return value, "measured", nil
}

func parseNvidiaPercentState(input string) (float64, string, error) {
	value, status, err := parseNvidiaOptionalFloatState(input, 0, 100)
	if status != "measured" {
		return 0, status, err
	}
	return *value, status, nil
}

func parseNvidiaOptionalFloatState(input string, min, max float64) (*float64, string, error) {
	if input == "" || strings.EqualFold(input, "N/A") {
		return nil, "unsupported", nil
	}
	value, err := strconv.ParseFloat(input, 64)
	if err != nil {
		return nil, "failed", err
	}
	if math.IsNaN(value) || math.IsInf(value, 0) || value < min || value > max {
		return nil, "failed", fmt.Errorf("value %q outside valid range [%g,%g]", input, min, max)
	}
	return &value, "measured", nil
}
