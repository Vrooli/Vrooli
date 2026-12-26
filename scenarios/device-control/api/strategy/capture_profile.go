package strategy

import (
	"fmt"
	"time"
)

// Capture modes. Framed emits raw RGB frames from Android screenrecord for
// older routes; H.264 is the normal hardware-encoded path.
const (
	CaptureModeFramed = "framed"
	CaptureModeH264   = "h264"
)

// CaptureProfile is one declared live-capture configuration. The adaptive
// planner selects from this closed table and steps down on measured failure,
// low frame rate or backpressure instead of hardcoding a single stream shape.
type CaptureProfile struct {
	ID                string `json:"id"`
	Mode              string `json:"mode"`
	MaxSide           int    `json:"max_side"`
	Bitrate           int    `json:"bitrate,omitempty"`
	MaxBytesPerSecond int    `json:"max_bytes_per_second,omitempty"`
	JPEGQuality       int    `json:"jpeg_quality,omitempty"`
	Description       string `json:"description,omitempty"`
}

// CaptureProfileRequest is the bounded input to the pure capture planner.
// Measurements come from prior streams for the same device identity.
type CaptureProfileRequest struct {
	Transport              string
	TV                     bool
	Guest                  bool
	LowSDK                 bool
	LastProfile            string
	RecentFailures         int
	ObservedFPS            float64
	ObservedBytesPerSecond int64
	ObservedDropped        int
}

// CaptureProfileMeasurement is the most recent observed live-capture result
// for one device identity. It makes the adaptive planner's memory queryable
// instead of leaving the choice and its evidence inside a live viewer.
type CaptureProfileMeasurement struct {
	Profile                string     `json:"profile"`
	ObservedFPS            float64    `json:"observed_fps,omitempty"`
	ObservedBytesPerSecond int64      `json:"observed_bytes_per_second,omitempty"`
	ObservedDropped        int        `json:"observed_dropped,omitempty"`
	RecentFailures         int        `json:"recent_failures,omitempty"`
	MeasuredAt             *time.Time `json:"measured_at,omitempty"`
}

// CaptureProfileReporter exposes the last measured capture profile for this
// device, when one exists. It is optional: transports without live capture do
// not implement it, and callers simply render no diagnostic.
type CaptureProfileReporter interface {
	CaptureProfileStatus() (CaptureProfileMeasurement, bool)
}

// CaptureProfilePlan is the selected profile, ordered fallbacks, and the
// observable reason for choosing it.
type CaptureProfilePlan struct {
	Selected  CaptureProfile   `json:"selected"`
	Fallbacks []CaptureProfile `json:"fallbacks,omitempty"`
	Reason    string           `json:"reason,omitempty"`
	Degraded  bool             `json:"degraded,omitempty"`
}

var captureProfiles = [...]CaptureProfile{
	{ID: "h264-1080", Mode: CaptureModeH264, MaxSide: 1080, Bitrate: 3000000, Description: "Full-width H.264 preview for a local or wired route."},
	{ID: "h264-720", Mode: CaptureModeH264, MaxSide: 720, Bitrate: 2000000, Description: "Reduced H.264 preview for wireless routes or after H.264 fallback."},
	{ID: "framed-720", Mode: CaptureModeFramed, MaxSide: 720, MaxBytesPerSecond: 8 << 20, JPEGQuality: 75, Description: "Framed RGB preview for local older-SDK routes and guests."},
	{ID: "framed-640", Mode: CaptureModeFramed, MaxSide: 640, MaxBytesPerSecond: 4 << 20, JPEGQuality: 75, Description: "Framed RGB preview for wireless routes."},
	{ID: "framed-480", Mode: CaptureModeFramed, MaxSide: 480, MaxBytesPerSecond: 4 << 20, JPEGQuality: 75, Description: "Low-bandwidth framed RGB preview for wireless TVs."},
}

// CaptureProfiles returns every declared capture profile in stable order.
func CaptureProfiles() []CaptureProfile { return append([]CaptureProfile(nil), captureProfiles[:]...) }

// CaptureProfileByID looks up one declared profile.
func CaptureProfileByID(id string) (CaptureProfile, bool) {
	for _, profile := range captureProfiles {
		if profile.ID == id {
			return profile, true
		}
	}
	return CaptureProfile{}, false
}

func captureFallbackOrder(profile CaptureProfile, req CaptureProfileRequest) []CaptureProfile {
	order := []string{}
	switch profile.ID {
	case "h264-1080":
		order = []string{"h264-720", "framed-720", "framed-640", "framed-480"}
	case "h264-720":
		if req.Guest {
			order = []string{"framed-720", "framed-640", "framed-480"}
		} else {
			order = []string{"framed-640", "framed-480"}
		}
	case "framed-720":
		order = []string{"framed-640", "framed-480"}
		if !req.Guest && !req.LowSDK {
			order = append(order, "h264-720")
		}
	case "framed-640":
		order = []string{"framed-480"}
		if !req.LowSDK {
			order = append(order, "h264-720")
		}
	case "framed-480":
		if !req.LowSDK {
			order = append(order, "framed-640")
		}
		order = append(order, "h264-720")
	}
	out := make([]CaptureProfile, 0, len(order))
	for _, id := range order {
		if candidate, ok := CaptureProfileByID(id); ok && candidate.ID != profile.ID {
			out = append(out, candidate)
		}
	}
	return out
}

func defaultCaptureProfile(req CaptureProfileRequest) CaptureProfile {
	wireless := req.Transport == "wireless"
	switch {
	case req.Guest:
		profile, _ := CaptureProfileByID("framed-720")
		return profile
	case req.LowSDK && wireless && req.TV:
		profile, _ := CaptureProfileByID("framed-480")
		return profile
	case req.LowSDK && wireless:
		profile, _ := CaptureProfileByID("framed-640")
		return profile
	case req.LowSDK:
		profile, _ := CaptureProfileByID("framed-720")
		return profile
	case wireless:
		profile, _ := CaptureProfileByID("h264-720")
		return profile
	default:
		profile, _ := CaptureProfileByID("h264-1080")
		return profile
	}
}

// PlanCaptureProfile chooses the next live-capture profile from declared
// defaults and prior measurements. A remembered profile is retained while it
// is healthy; failures, dropped pictures, very low FPS or byte-rate
// backpressure step down to the next fallback and mark the plan degraded.
func PlanCaptureProfile(req CaptureProfileRequest) CaptureProfilePlan {
	base := defaultCaptureProfile(req)
	selected := base
	reason := "default profile for " + captureRouteLabel(req)
	degraded := false

	if current, ok := CaptureProfileByID(req.LastProfile); ok {
		// A remembered profile is kept only while healthy; the route default
		// still governs a first run, and a proven fallback such as H.264 on an
		// older route remains usable instead of oscillating every stream.
		selected = current
		reason = "remembered healthy profile for " + captureRouteLabel(req)
	}

	if selected.ID != "" {
		stalled := req.RecentFailures > 0 || req.ObservedDropped > 0 ||
			(req.ObservedFPS > 0 && req.ObservedFPS < 5) ||
			(selected.MaxBytesPerSecond > 0 && req.ObservedBytesPerSecond > int64(selected.MaxBytesPerSecond))
		if stalled {
			fallbacks := captureFallbackOrder(selected, req)
			if len(fallbacks) > 0 {
				selected = fallbacks[0]
				reason = fmt.Sprintf("stepped down from %s after measured pressure", req.LastProfile)
				degraded = true
			}
		}
	}
	if selected.ID == "" {
		selected = base
	}
	return CaptureProfilePlan{Selected: selected, Fallbacks: captureFallbackOrder(selected, req), Reason: reason, Degraded: degraded}
}

func captureRouteLabel(req CaptureProfileRequest) string {
	if req.Guest {
		return "isolated guest"
	}
	if req.Transport == "wireless" {
		if req.TV {
			return "wireless TV"
		}
		return "wireless route"
	}
	if req.LowSDK {
		return "older Android route"
	}
	if req.Transport == "" {
		return "default route"
	}
	return req.Transport + " route"
}
