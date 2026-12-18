package desktopcompanion

import (
	"context"
	"testing"
	"time"

	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
)

type readinessBackend struct{}

func (readinessBackend) Probe(context.Context, string) (Probe, error) {
	return Probe{ActiveUser: "alice", SessionType: "Aqua", DisplayID: "main", CaptureAllowed: true, InputAllowed: true, ClipboardAllowed: true, GeometryRevision: "geometry-1", VP8EncoderAvailable: true}, nil
}
func (readinessBackend) Apply(context.Context, *desktopv1.InputRequest) error { return nil }
func (readinessBackend) ReadClipboard(context.Context) (string, error)        { return "", nil }
func (readinessBackend) WriteClipboard(context.Context, string) error         { return nil }
func (readinessBackend) CaptureVP8(context.Context, desktopwebrtc.CaptureTarget) ([]byte, time.Duration, error) {
	return []byte{0x10, 0x00, 0x00}, 33 * time.Millisecond, nil
}
func (readinessBackend) CaptureJPEG(context.Context, desktopwebrtc.CaptureTarget) ([]byte, error) {
	return []byte("jpeg-fixture"), nil
}
func (readinessBackend) ReleaseHeld(context.Context) error { return nil }
func (readinessBackend) Close(context.Context) error       { return nil }

func TestClassifyFailsClosedAtEachMacOSBoundary(t *testing.T) {
	tests := []struct {
		name  string
		probe Probe
		want  desktopv1.ReadinessState
	}{
		{"no session", Probe{}, desktopv1.ReadinessState_READINESS_STATE_NO_SESSION},
		{"optional clipboard absent", Probe{ActiveUser: "fixture", SessionType: "Aqua", DisplayID: "main", CaptureAllowed: true, InputAllowed: true, VP8EncoderAvailable: true}, desktopv1.ReadinessState_READINESS_STATE_READY},
		{"console user without Aqua session", Probe{ActiveUser: "alice", SessionType: "LoginWindow"}, desktopv1.ReadinessState_READINESS_STATE_NO_SESSION},
		{"permission", Probe{ActiveUser: "alice", SessionType: "Aqua", PermissionCode: "screen_recording_required"}, desktopv1.ReadinessState_READINESS_STATE_PERMISSION_REQUIRED},
		{"display not selected", Probe{ActiveUser: "alice", SessionType: "Aqua", PermissionCode: "display_not_selected"}, desktopv1.ReadinessState_READINESS_STATE_NO_DISPLAY},
		{"clipboard unavailable", Probe{ActiveUser: "alice", SessionType: "Aqua", PermissionCode: "clipboard_unavailable"}, desktopv1.ReadinessState_READINESS_STATE_FAILED},
		{"no display", Probe{ActiveUser: "alice", SessionType: "Aqua"}, desktopv1.ReadinessState_READINESS_STATE_NO_DISPLAY},
		{"clipboard unavailable", Probe{ActiveUser: "alice", SessionType: "Aqua", DisplayID: "display-1", CaptureAllowed: true, InputAllowed: true}, desktopv1.ReadinessState_READINESS_STATE_FAILED},
		{"VP8 encoder unavailable", Probe{ActiveUser: "alice", SessionType: "Aqua", DisplayID: "display-1", CaptureAllowed: true, InputAllowed: true, ClipboardAllowed: true, PermissionCode: "vp8_encoder_unavailable"}, desktopv1.ReadinessState_READINESS_STATE_FAILED},
		{"ready", Probe{ActiveUser: "alice", SessionType: "Aqua", DisplayID: "display-1", CaptureAllowed: true, InputAllowed: true, ClipboardAllowed: true, VP8EncoderAvailable: true}, desktopv1.ReadinessState_READINESS_STATE_READY},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, _, _ := classify(tt.probe)
			if state != tt.want {
				t.Fatalf("state=%v want=%v", state, tt.want)
			}
		})
	}
}

func TestClassifyUsesActionableRecoveryForTypedMacOSBoundaries(t *testing.T) {
	state, reason, recovery := classify(Probe{ActiveUser: "alice", SessionType: "Aqua", PermissionCode: "display_not_selected"})
	if state != desktopv1.ReadinessState_READINESS_STATE_NO_DISPLAY || reason != "display_not_selected" || recovery != "select_one_available_display" {
		t.Fatalf("display selection = state %v reason %q recovery %q", state, reason, recovery)
	}
	state, reason, recovery = classify(Probe{ActiveUser: "alice", SessionType: "Aqua", PermissionCode: "clipboard_unavailable"})
	if state != desktopv1.ReadinessState_READINESS_STATE_FAILED || reason != "clipboard_unavailable" || recovery != "inspect_companion_health" {
		t.Fatalf("clipboard = state %v reason %q recovery %q", state, reason, recovery)
	}
	state, reason, recovery = classify(Probe{ActiveUser: "alice", SessionType: "Aqua", PermissionCode: "vp8_encoder_unavailable"})
	if state != desktopv1.ReadinessState_READINESS_STATE_FAILED || reason != "vp8_encoder_unavailable" || recovery != "install_ffmpeg_with_libvpx" {
		t.Fatalf("encoder = state %v reason %q recovery %q", state, reason, recovery)
	}
}

func TestReadinessPublishesCompanionVersion(t *testing.T) {
	now := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	provider := HostProvider{Backend: readinessBackend{}, CompanionVersion: "0.1.0-darwin", Now: func() time.Time { return now }}
	readiness, err := provider.Readiness(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	if readiness.GetCompanionVersion() != "0.1.0-darwin" || !readiness.GetObservedAt().AsTime().Equal(now) {
		t.Fatalf("readiness = %+v", readiness)
	}
}

func TestProviderExposesNativeVP8Capture(t *testing.T) {
	provider := HostProvider{Backend: readinessBackend{}}
	payload, duration, err := provider.CaptureVP8(context.Background(), desktopwebrtc.CaptureTarget{DisplayID: "main", GeometryRevision: "geometry-1"})
	if err != nil || len(payload) == 0 || duration <= 0 {
		t.Fatalf("payload=%v duration=%v err=%v", payload, duration, err)
	}
}

func TestProviderExposesNativeLifecycle(t *testing.T) {
	provider := HostProvider{Backend: readinessBackend{}}
	if err := provider.ReleaseHeld(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := provider.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestCompanionHonorsConfiguredMonitorAndAdvertisesAuthorizedJPEG(t *testing.T) {
	p := HostProvider{Backend: readinessBackend{}, DisplayID: "main"}
	ready, err := p.Readiness(t.Context(), "")
	if err != nil || !ready.GetHttpsFramesAllowed() || ready.GetSelectedDisplayId() != "main" {
		t.Fatalf("ready=%v err=%v", ready, err)
	}
	p.DisplayID = "old-display"
	ready, err = p.Readiness(t.Context(), "main")
	if err != nil || ready.GetState() != desktopv1.ReadinessState_READINESS_STATE_NO_DISPLAY || ready.GetHttpsFramesAllowed() {
		t.Fatalf("stale display=%v err=%v", ready, err)
	}
}

func TestClassifySeparatesMissingNativeSupportFromAuthorization(t *testing.T) {
	for _, tc := range []struct {
		probe            Probe
		want             desktopv1.ReadinessState
		reason, recovery string
	}{
		{Probe{PermissionCode: "native_build_required"}, desktopv1.ReadinessState_READINESS_STATE_FAILED, "native_build_required", "rebuild_with_the_mac_sdk_and_cgo"},
		{Probe{PermissionCode: "screen_locked"}, desktopv1.ReadinessState_READINESS_STATE_LOCKED, "screen_locked", "unlock_the_approved_mac_desktop"},
		{Probe{PermissionCode: "no_display"}, desktopv1.ReadinessState_READINESS_STATE_NO_DISPLAY, "no_display", "attach_or_wake_the_main_display"},
		{Probe{PermissionCode: "display_size_unsupported"}, desktopv1.ReadinessState_READINESS_STATE_NO_DISPLAY, "display_size_unsupported", "reduce_the_main_display_resolution"},
		{Probe{PermissionCode: "mac_console_inactive"}, desktopv1.ReadinessState_READINESS_STATE_NO_SESSION, "mac_console_inactive", "sign_in_to_the_paired_mac_account"},
		{Probe{PermissionCode: "mac_console_mismatch"}, desktopv1.ReadinessState_READINESS_STATE_NO_SESSION, "mac_console_mismatch", "switch_to_the_paired_mac_account"},
		{Probe{PermissionCode: "mac_console_unverified"}, desktopv1.ReadinessState_READINESS_STATE_NO_SESSION, "mac_console_unverified", "check_the_paired_mac_login"},
		{Probe{PermissionCode: "mac_session_unverified"}, desktopv1.ReadinessState_READINESS_STATE_NO_SESSION, "mac_session_unverified", "restart_the_companion_in_the_paired_mac_login"},
		{Probe{SessionType: "Aqua", ActiveUser: "fixture", PermissionCode: "screen_recording_required"}, desktopv1.ReadinessState_READINESS_STATE_PERMISSION_REQUIRED, "screen_recording_required", "allow_screen_recording_for_the_companion"},
		{Probe{SessionType: "Aqua", ActiveUser: "fixture", PermissionCode: "accessibility_required"}, desktopv1.ReadinessState_READINESS_STATE_PERMISSION_REQUIRED, "accessibility_required", "allow_accessibility_for_the_companion"},
		{Probe{SessionType: "Aqua", ActiveUser: "fixture", PermissionCode: "unexpected backend detail"}, desktopv1.ReadinessState_READINESS_STATE_FAILED, "native_capability_unavailable", "inspect_companion_health"},
	} {
		state, reason, recovery := classify(tc.probe)
		if state != tc.want || reason != tc.reason || recovery != tc.recovery {
			t.Fatalf("%q gave %v %q %q", tc.probe.PermissionCode, state, reason, recovery)
		}
	}
}

type windowsLogin struct {
	readinessBackend
	locked bool
}

func (w windowsLogin) Probe(context.Context, string) (Probe, error) {
	if w.locked {
		return Probe{SessionType: "Windows", PermissionCode: "screen_locked"}, nil
	}
	return Probe{SessionType: "Windows", ActiveUser: "test", DisplayID: "main", Width: 320, Height: 240, GeometryRevision: "fixture", CaptureAllowed: true, InputAllowed: true}, nil
}
func TestWindowsHTTPSDoesNotNeedAnExternalEncoder(t *testing.T) {
	p := HostProvider{Backend: windowsLogin{}, DisplayID: "main"}
	status, err := p.Readiness(t.Context(), "main")
	if err != nil || status.GetState() != desktopv1.ReadinessState_READINESS_STATE_READY || !status.GetHttpsFramesAllowed() || status.GetClipboardAllowed() || status.GetRecovery() != "install_ffmpeg_for_webrtc" {
		t.Fatalf("preview readiness %v %v", status, err)
	}
	p.Backend = windowsLogin{locked: true}
	status, err = p.Readiness(t.Context(), "main")
	if err != nil || status.GetState() != desktopv1.ReadinessState_READINESS_STATE_LOCKED || status.GetInputAllowed() || status.GetHttpsFramesAllowed() {
		t.Fatalf("locked %v %v", status, err)
	}
}
