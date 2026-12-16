package auth

import (
	"log"

	"scenario-authenticator/internal/accounts"
	"scenario-authenticator/internal/module"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
)

// Module returns the AccountsService Connect-RPC contribution. The accounts
// schema (+ realms seed) is registered separately in modules.AllSchemas; this
// module owns only the transport mount.
func Module(svc *accounts.Service, logger *log.Logger) module.Module {
	connectPath, connectHandler := accountsconnect.NewAccountsServiceHandler(NewConnectHandler(Deps{
		Service: svc,
		Logger:  logger,
	}))
	return module.Module{
		Name: "auth",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
		},
		Endpoints: Endpoints,
	}
}

// Schema re-exports the accounts schema so the modules registry can collect it
// from this handler package uniformly with the other domains.
func Schema() string { return accounts.Schema() }

// Endpoints describes the AccountsService surface. Paths reference the generated
// *Procedure constants so renaming an RPC in accounts.proto breaks this at
// compile time; the global parity test asserts every RPC has exactly one entry.
var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "auth_register",
		Path:        accountsconnect.AccountsServiceRegisterProcedure,
		Method:      "POST",
		Summary:     "Register an account",
		Description: "Creates an account in a realm and returns it auto-signed-in (access + refresh token). Duplicate email yields already_exists; weak input yields invalid_argument.",
		Category:    "auth",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"email": "string (required)", "password": "string (required, >=8 chars, upper+lower+digit)",
			"username": "string", "realm": "string (default realm if empty)",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"account": "Account", "tokens": "TokenPair",
		}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Invalid email or weak password"},
			{Status: 409, Code: "already_exists", Description: "Email already registered in the realm"},
			{Status: 412, Code: "failed_precondition", Description: "MFA enrollment is required before a session can be issued"},
		},
		Examples: []module.Example{{Name: "Register", Curl: "curl http://localhost:${API_PORT}/vrooli.scenario_authenticator.v1.accounts.AccountsService/Register -H 'Content-Type: application/json' -d '{\"email\":\"a@b.co\",\"password\":\"Passw0rd\"}'"}},
	},
	{
		ID:          "auth_login",
		Path:        accountsconnect.AccountsServiceLoginProcedure,
		Method:      "POST",
		Summary:     "Sign in",
		Description: "Verifies credentials and issues a fresh access + refresh token after MFA when enrolled. Unknown account and wrong password both yield unauthenticated (anti-enumeration); a locked account yields permission_denied.",
		Category:    "auth",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"email": "string (required)", "password": "string (required)", "realm": "string", "totp_code": "string", "recovery_code": "string", "mfa_challenge": "string",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"account": "Account", "tokens": "TokenPair", "mfa_required": "bool", "mfa_challenge": "string",
		}},
		Errors: []module.ErrorDesc{
			{Status: 401, Code: "unauthenticated", Description: "Invalid email or password"},
			{Status: 403, Code: "permission_denied", Description: "Account temporarily locked"},
			{Status: 412, Code: "failed_precondition", Description: "MFA enrollment is required for this realm"},
		},
		Examples: []module.Example{{Name: "Login", Curl: "curl http://localhost:${API_PORT}/vrooli.scenario_authenticator.v1.accounts.AccountsService/Login -H 'Content-Type: application/json' -d '{\"email\":\"a@b.co\",\"password\":\"Passw0rd\"}'"}},
	},
	{
		ID:          "auth_refresh",
		Path:        accountsconnect.AccountsServiceRefreshProcedure,
		Method:      "POST",
		Summary:     "Rotate a refresh token",
		Description: "Rotates the presented refresh token single-use and mints a new access token. Replaying an already-rotated token revokes the whole token family (reuse detection) and yields unauthenticated.",
		Category:    "auth",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"refresh_token": "string (required)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"tokens": "TokenPair"}},
		Errors:      []module.ErrorDesc{{Status: 401, Code: "unauthenticated", Description: "Invalid or replayed refresh token"}},
		Examples:    []module.Example{{Name: "Refresh", Curl: "curl http://localhost:${API_PORT}/vrooli.scenario_authenticator.v1.accounts.AccountsService/Refresh -H 'Content-Type: application/json' -d '{\"refresh_token\":\"...\"}'"}},
	},
	{
		ID:          "auth_verify_decision",
		Path:        accountsconnect.AccountsServiceVerifyDecisionProcedure,
		Method:      "POST",
		Summary:     "Verify credentials for one decision",
		Description: "Verifies fresh password and any enrolled MFA without creating a login session. A successful response contains a short-lived proof bound to the supplied SHA-256 decision digest and no capability scopes.",
		Category:    "authorization",
		Request: &module.Schema{Type: "object", Properties: map[string]string{
			"credentials": "LoginRequest (required)", "decision_digest": "lowercase SHA-256 hex (required)",
		}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"proof": "short-lived decision-scoped proof", "mfa_required": "bool", "mfa_challenge": "string",
		}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "Credentials or decision digest are invalid"},
			{Status: 401, Code: "unauthenticated", Description: "Invalid email, password, or MFA code"},
			{Status: 403, Code: "permission_denied", Description: "Account temporarily locked"},
			{Status: 412, Code: "failed_precondition", Description: "MFA enrollment is required for this realm"},
		},
	},
	{
		ID:          "auth_change_password",
		Path:        accountsconnect.AccountsServiceChangePasswordProcedure,
		Method:      "POST",
		Summary:     "Change account password",
		Description: "Verifies the current password, stores a new Argon2id hash, revokes every live session, and records an audit event.",
		Category:    "auth",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)", "current_password": "string (required)", "new_password": "string (required, >=8 chars, upper+lower+digit)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"revoked_sessions": "int64"}},
		Errors: []module.ErrorDesc{
			{Status: 400, Code: "invalid_argument", Description: "New password does not meet policy"},
			{Status: 401, Code: "unauthenticated", Description: "Invalid access token or current password"},
		},
	},
	{
		ID:          "auth_logout",
		Path:        accountsconnect.AccountsServiceLogoutProcedure,
		Method:      "POST",
		Summary:     "Sign out",
		Description: "Blacklists the access token until its own expiry and revokes the caller's sessions. Idempotent.",
		Category:    "auth",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{}},
		Examples:    []module.Example{{Name: "Logout", Curl: "curl http://localhost:${API_PORT}/vrooli.scenario_authenticator.v1.accounts.AccountsService/Logout -H 'Content-Type: application/json' -d '{\"access_token\":\"...\"}'"}},
	},
	{
		ID:          "auth_validate",
		Path:        accountsconnect.AccountsServiceValidateProcedure,
		Method:      "POST",
		Summary:     "Validate an access token",
		Description: "Verifies an access token server-side (signature, expiry, issuer, realm aud, not blacklisted) and returns its claims. Relying parties should prefer local JWKS verification; this is for callers that cannot verify locally.",
		Category:    "auth",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"valid": "bool", "user_id": "string", "email": "string", "roles": "array<string>", "scopes": "array<string>", "realm": "string", "expires_at": "timestamp",
		}},
		Examples: []module.Example{{Name: "Validate", Curl: "curl http://localhost:${API_PORT}/vrooli.scenario_authenticator.v1.accounts.AccountsService/Validate -H 'Content-Type: application/json' -d '{\"access_token\":\"...\"}'"}},
	},
	{
		ID:          "auth_grant_scope",
		Path:        accountsconnect.AccountsServiceGrantScopeProcedure,
		Method:      "POST",
		Summary:     "Grant a principal scope",
		Description: "Assigns an opaque scope to the authenticated principal and records an audit event.",
		Category:    "authorization",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)", "principal_id": "string", "scope": "string (required)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"principal_id": "string", "scopes": "array<string>"}},
		Errors:      []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Scope must not be empty"}, {Status: 401, Code: "unauthenticated", Description: "Invalid access token"}},
	},
	{
		ID:          "auth_revoke_scope",
		Path:        accountsconnect.AccountsServiceRevokeScopeProcedure,
		Method:      "POST",
		Summary:     "Revoke a principal scope",
		Description: "Removes an opaque scope from the authenticated principal and records an audit event.",
		Category:    "authorization",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)", "principal_id": "string", "scope": "string (required)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"principal_id": "string", "scopes": "array<string>"}},
		Errors:      []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Scope must not be empty"}, {Status: 401, Code: "unauthenticated", Description: "Invalid access token"}},
	},
	{
		ID:          "auth_list_scopes",
		Path:        accountsconnect.AccountsServiceListScopesProcedure,
		Method:      "POST",
		Summary:     "List principal scopes",
		Description: "Lists opaque scopes assigned to the authenticated principal.",
		Category:    "authorization",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)", "principal_id": "string"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"principal_id": "string", "scopes": "array<string>"}},
		Errors:      []module.ErrorDesc{{Status: 401, Code: "unauthenticated", Description: "Invalid access token"}},
	},
	{
		ID:          "auth_set_roles",
		Path:        accountsconnect.AccountsServiceSetRolesProcedure,
		Method:      "POST",
		Summary:     "Replace principal roles",
		Description: "Replaces coarse realm roles. Only administrators may target another principal, and the last realm administrator cannot remove its own administrator role.",
		Category:    "authorization",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)", "principal_id": "string", "roles": "array<string> (required)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "email": "string", "roles": "array<string>", "realm": "string"}},
		Errors: []module.ErrorDesc{
			{Status: 401, Code: "unauthenticated", Description: "Invalid access token or unauthorized target"},
			{Status: 412, Code: "failed_precondition", Description: "The operation would remove the last realm administrator"},
		},
	},
	{
		ID:          "auth_link_machine_account",
		Path:        accountsconnect.AccountsServiceLinkMachineAccountProcedure,
		Method:      "POST",
		Summary:     "Link a local machine principal",
		Description: "Binds the signed-in account to a machine and opaque local principal. A default binding is required for password-free exchange.",
		Category:    "auth",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)", "machine_id": "string (required)", "local_principal": "string (required)", "realm": "string", "is_default": "bool"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"machine_id": "string", "local_principal": "string", "account_id": "string", "realm": "string", "is_default": "bool", "linked_at": "timestamp"}},
		Errors:      []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Invalid machine binding"}, {Status: 401, Code: "unauthenticated", Description: "Invalid access token"}},
	},
	{
		ID:          "auth_revoke_machine_account",
		Path:        accountsconnect.AccountsServiceRevokeMachineAccountProcedure,
		Method:      "POST",
		Summary:     "Revoke a machine binding",
		Description: "Removes the caller's machine binding, or a selected account binding for an administrator. The operation is idempotent and audited.",
		Category:    "auth",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)", "machine_id": "string (required)", "local_principal": "string (required)", "principal_id": "string"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"revoked_count": "int64"}},
		Errors:      []module.ErrorDesc{{Status: 401, Code: "unauthenticated", Description: "Invalid access token or unauthorized target"}},
	},
	{
		ID:          "auth_exchange_machine_principal",
		Path:        accountsconnect.AccountsServiceExchangeMachinePrincipalProcedure,
		Method:      "POST",
		Summary:     "Exchange a local principal for a token",
		Description: "Local Unix-socket-only exchange of a kernel-verified principal for a normal short-lived access and refresh token.",
		Category:    "auth",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"machine_id": "string (required)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"account": "Account", "tokens": "TokenPair"}},
		Errors:      []module.ErrorDesc{{Status: 401, Code: "unauthenticated", Description: "Unbound or unverified local principal"}, {Status: 412, Code: "failed_precondition", Description: "Ambiguous default binding"}},
	},
	{
		ID:          "auth_issue_break_glass",
		Path:        accountsconnect.AccountsServiceIssueBreakGlassProcedure,
		Method:      "POST",
		Summary:     "Issue a short-lived break-glass credential",
		Description: "Issues an offline-verifiable credential from provisioned owner-only material, bounded by the account's current scopes.",
		Category:    "auth",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)", "scopes": "array<string>"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"credential": "string", "expires_at": "int64"}},
		Errors:      []module.ErrorDesc{{Status: 401, Code: "unauthenticated", Description: "Invalid access token or unavailable provision"}, {Status: 400, Code: "invalid_argument", Description: "Requested scope exceeds account ceiling"}},
	},
	{
		ID:          "auth_issue_service_principal",
		Path:        accountsconnect.AccountsServiceIssueServicePrincipalProcedure,
		Method:      "POST",
		Summary:     "Issue or rotate a service-principal credential",
		Description: "A verified human named as a profile issuer (or a realm administrator) mints the credential for an operator-configured service principal. Audience and scopes come only from the profile. The credential is stored in the credential authority and never returned.",
		Category:    "auth",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string (required)", "name": "string (required)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"name": "string", "audience": "string", "scopes": "array<string>", "credential_identity": "string", "credential_field": "string", "issued_at": "timestamp"}},
		Errors:      []module.ErrorDesc{{Status: 403, Code: "permission_denied", Description: "Caller is not a verified authorized issuer"}, {Status: 404, Code: "not_found", Description: "No profile names this principal"}, {Status: 503, Code: "unavailable", Description: "Credential authority unavailable"}},
	},
	{
		ID: "auth_mint_session_delegation", Path: accountsconnect.AccountsServiceMintSessionDelegationProcedure, Method: "POST", Category: "auth",
		Summary:  "Mint a session-bound delegation from verified operator proof",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string", "wc_session_id": "string", "resource": "string"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"delegation_token": "string", "expires_at": "timestamp"}},
	},
	{
		ID:          "auth_exchange_service_credential",
		Path:        accountsconnect.AccountsServiceExchangeServiceCredentialProcedure,
		Method:      "POST",
		Summary:     "Exchange a service credential for a short-lived service token",
		Description: "Returns an access token with actor_kind service, bound to the principal's single resource audience and fixed scopes. No refresh token is issued.",
		Category:    "auth",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"credential": "string (required)"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"access_token": "string", "access_token_expires_at": "timestamp", "audience": "string", "subject": "string", "scopes": "array<string>"}},
		Errors:      []module.ErrorDesc{{Status: 401, Code: "unauthenticated", Description: "Credential is not the currently issued one, or the principal is revoked/unconfigured"}},
	},
}
