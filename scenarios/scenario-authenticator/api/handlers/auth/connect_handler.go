// Package auth implements the AccountsService Connect-RPC surface (register,
// login, change-password, refresh, logout, validate) over the accounts.Service orchestrator. It
// is the typed transport edge: it maps the service's domain errors to Connect
// codes and translates between the proto wire types and the domain types.
package auth

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"

	"scenario-authenticator/internal/accounts"
	"scenario-authenticator/internal/authorization"
	"scenario-authenticator/internal/localexchange"
)

// Deps wires the AccountsService handler.
type Deps struct {
	Service *accounts.Service
	Logger  *log.Logger
}

type connectHandler struct {
	deps Deps
}

// NewConnectHandler constructs the AccountsService handler.
func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	return &connectHandler{deps: d}
}

func (h *connectHandler) Register(ctx context.Context, req *connect.Request[accountsv1.RegisterRequest]) (*connect.Response[accountsv1.RegisterResponse], error) {
	res, err := h.deps.Service.Register(ctx, accounts.RegisterParams{
		Email: req.Msg.GetEmail(), Password: req.Msg.GetPassword(),
		Username: req.Msg.GetUsername(), Realm: req.Msg.GetRealm(), Resource: req.Msg.GetResource(),
	}, metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("Register", err)
	}
	response := connect.NewResponse(&accountsv1.RegisterResponse{
		Account: accountToProto(res.Account),
		Tokens:  tokensToProto(res),
	})
	setAuthCookies(response, req.Header(), res)
	return response, nil
}

func (h *connectHandler) Login(ctx context.Context, req *connect.Request[accountsv1.LoginRequest]) (*connect.Response[accountsv1.LoginResponse], error) {
	res, err := h.deps.Service.Login(ctx, accounts.LoginParams{
		Email: req.Msg.GetEmail(), Password: req.Msg.GetPassword(), Realm: req.Msg.GetRealm(), Resource: req.Msg.GetResource(),
		TOTPCode: req.Msg.GetTotpCode(), RecoveryCode: req.Msg.GetRecoveryCode(), MFAChallenge: req.Msg.GetMfaChallenge(),
	}, metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("Login", err)
	}
	response := connect.NewResponse(&accountsv1.LoginResponse{
		Account: accountToProto(res.Account), Tokens: tokensToProto(res),
		MfaRequired: res.MFARequired, MfaChallenge: res.MFAChallenge,
	})
	setAuthCookies(response, req.Header(), res)
	return response, nil
}

func (h *connectHandler) VerifyDecision(ctx context.Context, req *connect.Request[accountsv1.VerifyDecisionRequest]) (*connect.Response[accountsv1.VerifyDecisionResponse], error) {
	credentials := req.Msg.GetCredentials()
	if credentials == nil {
		return nil, h.toConnectErr("VerifyDecision", accounts.InvalidInputError{Msg: "credentials are required"})
	}
	result, err := h.deps.Service.VerifyDecision(ctx, accounts.LoginParams{
		Email: credentials.GetEmail(), Password: credentials.GetPassword(), Realm: credentials.GetRealm(),
		TOTPCode: credentials.GetTotpCode(), RecoveryCode: credentials.GetRecoveryCode(), MFAChallenge: credentials.GetMfaChallenge(),
	}, req.Msg.GetDecisionDigest(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("VerifyDecision", err)
	}
	return connect.NewResponse(&accountsv1.VerifyDecisionResponse{
		Proof: result.AccessToken, MfaRequired: result.MFARequired, MfaChallenge: result.MFAChallenge,
	}), nil
}

func (h *connectHandler) ChangePassword(ctx context.Context, req *connect.Request[accountsv1.ChangePasswordRequest]) (*connect.Response[accountsv1.ChangePasswordResponse], error) {
	revoked, err := h.deps.Service.ChangePassword(ctx, req.Msg.GetAccessToken(), req.Msg.GetCurrentPassword(), req.Msg.GetNewPassword(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("ChangePassword", err)
	}
	return connect.NewResponse(&accountsv1.ChangePasswordResponse{RevokedSessions: int64(revoked)}), nil
}

func (h *connectHandler) Refresh(ctx context.Context, req *connect.Request[accountsv1.RefreshRequest]) (*connect.Response[accountsv1.RefreshResponse], error) {
	res, err := h.deps.Service.Refresh(ctx, req.Msg.GetRefreshToken(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("Refresh", err)
	}
	response := connect.NewResponse(&accountsv1.RefreshResponse{Tokens: tokensToProto(res)})
	setAuthCookies(response, req.Header(), res)
	return response, nil
}

func (h *connectHandler) Logout(ctx context.Context, req *connect.Request[accountsv1.LogoutRequest]) (*connect.Response[accountsv1.LogoutResponse], error) {
	if err := h.deps.Service.Logout(ctx, req.Msg.GetAccessToken(), metaFrom(req)); err != nil {
		return nil, h.toConnectErr("Logout", err)
	}
	response := connect.NewResponse(&accountsv1.LogoutResponse{})
	clearAuthCookies(response)
	return response, nil
}

func (h *connectHandler) Validate(ctx context.Context, req *connect.Request[accountsv1.ValidateRequest]) (*connect.Response[accountsv1.ValidateResponse], error) {
	vt, ok, err := h.deps.Service.Validate(ctx, req.Msg.GetAccessToken())
	if err != nil {
		return nil, h.toConnectErr("Validate", err)
	}
	resp := &accountsv1.ValidateResponse{Valid: ok}
	if ok {
		resp.UserId = vt.UserID
		resp.Email = vt.Email
		resp.Roles = vt.Roles
		resp.Scopes = vt.Scopes
		resp.Realm = vt.Realm
		resp.Audience = vt.Audience
		if !vt.ExpiresAt.IsZero() {
			resp.ExpiresAt = timestamppb.New(vt.ExpiresAt)
		}
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) GrantScope(ctx context.Context, req *connect.Request[accountsv1.GrantScopeRequest]) (*connect.Response[accountsv1.ScopeResponse], error) {
	principalID, err := h.deps.Service.PrincipalID(ctx, req.Msg.GetAccessToken(), req.Msg.GetPrincipalId())
	if err != nil {
		return nil, h.toConnectErr("GrantScope", err)
	}
	scopes, err := h.deps.Service.GrantScope(ctx, req.Msg.GetAccessToken(), principalID, req.Msg.GetScope(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("GrantScope", err)
	}
	return connect.NewResponse(&accountsv1.ScopeResponse{PrincipalId: principalID, Scopes: scopes}), nil
}

func (h *connectHandler) RevokeScope(ctx context.Context, req *connect.Request[accountsv1.RevokeScopeRequest]) (*connect.Response[accountsv1.ScopeResponse], error) {
	principalID, err := h.deps.Service.PrincipalID(ctx, req.Msg.GetAccessToken(), req.Msg.GetPrincipalId())
	if err != nil {
		return nil, h.toConnectErr("RevokeScope", err)
	}
	scopes, err := h.deps.Service.RevokeScope(ctx, req.Msg.GetAccessToken(), principalID, req.Msg.GetScope(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("RevokeScope", err)
	}
	return connect.NewResponse(&accountsv1.ScopeResponse{PrincipalId: principalID, Scopes: scopes}), nil
}

func (h *connectHandler) ListScopes(ctx context.Context, req *connect.Request[accountsv1.ListScopesRequest]) (*connect.Response[accountsv1.ListScopesResponse], error) {
	principalID, err := h.deps.Service.PrincipalID(ctx, req.Msg.GetAccessToken(), req.Msg.GetPrincipalId())
	if err != nil {
		return nil, h.toConnectErr("ListScopes", err)
	}
	scopes, err := h.deps.Service.ListScopes(ctx, req.Msg.GetAccessToken(), principalID)
	if err != nil {
		return nil, h.toConnectErr("ListScopes", err)
	}
	return connect.NewResponse(&accountsv1.ListScopesResponse{PrincipalId: principalID, Scopes: scopes}), nil
}

func (h *connectHandler) SetRoles(ctx context.Context, req *connect.Request[accountsv1.SetRolesRequest]) (*connect.Response[accountsv1.Account], error) {
	account, err := h.deps.Service.SetRoles(ctx, req.Msg.GetAccessToken(), req.Msg.GetPrincipalId(), req.Msg.GetRoles(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("SetRoles", err)
	}
	return connect.NewResponse(accountToProto(account)), nil
}

func (h *connectHandler) LinkMachineAccount(ctx context.Context, req *connect.Request[accountsv1.LinkMachineAccountRequest]) (*connect.Response[accountsv1.LinkMachineAccountResponse], error) {
	binding, err := h.deps.Service.LinkMachineAccount(ctx, req.Msg.GetAccessToken(), req.Msg.GetMachineId(), req.Msg.GetLocalPrincipal(), req.Msg.GetRealm(), req.Msg.GetIsDefault(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("LinkMachineAccount", err)
	}
	return connect.NewResponse(&accountsv1.LinkMachineAccountResponse{
		MachineId: binding.MachineID, LocalPrincipal: binding.LocalPrincipal,
		AccountId: binding.AccountID, Realm: binding.RealmID, IsDefault: binding.IsDefault,
		LinkedAt: timestamppb.New(binding.LinkedAt),
	}), nil
}

func (h *connectHandler) RevokeMachineAccount(ctx context.Context, req *connect.Request[accountsv1.RevokeMachineAccountRequest]) (*connect.Response[accountsv1.RevokeMachineAccountResponse], error) {
	count, err := h.deps.Service.RevokeMachineAccount(ctx, req.Msg.GetAccessToken(), req.Msg.GetMachineId(), req.Msg.GetLocalPrincipal(), req.Msg.GetPrincipalId(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("RevokeMachineAccount", err)
	}
	return connect.NewResponse(&accountsv1.RevokeMachineAccountResponse{RevokedCount: int64(count)}), nil
}

func (h *connectHandler) ExchangeMachinePrincipal(ctx context.Context, req *connect.Request[accountsv1.ExchangeMachinePrincipalRequest]) (*connect.Response[accountsv1.LoginResponse], error) {
	principal, ok := localexchange.PeerPrincipal(ctx)
	if !ok {
		return nil, h.toConnectErr("ExchangeMachinePrincipal", accounts.ErrMachineExchangeRefused)
	}
	res, err := h.deps.Service.ExchangeMachinePrincipal(ctx, req.Msg.GetMachineId(), principal.String(), req.Msg.GetResource(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("ExchangeMachinePrincipal", err)
	}
	return connect.NewResponse(&accountsv1.LoginResponse{Account: accountToProto(res.Account), Tokens: tokensToProto(res)}), nil
}

func (h *connectHandler) IssueBreakGlass(ctx context.Context, req *connect.Request[accountsv1.IssueBreakGlassRequest]) (*connect.Response[accountsv1.IssueBreakGlassResponse], error) {
	token, expiresAt, err := h.deps.Service.IssueBreakGlass(ctx, req.Msg.GetAccessToken(), req.Msg.GetScopes(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("IssueBreakGlass", err)
	}
	return connect.NewResponse(&accountsv1.IssueBreakGlassResponse{Credential: token, ExpiresAt: expiresAt.Unix()}), nil
}

func (h *connectHandler) IssueServicePrincipal(ctx context.Context, req *connect.Request[accountsv1.IssueServicePrincipalRequest]) (*connect.Response[accountsv1.IssueServicePrincipalResponse], error) {
	res, err := h.deps.Service.IssueServicePrincipal(ctx, req.Msg.GetAccessToken(), req.Msg.GetName(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("IssueServicePrincipal", err)
	}
	return connect.NewResponse(&accountsv1.IssueServicePrincipalResponse{
		Name: res.Name, Audience: res.Audience, Scopes: res.Scopes,
		CredentialIdentity: res.CredentialIdentity, CredentialField: res.CredentialField,
		IssuedAt: timestamppb.New(res.IssuedAt),
	}), nil
}

func (h *connectHandler) ExchangeServiceCredential(ctx context.Context, req *connect.Request[accountsv1.ExchangeServiceCredentialRequest]) (*connect.Response[accountsv1.ExchangeServiceCredentialResponse], error) {
	res, err := h.deps.Service.ExchangeServiceCredential(ctx, req.Msg.GetCredential(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("ExchangeServiceCredential", err)
	}
	return connect.NewResponse(&accountsv1.ExchangeServiceCredentialResponse{
		AccessToken: res.AccessToken, AccessTokenExpiresAt: timestamppb.New(res.ExpiresAt),
		Audience: res.Audience, Subject: res.Subject, Scopes: res.Scopes,
	}), nil
}

func (h *connectHandler) MintSessionDelegation(ctx context.Context, req *connect.Request[accountsv1.MintSessionDelegationRequest]) (*connect.Response[accountsv1.MintSessionDelegationResponse], error) {
	token, expiresAt, err := h.deps.Service.MintSessionDelegation(ctx, req.Msg.GetAccessToken(), req.Msg.GetWcSessionId(), req.Msg.GetResource(), metaFrom(req))
	if err != nil {
		return nil, h.toConnectErr("MintSessionDelegation", err)
	}
	return connect.NewResponse(&accountsv1.MintSessionDelegationResponse{
		DelegationToken: token, ExpiresAt: timestamppb.New(expiresAt),
	}), nil
}

// toConnectErr maps the service's domain errors to Connect codes. Login/refresh
// failures collapse to a single code+message (anti-enumeration); unexpected
// errors are logged and surfaced as Internal without leaking detail.
func (h *connectHandler) toConnectErr(op string, err error) error {
	var limited *accounts.ExchangeRateLimitedError
	switch {
	case errors.As(err, &limited):
		result := connect.NewError(connect.CodeResourceExhausted, limited)
		result.Meta().Set("Retry-After", strconv.Itoa(int((limited.RetryAfter+time.Second-1)/time.Second)))
		return result
	case errors.Is(err, accounts.ErrRefreshUnavailable), errors.Is(err, accounts.ErrExchangeLimitUnavailable):
		return connect.NewError(connect.CodeUnavailable, errors.New("authentication state unavailable"))
	case errors.Is(err, accounts.ErrEmailTaken):
		return connect.NewError(connect.CodeAlreadyExists, errors.New("email already registered"))
	case errors.Is(err, accounts.ErrInvalidCredentials):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("invalid email or password"))
	case errors.Is(err, accounts.ErrRefreshRejected):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("refresh token rejected"))
	case errors.Is(err, accounts.ErrAccountLocked):
		return connect.NewError(connect.CodePermissionDenied, accounts.ErrAccountLocked)
	case errors.Is(err, accounts.ErrMFARequired):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("multi-factor authentication enrollment is required"))
	case errors.Is(err, accounts.ErrMFACode):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("multi-factor authentication code is invalid"))
	case errors.Is(err, authorization.ErrInvalidScope):
		return connect.NewError(connect.CodeInvalidArgument, errors.New("scope must not be empty"))
	case errors.Is(err, authorization.ErrPrincipalNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("principal not found"))
	case errors.Is(err, accounts.ErrMachineBindingNotFound), errors.Is(err, accounts.ErrMachineExchangeRefused):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("local principal is not linked"))
	case errors.Is(err, accounts.ErrMachineBindingAmbiguous):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("local principal has multiple default bindings"))
	case errors.Is(err, accounts.ErrMachineBindingInvalid):
		return connect.NewError(connect.CodeInvalidArgument, errors.New("invalid machine binding"))
	case errors.Is(err, accounts.ErrServicePrincipalForbidden):
		return connect.NewError(connect.CodePermissionDenied, accounts.ErrServicePrincipalForbidden)
	case errors.Is(err, accounts.ErrServicePrincipalUnknown):
		return connect.NewError(connect.CodeNotFound, accounts.ErrServicePrincipalUnknown)
	case errors.Is(err, accounts.ErrServiceCredentialRejected):
		return connect.NewError(connect.CodeUnauthenticated, accounts.ErrServiceCredentialRejected)
	case errors.Is(err, accounts.ErrServiceCustodyUnavailable):
		return connect.NewError(connect.CodeUnavailable, accounts.ErrServiceCustodyUnavailable)
	// An invalid argument, so an app's sign-in form shows these words.
	case errors.Is(err, accounts.ErrFirstOwnerNeedsProof):
		return connect.NewError(connect.CodeInvalidArgument, accounts.ErrFirstOwnerNeedsProof)
	case errors.Is(err, accounts.ErrAdministrationRefused):
		return connect.NewError(connect.CodePermissionDenied, accounts.ErrAdministrationRefused)
	case errors.Is(err, accounts.ErrLastAdministrator):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("cannot remove the last realm administrator"))
	}
	var inputErr accounts.InvalidInputError
	if errors.As(err, &inputErr) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New(inputErr.Msg))
	}
	h.deps.Logger.Printf("auth.%s: %v", op, err)
	return connect.NewError(connect.CodeInternal, errors.New("internal error"))
}

func accountToProto(a accounts.Account) *accountsv1.Account {
	pa := &accountsv1.Account{
		Id: a.ID, Email: a.Email, Username: a.Username, Roles: a.Roles,
		Scopes: a.Scopes,
		Realm:  a.RealmID, EmailVerified: a.EmailVerified,
	}
	if !a.CreatedAt.IsZero() {
		pa.CreatedAt = timestamppb.New(a.CreatedAt)
	}
	return pa
}

func tokensToProto(r accounts.AuthResult) *accountsv1.TokenPair {
	tp := &accountsv1.TokenPair{AccessToken: r.AccessToken, RefreshToken: r.RefreshToken, Audience: r.Audience}
	if !r.AccessExpiresAt.IsZero() {
		tp.AccessTokenExpiresAt = timestamppb.New(r.AccessExpiresAt)
	}
	return tp
}

const (
	accessCookieName  = "vrooli_access_token"
	refreshCookieName = "vrooli_refresh_token"
	refreshCookieAge  = 7 * 24 * 60 * 60
)

// setAuthCookies gives same-origin browsers an HttpOnly session path. The
// token fields remain in the typed response for CLI and existing API clients;
// the browser UI deliberately does not copy them into JavaScript storage.
func setAuthCookies[T any](response *connect.Response[T], headers http.Header, result accounts.AuthResult) {
	if response == nil || strings.TrimSpace(result.AccessToken) == "" || result.AccessExpiresAt.IsZero() {
		return
	}
	secure := cookieSecure(headers)
	maxAge := int(time.Until(result.AccessExpiresAt).Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	response.Header().Add("Set-Cookie", (&http.Cookie{
		Name: accessCookieName, Value: result.AccessToken, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	}).String())
	if strings.TrimSpace(result.RefreshToken) != "" {
		response.Header().Add("Set-Cookie", (&http.Cookie{
			Name: refreshCookieName, Value: result.RefreshToken, Path: "/", MaxAge: refreshCookieAge,
			HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
		}).String())
	}
}

func clearAuthCookies[T any](response *connect.Response[T]) {
	if response == nil {
		return
	}
	for _, name := range []string{accessCookieName, refreshCookieName} {
		response.Header().Add("Set-Cookie", (&http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode}).String())
	}
}

func cookieSecure(headers http.Header) bool {
	if raw := strings.TrimSpace(os.Getenv("VROOLI_AUTH_COOKIE_SECURE")); raw != "" {
		secure, err := strconv.ParseBool(raw)
		return err == nil && secure
	}
	return strings.EqualFold(strings.TrimSpace(headers.Get("X-Forwarded-Proto")), "https")
}

// metaFrom extracts the request-scoped IP + user agent for sessions/audit. IP
// honors the standard forwarding headers then falls back to the peer address.
func metaFrom[T any](req *connect.Request[T]) accounts.RequestMeta {
	hdr := req.Header()
	ip := clientIP(hdr.Get("X-Forwarded-For"), hdr.Get("X-Real-IP"), req.Peer().Addr)
	return accounts.RequestMeta{IP: ip, UserAgent: hdr.Get("User-Agent")}
}

func clientIP(forwardedFor, realIP, peerAddr string) string {
	if forwardedFor != "" {
		return strings.TrimSpace(strings.Split(forwardedFor, ",")[0])
	}
	if realIP != "" {
		return realIP
	}
	if host, _, err := net.SplitHostPort(peerAddr); err == nil {
		return host
	}
	return peerAddr
}
