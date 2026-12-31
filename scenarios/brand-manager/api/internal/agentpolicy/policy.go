// Package agentpolicy applies the workspace owner's restrictions after the
// platform establishes caller provenance. It never authenticates a caller.
package agentpolicy

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	"brand-manager/internal/workspace"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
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

func refuse(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(document{"code": "permission_denied", "message": message, "error": message})
}

func Middleware(next http.Handler) http.Handler {
	reviews := newInbox()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := path.Clean(r.URL.Path)
		if route == "/health" || route == "/api/v1/health" || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		caller := requestCaller(r)
		if !caller.valid(r) {
			refuse(w, 403, "Agent identity could not be verified.")
			return
		}
		if reviews.handleOperator(w, r, route, caller) {
			return
		}
		external := strings.HasPrefix(route, "/api/v1/agent-guide/")
		if caller.agent || external {
			if !reviews.authorize(w, r, route, caller, external) {
				return
			}
		}
		if external {
			guide(w, path.Base(route))
			return
		}
		next.ServeHTTP(w, r)
	})
}

type caller struct {
	provenance     provenance.Provenance
	principal      identity.Principal
	present, agent bool
}

// Observed agent signals only narrow existing access. A caller header
// cannot serve as proof of identity or bypass a verified restriction.
func requestCaller(r *http.Request) caller {
	p := provenance.FromContext(r.Context())
	principal, present := identity.PrincipalFromContext(r.Context())
	hint := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Vrooli-Caller")))
	agent := p.IsAgent() || principal.Kind == identity.ActorAgent || p.Invocation.HarnessKind != "" || strings.Contains(hint, "agent")
	return caller{provenance: p, principal: principal, present: present, agent: agent}
}

func (c caller) valid(r *http.Request) bool {
	p := c.provenance
	if p.VerificationStatus == provenance.VerificationInvalid || p.VerificationStatus == provenance.VerificationUnavailable {
		return false
	}
	if r.Header.Get("X-Agent-Identity-Token") != "" && !p.IsVerifiedAgent() {
		return false
	}
	return !p.IsAgent() || p.ExpiresAt.IsZero() || time.Now().Before(p.ExpiresAt)
}

func (i *inbox) handleOperator(w http.ResponseWriter, r *http.Request, route string, c caller) bool {
	restricted := c.agent || c.present && !c.principal.IsHuman()
	if route == requests || strings.HasPrefix(route, requests+"/") {
		if restricted || r.Header.Get("X-Vrooli-Test-Mode") == "1" {
			refuse(w, 403, "Review requests from the operator workspace.")
		} else {
			i.handle(w, r, route)
		}
		return true
	}
	if restricted && adminWrite(route, r.Method) {
		refuse(w, 403, "Only the operator can change workspace preferences or storage.")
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
	if err != nil || json.Unmarshal(raw, &settings) != nil || settings == nil {
		refuse(w, 503, "Agent preferences unavailable.")
		return nil
	}
	if external {
		if settings["mcp"] != true || r.Method != "GET" || r.Header.Get("X-Vrooli-Test-Mode") == "1" {
			refuse(w, 403, "External guide access is off.")
			return nil
		}
	}
	return settings
}

func requestBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	if r.Body == nil || r.Method == http.MethodGet || r.Method == http.MethodHead {
		return nil, nil
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	if err == nil {
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	return body, err
}

func (i *inbox) authorize(w http.ResponseWriter, r *http.Request, route string, c caller, external bool) bool {
	settings := preferences(w, r, external)
	if settings == nil {
		return false
	}
	body, err := requestBody(w, r)
	if err != nil {
		refuse(w, 413, "Request too large.")
		return false
	}
	op, err := classify(r, route, body)
	if err != nil {
		refuse(w, 400, err.Error())
		return false
	}
	ask, err := op.reviewRequired(settings)
	if err != nil {
		refuse(w, 403, err.Error())
		return false
	}
	if !c.covers(r, route, op) {
		refuse(w, 403, "The delegated operation does not cover this action.")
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

// A local decision cannot expand the delegated operation.
func (c caller) covers(r *http.Request, route string, op operation) bool {
	p, principal, present := c.provenance, c.principal, c.present
	if p.Grant == nil && principal.Grant == nil {
		return true
	}
	ctx := r.Context()
	if !present && p.IsVerifiedAgent() {
		ctx = identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorAgent, Verified: true, Subject: p.RunID, Owner: p.Subject, Source: identity.SourceAgentProvenance, Scopes: p.Scopes, Grant: p.Grant, ExpiresAt: p.ExpiresAt})
	}
	for _, key := range op.keys {
		permission, known := permissions[key]
		if !known {
			return false
		}
		if _, err := authn.RequireOperation(ctx, "brand-manager:"+permission.effect, permission.operation, "brand-manager:"+strings.TrimPrefix(route, "/")); err != nil {
			return false
		}
	}
	return true
}

func (i *inbox) review(w http.ResponseWriter, r *http.Request, p provenance.Provenance, op operation, body []byte) bool {
	if !p.IsVerifiedAgent() {
		refuse(w, 428, "Operator review requires a verified Agent Manager run. Use the operator workspace.")
		return false
	}
	digest := sha256.New()
	fmt.Fprintf(digest, "%q %q %q %q %q %q", p.RunID, r.Method, r.URL.RequestURI(), r.Header.Get("Content-Type"), op.keys, op.subject)
	digest.Write(body)
	return i.check(w, fmt.Sprintf("%x", digest.Sum(nil)), p.RunID, op)
}
