package main

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"

	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
)

// Print the companion's own readiness, without opening a listener, acquiring a
// session or identifying the user. Do not serialize the whole RPC response.
type preflightReport struct {
	Platform string `json:"platform"`
	Version  string `json:"version"`
	State    string `json:"state"`
	Reason   string `json:"reason"`
	Recovery string `json:"recovery,omitempty"`
	Width    uint32 `json:"width,omitempty"`
	Height   uint32 `json:"height,omitempty"`
	Capture  bool   `json:"capture_allowed"`
	Input    bool   `json:"input_allowed"`
	HTTPS    bool   `json:"https_frames_allowed"`
}

func preflight(ctx context.Context, w io.Writer, platform string, p desktopwebrtc.Provider, display string) error {
	result := preflightReport{Platform: platform, Version: companionVersion, State: "failed"}
	if p == nil {
		switch platform {
		case "linux":
			result.Reason, result.Recovery = "binding_required", "select_the_exact_wayland_session_and_compositor"
		case "windows":
			result.Reason, result.Recovery = "windows_transport_unavailable", "use_the_isolated_ui_automation_fixture"
		default:
			result.Reason, result.Recovery = "unsupported_platform", "select_a_supported_companion"
		}
	} else {
		bounded, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		r, err := p.Readiness(bounded, display)
		if err != nil || r == nil {
			result.Reason, result.Recovery = "readiness_unavailable", "inspect_companion_health"
		} else {
			result.State = strings.ToLower(strings.TrimPrefix(r.State.String(), "READINESS_STATE_"))
			result.Reason, result.Recovery = r.ReasonCode, r.Recovery
			if r.State == desktopv1.ReadinessState_READINESS_STATE_READY {
				result.Capture, result.Input, result.HTTPS = r.CaptureAllowed, r.InputAllowed, r.HttpsFramesAllowed
				for _, d := range r.Displays {
					if d.GetSelected() && d.GetId() == r.SelectedDisplayId {
						result.Width, result.Height = d.GetWidth(), d.GetHeight()
						break
					}
				}
			}
		}
	}
	return json.NewEncoder(w).Encode(result)
}
