package scenario

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"vrooli-bridge/internal/auth"
	internal "vrooli-bridge/internal/scenario"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/platform-go/desktopowner"
	"github.com/vrooli/platform-go/nodestate"
)

type Deps struct {
	Service internal.Service
	// Facts, when set, explains a contract failure in version terms. It is only
	// consulted on the failure path.
	Facts TargetFacts
}

// TargetFacts supplies what turns "the target is missing a procedure" into an
// actionable answer: which revision the target runs, which the control plane
// runs, and the one update path that can close the gap.
type TargetFacts interface {
	VersionFacts(ctx context.Context, nodeID, scenario string) VersionFacts
}

// VersionFacts is the version context attached to a contract failure. Empty
// fields are unknown and are omitted from the wire.
type VersionFacts struct {
	TargetRevision       string
	ControlPlaneRevision string
	// UpdatePath is "provision" when `provision sync` can update the node,
	// "reonboard" when only re-running onboarding can, or "restart" when the
	// node already has the control plane's revision and only the scenario's
	// running process predates it.
	UpdatePath    string
	UpdateCommand string
}

type handler struct{ deps Deps }

func NewHandler(deps Deps) *handler { return &handler{deps: deps} }

const (
	deviceControlScenario = desktopowner.Scenario
	desktopSessionService = desktopowner.Service
)

var upstreamHTTPStatusPattern = regexp.MustCompile(`(?i)\bHTTP\s+(\d{3})\b`)

type scenarioProxyFailure struct {
	code           connect.Code
	classification string
	message        string
	retry          bool
	upstreamStatus int
	version        VersionFacts
	targetDetail   string
	missingScope   string
}

// withVersionFacts explains a contract failure as the version skew it almost
// always is. A missing procedure on a reachable target means the target runs an
// older build than its caller, so the remedy is to update the target, not to
// retry or re-apply.
func (f scenarioProxyFailure) withVersionFacts(facts VersionFacts) scenarioProxyFailure {
	if f.classification != "target_incompatible" && f.classification != "contract_mismatch" {
		return f
	}
	f.version = facts
	switch {
	case facts.UpdatePath == "restart":
		// Same revision on both sides: the source is not behind, the running
		// process is. "Update the target" would send the operator to re-ship a
		// tree that is already there.
		f.message += fmt.Sprintf("; the target already has revision %s but its running scenario has not restarted onto it", facts.TargetRevision)
	case facts.TargetRevision != "" && facts.ControlPlaneRevision != "" && facts.TargetRevision != facts.ControlPlaneRevision:
		f.message += fmt.Sprintf("; the target runs revision %s and the control plane runs %s", facts.TargetRevision, facts.ControlPlaneRevision)
	}
	if facts.UpdateCommand != "" {
		f.message += "; fix it with `" + facts.UpdateCommand + "`"
	}
	return f
}

// classifyScenarioProxyFailure turns the node agent's bounded response into a
// stable Connect error. The agent intentionally returns an opaque error string
// because the scenario response body is otherwise raw protobuf; the Bridge is
// the first owner that has enough context to classify the failure for callers.
func classifyScenarioProxyFailure(err error, scenario, procedure string, responseBody ...[]byte) scenarioProxyFailure {
	message := strings.TrimSpace(err.Error())
	var missing missingGrant
	if errors.As(err, &missing) {
		return scenarioProxyFailure{code: connect.CodePermissionDenied, classification: "node_permission_missing", message: message, targetDetail: message, missingScope: missing.scope}
	}
	if at := strings.Index(message, nodestate.LimitedHere); at >= 0 {
		return scenarioProxyFailure{code: connect.CodePermissionDenied, classification: "node_limited_there", message: message[at:], targetDetail: message[at:]}
	}
	failure := scenarioProxyFailure{
		code:           connect.CodeUnavailable,
		classification: "target_unreachable",
		message:        fmt.Sprintf("target scenario %q could not answer %s: %s", scenario, procedure, message),
		retry:          true,
	}
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(message), "deadline exceeded") || strings.Contains(strings.ToLower(message), "timed out") {
		failure.code = connect.CodeDeadlineExceeded
		failure.classification = "target_timeout"
		failure.message = fmt.Sprintf("target scenario %q did not answer %s before the deadline; retry after checking the target agent", scenario, procedure)
		return failure
	}

	statusMatch := upstreamHTTPStatusPattern.FindStringSubmatch(message)
	if len(statusMatch) != 2 {
		return failure
	}
	status, parseErr := strconv.Atoi(statusMatch[1])
	if parseErr != nil {
		return failure
	}
	failure.upstreamStatus = status
	switch {
	case status == http.StatusNotFound:
		failure.code = connect.CodeFailedPrecondition
		failure.classification = "target_incompatible"
		failure.retry = false
		failure.message = fmt.Sprintf("target scenario %q is missing the required API procedure %s; refresh or redeploy that scenario on the target", scenario, procedure)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		failure.code = connect.CodePermissionDenied
		failure.classification = "target_unauthorized"
		failure.retry = false
		failure.message = fmt.Sprintf("target scenario %q refused API procedure %s; refresh the target trust or permission grant", scenario, procedure)
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity:
		failure.code = connect.CodeFailedPrecondition
		failure.classification = "contract_mismatch"
		failure.retry = false
		failure.message = fmt.Sprintf("target scenario %q rejected API procedure %s because its contract is incompatible; refresh or redeploy the target scenario", scenario, procedure)
	case status == http.StatusNotImplemented:
		failure.code = connect.CodeUnimplemented
		failure.classification = "target_unsupported"
		failure.retry = false
		failure.message = fmt.Sprintf("target scenario %q does not support API procedure %s on the target's platform", scenario, procedure)
	case status >= http.StatusInternalServerError:
		failure.classification = "target_service_failure"
		failure.message = fmt.Sprintf("target scenario %q failed while answering %s; retry after checking the target service", scenario, procedure)
	}
	// device-control's desktop session owns a route-specific allowlist of
	// privacy/lease outcomes (writeDesktopOwnerOutcome); anything outside that
	// matrix must stay opaque rather than leak through generic detail.
	if scenario != desktopowner.Scenario && status != http.StatusUnauthorized && status != http.StatusForbidden {
		failure.targetDetail = targetErrorDetail(responseBody...)
		if failure.targetDetail != "" && failure.classification != "target_timeout" {
			failure.message += ": " + failure.targetDetail
		}
	}
	return failure
}

// targetErrorDetail extracts one bounded, single-line error message from a
// target scenario's JSON error body. The Bridge proxy is owner-gated and the
// target body is already bounded; preserving the target's own explanation keeps
// platform-unsupported, validation and precondition reasons observable instead
// of flattening every failure into a generic classification. Non-JSON or
// boilerplate bodies contribute no detail.
func targetErrorDetail(bodies ...[]byte) string {
	if len(bodies) == 0 || len(bodies[0]) == 0 {
		return ""
	}
	body := bytes.TrimSpace(bodies[0])
	if len(body) == 0 || body[0] != '{' || len(body) > 64<<10 {
		return ""
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	raw := ""
	if errValue, ok := payload["error"]; ok {
		switch value := errValue.(type) {
		case string:
			raw = value
		case map[string]any:
			raw = firstJSONString(value, "message", "detail")
		}
	}
	if raw == "" {
		raw = firstJSONString(payload, "message", "detail")
	}
	detail := sanitizeTargetDetail(raw)
	if detail == "" || boilerplateTargetDetail(detail) {
		return ""
	}
	return detail
}

func firstJSONString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := values[key].(string); ok {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func sanitizeTargetDetail(raw string) string {
	var builder strings.Builder
	space := false
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || r == '\u2028' || r == '\u2029' {
			if !space && builder.Len() > 0 {
				builder.WriteByte(' ')
				space = true
			}
			continue
		}
		space = false
		builder.WriteRune(r)
	}
	detail := strings.TrimSpace(builder.String())
	runes := []rune(detail)
	if len(runes) > 240 {
		detail = strings.TrimSpace(string(runes[:240])) + "…"
	}
	return detail
}

func boilerplateTargetDetail(detail string) bool {
	lower := strings.ToLower(strings.TrimSpace(detail))
	switch lower {
	case "404 page not found", "not found", "method not allowed", "bad request", "internal server error":
		return true
	}
	return strings.HasPrefix(lower, "scenario api returned http ")
}

func writeScenarioProxyFailure(w http.ResponseWriter, r *http.Request, failure scenarioProxyFailure) {
	connectErr := connect.NewError(failure.code, errors.New(failure.message))
	connectErr.Meta().Set("X-Vrooli-Error-Code", failure.classification)
	connectErr.Meta().Set("X-Vrooli-Retryable", strconv.FormatBool(failure.retry))
	if failure.upstreamStatus != 0 {
		connectErr.Meta().Set("X-Vrooli-Upstream-Status", strconv.Itoa(failure.upstreamStatus))
	}
	for key, value := range map[string]string{
		"X-Vrooli-Target-Revision":        failure.version.TargetRevision,
		"X-Vrooli-Control-Plane-Revision": failure.version.ControlPlaneRevision,
		"X-Vrooli-Update-Path":            failure.version.UpdatePath,
		"X-Vrooli-Update-Command":         failure.version.UpdateCommand,
	} {
		if value != "" {
			connectErr.Meta().Set(key, value)
		}
	}
	if failure.missingScope != "" {
		connectErr.Meta().Set("X-Vrooli-Missing-Scope", failure.missingScope)
	}
	if failure.targetDetail != "" {
		connectErr.Meta().Set("X-Vrooli-Target-Detail", failure.targetDetail)
	}
	if err := connect.NewErrorWriter().Write(w, r, connectErr); err != nil {
		http.Error(w, failure.message, http.StatusBadGateway)
	}
}

// The node agent reports both the upstream status and the bounded body over
// the correlated scenario channel. Only documented lease and privacy outcomes
// cross this error boundary. Generic owner and proxy errors use diagnostics.
func writeDesktopOwnerOutcome(w http.ResponseWriter, request internal.Request, response internal.Response) bool {
	if !desktopowner.AllowsRPC(request.Scenario, request.Service, request.Method, request.HTTPPath, request.HTTPMethod) ||
		response.Truncated || response.TimedOut || len(response.Body) > 1024 {
		return false
	}
	var leaseBound bool
	switch request.Method {
	case "Input", "Clipboard", "ReadFrame", "SetPreviewPrivacy":
		leaseBound = true
	case "CloseSession":
	default:
		return false
	}
	var outcome struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(response.Body, &outcome); err != nil {
		return false
	}
	var status int
	closeCode := desktopowner.CloseSessionErrorCode(outcome.Code, outcome.Message)
	switch {
	case request.Method == "CloseSession" && closeCode == desktopowner.CloseSessionAbsentCode:
		status = http.StatusNotFound
	case request.Method == "CloseSession" && closeCode == desktopowner.CloseSessionCleanupPendingCode:
		status = http.StatusBadRequest
	case request.Method == "ReadFrame" && outcome.Code == "failed_precondition" && (outcome.Message == desktopowner.PreviewProtectedMessage || outcome.Message == desktopowner.PreviewFocusUnknownMessage || outcome.Message == desktopowner.PreviewPausedMessage):
		status = http.StatusBadRequest
	case leaseBound && outcome.Code == "failed_precondition" && (outcome.Message == desktopowner.SessionRevokedMessage || outcome.Message == desktopowner.StaleLeaseMessage):
		status = http.StatusBadRequest
	case leaseBound && outcome.Code == "permission_denied" && outcome.Message == desktopowner.ViewerOnlyMessage:
		status = http.StatusForbidden
	case request.Method == "SetPreviewPrivacy" && outcome.Code == "failed_precondition" && outcome.Message == desktopowner.NotReadyMessage:
		status = http.StatusBadRequest
	default:
		return false
	}
	if response.Error != fmt.Sprintf("scenario API returned HTTP %d", status) {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	if closeCode != "" {
		w.Header().Set(desktopowner.ErrorCodeHeader, closeCode)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(outcome)
	return true
}

// Call is the raw-protobuf HTTP edge used by typed Connect clients after
// discovery resolves a registered target. The request path contributes only
// the governed scenario/service/method identity; payload bytes remain opaque.
func (h *handler) Call(w http.ResponseWriter, r *http.Request) {
	caller, err := auth.RequireDispatchCaller(r.Context())
	if err != nil {
		writeProxyError(w, http.StatusUnauthorized, err)
		return
	}
	actor, subject, app := "owner", caller.OwnerID, false
	if caller.Kind == identity.ActorService {
		if subject, app = caller.App(); !app {
			writeProxyError(w, http.StatusUnauthorized, auth.ErrUnauthenticated)
			return
		}
		actor = "app"
	}
	vars := mux.Vars(r)
	nodeID := strings.TrimSpace(vars["node"])
	scenarioName := strings.TrimSpace(vars["scenario"])
	serviceName, methodName, err := splitProcedure(vars["procedure"])
	if nodeID == "" || scenarioName == "" || err != nil {
		if err != nil {
			writeProxyError(w, http.StatusBadRequest, err)
			return
		}
		writeProxyError(w, http.StatusBadRequest, errors.New("target, scenario, service, and method are required"))
		return
	}
	if app && scenarioName == deviceControlScenario && serviceName == desktopSessionService {
		writeProxyError(w, http.StatusForbidden, errors.New("only a person may use the screen of another computer"))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, int64(internal.MaxResponseBytes)+1))
	if err != nil {
		writeProxyError(w, http.StatusBadRequest, err)
		return
	}
	if uint64(len(body)) > internal.MaxResponseBytes {
		writeProxyError(w, http.StatusRequestEntityTooLarge, errors.New("scenario request exceeds byte limit"))
		return
	}
	timeoutSeconds := int64(30)
	if scenarioName == deviceControlScenario && serviceName == desktopSessionService && methodName == "GetReadiness" {
		// A Wayland portal may wait 30 seconds for the local user's grant.
		// Leave time for the result to cross Bridge and the upstream proxy.
		timeoutSeconds = 38
	}
	request := internal.Request{
		Actor: actor, Subject: subject, App: app, NodeID: nodeID, Scenario: scenarioName, Service: serviceName, Method: methodName,
		HTTPPath:   strings.Trim(vars["procedure"], "/"),
		HTTPMethod: r.Header.Get("X-Vrooli-HTTP-Method"),
		Body:       body, TimeoutSeconds: timeoutSeconds, MaxResponseBytes: internal.MaxResponseBytes,
	}
	response, err := h.deps.Service.Call(r.Context(), request)
	if err != nil {
		if writeDesktopOwnerOutcome(w, request, response) {
			return
		}
		failure := classifyScenarioProxyFailure(err, scenarioName, "/"+strings.Trim(vars["procedure"], "/"), response.Body)
		if h.deps.Facts != nil && (failure.classification == "target_incompatible" || failure.classification == "contract_mismatch") {
			failure = failure.withVersionFacts(h.deps.Facts.VersionFacts(r.Context(), nodeID, scenarioName))
		}
		writeScenarioProxyFailure(w, r, failure)
		return
	}
	if scenarioName == deviceControlScenario && serviceName == desktopSessionService {
		// Web Console uses Connect-JSON for the browser-facing desktop pane.
		// The node agent makes the matching JSON hop to the managed companion;
		// ordinary scenario proxy procedures remain raw protobuf.
		w.Header().Set("Content-Type", "application/json")
	} else {
		w.Header().Set("Content-Type", "application/proto")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(response.Body)
}

func writeProxyError(w http.ResponseWriter, status int, err error) {
	http.Error(w, strings.TrimSpace(err.Error()), status)
}
