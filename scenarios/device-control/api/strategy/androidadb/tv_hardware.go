package androidadb

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const maxTVHardwareProbeBytes = 256 << 10

var (
	tvInputIDPattern       = regexp.MustCompile(`(?i)\b(mId|inputId|input_id|id)\s*[:=]\s*["']?([^\s,"'}]+)`)
	tvInputNamePattern     = regexp.MustCompile(`(?i)\b(mLabel|label|name)\s*[:=]\s*["']?([^,\r\n}]+)`)
	tvInputStatePattern    = regexp.MustCompile(`(?i)\b(mState|state|connectionState)\s*[:=]\s*(connected|disconnected|active|inactive|unknown)\b`)
	tvHDMIPortPattern      = regexp.MustCompile(`(?i)HDMI\D*([1-9][0-9]*)`)
	tvCurrentInputPattern  = regexp.MustCompile(`(?im)^\s*(mCurrentInputId|currentInputId|current input)\s*[:=]\s*(.+?)\s*$`)
	tvActiveSourcePattern  = regexp.MustCompile(`(?im)^\s*(active source|mActiveSource)\s*[:=]\s*(.+?)\s*$`)
	tvCECValuePattern      = regexp.MustCompile(`(?im)^\s*(mCecEnabled|cecEnabled|isCecEnabled|CEC enabled|mCecAvailable|cecSupported|hdmiCecSupported)\s*[:=]\s*(true|false|1|0|enabled|disabled|supported|unsupported|available|unavailable)\b`)
	tvUnsupportedPattern   = regexp.MustCompile(`(?i)(can't find service|cannot find service|no service)\s*:?\s*(hdmi_control|tv_input)\b`)
	tvVendorServicePattern = regexp.MustCompile(`(?i)(hdmi|cec|hisense|hisilicon|mediatek|mtk|tvinput|tv_input|tvservice|tvsystem)`)
)

// InspectTVHardware reads fixed Android properties and service inventories.
// It never actuates inputs and never captures display pixels.
func (a *Adapter) InspectTVHardware(ctx context.Context) (strategy.TVHardwareInspection, error) {
	report := strategy.TVHardwareInspection{Inputs: []strategy.TVHardwareInput{}}
	read := func(args ...string) (string, bool) {
		var output []byte
		var err error
		commandArgs := a.args(args...)
		if bounded, ok := a.runner.(boundedRunner); ok {
			output, err = bounded.RunBounded(ctx, "adb", maxTVHardwareProbeBytes, commandArgs...)
		} else {
			output, err = a.runner.Run(ctx, "adb", commandArgs...)
		}
		if err != nil || len(output) == 0 || len(output) > maxTVHardwareProbeBytes {
			return "", false
		}
		return strings.TrimSpace(string(output)), true
	}
	property := func(key string) strategy.HardwareFact {
		source := "adb shell getprop " + key
		value, ok := read("shell", "getprop", key)
		if !ok {
			return strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: source, Reason: "read-only property probe failed or exceeded its response bound"}
		}
		if value == "" || value == "[unknown]" {
			return strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: source, Reason: "property was empty; hardware identity is not established"}
		}
		return strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: value, EvidenceSource: source}
	}

	report.Brand = property("ro.product.brand")
	report.Model = property("ro.product.model")
	report.Device = property("ro.product.device")
	report.AndroidRelease = property("ro.build.version.release")
	firmwareID := property("ro.build.display.id")
	firmwareIncremental := property("ro.build.version.incremental")
	report.Firmware = combineFirmwareFacts(firmwareID, firmwareIncremental)

	inputSource := "adb shell dumpsys tv_input"
	inputDump, inputOK := read("shell", "dumpsys", "tv_input")
	if !inputOK {
		report.InputEnumeration = strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: inputSource, Reason: "TV input service read failed or exceeded its response bound"}
	} else if tvServiceUnavailable(inputDump, "tv_input") {
		report.InputEnumeration = strategy.HardwareFact{Status: strategy.HardwareFactUnsupported, EvidenceSource: inputSource, Reason: "Android reports that the tv_input service is unavailable"}
	} else {
		report.Inputs = ParseTVHardwareInputs(inputDump, inputSource)
		uniqueCount, ambiguousCount := 0, 0
		for _, input := range report.Inputs {
			if input.Status == strategy.HardwareFactObserved {
				uniqueCount++
			} else {
				ambiguousCount++
			}
		}
		if uniqueCount == 0 {
			report.InputEnumeration = strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: inputSource, Reason: "service responded but exposed no unique recognized input identity; names are not inferred"}
		} else {
			value := fmt.Sprintf("%d unique input(s)", uniqueCount)
			if ambiguousCount > 0 {
				value += fmt.Sprintf("; %d ambiguous input identity/identities", ambiguousCount)
			}
			report.InputEnumeration = strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: value, EvidenceSource: inputSource}
		}
	}

	hdmiSource := "adb shell dumpsys hdmi_control"
	hdmiDump, hdmiOK := read("shell", "dumpsys", "hdmi_control")
	if !hdmiOK {
		report.CEC = strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: hdmiSource, Reason: "HDMI control service read failed or exceeded its response bound"}
		report.CurrentInput = strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: hdmiSource, Reason: "current input read failed or exceeded its response bound"}
		report.ActiveSource = strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: hdmiSource, Reason: "active source read failed or exceeded its response bound"}
	} else {
		report.CEC = ParseCECSignal(hdmiDump, hdmiSource)
		report.CurrentInput = ParseCurrentTVInput(hdmiDump, hdmiSource)
		report.ActiveSource = ParseActiveTVSource(hdmiDump, hdmiSource)
		if report.CEC.Status == strategy.HardwareFactUnknown && tvServiceUnavailable(hdmiDump, "hdmi_control") {
			report.CEC = strategy.HardwareFact{Status: strategy.HardwareFactUnsupported, EvidenceSource: hdmiSource, Reason: "Android reports that the HDMI control service is unavailable"}
		}
	}
	if report.CurrentInput.Status == strategy.HardwareFactUnknown && inputOK {
		if fromTVInput := ParseCurrentTVInput(inputDump, inputSource); fromTVInput.Status == strategy.HardwareFactObserved {
			report.CurrentInput = fromTVInput
		}
	}

	serviceSource := "adb shell service list"
	serviceDump, serviceOK := read("shell", "service", "list")
	if !serviceOK {
		report.VendorServices = strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: serviceSource, Reason: "binder service inventory failed or exceeded its response bound"}
	} else {
		services := parseTVVendorServices(serviceDump)
		if len(services) > 0 {
			report.VendorServices = strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: strings.Join(services, ", "), EvidenceSource: serviceSource}
		} else {
			report.VendorServices = strategy.HardwareFact{Status: strategy.HardwareFactUnsupported, EvidenceSource: serviceSource, Reason: "no HDMI/CEC/TV/vendor-named binder service was exposed; this does not rule out non-binder vendor interfaces"}
		}
	}

	report.CapturePaths = []strategy.HardwareFact{
		{Status: strategy.HardwareFactUnknown, Value: "Android display pixels", EvidenceSource: "not probed by this inventory", Reason: "pixel access and fidelity require a separate capture operation; no frame was captured"},
		{Status: strategy.HardwareFactUnknown, Value: "external HDMI source pixels", EvidenceSource: "not established by read-only properties or service dumps", Reason: "HDMI routing, HDCP/protection, and external-source visibility remain untested"},
	}
	report.ObservedAt = time.Now().UTC()
	return report, nil
}

func combineFirmwareFacts(displayID, incremental strategy.HardwareFact) strategy.HardwareFact {
	values := make([]string, 0, 2)
	if displayID.Status == strategy.HardwareFactObserved {
		values = append(values, "display_id="+displayID.Value)
	}
	if incremental.Status == strategy.HardwareFactObserved {
		values = append(values, "incremental="+incremental.Value)
	}
	if len(values) == 0 {
		return strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: displayID.EvidenceSource + "; " + incremental.EvidenceSource, Reason: "neither firmware property returned a value"}
	}
	return strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: strings.Join(values, "; "), EvidenceSource: displayID.EvidenceSource + "; " + incremental.EvidenceSource}
}

// ParseTVHardwareInputs extracts only explicit input IDs and labels. Repeated
// exact IDs remain present as an unknown, ineligible input instead of being
// resolved by dump order.
func ParseTVHardwareInputs(dump, source string) []strategy.TVHardwareInput {
	type entry struct{ id, name, state string }
	entries := []entry{}
	var current entry
	flush := func() {
		if current.id != "" || current.name != "" {
			entries = append(entries, current)
		}
		current = entry{}
	}
	for _, line := range strings.Split(dump, "\n") {
		if match := tvInputIDPattern.FindStringSubmatch(line); len(match) == 3 {
			if current.id != "" || current.name != "" {
				flush()
			}
			current.id = strings.TrimSpace(match[2])
		}
		if match := tvInputNamePattern.FindStringSubmatch(line); len(match) == 3 {
			name := strings.Trim(strings.TrimSpace(match[2]), "\"'")
			if name != "" {
				current.name = name
			}
		}
		if match := tvInputStatePattern.FindStringSubmatch(line); len(match) == 3 {
			current.state = strings.ToLower(match[2])
		}
	}
	flush()
	indexes := map[string]int{}
	result := make([]strategy.TVHardwareInput, 0, len(entries))
	for _, item := range entries {
		id := strings.TrimSpace(item.id)
		name := strings.TrimSpace(item.name)
		if id == "" && name == "" {
			continue
		}
		key := id
		if key == "" {
			key = name
		}
		if prior, duplicate := indexes[key]; duplicate {
			// Multiple raw records with the same exact input ID can disagree
			// about state or name. Preserve the ID for diagnosis, but make it
			// ineligible for the lease-bound selector instead of choosing one
			// record by output order.
			ambiguous := &result[prior]
			ambiguous.Status = strategy.HardwareFactUnknown
			ambiguous.Port = nil
			ambiguous.State = strategy.HardwareFact{
				Status:         strategy.HardwareFactUnknown,
				EvidenceSource: source,
				Reason:         "tv_input dump contains duplicate exact input IDs; connection state is ambiguous",
			}
			continue
		}
		indexes[key] = len(result)
		if name == "" {
			name = id
		}
		state := strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: source, Reason: "input dump did not expose an explicit connection or active state"}
		if item.state != "" {
			state = strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: item.state, EvidenceSource: source}
		}
		input := strategy.TVHardwareInput{ID: key, Name: name, State: state, Status: strategy.HardwareFactObserved, EvidenceSource: source}
		if match := tvHDMIPortPattern.FindStringSubmatch(id + " " + name); len(match) == 2 {
			port := 0
			for _, r := range match[1] {
				port = port*10 + int(r-'0')
			}
			input.Port = &port
		}
		result = append(result, input)
	}
	return result
}

func ParseCurrentTVInput(dump, source string) strategy.HardwareFact {
	if match := tvCurrentInputPattern.FindStringSubmatch(dump); len(match) == 3 {
		value := strings.Trim(strings.TrimSpace(match[2]), "\"'")
		if value != "" && !strings.EqualFold(value, "none") && !strings.EqualFold(value, "null") {
			return strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: value, EvidenceSource: source}
		}
	}
	return strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: source, Reason: "no explicit active-input/source field was recognized"}
}

func ParseActiveTVSource(dump, source string) strategy.HardwareFact {
	if match := tvActiveSourcePattern.FindStringSubmatch(dump); len(match) == 3 {
		value := strings.Trim(strings.TrimSpace(match[2]), "\"'")
		if value != "" && !strings.EqualFold(value, "none") && !strings.EqualFold(value, "null") {
			return strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: value, EvidenceSource: source}
		}
	}
	return strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: source, Reason: "HDMI service exposed no explicit active source field"}
}

func ParseCECSignal(dump, source string) strategy.HardwareFact {
	if tvServiceUnavailable(dump, "hdmi_control") {
		return strategy.HardwareFact{Status: strategy.HardwareFactUnsupported, EvidenceSource: source, Reason: "Android explicitly reports HDMI control service unavailable"}
	}
	if match := tvCECValuePattern.FindStringSubmatch(dump); len(match) == 3 {
		value := strings.ToLower(match[2])
		switch value {
		case "true", "1", "enabled", "supported", "available":
			return strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: value, EvidenceSource: source}
		case "false", "0", "disabled", "unsupported", "unavailable":
			return strategy.HardwareFact{Status: strategy.HardwareFactObserved, Value: value, EvidenceSource: source, Reason: "explicit state observed; not a capability inference from model"}
		}
	}
	return strategy.HardwareFact{Status: strategy.HardwareFactUnknown, EvidenceSource: source, Reason: "service dump contains no recognized explicit CEC support or enablement field"}
}

func tvServiceUnavailable(dump, service string) bool {
	match := tvUnsupportedPattern.FindStringSubmatch(dump)
	return len(match) == 3 && strings.EqualFold(match[2], service)
}

func parseTVVendorServices(dump string) []string {
	seen := map[string]bool{}
	services := []string{}
	for _, line := range strings.Split(dump, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && tvVendorServicePattern.MatchString(line) && !seen[line] {
			seen[line] = true
			services = append(services, line)
		}
	}
	return services
}
