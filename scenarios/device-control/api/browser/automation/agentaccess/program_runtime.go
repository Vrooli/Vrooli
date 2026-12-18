package agentaccess

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/browserworkflow"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

var ProgramRuntimeRole = browserworkflow.ProgramRuntimeRole
var errProgramRuntimeDenied = errors.New("program workflow delegation denied")

// AdmitProgramRuntime authenticates the named calling service on exact unary
// routes only. The agent proof accompanies the delegated request. It is NOT
// the service's authority. Each typed handler resolves the requested object's
// project and asks Agent Manager for the run's current grant on that project.
func AdmitProgramRuntime(r *http.Request, verifier authn.TokenVerifier) (*http.Request, error) {
	if verifier == nil || r == nil || r.Method != http.MethodPost || r.URL == nil ||
		r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" ||
		r.URL.EscapedPath() != r.URL.Path || !browserworkflow.AllowsProcedure(r.URL.Path) {
		return nil, errProgramRuntimeDenied
	}
	oneProof := func(name, prefix string) string {
		values := r.Header.Values(name)
		if len(values) != 1 {
			return ""
		}
		value, found := strings.CutPrefix(values[0], prefix)
		if !found || len(value) > 16<<10 || strings.ContainsAny(value, ", \t\r\n") {
			return ""
		}
		return value
	}
	serviceToken := oneProof("Authorization", "Bearer ")
	identityToken := oneProof("X-Agent-Identity-Token", "")
	grant := oneProof("X-Vrooli-Browser-Grant-Receipt", "")
	if serviceToken == "" || identityToken == "" || grant == "" {
		return nil, errProgramRuntimeDenied
	}
	principal, err := verifier.Verify(r.Context(), serviceToken)
	if err != nil || principal.Issuer != "scenario-authenticator" {
		return nil, errProgramRuntimeDenied
	}
	source, err := ProgramRuntimeRole.Source(principal)
	if err != nil || source != browserworkflow.ProgramRuntime {
		return nil, errProgramRuntimeDenied
	}
	ctx := identity.WithPrincipal(r.Context(), principal)
	ctx = WithBrowserAgentCredentials(ctx, identityToken, grant)
	// Do not expose credentials to later headers, redirects or handler logs.
	admitted := r.Clone(ctx)
	admitted.Header.Del("Authorization")
	admitted.Header.Del("X-Agent-Identity-Token")
	admitted.Header.Del("X-Vrooli-Browser-Grant-Receipt")
	return admitted, nil
}

// AuthorizeWorkflowObservation resolves the run's live managed grant. The
// session manager performs pre-open admission and applies the broker's
// metered policy to every action. Project access alone cannot launch a browser.
func (a *AgentManagerProjectScopeAuthorizer) AuthorizeWorkflowObservation(ctx context.Context, target string, actions int) (*sessionpermission.ManagedSession, error) {
	if a == nil || a.RunContext == nil || actions < 1 {
		return nil, errProgramRuntimeDenied
	}
	run := *a.RunContext
	client := &http.Client{Timeout: 10 * time.Second}
	if run.Client != nil {
		*client = *run.Client
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	run.Client = client
	trusted, err := run.ResolveBrowserOpen(ctx)
	if err != nil {
		return nil, errProgramRuntimeDenied
	}
	resolver := &AgentManagerProfileResolver{RunContext: &run, ByteBudgetVerifier: a.ByteBudgetVerifier}
	profile, policy, err := resolver.resolve(ctx, trusted.PermissionRef, trusted.CallerID)
	if err != nil || profile.ProfileMode != "fresh" || !profile.View || !profile.AllowsURL(target) ||
		profile.MaxActions < int64(actions) || (profile.MaxBytes > 0 && a.ByteBudgetVerifier == nil) {
		return nil, errProgramRuntimeDenied
	}
	return &sessionpermission.ManagedSession{
		Profile: profile, Caller: &run,
		Open:           sessionpermission.OpenRequest{Backend: sessionpermission.BackendManaged, ProfileID: trusted.PermissionRef, InitialURL: target, GrantReceipt: trusted.GrantReceipt},
		OpenAuthorizer: &AgentManagerOpenAuthorizer{BaseURL: run.BaseURL, Client: client, Context: &run},
		Authorizer:     &sessionAuthorizer{resolver: resolver, caller: &run, permissionRef: trusted.PermissionRef, profile: profile, policy: policy, expectedCallerID: trusted.CallerID},
	}, nil
}
