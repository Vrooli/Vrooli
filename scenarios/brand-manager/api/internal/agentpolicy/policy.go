// Package agentpolicy applies the workspace owner's restrictions after the
// platform establishes caller provenance. It never authenticates a caller.
package agentpolicy

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"

	"brand-manager/internal/workspace"
	"github.com/vrooli/api-core/provenance"
)

type document = map[string]any

const (
	read     = "a_read"
	draft    = "a_draft"
	draw     = "a_draw"
	pay      = "a_pay"
	approve  = "a_ok"
	publish  = "a_app"
	requests = "/api/v1/agent-requests"
)

var permissions = map[string]struct{ label, effect, operation string }{
	read:    {"Read guides and files", "read", "branding.read"},
	draft:   {"Change a draft", "write", "branding.edit"},
	draw:    {"Draw locally", "write", "branding.draw"},
	pay:     {"Draw with a paid provider", "destructive", "branding.draw_paid"},
	approve: {"Approve a version", "destructive", "branding.approve"},
	publish: {"Change an app", "destructive", "branding.deliver"},
}

func mode(settings document, key string) string {
	if value, exists := settings[key]; exists {
		switch value {
		case "ask":
			return "ask"
		case "yes":
			return "yes"
		default:
			return "no"
		}
	}
	if key == pay {
		return "ask"
	}
	return "yes"
}

func Middleware(next http.Handler) http.Handler {
	return newInbox().wrap(next)
}

func (reviews *inbox) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := path.Clean(r.URL.Path)
		if route == "/health" || route == "/api/v1/health" || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		caller := requestCaller(r)
		if caller.provenance.VerificationStatus == provenance.VerificationUnavailable {
			reject(w, r, 503, "identity_unavailable", "Agent identity verification is unavailable. Try again when the service recovers.")
			return
		}
		if !caller.valid(r, reviews.now()) {
			denied(w, "Agent identity could not be verified.")
			return
		}
		if reviews.handleOperator(w, r, route, caller) {
			return
		}
		external := strings.HasPrefix(route, "/api/v1/agent-guide/")
		if caller.agent || external || caller.bounded {
			if !reviews.authorize(w, r, route, caller, external) {
				return
			}
		}
		if external {
			guide(w, strings.TrimPrefix(route, "/api/v1/agent-guide/"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (i *inbox) handleOperator(w http.ResponseWriter, r *http.Request, route string, c caller) bool {
	restricted := c.agent || c.bounded || c.present && !c.principal.IsHuman()
	if route == requests || strings.HasPrefix(route, requests+"/") {
		if restricted || r.Header.Get("X-Vrooli-Test-Mode") == "1" {
			denied(w, "Review requests from the operator workspace.")
		} else {
			i.handle(w, r, route)
		}
		return true
	}
	if restricted && adminWrite(route, r.Method) {
		denied(w, "Only the operator can change workspace preferences or storage.")
		return true
	}
	return false
}

func adminWrite(route, method string) bool {
	return method != "GET" && (route == "/api/v1/workspace/settings" || route == "/api/v1/intake/storage" || route == "/api/v1/intake/backups")
}

func preferences(w http.ResponseWriter, r *http.Request, external bool) document {
	raw, err := workspace.Settings()
	var settings document
	if err != nil {
		reject(w, r, 503, "preferences_unavailable", "Cannot read agent preferences. Check library storage and try again.")
		return nil
	}
	if json.Unmarshal(raw, &settings) != nil || settings == nil {
		reject(w, r, 503, "invalid_preferences", "The saved preferences are unreadable. Repair the workspace settings before retrying.")
		return nil
	}
	if external {
		if settings["mcp"] != true || r.Header.Get("X-Vrooli-Test-Mode") == "1" {
			denied(w, "External guide access is off.")
			return nil
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			reject(w, r, 405, "method_not_allowed", "Use GET to read an approved guide.")
			return nil
		}
	}
	return settings
}

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if r.ContentLength > limit {
		return nil, &http.MaxBytesError{Limit: limit}
	}
	if r.Body == nil {
		if r.ContentLength > 0 {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, nil
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return nil, err
	}
	if r.ContentLength > 0 && int64(len(data)) != r.ContentLength {
		return nil, io.ErrUnexpectedEOF
	}
	return data, r.Context().Err()
}

func (i *inbox) authorize(w http.ResponseWriter, r *http.Request, route string, c caller, external bool) bool {
	body, err := readBody(w, r, 64<<20)
	if err != nil {
		bodyFailure(w, r, err, "64 MiB")
		return false
	}
	// Long uploads can outlive an identity or a preference change. Read the
	// live policy after receiving the complete request.
	if !c.valid(r, i.now()) {
		denied(w, "The agent identity expired. Renew it before retrying.")
		return false
	}
	settings := preferences(w, r, external)
	if settings == nil {
		return false
	}
	if r.Body != nil && r.Body != http.NoBody {
		_ = r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	op, err := classify(r, route, body)
	if errors.Is(err, errSavedBrandUnavailable) {
		reject(w, r, 503, "workspace_unavailable", "Cannot check the saved brand. Check the library before retrying.")
		return false
	}
	if err != nil {
		reject(w, r, 400, "invalid_request", err.Error())
		return false
	}
	ask, err := op.reviewRequired(settings)
	if err != nil {
		denied(w, err.Error())
		return false
	}
	if err := c.checkGrant(r, route, op); err != nil {
		grantFailure(w, r, err)
		return false
	}
	if err := r.Context().Err(); err != nil {
		bodyFailure(w, r, err, "64 MiB")
		return false
	}
	return !ask || i.review(w, r, c.provenance, op, body)
}

func (op operation) reviewRequired(settings document) (bool, error) {
	ask := op.locked
	for _, key := range op.keys {
		switch mode(settings, key) {
		case "no":
			return false, errors.New(permissions[key].label + " is disabled in Agents and connections.")
		case "ask":
			ask = true
		}
	}
	return ask, nil
}
