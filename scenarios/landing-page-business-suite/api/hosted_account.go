package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/lpbsidentity"
	account "landing-page-business-suite-api/handlers/account"
	"landing-page-business-suite-api/internal/nativegrants"
)

// hostedInstallation is the operator registration for one installation
// principal. Scopes lists the grants it may request; empty means read-only.
// account:connect must be listed explicitly and is limited by product policy.
type hostedInstallation struct {
	Tenant       string   `json:"tenant"`
	Installation string   `json:"installation"`
	Scopes       []string `json:"scopes,omitempty"`
}

func (r hostedInstallation) valid() bool {
	for _, value := range []string{r.Tenant, r.Installation} {
		if value == "" || strings.TrimSpace(value) != value || len(value) > 256 {
			return false
		}
	}
	return true
}

func (r hostedInstallation) scopes() []string {
	if len(r.Scopes) == 0 {
		return []string{lpbsidentity.HostedScopeRead}
	}
	return r.Scopes
}

// permits reports whether the registration may request scope for client.
func (r hostedInstallation) permits(client, scope string) bool {
	return lpbsidentity.HostedScopeAllowed(client, scope) && slices.Contains(r.scopes(), scope)
}

func (r hostedInstallation) same(other hostedInstallation) bool {
	return r.Tenant == other.Tenant && r.Installation == other.Installation && slices.Equal(r.scopes(), other.scopes())
}

type hostedStore interface {
	ResolveHostedAccount(context.Context, nativegrants.HostedBinding, string) (string, error)
	BeginHosted(context.Context, nativegrants.HostedBinding, string) (nativegrants.HostedRequest, error)
	ResumeHosted(context.Context, nativegrants.HostedRequest, string, bool) (string, nativegrants.HostedSession, error)
	DisconnectHosted(context.Context, nativegrants.HostedBinding, string) error
}

func hostedRegistrations(legacy, shared string) map[string]hostedInstallation {
	result := map[string]hostedInstallation{}
	for i, raw := range []string{legacy, shared} {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var entries map[string]hostedInstallation
		if json.Unmarshal([]byte(raw), &entries) != nil {
			return nil
		}
		for source, registration := range entries {
			client := lpbsidentity.HostedClientFromSource(source)
			if client == "" || (i == 0 && client != "web-console") {
				continue
			}
			if !registration.valid() {
				return nil
			}
			for _, scope := range registration.Scopes {
				if !lpbsidentity.HostedScopeAllowed(client, scope) {
					return nil
				}
			}
			if old, ok := result[source]; ok && !old.same(registration) {
				return nil
			}
			result[source] = registration
		}
	}
	return result
}

func (s *Server) registerHostedDevices() {
	registrations := hostedRegistrations(resolveConfig("LPBS_HOSTED_WEB_CONSOLES"), resolveConfig("LPBS_HOSTED_INSTALLATIONS"))
	if s.nativeGrants == nil || s.servicePrincipalVerifier == nil || len(registrations) == 0 {
		return
	}
	s.router.HandleFunc(lpbsidentity.HostedAccountPath, hostedDevice(s.servicePrincipalVerifier, registrations, s.nativeGrants, s.hostedSummary)).Methods(http.MethodPost)
	for source := range registrations {
		if lpbsidentity.HostedClientFromSource(source) == "web-console" {
			s.hostedWebConsoleRegistered = true
			break
		}
	}
}

func hostedDevice(verifier authn.TokenVerifier, registrations map[string]hostedInstallation, store hostedStore, summary func(context.Context, string) (*lpbsidentity.HostedSummary, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		source, err := lpbsidentity.HostedAccount.VerifiedSource(ctx, verifier, r.Header)
		reg, ok := registrations[source]
		if err != nil || !ok || lpbsidentity.HostedClientFromSource(source) == "" || !reg.valid() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var in lpbsidentity.HostedRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if r.Method != http.MethodPost || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			w.WriteHeader(400)
			return
		}
		client, scope := lpbsidentity.HostedClientFromSource(source), in.Scope
		if scope == "" {
			scope = lpbsidentity.HostedScopeRead
		}
		if !lpbsidentity.HostedScopeAllowed(client, scope) {
			w.WriteHeader(400)
			return
		}
		if !reg.permits(client, scope) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		binding := nativegrants.HostedBinding{Client: client, Tenant: reg.Tenant, Installation: reg.Installation, Principal: in.Principal, Workspace: in.Workspace, Scope: scope}
		var out lpbsidentity.HostedResponse
		if scope != lpbsidentity.HostedScopeRead && (in.Action == "summary" || in.Action == "disconnect") {
			// A connected machine holds an ordinary customer session. It
			// refreshes and signs out through the customer session endpoints.
			w.WriteHeader(400)
			return
		}
		switch in.Action {
		case "begin":
			var req nativegrants.HostedRequest
			req, err = store.BeginHosted(ctx, binding, in.Challenge)
			out.Status, out.RequestID, out.ExpiresAt = "pending", req.ID, &req.ExpiresAt
		case "resume", "cancel":
			var session nativegrants.HostedSession
			out.Status, session, err = store.ResumeHosted(ctx, nativegrants.HostedRequest{ID: in.RequestID, HostedBinding: binding}, in.Verifier, in.Action == "cancel")
			if err == nil && out.Status == "consumed" {
				out.Secret, out.RefreshToken, out.ExpiresAt = session.Secret, session.RefreshToken, &session.ExpiresAt
			}
		case "summary":
			var subject string
			subject, err = store.ResolveHostedAccount(ctx, binding, in.Secret)
			if err == nil {
				out.Summary, err = summary(ctx, subject)
				if err == nil {
					// Recheck after commerce reads so a concurrent disconnect wins.
					var current string
					current, err = store.ResolveHostedAccount(ctx, binding, in.Secret)
					if err == nil && current != subject {
						err = nativegrants.ErrRejected
					}
					out.Status = "connected"
				}
			}
		case "disconnect":
			err = store.DisconnectHosted(ctx, binding, in.Secret)
			out.Status = "disconnected"
		default:
			w.WriteHeader(400)
			return
		}
		switch {
		case errors.Is(err, nativegrants.ErrRejected):
			w.WriteHeader(409)
		case errors.Is(err, nativegrants.ErrPollTooSoon):
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(429)
		case err != nil:
			w.WriteHeader(503)
		default:
			writeJSON(w, out)
		}
	}
}

func (s *Server) hostedSummary(ctx context.Context, subject string) (*lpbsidentity.HostedSummary, error) {
	user, err := s.userAuthService.GetUserByID(ctx, subject)
	if err != nil {
		return nil, err
	}
	if user == nil || user.ID != subject || !user.EmailVerified || strings.TrimSpace(user.Email) == "" {
		return nil, nativegrants.ErrRejected
	}
	membership, err := s.businessAccounts.ResolveForUser(ctx, user.ID, user.Email, "")
	if err != nil {
		return nil, err
	}
	return account.HostedSummary(ctx, s.accountService, user.Email, membership.ID)
}
