// Package billing owns checkout and customer-portal transport.
package billing

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
)

// Payments is the billing-domain capability exposed through the generated
// LandingPagePaymentsService contract.
type Payments interface {
	CreateCheckoutSessionWithAttributionContext(context.Context, commerce.CheckoutItem, string, string, string, commerce.Attribution) (*lpbsv1.CheckoutSession, error)
	CreateCheckoutSessionForBusinessAccountWithAttributionContext(context.Context, commerce.CheckoutItem, string, string, string, string, commerce.Attribution) (*lpbsv1.CheckoutSession, error)
	VerifySubscriptionContext(context.Context, string) (*shared.SubscriptionStatus, error)
	CancelSubscriptionContext(context.Context, string) (*lpbsv1.CancelSubscriptionResponse, error)
	CreateBillingPortalSessionForBusinessAccount(context.Context, string, string, string) (*lpbsv1.BillingPortalResponse, error)
}

type ConnectDependencies struct {
	Payments               Payments
	ValidateEmail          func(string) (string, error)
	PublicBaseURL          string
	UserEmail              func(context.Context) string
	UserID                 func(context.Context) string
	ResolveBusinessAccount func(context.Context, string, string, string) (businessaccount.Account, error)
	RequireRecentAuth      func(http.HandlerFunc) http.HandlerFunc
	OptionalUserAuth       func(http.HandlerFunc) http.HandlerFunc
}

type ConnectHandler struct{ deps ConnectDependencies }

func NewConnectHandler(deps ConnectDependencies) *ConnectHandler { return &ConnectHandler{deps: deps} }

func invalidArgument(format string, args ...any) error {
	return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf(format, args...))
}

func internal(operation string, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return connect.NewError(connect.CodeInternal, fmt.Errorf("could not %s", operation))
}

// billingReturn binds every browser return to the configured public site.
// Empty portal returns delegate to the provider's configured default.
func (h *ConnectHandler) billingReturn(raw, fallback string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = fallback
	}
	if raw == "" {
		return "", nil
	}
	base, err := url.Parse(h.deps.PublicBaseURL)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return "", errors.New("billing public origin unavailable")
	}
	local := strings.EqualFold(base.Hostname(), "localhost") || net.ParseIP(base.Hostname()).IsLoopback()
	if base.Scheme != "https" && !(local && base.Scheme == "http") {
		return "", errors.New("billing requires a secure public origin")
	}
	dest, err := url.Parse(raw)
	if err != nil || dest.User != nil || dest.Opaque != "" || strings.Contains(dest.Path, `\`) || strings.HasPrefix(dest.Path, "//") || strings.HasPrefix(raw, "//") {
		return "", errors.New("invalid billing return")
	}
	if !dest.IsAbs() && !strings.HasPrefix(raw, "/") {
		return "", errors.New("billing return must be a site path or absolute URL")
	}
	if dest.IsAbs() && (dest.Scheme != base.Scheme || !strings.EqualFold(dest.Host, base.Host)) {
		return "", errors.New("billing return must stay on the public site")
	}
	return base.ResolveReference(dest).String(), nil
}

func (h *ConnectHandler) CreateCheckoutSession(ctx context.Context, request *connect.Request[lpbsv1.CreateCheckoutSessionRequest]) (*connect.Response[lpbsv1.CreateCheckoutSessionResponse], error) {
	input := request.Msg
	priceID := strings.TrimSpace(input.GetPriceId())
	if priceID == "" {
		return nil, invalidArgument("price_id is required")
	}
	if input.GetAmountCents() < 0 {
		return nil, invalidArgument("amount_cents must not be negative")
	}
	item := commerce.CheckoutItem{PriceID: priceID, AmountCents: input.GetAmountCents()}
	email := strings.TrimSpace(input.GetCustomerEmail())
	// A signed-in buyer pays as their account, so what they buy is found there.
	// A buyer who is not signed in gives their address to the payment provider.
	if h.deps.UserEmail != nil {
		if signedIn := strings.TrimSpace(h.deps.UserEmail(ctx)); signedIn != "" {
			email = signedIn
		}
	}
	businessAccountID := strings.TrimSpace(input.GetBusinessAccountId())
	// A selected business account supplies the authoritative billing email
	// below; only an account-less credit purchase must name its buyer.
	if input.GetSessionKind() == lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP && email == "" && businessAccountID == "" {
		return nil, invalidArgument("customer_email is required for credit purchases without a business account")
	}
	if email != "" {
		var err error
		email, err = h.deps.ValidateEmail(email)
		if err != nil {
			return nil, invalidArgument("invalid customer_email: %v", err)
		}
	}
	if businessAccountID != "" {
		if h.deps.UserID == nil || h.deps.UserEmail == nil || h.deps.ResolveBusinessAccount == nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authenticated business account required"))
		}
		userID := strings.TrimSpace(h.deps.UserID(ctx))
		if userID == "" {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authenticated business account required"))
		}
		account, resolveErr := h.deps.ResolveBusinessAccount(ctx, userID, strings.TrimSpace(h.deps.UserEmail(ctx)), businessAccountID)
		if resolveErr != nil || strings.TrimSpace(account.ID) == "" || strings.TrimSpace(account.BillingEmail) == "" {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("business account selection rejected"))
		}
		businessAccountID = account.ID
		// The selected account's billing identity is authoritative. The request
		// email cannot redirect a purchase to another commercial subject.
		email = account.BillingEmail
	}
	successURL, err := h.billingReturn(input.GetSuccessUrl(), "/thank-you?type=checkout&session_id={CHECKOUT_SESSION_ID}")
	if err != nil {
		return nil, invalidArgument("invalid success_url: %v", err)
	}
	cancelURL, err := h.billingReturn(input.GetCancelUrl(), "/checkout")
	if err != nil {
		return nil, invalidArgument("invalid cancel_url: %v", err)
	}
	var session *lpbsv1.CheckoutSession
	attribution := commerce.Attribution{VisitorID: input.GetVisitorId(), SessionID: input.GetSessionId(), VariantSlug: input.GetVariantSlug(), LandingPath: input.GetLandingPath(), DeviceClass: input.GetDeviceClass(), UTMSource: input.GetUtmSource(), UTMMedium: input.GetUtmMedium(), UTMCampaign: input.GetUtmCampaign(), UTMContent: input.GetUtmContent()}
	if businessAccountID != "" {
		session, err = h.deps.Payments.CreateCheckoutSessionForBusinessAccountWithAttributionContext(ctx, item, successURL, cancelURL, email, businessAccountID, attribution)
	} else {
		session, err = h.deps.Payments.CreateCheckoutSessionWithAttributionContext(ctx, item, successURL, cancelURL, email, attribution)
	}
	if errors.Is(err, commerce.ErrInvalidPurchaseAmount) {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if errors.Is(err, commerce.ErrIncludedCreditsRequireAccount) {
		// A credits-bearing plan cannot be sold account-less. Report a
		// precondition the client can act on (sign in, pick an account) rather
		// than a misleading internal failure.
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err != nil {
		return nil, internal("create checkout session", err)
	}
	return connect.NewResponse(&lpbsv1.CreateCheckoutSessionResponse{Session: session}), nil
}

func (h *ConnectHandler) VerifySubscription(ctx context.Context, request *connect.Request[lpbsv1.VerifySubscriptionRequest]) (*connect.Response[shared.VerifySubscriptionResponse], error) {
	identity := strings.TrimSpace(request.Msg.GetUserIdentity())
	if identity == "" {
		return nil, invalidArgument("user_identity is required")
	}
	status, err := h.deps.Payments.VerifySubscriptionContext(ctx, identity)
	if err != nil {
		return nil, internal("verify subscription", err)
	}
	return connect.NewResponse(&shared.VerifySubscriptionResponse{Status: status}), nil
}

func (h *ConnectHandler) CancelSubscription(ctx context.Context, request *connect.Request[lpbsv1.CancelSubscriptionRequest]) (*connect.Response[lpbsv1.CancelSubscriptionResponse], error) {
	identity := strings.TrimSpace(request.Msg.GetUserIdentity())
	if identity == "" {
		return nil, invalidArgument("user_identity is required")
	}
	response, err := h.deps.Payments.CancelSubscriptionContext(ctx, identity)
	if err != nil {
		return nil, internal("cancel subscription", err)
	}
	return connect.NewResponse(response), nil
}

func (h *ConnectHandler) GetBillingPortal(ctx context.Context, request *connect.Request[lpbsv1.GetBillingPortalRequest]) (*connect.Response[lpbsv1.BillingPortalResponse], error) {
	user := h.deps.UserEmail(ctx)
	if user == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	returnURL, err := h.billingReturn(request.Msg.GetReturnUrl(), "")
	if err != nil {
		return nil, invalidArgument("invalid return URL: %v", err)
	}
	if h.deps.UserID == nil || h.deps.ResolveBusinessAccount == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("account-scoped billing portal unavailable"))
	}
	userID := strings.TrimSpace(h.deps.UserID(ctx))
	if userID == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	account, err := h.deps.ResolveBusinessAccount(ctx, userID, user, "")
	if err != nil || account.ID == "" || account.BillingEmail == "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("personal account is unavailable"))
	}
	response, err := h.deps.Payments.CreateBillingPortalSessionForBusinessAccount(ctx, account.BillingEmail, account.ID, returnURL)
	if err != nil {
		return nil, internal("create billing portal", err)
	}
	return connect.NewResponse(response), nil
}

// Only checkout supports anonymous access. Arbitrary Stripe lookups and
// cancellation require administrator verification. Customers read their own
// plan through AccountService, which resolves membership on the server.
func RegisterConnectRoutes(router *mux.Router, deps ConnectDependencies, requireUserAuth, requireAdmin func(http.HandlerFunc) http.HandlerFunc) {
	_, service := lpbsconnect.NewLandingPagePaymentsServiceHandler(NewConnectHandler(deps))
	checkout := http.HandlerFunc(service.ServeHTTP)
	if deps.OptionalUserAuth != nil {
		checkout = deps.OptionalUserAuth(checkout)
	}
	router.Handle(lpbsconnect.LandingPagePaymentsServiceCreateCheckoutSessionProcedure, checkout).Methods(http.MethodPost)
	mount := func(path string, authorize func(http.HandlerFunc) http.HandlerFunc) {
		if authorize != nil {
			router.Handle(path, authorize(service.ServeHTTP)).Methods(http.MethodPost)
		}
	}
	mount(lpbsconnect.LandingPagePaymentsServiceVerifySubscriptionProcedure, requireAdmin)
	mount(lpbsconnect.LandingPagePaymentsServiceCancelSubscriptionProcedure, requireAdmin)
	billingAuth := requireUserAuth
	if deps.RequireRecentAuth != nil {
		billingAuth = deps.RequireRecentAuth
	}
	mount(lpbsconnect.LandingPagePaymentsServiceGetBillingPortalProcedure, billingAuth)
}
