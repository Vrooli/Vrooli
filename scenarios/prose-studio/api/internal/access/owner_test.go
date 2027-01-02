package access

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
)

const auditPath = "/api/v1/studio/manuscript/audit"

type fixedProvider struct {
	source    identity.AuthSource
	principal identity.Principal
}

func (p fixedProvider) Source() identity.AuthSource { return p.source }
func (p fixedProvider) VerifyRequest(context.Context, *http.Request) (identity.Principal, error) {
	return p.principal, nil
}

func auditRequest() *http.Request {
	r := httptest.NewRequest(http.MethodPost, "http://localhost"+auditPath, strings.NewReader(`{}`))
	r.RemoteAddr = "127.0.0.1:5678"
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return r
}

func TestManuscriptAuditAccessBoundary(t *testing.T) {
	calls := 0
	h := Workspace(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusNoContent)
	}))

	// Local use without an identity header remains the owner's positive path.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, auditRequest())
	if w.Code != http.StatusNoContent || calls != 1 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("local positive path: code=%d calls=%d", w.Code, calls)
	}

	for name, edit := range map[string]func(*http.Request){
		"agent identity token": func(r *http.Request) { r.Header.Set("X-Agent-Identity-Token", "fixture-agent") },
		"agent operation token": func(r *http.Request) {
			r.Header.Set("X-Agent-Operation-Token", "fixture-operation")
		},
		"empty agent header":     func(r *http.Request) { r.Header.Set("X-Agent-Identity-Token", "") },
		"cross-site":             func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"forwarded address":      func(r *http.Request) { r.Header.Set("X-Forwarded-For", "203.0.113.3") },
		"external host":          func(r *http.Request) { r.Host, r.URL.Host = "prose.example", "prose.example" },
		"forged bearer identity": func(r *http.Request) { r.Header.Set("Authorization", "Bearer forged") },
	} {
		calls = 0
		w := httptest.NewRecorder()
		r := auditRequest()
		edit(r)
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || calls != 0 || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: code=%d calls=%d body=%s", name, w.Code, calls, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"code":"permission_denied"`) {
			t.Errorf("%s: body=%s", name, w.Body.String())
		}
	}
}

func TestManuscriptAuditOwnerIdentityAndAgentPrincipal(t *testing.T) {
	owner := identity.Principal{
		Kind: identity.ActorHuman, Verified: true, Subject: "owner-1",
		Source: identity.SourceScenarioAuthenticator, Roles: []string{"owner"},
		AuthenticationMethods: []string{"pwd"}, ExpiresAt: time.Now().Add(time.Hour),
	}
	ownerReq := auditRequest()
	ownerReq.Header.Set("Authorization", "Bearer fixture-owner")
	ownerConfig := authn.Config{Providers: []authn.Provider{fixedProvider{identity.SourceScenarioAuthenticator, owner}}}
	if !Permitted(ownerConfig, ownerReq, "prose-studio:write") {
		t.Fatal("verified installation owner must be admitted")
	}

	agent := identity.Principal{
		Kind: identity.ActorAgent, Verified: true, Subject: "run-1", Owner: "owner-1",
		Source: identity.SourceAgentProvenance, Scopes: []string{"prose-studio:write"},
		ExpiresAt: time.Now().Add(time.Hour),
	}
	agentReq := auditRequest()
	agentReq.Header.Set("Authorization", "Bearer fixture-agent")
	agentConfig := authn.Config{Providers: []authn.Provider{fixedProvider{identity.SourceAgentProvenance, agent}}}
	if Permitted(agentConfig, agentReq, "prose-studio:write") {
		t.Fatal("agent principal must not be promoted to installation owner")
	}
}

func TestManuscriptAuditDeniesVerifiedAgentWithScopeAndGrant(t *testing.T) {
	calls := 0
	verifyCalls := 0
	verifier := provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		verifyCalls++
		if token != "fixture-verified-agent" {
			return &cliutil.VerifyResult{Valid: false}, nil
		}
		expires := time.Now().Add(time.Hour)
		grant := `{"id":"fixture-grant","policy":"manuscript-audit","approver":"owner-1","operations":["manuscript.audit"],"targets":["prose-studio:manuscript/audit"],"expires_at":"` + expires.UTC().Format(time.RFC3339Nano) + `"}`
		return &cliutil.VerifyResult{
			Valid: true,
			Claims: &cliutil.VerifiedClaims{
				RunID: "run-audit", Subject: "owner-1", ProfileKey: "fixture-profile",
				Scopes: []string{"prose-studio:write"}, ExpiresAt: expires.Unix(),
				Meta: map[string]string{"operation_grant": grant},
			},
		}, nil
	})
	h := provenance.Middleware(verifier)(Workspace(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusNoContent)
	})))

	for name, headers := range map[string]map[string]string{
		"verified baseline": {"X-Agent-Identity-Token": "fixture-verified-agent"},
		"paired operation":  {"X-Agent-Identity-Token": "fixture-verified-agent", "X-Agent-Operation-Token": "fixture-operation"},
		"invalid baseline":  {"X-Agent-Identity-Token": "fixture-invalid-agent"},
	} {
		calls = 0
		r := auditRequest()
		for key, value := range headers {
			r.Header.Set(key, value)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || calls != 0 {
			t.Errorf("%s: code=%d calls=%d body=%s", name, w.Code, calls, w.Body.String())
		}
	}
	if verifyCalls == 0 {
		t.Fatal("agent tokens must be verified before the access boundary denies them")
	}
}
