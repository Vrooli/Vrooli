package handlers

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
)

var remoteHTTPStatusPattern = regexp.MustCompile(`(?i)\bHTTP\s+(\d{3})\b`)

const (
	remotePlatformUnsupportedMessage = "This measurement is not supported on the selected machine's platform."
	remoteStaleAccessMessage         = "Machine access changed. Refresh the machine list and try again."
	remoteReadRefusedMessage         = "The machine refused the read. Check Vega and the Bridge agent on that machine."
	remoteGrantRequiredMessage       = "Grant Vega read access in Machines and retry."
	remoteMissingProcedureMessage    = "The selected machine's Vega API is missing this read procedure; refresh or redeploy Vega on that machine."
)

// remoteFailure turns a node-reach, Connect, or Bridge proxy failure into an
// operator-readable API error without flattening every cause into "remote node
// is not available". The node's platform/contract distinctions are preserved so
// a genuinely unsupported macOS measurement does not look like an outage.
func remoteFailure(err error) *apierrors.APIError {
	if err == nil {
		return apierrors.Unavailable("remote machine")
	}
	var apiErr *apierrors.APIError
	if errors.As(err, &apiErr) {
		return apiErr
	}
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		switch connectErr.Code() {
		case connect.CodePermissionDenied:
			// A refusal from the target can occur even when Bridge granted
			// the read. Never ask for a new grant based on a 403 alone.
			if connectErr.Meta().Get("X-Vrooli-Error-Code") == "target_unauthorized" {
				return apierrors.Forbidden(remoteReadRefusedMessage)
			}
			return apierrors.Forbidden("Bridge denied the read. Check Vega read access in Machines.")
		case connect.CodeUnauthenticated:
			return remoteUnproven()
		case connect.CodeInvalidArgument:
			return apierrors.Validation("remote request", connectErr.Message())
		case connect.CodeNotFound:
			return apierrors.NotFound("remote resource", connectErr.Message())
		case connect.CodeFailedPrecondition:
			if strings.Contains(strings.ToLower(connectErr.Message()), "access changed") {
				return apierrors.Conflict(remoteStaleAccessMessage)
			}
			return &apierrors.APIError{Category: apierrors.CategoryUnavailable, UserMessage: connectErr.Message(), Recovery: apierrors.RecoveryCheckConfig}
		case connect.CodeUnimplemented:
			message := appendRemoteDetail(remotePlatformUnsupportedMessage, bridgeMessageTargetDetail(connectErr.Message()))
			return &apierrors.APIError{Category: apierrors.CategoryUnavailable, UserMessage: message, Recovery: apierrors.RecoveryCheckConfig}
		case connect.CodeDeadlineExceeded:
			return &apierrors.APIError{Category: apierrors.CategoryUnavailable, UserMessage: "The selected machine did not answer before the deadline; retry after checking its agent.", Recovery: apierrors.RecoveryWait}
		}
	}
	switch {
	case nodereach.IsKind(err, nodereach.ErrMissingScope):
		return apierrors.Forbidden(remoteGrantRequiredMessage)
	case nodereach.IsKind(err, nodereach.ErrNodeNotFound):
		return apierrors.NotFound("remote machine", "the selected node is not in the current Bridge registry")
	case nodereach.IsKind(err, nodereach.ErrBridgeUnavailable):
		return apierrors.Unavailable("Vrooli Bridge")
	case nodereach.IsKind(err, nodereach.ErrUnauthenticated):
		return remoteUnproven()
	case nodereach.IsKind(err, nodereach.ErrInvalidRequest):
		return apierrors.Validation("remote request", "the selected machine request was invalid")
	}
	text := err.Error()
	lower := strings.ToLower(text)
	// Bridge wraps the target's own status inside its Connect error body, so
	// inspect the embedded upstream statuses before falling back to the outer
	// proxy status.
	statuses := map[int]bool{}
	for _, match := range remoteHTTPStatusPattern.FindAllStringSubmatch(text, -1) {
		if len(match) == 2 {
			if status, convErr := strconv.Atoi(match[1]); convErr == nil {
				statuses[status] = true
			}
		}
	}
	detail := remoteTargetDetailFromText(text)
	switch {
	case statuses[501] || strings.Contains(text, `"code":"unimplemented"`):
		return &apierrors.APIError{Category: apierrors.CategoryUnavailable, UserMessage: appendRemoteDetail(remotePlatformUnsupportedMessage, detail), Recovery: apierrors.RecoveryCheckConfig}
	case statuses[404] || strings.Contains(lower, "missing the required api procedure"):
		return &apierrors.APIError{Category: apierrors.CategoryUnavailable, UserMessage: appendRemoteDetail(remoteMissingProcedureMessage, detail), Recovery: apierrors.RecoveryCheckConfig}
	case strings.Contains(lower, "lacks scope") || strings.Contains(lower, "missing scope"):
		return apierrors.Forbidden(remoteGrantRequiredMessage)
	case statuses[401] || statuses[403] || strings.Contains(lower, "permission_denied"):
		return apierrors.Forbidden(remoteReadRefusedMessage)
	case statuses[400] || statuses[422] || strings.Contains(lower, "contract mismatch") || strings.Contains(lower, "contract is incompatible"):
		return apierrors.Validation("remote request", appendRemoteDetail("the selected machine rejected this request", detail))
	case strings.Contains(lower, "no such host") || strings.Contains(lower, "connection refused") || strings.Contains(lower, "i/o timeout") || strings.Contains(lower, "deadline exceeded"):
		return &apierrors.APIError{Category: apierrors.CategoryUnavailable, UserMessage: "The selected machine could not be reached; check its Bridge agent and retry.", Recovery: apierrors.RecoveryWait}
	case strings.Contains(lower, "stale") && strings.Contains(lower, "machine access"):
		return apierrors.Conflict(remoteStaleAccessMessage)
	}
	return &apierrors.APIError{Category: apierrors.CategoryUnavailable, UserMessage: "The selected machine is not available; check its Bridge connection and retry.", Recovery: apierrors.RecoveryWait}
}

// remoteUnproven is Bridge not knowing this app. No sign-in here lifts that, so
// it must not look like the refusal that asks for one.
func remoteUnproven() *apierrors.APIError {
	return &apierrors.APIError{Category: apierrors.CategoryUnavailable, UserMessage: "Vrooli Bridge could not authenticate this machine read.", Recovery: apierrors.RecoveryCheckConfig}
}

func appendRemoteDetail(base, detail string) string {
	base = strings.TrimSpace(base)
	detail = strings.TrimSpace(detail)
	if detail == "" || strings.Contains(base, detail) {
		return base
	}
	if strings.HasSuffix(base, ".") {
		return base + " " + detail
	}
	return base + ": " + detail
}

// remoteTargetDetailFromText recovers the target scenario's bounded error
// detail from a Bridge proxy error. Production remote reads arrive as
// nodereach transport errors containing the serialized Connect error body.
func remoteTargetDetailFromText(text string) string {
	trimmed := strings.TrimSpace(text)
	if start := strings.Index(trimmed, "{"); start >= 0 {
		var payload map[string]any
		if err := json.Unmarshal([]byte(trimmed[start:]), &payload); err == nil {
			message := ""
			if value, ok := payload["error"]; ok {
				switch typed := value.(type) {
				case string:
					message = typed
				case map[string]any:
					message, _ = typed["message"].(string)
				}
			}
			if strings.TrimSpace(message) == "" {
				message, _ = payload["message"].(string)
			}
			if strings.TrimSpace(message) != "" {
				return bridgeMessageTargetDetail(message)
			}
		}
	}
	return bridgeMessageTargetDetail(trimmed)
}

func bridgeMessageTargetDetail(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return ""
	}
	for _, marker := range []string{
		" on the target's platform: ",
		"because its contract is incompatible; refresh or redeploy the target scenario: ",
		"refresh or redeploy that scenario on the target: ",
	} {
		if index := strings.Index(message, marker); index >= 0 {
			return boundedRemoteDetail(message[index+len(marker):])
		}
	}
	lower := strings.ToLower(message)
	if strings.Contains(lower, "target scenario") || strings.Contains(lower, "scenario proxy returned") {
		return ""
	}
	return boundedRemoteDetail(message)
}

func boundedRemoteDetail(detail string) string {
	detail = strings.Join(strings.Fields(detail), " ")
	if detail == "" || strings.EqualFold(detail, "404 page not found") {
		return ""
	}
	runes := []rune(detail)
	if len(runes) > 240 {
		detail = strings.TrimSpace(string(runes[:240])) + "…"
	}
	return detail
}
