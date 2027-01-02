package strategy

import (
	"context"
	"time"
)

type HardwareFactStatus string

const (
	HardwareFactObserved    HardwareFactStatus = "observed"
	HardwareFactUnsupported HardwareFactStatus = "unsupported"
	HardwareFactUnknown     HardwareFactStatus = "unknown"
)

// HardwareFact keeps each hardware assertion attached to its exact read-only
// source. Unsupported means the source explicitly said the feature/service is
// unavailable; an unrecognized or failed read remains unknown.
type HardwareFact struct {
	Status         HardwareFactStatus `json:"status"`
	Value          string             `json:"value,omitempty"`
	EvidenceSource string             `json:"evidence_source"`
	Reason         string             `json:"reason,omitempty"`
}

type TVHardwareInput struct {
	ID             string             `json:"id"`
	Name           string             `json:"name,omitempty"`
	Port           *int               `json:"port,omitempty"`
	State          HardwareFact       `json:"state"`
	Status         HardwareFactStatus `json:"status"`
	EvidenceSource string             `json:"evidence_source"`
}

// TVHardwareInspection is a read-only snapshot. It deliberately separates
// Android API/service presence from actual source switching or pixel capture.
type TVHardwareInspection struct {
	ObservedAt       time.Time         `json:"observed_at"`
	FriendlyName     HardwareFact      `json:"friendly_name"`
	Brand            HardwareFact      `json:"brand"`
	Model            HardwareFact      `json:"model"`
	Device           HardwareFact      `json:"device"`
	AndroidRelease   HardwareFact      `json:"android_release"`
	Firmware         HardwareFact      `json:"firmware"`
	Inputs           []TVHardwareInput `json:"inputs"`
	InputEnumeration HardwareFact      `json:"input_enumeration"`
	CurrentInput     HardwareFact      `json:"current_input"`
	ActiveSource     HardwareFact      `json:"active_source"`
	CEC              HardwareFact      `json:"cec"`
	VendorServices   HardwareFact      `json:"vendor_services"`
	CapturePaths     []HardwareFact    `json:"capture_paths"`
}

// TVHardwareInspector exposes bounded non-mutating Android-TV inventory.
// It does not switch inputs, capture frames, or imply hardware support from
// the reported manufacturer/model.
type TVHardwareInspector interface {
	InspectTVHardware(context.Context) (TVHardwareInspection, error)
}

// TVInputSelector selects one exact input identity returned by
// TVHardwareInspector. Implementations must not reinterpret a port number or
// input label supplied by a caller as an adapter command.
type TVInputSelector interface {
	SelectTVInput(context.Context, string) error
}
