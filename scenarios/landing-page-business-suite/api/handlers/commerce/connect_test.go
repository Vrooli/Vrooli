package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
)

type fakePayments struct {
	checkout        func(string, string, string, string) (*lpbsv1.CheckoutSession, error)
	accountCheckout func(string, string, string, string, string, commerce.Attribution) (*lpbsv1.CheckoutSession, error)
	portal          func(context.Context, string, string, string) (*lpbsv1.BillingPortalResponse, error)
	item            func(commerce.CheckoutItem) error
}

func (f fakePayments) observe(item commerce.CheckoutItem) error {
	if f.item == nil {
		return nil
	}
	return f.item(item)
}

func (f fakePayments) CreateCheckoutSessionForBusinessAccountWithAttributionContext(_ context.Context, item commerce.CheckoutItem, success, cancel, email, account string, attribution commerce.Attribution) (*lpbsv1.CheckoutSession, error) {
	if err := f.observe(item); err != nil {
		return nil, err
	}
	return f.accountCheckout(item.PriceID, success, cancel, email, account, attribution)
}

func (f fakePayments) CreateCheckoutSessionWithAttributionContext(_ context.Context, item commerce.CheckoutItem, success, cancel, email string, _ commerce.Attribution) (*lpbsv1.CheckoutSession, error) {
	if err := f.observe(item); err != nil {
		return nil, err
	}
	return f.checkout(item.PriceID, success, cancel, email)
}

func (fakePayments) VerifySubscriptionContext(context.Context, string) (*shared.SubscriptionStatus, error) {
	return &shared.SubscriptionStatus{}, nil
}

func (fakePayments) CancelSubscriptionContext(context.Context, string) (*lpbsv1.CancelSubscriptionResponse, error) {
	return &lpbsv1.CancelSubscriptionResponse{}, nil
}

func (f fakePayments) CreateBillingPortalSessionForBusinessAccount(ctx context.Context, user, account, returnURL string) (*lpbsv1.BillingPortalResponse, error) {
	return f.portal(ctx, user, account, returnURL)
}

func testConnectDependencies(payments Payments) ConnectDependencies {
	return ConnectDependencies{
		Payments:      payments,
		ValidateEmail: func(email string) (string, error) { return email, nil },
		PublicBaseURL: "https://app.example.test",
		UserEmail:     func(context.Context) string { return "user@example.test" },
		UserID:        func(context.Context) string { return "user-1" },
	}
}

func TestCreateCheckoutBindsExplicitBusinessAccount(t *testing.T) {
	var gotAccount, gotEmail string
	payments := fakePayments{accountCheckout: func(_, _, _, email, account string, _ commerce.Attribution) (*lpbsv1.CheckoutSession, error) {
		gotAccount, gotEmail = account, email
		return &lpbsv1.CheckoutSession{SessionId: "cs_account"}, nil
	}}
	deps := testConnectDependencies(payments)
	deps.ResolveBusinessAccount = func(_ context.Context, userID, email, requested string) (businessaccount.Account, error) {
		if userID != "user-1" || email != "user@example.test" || requested != "acct-1" {
			t.Fatalf("resolver inputs user=%q email=%q requested=%q", userID, email, requested)
		}
		return businessaccount.Account{ID: "acct-1", BillingEmail: "billing@example.test"}, nil
	}
	handler := NewConnectHandler(deps)
	response, err := handler.CreateCheckoutSession(context.Background(), connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{
		PriceId: "price_pro", CustomerEmail: "attacker@example.test", BusinessAccountId: "acct-1",
	}))
	if err != nil {
		t.Fatalf("account checkout error: %v", err)
	}
	if response.Msg.GetSession().GetSessionId() != "cs_account" || gotAccount != "acct-1" || gotEmail != "billing@example.test" {
		t.Fatalf("response=%#v account=%q email=%q", response.Msg, gotAccount, gotEmail)
	}
}

// What a signed-in person pays for belongs to their account. Otherwise a
// different address typed at the payment provider would hide it from them.
func TestCreateCheckoutBindsTheSignedInPersonsAccount(t *testing.T) {
	for _, test := range []struct{ signedIn, asked, want string }{
		{"user@example.test", "", "user@example.test"},
		{"user@example.test", "other@example.test", "user@example.test"},
		{"", "", ""},
		{"", "buyer@example.test", "buyer@example.test"},
	} {
		got := "unset"
		deps := testConnectDependencies(fakePayments{checkout: func(_, _, _, email string) (*lpbsv1.CheckoutSession, error) {
			got = email
			return &lpbsv1.CheckoutSession{SessionId: "cs"}, nil
		}})
		deps.UserEmail = func(context.Context) string { return test.signedIn }
		if _, err := NewConnectHandler(deps).CreateCheckoutSession(t.Context(), connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{PriceId: "price_support", CustomerEmail: test.asked})); err != nil {
			t.Fatal(err)
		}
		if got != test.want {
			t.Errorf("signed in as %q, asked %q: paid as %q, want %q", test.signedIn, test.asked, got, test.want)
		}
	}
}

func TestCreateCheckoutRequiresEmailForCreditTopup(t *testing.T) {
	deps := testConnectDependencies(fakePayments{})
	deps.UserEmail = func(context.Context) string { return "" }
	handler := NewConnectHandler(deps)
	_, err := handler.CreateCheckoutSession(context.Background(), connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{
		PriceId: "price_credits", SessionKind: lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP,
	}))
	if got := connect.CodeOf(err); got != connect.CodeInvalidArgument {
		t.Fatalf("code = %v, want %v", got, connect.CodeInvalidArgument)
	}
}

// A credits-bearing plan cannot be sold account-less. The refusal must be a
// precondition the client can act on (sign in, choose an account), never a
// misleading internal failure that a retry loop cannot resolve.
func TestCreateCheckoutMapsIncludedCreditsPrecondition(t *testing.T) {
	deps := testConnectDependencies(fakePayments{checkout: func(_, _, _, _ string) (*lpbsv1.CheckoutSession, error) {
		return nil, commerce.ErrIncludedCreditsRequireAccount
	}})
	_, err := NewConnectHandler(deps).CreateCheckoutSession(context.Background(), connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{PriceId: "price_aquila_plus"}))
	if got := connect.CodeOf(err); got != connect.CodeFailedPrecondition {
		t.Fatalf("code = %v, want %v", got, connect.CodeFailedPrecondition)
	}
	if !strings.Contains(err.Error(), "authenticated account") {
		t.Fatalf("refusal must explain the precondition: %v", err)
	}
}

func TestCreateCheckoutCarriesChosenAmountAndMapsAmountRejections(t *testing.T) {
	var got commerce.CheckoutItem
	payments := fakePayments{
		accountCheckout: func(_, _, _, _, _ string, _ commerce.Attribution) (*lpbsv1.CheckoutSession, error) {
			return &lpbsv1.CheckoutSession{SessionId: "cs_variable"}, nil
		},
		item: func(item commerce.CheckoutItem) error {
			got = item
			if item.AmountCents == 2550 {
				return fmt.Errorf("%w: amount 2550 cents is not a multiple of 100 cents from 500", commerce.ErrInvalidPurchaseAmount)
			}
			return nil
		},
	}
	deps := testConnectDependencies(payments)
	deps.ResolveBusinessAccount = func(context.Context, string, string, string) (businessaccount.Account, error) {
		return businessaccount.Account{ID: "acct-1", BillingEmail: "billing@example.test"}, nil
	}
	handler := NewConnectHandler(deps)
	request := func(amount int64) error {
		_, err := handler.CreateCheckoutSession(context.Background(), connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{
			PriceId: "credits_custom_usd", SessionKind: lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP,
			CustomerEmail: "user@example.test", BusinessAccountId: "acct-1", AmountCents: amount,
		}))
		return err
	}
	if err := request(2500); err != nil {
		t.Fatalf("variable checkout error: %v", err)
	}
	if got.PriceID != "credits_custom_usd" || got.AmountCents != 2500 {
		t.Fatalf("checkout item = %#v", got)
	}
	if code := connect.CodeOf(request(2550)); code != connect.CodeInvalidArgument {
		t.Fatalf("off-step amount code = %v, want invalid argument", code)
	}
	if code := connect.CodeOf(request(-100)); code != connect.CodeInvalidArgument {
		t.Fatalf("negative amount code = %v, want invalid argument", code)
	}
}

func TestCreditTopupWithBusinessAccountUsesAccountBillingEmail(t *testing.T) {
	var gotEmail, gotAccount string
	deps := testConnectDependencies(fakePayments{accountCheckout: func(_, _, _, email, account string, _ commerce.Attribution) (*lpbsv1.CheckoutSession, error) {
		gotEmail, gotAccount = email, account
		return &lpbsv1.CheckoutSession{SessionId: "cs_server"}, nil
	}})
	deps.ResolveBusinessAccount = func(context.Context, string, string, string) (businessaccount.Account, error) {
		return businessaccount.Account{ID: "acct-1", BillingEmail: "billing@example.test"}, nil
	}
	_, err := NewConnectHandler(deps).CreateCheckoutSession(context.Background(), connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{
		PriceId: "price_credits", SessionKind: lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP, BusinessAccountId: "acct-1",
	}))
	if err != nil {
		t.Fatalf("account credit checkout without email: %v", err)
	}
	if gotEmail != "billing@example.test" || gotAccount != "acct-1" {
		t.Fatalf("email=%q account=%q, want the account billing identity", gotEmail, gotAccount)
	}
}

func TestGetBillingPortalUsesAuthenticatedIdentityAndTypedReturnURL(t *testing.T) {
	var gotUser, gotReturnURL string
	deps := testConnectDependencies(fakePayments{portal: func(_ context.Context, user, account, returnURL string) (*lpbsv1.BillingPortalResponse, error) {
		if account != "personal:user-1" {
			t.Fatal(account)
		}
		gotUser, gotReturnURL = user, returnURL
		return &lpbsv1.BillingPortalResponse{Url: "https://billing.example.test/session"}, nil
	}})
	deps.ResolveBusinessAccount = func(_ context.Context, id, email, requested string) (businessaccount.Account, error) {
		if requested != "" || id != "user-1" || email != "user@example.test" {
			t.Fatal("wrong portal identity")
		}
		return businessaccount.Account{ID: "personal:user-1", BillingEmail: "billing@example.test"}, nil
	}
	handler := NewConnectHandler(deps)
	response, err := handler.GetBillingPortal(context.Background(), connect.NewRequest(&lpbsv1.GetBillingPortalRequest{ReturnUrl: "https://app.example.test/account"}))
	if err != nil || response.Msg.GetUrl() == "" || gotUser != "billing@example.test" || gotReturnURL != "https://app.example.test/account" {
		t.Fatalf("response=%#v user=%q returnURL=%q err=%v", response, gotUser, gotReturnURL, err)
	}
}

func TestRegisterConnectRoutesServesGeneratedCheckoutProcedure(t *testing.T) {
	router := mux.NewRouter()
	// The public route: nobody is signed in.
	deps := testConnectDependencies(fakePayments{})
	deps.UserEmail = func(context.Context) string { return "" }
	deps.Payments = fakePayments{checkout: func(price, success, cancel, email string) (*lpbsv1.CheckoutSession, error) {
		if price != "price_1" || email != "buyer@example.test" || success != "https://app.example.test/success" || cancel != "https://app.example.test/cancel" {
			t.Fatalf("checkout inputs price=%q email=%q success=%q cancel=%q", price, email, success, cancel)
		}
		return &lpbsv1.CheckoutSession{SessionId: "cs_1", Url: "https://checkout.example.test/cs_1"}, nil
	}}
	RegisterConnectRoutes(router, deps, func(next http.HandlerFunc) http.HandlerFunc { return next }, func(next http.HandlerFunc) http.HandlerFunc { return next })
	server := httptest.NewServer(router)
	defer server.Close()
	client := lpbsconnect.NewLandingPagePaymentsServiceClient(server.Client(), server.URL)
	response, err := client.CreateCheckoutSession(context.Background(), connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{
		PriceId: "price_1", CustomerEmail: "buyer@example.test", SuccessUrl: "/success", CancelUrl: "/cancel",
	}))
	if err != nil || response.Msg.GetSession().GetSessionId() != "cs_1" {
		t.Fatalf("response=%#v err=%v", response, err)
	}
}

func TestBillingReturnsStayOnPublicSite(t *testing.T) {
	h := NewConnectHandler(testConnectDependencies(fakePayments{}))
	for _, raw := range []string{"//other.example/", "https://other.example/", "https://app.example.test:9090/", "http://app.example.test/", "https://user@app.example.test/", "/\\other.example", "/%2fother.example", "javascript:invalid", "relative"} {
		t.Run(raw, func(t *testing.T) {
			for _, req := range []*lpbsv1.CreateCheckoutSessionRequest{{PriceId: "price", SuccessUrl: raw}, {PriceId: "price", CancelUrl: raw}} {
				if _, err := h.CreateCheckoutSession(t.Context(), connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeInvalidArgument {
					t.Fatalf("checkout return accepted: %v", err)
				}
			}
			if _, err := h.GetBillingPortal(t.Context(), connect.NewRequest(&lpbsv1.GetBillingPortalRequest{ReturnUrl: raw})); connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("portal return accepted: %v", err)
			}
		})
	}
	for _, tc := range []struct{ raw, fallback, want string }{
		{"", "", ""}, {"", "/checkout", "https://app.example.test/checkout"},
		{"/account/credits?checkout=complete", "", "https://app.example.test/account/credits?checkout=complete"},
		{"https://app.example.test/account#billing", "", "https://app.example.test/account#billing"},
	} {
		got, err := h.billingReturn(tc.raw, tc.fallback)
		if err != nil || got != tc.want {
			t.Errorf("return %q got %q, %v", tc.raw, got, err)
		}
	}
}

func TestBillingTransportRejectsMissingIdentityAndRedactsErrors(t *testing.T) {
	deps := testConnectDependencies(fakePayments{checkout: func(_, _, _, _ string) (*lpbsv1.CheckoutSession, error) {
		return nil, errors.New("sensitive provider details")
	}})
	deps.UserEmail = func(context.Context) string { return "" }
	h := NewConnectHandler(deps)
	if _, err := h.GetBillingPortal(t.Context(), connect.NewRequest(&lpbsv1.GetBillingPortalRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("portal error %v", err)
	}
	if _, err := h.CreateCheckoutSession(t.Context(), connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing price error %v", err)
	}
	if _, err := h.CreateCheckoutSession(t.Context(), connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{PriceId: "price"})); connect.CodeOf(err) != connect.CodeInternal || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("checkout error %v", err)
	}
}

func TestBillingTransportProtectsIdentityLookups(t *testing.T) {
	for _, configured := range []bool{false, true} {
		var admin func(http.HandlerFunc) http.HandlerFunc
		if configured {
			admin = func(next http.HandlerFunc) http.HandlerFunc {
				return func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("X-Test-Admin") != "verified" {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					next(w, r)
				}
			}
		}
		router := mux.NewRouter()
		RegisterConnectRoutes(router, testConnectDependencies(fakePayments{}), func(next http.HandlerFunc) http.HandlerFunc { return next }, admin)
		for _, path := range []string{lpbsconnect.LandingPagePaymentsServiceVerifySubscriptionProcedure, lpbsconnect.LandingPagePaymentsServiceCancelSubscriptionProcedure} {
			for _, verified := range []bool{false, true} {
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"userIdentity":"buyer@example.invalid"}`))
				req.Header.Set("Content-Type", "application/json")
				if verified {
					req.Header.Set("X-Test-Admin", "verified")
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				want := http.StatusNotFound
				if configured {
					want = http.StatusForbidden
					if verified {
						want = http.StatusOK
					}
				}
				if w.Code != want {
					t.Fatalf("%s configured=%t verified=%t got %d want %d", path, configured, verified, w.Code, want)
				}
			}
		}
	}
}
