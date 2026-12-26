package browserinteraction

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// Rejection is a pre-dispatch decision or an unconfirmed delivery. Its
// recovery text comes from the protocol, never from the page or a driver log.
type Rejection struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"error"`
}

type decision struct {
	status  int
	message string
}

var decisions = map[string]decision{
	"LIGHTHOUSE_SCOPE":              {http.StatusForbidden, "Use a fresh managed browser with permission to view and navigate this page. Keep the page open until the check finishes. Personal tabs cannot run Lighthouse."},
	"LIGHTHOUSE_ROUTE":              {http.StatusBadRequest, "Open the declared local scenario page directly. Use its exact HTTP origin and path without a query, redirect or fragment."},
	"LIGHTHOUSE_UNAVAILABLE":        {http.StatusUnprocessableEntity, "No anonymous score was verified. Check Performance Health in this workspace and confirm the exact page appears once in .vrooli/lighthouse.json for the selected scenario."},
	"BROWSER_ACTION_FAILED":         {http.StatusUnprocessableEntity, "The browser could not complete this action. Check the current page before trying again."},
	"ACCESSIBILITY_REFERENCE_STALE": {http.StatusConflict, "Read the page elements again and select a current, unambiguous reference."},
	"PRIVATE_INPUT_REQUIRED":        {http.StatusForbidden, "Hand control to the person for private input. Resume after they release control."},
	"BROWSER_PERMISSION_DENIED":     {http.StatusForbidden, "The current browser grant does not allow this action. Check the selected surface and scope."},
	"SESSION_BUSY":                  {http.StatusConflict, "The session is busy. Check control ownership and current activity before continuing."},
	"OUTCOME_UNKNOWN":               {http.StatusBadGateway, "Delivery could not be confirmed. Inspect the current page before deciding whether to repeat the action."},
}

// Reject accepts only a known code matching its defined status. Other errors
// receive a status-specific hint without disclosing request or response data.
func Reject(status int, code string) Rejection {
	if d, ok := decisions[code]; ok && d.status == status {
		return Rejection{Code: code, Message: d.message}
	}
	hint := http.StatusText(status)
	switch status {
	case http.StatusBadRequest:
		hint = "Check the operation, its typed parameters and the current page."
	case http.StatusUnauthorized:
		hint = "Use an active agent run."
	case http.StatusForbidden:
		hint = "Check browser capabilities and request access to the selected surface."
	case http.StatusNotFound:
		hint = "This session is unavailable to the current run."
	case http.StatusConflict:
		hint = "Observe the current page and control owner before continuing."
	}
	return Rejection{Message: hint}
}

func ResponseError(status int, body []byte) error {
	var wire struct {
		Code string `json:"code"`
	}
	if len(body) <= 4096 && json.Valid(body) {
		_ = json.Unmarshal(body, &wire)
	}
	r := Reject(status, wire.Code)
	if r.Code != "" {
		return fmt.Errorf("Device Control browser request failed (HTTP %d, %s). %s", status, r.Code, r.Message)
	}
	return fmt.Errorf("Device Control browser request failed (HTTP %d). %s", status, r.Message)
}
