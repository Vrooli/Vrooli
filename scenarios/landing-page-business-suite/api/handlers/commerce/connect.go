// Package billing owns checkout and customer-portal transport.
package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
	CreateCheckoutSession(string, string, string, string) (*lpbsv1.CheckoutSession, error)
	VerifySubscription(string) (*shared.SubscriptionStatus, error)
	CancelSubscription(string) (*lpbsv1.CancelSubscriptionResponse, error)
	CreateBillingPortalSession(context.Context, string, string) (*lpbsv1.BillingPortalResponse, error)
}

type ContextPayments interface {
	VerifySubscriptionContext(context.Context, string) (*shared.SubscriptionStatus, error)
	CancelSubscriptionContext(context.Context, string) (*lpbsv1.CancelSubscriptionResponse, error)
}

type AttributedPayments interface {
	CreateCheckoutSessionWithAttribution(string, string, string, string, commerce.Attribution) (*lpbsv1.CheckoutSession, error)
}

type AccountScopedPayments interface {
	CreateCheckoutSessionForBusinessAccount(string, string, string, string, string) (*lpbsv1.CheckoutSession, error)
	CreateCheckoutSessionForBusinessAccountWithAttribution(string, string, string, string, string, commerce.Attribution) (*lpbsv1.CheckoutSession, error)
}

type ContextCheckoutPayments interface {
	CreateCheckoutSessionContext(context.Context, string, string, string, string) (*lpbsv1.CheckoutSession, error)
}

type ContextAttributedPayments interface {
	CreateCheckoutSessionWithAttributionContext(context.Context, string, string, string, string, commerce.Attribution) (*lpbsv1.CheckoutSession, error)
}

type ContextAccountScopedPayments interface {
	CreateCheckoutSessionForBusinessAccountContext(context.Context, string, string, string, string, string) (*lpbsv1.CheckoutSession, error)
	CreateCheckoutSessionForBusinessAccountWithAttributionContext(context.Context, string, string, string, string, string, commerce.Attribution) (*lpbsv1.CheckoutSession, error)
}

type ConnectDependencies struct {
	Payments               Payments
	ValidateEmail          func(string) (string, error)
	NormalizeRedirect      func(string) (string, error)
	ValidateOptionalURL    func(string) (string, error)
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
	return connect.NewError(connect.CodeInternal, fmt.Errorf("%s: %w", operation, err))
}

func (h *ConnectHandler) CreateCheckoutSession(ctx context.Context, request *connect.Request[lpbsv1.CreateCheckoutSessionRequest]) (*connect.Response[lpbsv1.CreateCheckoutSessionResponse], error) {
	input := request.Msg
	priceID := strings.TrimSpace(input.GetPriceId())
	if priceID == "" {
		return nil, invalidArgument("price_id is required")
	}
	email := strings.TrimSpace(input.GetCustomerEmail())
	if input.GetSessionKind() == lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP && email == "" {
		return nil, invalidArgument("customer_email is required for credit purchases")
	}
	if email != "" {
		var err error
		email, err = h.deps.ValidateEmail(email)
		if err != nil {
			return nil, invalidArgument("invalid customer_email: %v", err)
		}
	}
	businessAccountID := strings.TrimSpace(input.GetBusinessAccountId())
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
	successURL, err := h.deps.NormalizeRedirect(input.GetSuccessUrl())
	if err != nil {
		return nil, invalidArgument("invalid success_url: %v", err)
	}
	cancelURL, err := h.deps.NormalizeRedirect(input.GetCancelUrl())
	if err != nil {
		return nil, invalidArgument("invalid cancel_url: %v", err)
	}
	var session *lpbsv1.CheckoutSession
	if businessAccountID != "" {
		attributed, ok := h.deps.Payments.(AccountScopedPayments)
		if !ok {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("account-scoped checkout unavailable"))
		}
		attribution := commerce.Attribution{VisitorID: input.GetVisitorId(), SessionID: input.GetSessionId(), VariantSlug: input.GetVariantSlug(), LandingPath: input.GetLandingPath(), DeviceClass: input.GetDeviceClass(), UTMSource: input.GetUtmSource(), UTMMedium: input.GetUtmMedium(), UTMCampaign: input.GetUtmCampaign()}
		if contextual, ok := h.deps.Payments.(ContextAccountScopedPayments); ok {
			session, err = contextual.CreateCheckoutSessionForBusinessAccountWithAttributionContext(ctx, priceID, successURL, cancelURL, email, businessAccountID, attribution)
		} else {
			session, err = attributed.CreateCheckoutSessionForBusinessAccountWithAttribution(priceID, successURL, cancelURL, email, businessAccountID, attribution)
		}
	} else if attributed, ok := h.deps.Payments.(AttributedPayments); ok {
		attribution := commerce.Attribution{VisitorID: input.GetVisitorId(), SessionID: input.GetSessionId(), VariantSlug: input.GetVariantSlug(), LandingPath: input.GetLandingPath(), DeviceClass: input.GetDeviceClass(), UTMSource: input.GetUtmSource(), UTMMedium: input.GetUtmMedium(), UTMCampaign: input.GetUtmCampaign()}
		if _, ok := h.deps.Payments.(ContextCheckoutPayments); ok {
			if contextAttributed, ok := h.deps.Payments.(ContextAttributedPayments); ok {
				session, err = contextAttributed.CreateCheckoutSessionWithAttributionContext(ctx, priceID, successURL, cancelURL, email, attribution)
			} else {
				// Preserve attribution when an older provider only implements the
				// context-free attributed capability.
				session, err = attributed.CreateCheckoutSessionWithAttribution(priceID, successURL, cancelURL, email, attribution)
			}
		} else {
			session, err = attributed.CreateCheckoutSessionWithAttribution(priceID, successURL, cancelURL, email, attribution)
		}
	} else {
		if contextual, ok := h.deps.Payments.(ContextCheckoutPayments); ok {
			session, err = contextual.CreateCheckoutSessionContext(ctx, priceID, successURL, cancelURL, email)
		} else {
			session, err = h.deps.Payments.CreateCheckoutSession(priceID, successURL, cancelURL, email)
		}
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
	var status *shared.SubscriptionStatus
	var err error
	if contextual, ok := h.deps.Payments.(ContextPayments); ok {
		status, err = contextual.VerifySubscriptionContext(ctx, identity)
	} else {
		status, err = h.deps.Payments.VerifySubscription(identity)
	}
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
	var response *lpbsv1.CancelSubscriptionResponse
	var err error
	if contextual, ok := h.deps.Payments.(ContextPayments); ok {
		response, err = contextual.CancelSubscriptionContext(ctx, identity)
	} else {
		response, err = h.deps.Payments.CancelSubscription(identity)
	}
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
	returnURL, err := h.deps.ValidateOptionalURL(request.Msg.GetReturnUrl())
	if err != nil {
		return nil, invalidArgument("invalid return URL: %v", err)
	}
	var response *lpbsv1.BillingPortalResponse
	if h.deps.ResolveBusinessAccount != nil {
		if h.deps.UserID == nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
		}
		userID := strings.TrimSpace(h.deps.UserID(ctx))
		if userID == "" {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
		}
		account, resolveErr := h.deps.ResolveBusinessAccount(ctx, userID, user, "")
		if resolveErr != nil || account.ID == "" || account.BillingEmail == "" {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("personal account is unavailable"))
		}
		payments, ok := h.deps.Payments.(interface {
			CreateBillingPortalSessionForBusinessAccount(context.Context, string, string, string) (*lpbsv1.BillingPortalResponse, error)
		})
		if !ok {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("account-scoped billing portal unavailable"))
		}
		response, err = payments.CreateBillingPortalSessionForBusinessAccount(ctx, account.BillingEmail, account.ID, returnURL)
	} else {
		response, err = h.deps.Payments.CreateBillingPortalSession(ctx, user, returnURL)
	}
	if err != nil {
		return nil, internal("create billing portal", err)
	}
	return connect.NewResponse(response), nil
}

// RegisterConnectRoutes mounts each generated procedure independently so its
// authorization matches the pre-existing operation, rather than applying one
// blanket policy to a mixed public/authenticated service.
func RegisterConnectRoutes(router *mux.Router, deps ConnectDependencies, requireUserAuth, requireAdmin func(http.HandlerFunc) http.HandlerFunc) {
	_, service := lpbsconnect.NewLandingPagePaymentsServiceHandler(NewConnectHandler(deps))
	mount := func(path string, middleware func(http.HandlerFunc) http.HandlerFunc) {
		handler := http.HandlerFunc(service.ServeHTTP)
		if middleware != nil {
			handler = middleware(handler)
		}
		router.Handle(path, handler).Methods(http.MethodPost)
	}
	mount(lpbsconnect.LandingPagePaymentsServiceCreateCheckoutSessionProcedure, deps.OptionalUserAuth)
	mount(lpbsconnect.LandingPagePaymentsServiceVerifySubscriptionProcedure, nil)
	mount(lpbsconnect.LandingPagePaymentsServiceCancelSubscriptionProcedure, requireAdmin)
	billingAuth := requireUserAuth
	if deps.RequireRecentAuth != nil {
		billingAuth = deps.RequireRecentAuth
	}
	mount(lpbsconnect.LandingPagePaymentsServiceGetBillingPortalProcedure, billingAuth)
}
