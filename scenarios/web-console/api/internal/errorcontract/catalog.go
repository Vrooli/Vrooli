package errorcontract

import (
	"net/http"

	"github.com/vrooli/api-core/apihttp"
)

const (
	CodeCapabilityInstallFailed = "capability_install_failed"
	CodeCapabilityActionFailed  = "capability_action_failed"
	CodeAgentUpdateActionFailed = "agent_update_action_failed"
)

// Definition bundles all fields needed to produce a structured error response.
// Handlers create these to separate error semantics from HTTP mechanics.
type Definition struct {
	Status   int
	Category string
	Message  string
	Recovery string
}

// Error codes → categories and recovery hints.
var catalog = map[string]Definition{
	"invalid_argument": {
		Status:   http.StatusBadRequest,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The request is invalid",
		Recovery: "Check the request and try again",
	},
	"method_not_allowed": {
		Status:   http.StatusMethodNotAllowed,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The request method is not supported for this endpoint",
		Recovery: "Use one of the methods supported by this endpoint",
	},
	"endpoint_not_found": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The requested endpoint was not found",
		Recovery: "Refresh the application and try the action again",
	},
	"resource_not_found": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The requested resource was not found",
		Recovery: "Refresh the resource list and try again",
	},
	"precondition_failed": {
		Status:   http.StatusPreconditionFailed,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The request cannot be completed in the current state",
		Recovery: "Refresh the current state and try again",
	},
	"precondition_required": {
		Status:   http.StatusPreconditionRequired,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The request is missing a required confirmation",
		Recovery: "Review the current state and provide the required confirmation",
	},
	"conflict": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The request conflicts with the current resource state",
		Recovery: "Refresh the resource state and try again",
	},
	"operation_not_supported": {
		Status:   http.StatusNotImplemented,
		Category: apihttp.FailureCategoryValidation,
		Message:  "This operation is not supported",
		Recovery: "Use an operation supported by this service version",
	},
	"invalid_body": {
		Status:   http.StatusBadRequest,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Request body is not valid JSON",
		Recovery: "Check the request body format and try again",
	},
	"request_too_large": {
		Status:   http.StatusRequestEntityTooLarge,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Request body exceeds the allowed size",
		Recovery: "Reduce the request size and try again",
	},
	"session_limit_reached": {
		Status:   http.StatusTooManyRequests,
		Category: apihttp.FailureCategoryResourceLimit,
		Message:  "Maximum number of concurrent sessions reached. Close an existing session and try again.",
		Recovery: "Close an unused terminal session, then retry",
	},
	"pty_spawn_failed": {
		Status:   http.StatusInternalServerError,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Failed to start terminal process. The configured shell may not be available.",
		Recovery: "Check the configured shell path or server logs",
	},
	"internal_error": {
		Status:   http.StatusInternalServerError,
		Category: apihttp.FailureCategoryInternal,
		Message:  "The operation failed",
		Recovery: "Share the request reference with server logs",
	},
	"session_not_found": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Session not found",
		Recovery: "The session may have ended. Open a new terminal.",
	},
	"session_state_conflict": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The session is not in a state that allows this action",
		Recovery: "Refresh the session state before trying again",
	},
	"browser_run_not_active": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Start a message in this conversation before connecting Chrome",
		Recovery: "Send a message to the agent, then try connecting Chrome again",
	},
	"browser_pairing_unavailable": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Ask the agent to start a browser in this conversation, then try again",
		Recovery: "Start a browser in the agent run, then try connecting Chrome again",
	},
	"idempotency_conflict": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "This operation key was already used for a different request",
		Recovery: "Start a new action with a new operation key",
	},
	"resource_limit_reached": {
		Status:   http.StatusTooManyRequests,
		Category: apihttp.FailureCategoryResourceLimit,
		Message:  "The session resource limit has been reached",
		Recovery: "Free resources, then retry",
	},
	"dependency_unavailable": {
		Status:   http.StatusServiceUnavailable,
		Category: apihttp.FailureCategoryDependency,
		Message:  "A required service is unavailable",
		Recovery: "Check service health, then retry when it is safe",
	},
	CodeCapabilityInstallFailed: {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "The capability installer did not complete",
		Recovery: "Check the target machine and installer output before retrying",
	},
	CodeCapabilityActionFailed: {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "The capability lifecycle action did not complete",
		Recovery: "Check the capability service and its logs before retrying",
	},
	CodeAgentUpdateActionFailed: {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "The agent update action did not complete",
		Recovery: "Check the target machine and agent update output before retrying",
	},
	"dependency_timeout": {
		Status:   http.StatusGatewayTimeout,
		Category: apihttp.FailureCategoryDependency,
		Message:  "The dependency did not respond before the request timed out",
		Recovery: "Retry shortly; if the problem continues, check dependency health",
	},
	"target_not_found": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The requested target was not found",
		Recovery: "Refresh available targets and choose one that exists",
	},
	"target_provider_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "The target service returned an invalid response",
		Recovery: "Retry shortly; if the problem continues, check the target service logs",
	},
	"upstream_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "An upstream service failed to complete the request",
		Recovery: "Retry shortly; if the problem continues, check the service logs",
	},
	"history_extension_outdated": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryDependency,
		Message:  "This version of Vrooli Device Control cannot access tab history.",
		Recovery: "Update or reload the extension in Chrome and share the tab again.",
	},
	"navigation_unavailable": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "There is no available history entry in that direction.",
		Recovery: "Open page history to see the available entries.",
	},
	"target_state_conflict": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The target is not in a state that allows this action",
		Recovery: "Refresh the target state before trying again",
	},
	"browser_handoff_requires_turn": {
		Status:   http.StatusForbidden,
		Category: apihttp.FailureCategoryAuthorization,
		Message:  "This conversation needs an authorized turn to control the browser",
		Recovery: "Ask the agent to use this browser and share it while the turn is active",
	},
	"browser_handoff_requires_origin": {
		Status:   http.StatusUnprocessableEntity,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Browser handoff requires a browser origin",
		Recovery: "Open the browser target before sharing or returning control",
	},
	"profile_not_found": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Shortcut profile not found",
		Recovery: "The profile may have been deleted. Refresh the profile list.",
	},
	"session_terminated": {
		Status:   http.StatusGone,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Session has terminated",
		Recovery: "The terminal process exited. Open a new terminal.",
	},
	"ai_provider_unavailable": {
		Status:   http.StatusServiceUnavailable,
		Category: apihttp.FailureCategoryDependency,
		Message:  "AI command generation is currently unavailable",
		Recovery: "Check that Ollama is running or OPENROUTER_API_KEY is set",
	},
	"credits_required": {
		Status:   http.StatusPaymentRequired,
		Category: apihttp.FailureCategoryResourceLimit,
		Message:  "Credits are required for routed AI inference",
		Recovery: "Add credits or choose a provider configured with your own key",
	},
	"outcome_uncertain": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryDependency,
		Message:  "The AI operation may have completed, but its result is not available",
		Recovery: "Reuse the same operation ID and exact request only to reconcile the uncertain operation. The original output may not be recoverable; check usage before starting a new request.",
	},
	"invalid_policy": {
		Status:   http.StatusBadRequest,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Invalid expiration policy",
		Recovery: "Use mode 'never', 'preset' (with 1h/8h/24h), or 'custom' (with a Go duration like 30m)",
	},
	"usage_mode_invalid": {
		Status:   http.StatusUnprocessableEntity,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The usage mode is invalid",
		Recovery: "Review the mode options and try again",
	},
	"usage_mode_reset_unknown": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The reset time for this usage window is unknown",
		Recovery: "Refresh usage data and choose a window with a known reset time",
	},
	"usage_mode_not_active": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The usage mode is no longer active",
		Recovery: "Refresh the current usage modes before trying again",
	},
	"owner_cleanup_unavailable": {
		Status:   http.StatusServiceUnavailable,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Session cleanup data is temporarily unavailable",
		Recovery: "Retry shortly; if the problem continues, check session storage health",
	},
	"owner_cleanup_conflict": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Session cleanup is blocked by another recovery operation",
		Recovery: "Wait for the active recovery operation to finish, then retry",
	},
	"owner_cleanup_failed": {
		Status:   http.StatusInternalServerError,
		Category: apihttp.FailureCategoryInternal,
		Message:  "Session cleanup could not be completed",
		Recovery: "Share the request reference with server logs",
	},
	"backend_unavailable": {
		Status:   http.StatusUnprocessableEntity,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Requested session backend is not available",
		Recovery: "Use 'standard' backend or install tmux",
	},
	"backend_unknown": {
		Status:   http.StatusUnprocessableEntity,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Unknown session backend",
		Recovery: "Use 'standard' or 'persistent'",
	},
	"voice_unavailable": {
		Status:   http.StatusServiceUnavailable,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Voice transcription is currently unavailable",
		Recovery: "Ensure Whisper is running (resource whisper on port 8090)",
	},
	"voice_transcribe_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Voice transcription request failed",
		Recovery: "Try again. If the problem persists, check Whisper logs.",
	},
	"speaker_verification_unavailable": {
		Status:   http.StatusServiceUnavailable,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Speaker verification is currently unavailable",
		Recovery: "Ensure the speaker-verification resource is running and healthy",
	},
	"speaker_verification_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Speaker verification request failed",
		Recovery: "Retry the request; if the problem persists, check speaker-verification logs",
	},
	"speaker_enrollment_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Speaker enrollment failed",
		Recovery: "Retry enrollment in a quieter environment or check speaker-verification logs",
	},
	"speaker_profile_clear_failed": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Failed to clear the active speaker profile",
		Recovery: "Refresh settings and try again",
	},
	"upload_too_large": {
		Status:   http.StatusRequestEntityTooLarge,
		Category: apihttp.FailureCategoryValidation,
		Message:  "File exceeds maximum upload size",
		Recovery: "Reduce the file size and try again (images up to 25 MiB, video up to 512 MiB)",
	},
	"group_not_found": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Tab group not found",
		Recovery: "The group may have been deleted. Refresh the workspace.",
	},
	"pane_not_found": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Workspace pane not found",
		Recovery: "The pane may have been removed. Refresh the workspace.",
	},
	"invalid_upload_type": {
		Status:   http.StatusBadRequest,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Unsupported file type",
		Recovery: "Upload an image, video, audio, PDF, archive, or text/code file. Executables are not accepted.",
	},
	"file_reference_invalid": {
		Status:   http.StatusBadRequest,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Invalid file reference",
		Recovery: "Use a valid file path and try again",
	},
	"file_reference_not_found": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Referenced file not found",
		Recovery: "Confirm the file path is correct relative to the project or current session directory",
	},
	"file_reference_not_allowed": {
		Status:   http.StatusForbidden,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Referenced path is outside allowed roots",
		Recovery: "Open files from the active project workspace only",
	},
	"file_reference_too_large": {
		Status:   http.StatusRequestEntityTooLarge,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Referenced file is too large to preview",
		Recovery: "Open a smaller file or inspect it directly in the terminal",
	},
	"file_reference_unresolvable": {
		Status:   http.StatusUnprocessableEntity,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Referenced file could not be resolved",
		Recovery: "Use an absolute path or a path relative to the active session directory",
	},
	"file_reference_not_previewable": {
		Status:   http.StatusUnsupportedMediaType,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Referenced file cannot be previewed",
		Recovery: "Open a markdown or text/code file instead",
	},
	"unauthorized": {
		Status:   http.StatusUnauthorized,
		Category: apihttp.FailureCategoryAuthorization,
		Message:  "Invalid or missing authentication token",
		Recovery: "Provide a valid authentication token",
	},
	"permission_denied": {
		Status:   http.StatusForbidden,
		Category: apihttp.FailureCategoryAuthorization,
		Message:  "This action is not authorized",
		Recovery: "Sign in with an identity that has permission for this action",
	},
	"notifications_unavailable": {
		Status:   http.StatusServiceUnavailable,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Notification services are temporarily unavailable",
		Recovery: "Retry shortly; if the problem continues, check notification-hub health",
	},
	"notifications_upstream_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Notification services returned an invalid response",
		Recovery: "Retry shortly; if the problem continues, check notification-hub logs",
	},
	"approval_not_found": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Decision not found",
		Recovery: "Refresh the approvals list; the decision may have been removed",
	},
	"approval_changed": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The requester updated this decision",
		Recovery: "Review the updated decision before answering",
	},
	"approval_already_resolved": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "This decision was already resolved",
		Recovery: "Refresh the approvals list to see the latest decision state",
	},
	"approval_service_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "The approvals service could not complete the request",
		Recovery: "Retry shortly; if the problem continues, check notification-hub logs",
	},
	"credential_operation_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Credential services could not complete the request",
		Recovery: "Retry shortly; if the problem continues, check credential authority logs",
	},
	"credential_authority_unavailable": {
		Status:   http.StatusServiceUnavailable,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Credential authority is temporarily unavailable",
		Recovery: "Retry shortly; if the problem continues, check credential authority health",
	},
	"commercial_context_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Commercial context could not be loaded",
		Recovery: "Retry shortly; if the problem continues, check the subscription authority logs",
	},
	"subscription_authority_unavailable": {
		Status:   http.StatusServiceUnavailable,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Subscription sign-in is temporarily unavailable",
		Recovery: "Check subscription authority health, then retry",
	},
	"invalid_authorization_request": {
		Status:   http.StatusBadRequest,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The sign-in callback is incomplete or invalid",
		Recovery: "Restart sign-in from Web Console",
	},
	"subscription_authorization_rejected": {
		Status:   http.StatusUnauthorized,
		Category: apihttp.FailureCategoryValidation,
		Message:  "The subscription authority rejected sign-in",
		Recovery: "Restart sign-in and approve the requested access",
	},
	"subscription_authorization_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "The subscription authority could not complete sign-in",
		Recovery: "Retry sign-in; if it continues, check subscription authority logs",
	},
	"subscription_sign_in_required": {
		Status:   http.StatusUnauthorized,
		Category: apihttp.FailureCategoryValidation,
		Message:  "A subscription sign-in is required",
		Recovery: "Sign in to the subscription account, then retry",
	},
	"tts_unavailable": {
		Status:   http.StatusServiceUnavailable,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Kokoro TTS is not available",
		Recovery: "Ensure the Kokoro resource is running",
	},
	"tts_input_required": {
		Status:   http.StatusBadRequest,
		Category: apihttp.FailureCategoryValidation,
		Message:  "TTS input text is required",
		Recovery: "Provide non-empty text in the 'input' field",
	},
	"tts_input_too_long": {
		Status:   http.StatusBadRequest,
		Category: apihttp.FailureCategoryValidation,
		Message:  "TTS input exceeds maximum length",
		Recovery: "Reduce input to 5000 characters or fewer",
	},
	"tts_invalid_format": {
		Status:   http.StatusBadRequest,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Unsupported audio response format",
		Recovery: "Use mp3, wav, opus, or flac",
	},
	"tts_synthesis_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "TTS synthesis request failed",
		Recovery: "Try again; if the problem persists, check Kokoro logs",
	},
	"tts_voice_list_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Failed to list TTS voices",
		Recovery: "Try again; if the problem persists, check Kokoro logs",
	},
	"tts_auto_disabled": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Auto-TTS is disabled",
		Recovery: "Enable Auto-speak AI responses in Settings before retrying",
	},
	"tts_target_missing": {
		Status:   http.StatusNotFound,
		Category: apihttp.FailureCategoryValidation,
		Message:  "No terminal session was available for TTS routing",
		Recovery: "Keep the owning Claude or Codex terminal open so web-console can route the TTS candidate back to it",
	},
	"tts_hook_not_registered": {
		Status:   http.StatusServiceUnavailable,
		Category: apihttp.FailureCategoryDependency,
		Message:  "Claude Stop hook is not registered",
		Recovery: "Restart web-console through its lifecycle or re-register the TTS hook",
	},
	"tts_browser_audio_blocked": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Browser audio is blocked until the page receives a user interaction",
		Recovery: "Click or press a key in the page, then retry playback",
	},
	"tts_playback_failed": {
		Status:   http.StatusBadGateway,
		Category: apihttp.FailureCategoryDependency,
		Message:  "TTS playback failed",
		Recovery: "Retry playback or switch to another backend",
	},
	"tts_fallback_used": {
		Status:   http.StatusOK,
		Category: apihttp.FailureCategoryDependency,
		Message:  "A fallback TTS backend was used",
		Recovery: "Review backend status to restore the preferred backend if needed",
	},
	"recovery_not_eligible": {
		Status:   http.StatusConflict,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Session is not eligible for recovery (only awaiting_recovery rows can be recovered)",
		Recovery: "List recoverable sessions with 'web-console session list-recoverable'",
	},
	"recovery_claude_session_id_required": {
		Status:   http.StatusUnprocessableEntity,
		Category: apihttp.FailureCategoryValidation,
		Message:  "Cannot recover a Claude session without a known agent_session_id (resuming the wrong project is unsafe)",
		Recovery: "Use the manual fallback in docs/guides/SESSION_RECOVERY.md to map the right Claude session",
	},
	"recovery_failed": {
		Status:   http.StatusInternalServerError,
		Category: apihttp.FailureCategoryInternal,
		Message:  "Recovery failed",
		Recovery: "Check server logs and try again, or fall back to the manual procedure",
	},
}

// Lookup returns the canonical definition for a stable error code.
func Lookup(code string) (Definition, bool) {
	definition, ok := catalog[code]
	return definition, ok
}

// Definitions returns a copy for catalog-wide invariant checks and tooling.
func Definitions() map[string]Definition {
	definitions := make(map[string]Definition, len(catalog))
	for code, definition := range catalog {
		definitions[code] = definition
	}
	return definitions
}

// FallbackCodeForHTTPStatus gives uncatalogued HTTP failures a stable code.
func FallbackCodeForHTTPStatus(status int) string {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return "invalid_argument"
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "permission_denied"
	case http.StatusPaymentRequired:
		return "credits_required"
	case http.StatusNotFound:
		return "endpoint_not_found"
	case http.StatusMethodNotAllowed:
		return "method_not_allowed"
	case http.StatusPreconditionFailed:
		return "precondition_failed"
	case http.StatusPreconditionRequired:
		return "precondition_required"
	case http.StatusConflict:
		return "conflict"
	case http.StatusRequestEntityTooLarge:
		return "request_too_large"
	case http.StatusTooManyRequests:
		return "resource_limit_reached"
	case http.StatusBadGateway:
		return "upstream_failed"
	case http.StatusServiceUnavailable:
		return "dependency_unavailable"
	case http.StatusGatewayTimeout:
		return "dependency_timeout"
	default:
		return "internal_error"
	}
}
