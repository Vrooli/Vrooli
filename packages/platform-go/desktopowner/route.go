// Package desktopowner defines the local companion route shared by Bridge and
// Device Control. It also names the owner-only RPCs carried by Bridge's
// scenario channel. WebRTC signaling has its own interactive grant channel.
package desktopowner

import "fmt"

const (
	Scenario         = "device-control"
	Service          = "vrooli.device_control.v1.desktop.DesktopSessionService"
	OptInEnvironment = "VROOLI_BRIDGE_DESKTOP_COMPANION"

	SessionAbsentMessage       = "desktop session is not open"
	SessionRevokedMessage      = "desktop session is revoked"
	StaleLeaseMessage          = "desktop lease epoch is stale"
	ViewerOnlyMessage          = "desktop session is viewer-only"
	NotReadyMessage            = "desktop is not ready"
	CleanupPendingMessage      = "desktop input cleanup is pending"
	PreviewProtectedMessage    = "desktop preview is hidden while a protected field has focus"
	PreviewFocusUnknownMessage = "desktop preview is waiting for reliable focus evidence"
	PreviewPausedMessage       = "desktop preview is paused by the controller"
	ManualPreviewPrivacyReason = "ready_manual_privacy"

	CloseSessionAbsentCode         = "desktop_session_absent"
	CloseSessionCleanupPendingCode = "desktop_cleanup_pending"
	ErrorCodeHeader                = "X-Desktop-Error-Code"
)

// CloseSessionErrorCode returns the stable semantic code for the two
// CloseSession outcomes that clients can safely handle. The Connect status
// and message remain part of the wire contract; callers use this code instead
// of maintaining their own message taxonomy.
func CloseSessionErrorCode(connectCode, message string) string {
	switch {
	case connectCode == "not_found" && message == SessionAbsentMessage:
		return CloseSessionAbsentCode
	case connectCode == "failed_precondition" && message == CleanupPendingMessage:
		return CloseSessionCleanupPendingCode
	default:
		return ""
	}
}

func SocketPath(uid int) string {
	return fmt.Sprintf("/run/user/%d/vrooli-desktop-companion.sock", uid)
}

func AllowsRPC(scenario, service, method, path, verb string) bool {
	if scenario != Scenario || service != Service || path != Service+"/"+method ||
		(verb != "" && verb != "POST") {
		return false
	}
	switch method {
	case "GetReadiness", "OpenSession", "AttachViewer", "TakeControl", "ReleaseControl",
		"Input", "Clipboard", "CloseSession", "ReadFrame", "SetPreviewPrivacy":
		return true
	default:
		return false
	}
}
