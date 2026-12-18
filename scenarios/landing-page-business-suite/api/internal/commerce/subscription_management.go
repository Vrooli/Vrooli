package commerce

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/proto"
)

// SubscriptionManagementService owns provider-backed cancellation and billing
// portal creation. It deliberately updates local state only after Stripe
// confirms cancellation, so a failed provider request cannot hide a charge.
type SubscriptionManagementService struct {
	store     StripeStore
	requester StripeRequester
	provider  *StripeProviderClient
	logf      func(string, map[string]interface{})
}

func NewSubscriptionManagementService(store StripeStore, requester StripeRequester, logf func(string, map[string]interface{})) *SubscriptionManagementService {
	return &SubscriptionManagementService{store: store, requester: requester, provider: NewStripeProviderClient(requester), logf: logf}
}

func (s *SubscriptionManagementService) Cancel(ctx context.Context, userIdentity string) (*lpbsv1.CancelSubscriptionResponse, error) {
	if s.store == nil || s.requester == nil {
		return nil, errors.New("subscription management dependencies unavailable")
	}
	var subscriptionID, status string
	var customerID sql.NullString
	err := s.store.QueryRow(`
		SELECT subscription_id, status, customer_id FROM subscriptions
		WHERE (customer_email = $1 OR customer_id = $1) AND status IN ('active', 'trialing')
		ORDER BY created_at DESC LIMIT 1
	`, userIdentity).Scan(&subscriptionID, &status, &customerID)
	if err == sql.ErrNoRows {
		return nil, errors.New("no active subscription found")
	}
	if err != nil {
		return nil, err
	}
	values := url.Values{"cancel_at_period_end": {"true"}}
	body, err := s.requester.Request(ctx, http.MethodPost, "/v1/subscriptions/"+url.PathEscape(subscriptionID), strings.NewReader(values.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		s.log("failed_to_cancel_subscription_on_stripe", map[string]interface{}{"id": subscriptionID, "user": userIdentity, "error": err.Error()})
		return nil, fmt.Errorf("failed to cancel subscription with Stripe: %w", err)
	}
	var result struct {
		ID                string `json:"id"`
		Status            string `json:"status"`
		CancelAtPeriodEnd bool   `json:"cancel_at_period_end"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.ID != subscriptionID || !result.CancelAtPeriodEnd || (result.Status != "active" && result.Status != "trialing") {
		return nil, errors.New("Stripe did not confirm period-end cancellation for the active subscription")
	}
	return &lpbsv1.CancelSubscriptionResponse{
		SubscriptionId: proto.String(subscriptionID),
		State:          MapSubscriptionState(result.Status),
		Message:        proto.String("Cancellation scheduled for the end of the current billing period; access remains active until then."),
	}, nil
}

func (s *SubscriptionManagementService) CreateBillingPortalSession(ctx context.Context, userIdentity, returnURL string) (*lpbsv1.BillingPortalResponse, error) {
	if s.store == nil || s.requester == nil {
		return nil, errors.New("subscription management dependencies unavailable")
	}
	user := strings.TrimSpace(userIdentity)
	if user == "" {
		return nil, errors.New("user identity is required")
	}
	customerID := NewAccountLinkService(s.store).LookupCustomerID(user)
	if customerID == "" {
		if strings.Contains(user, "@") {
			customer, err := s.provider.FindCustomerByEmail(ctx, user)
			if err != nil {
				return nil, err
			}
			if customer != nil {
				customerID = customer.ID
			}
		} else {
			customerID = user
		}
	}
	if customerID == "" {
		return nil, errors.New("no Stripe customer found for user")
	}
	return s.createCustomerBillingPortal(ctx, customerID, returnURL)
}

// CreateBillingPortalSessionForBusinessAccount opens the provider customer
// linked to the selected LPBS account. Email-only discovery cannot determine
// which workspace's subscriptions a provider customer exposes.
func (s *SubscriptionManagementService) CreateBillingPortalSessionForBusinessAccount(ctx context.Context, userIdentity, accountID, returnURL string) (*lpbsv1.BillingPortalResponse, error) {
	if s.store == nil || s.requester == nil {
		return nil, errors.New("subscription management dependencies unavailable")
	}
	if strings.TrimSpace(accountID) == "" {
		return nil, ErrBusinessAccountRequired
	}
	customerID, err := NewAccountLinkService(s.store).LookupCheckoutCustomer(ctx, userIdentity, accountID)
	if err != nil {
		return nil, err
	}
	if customerID == "" {
		return nil, errors.New("no Stripe customer established for the business account")
	}
	return s.createCustomerBillingPortal(ctx, customerID, returnURL)
}

func (s *SubscriptionManagementService) createCustomerBillingPortal(ctx context.Context, customerID, returnURL string) (*lpbsv1.BillingPortalResponse, error) {
	values := url.Values{"customer": {customerID}}
	if strings.TrimSpace(returnURL) != "" {
		values.Set("return_url", returnURL)
	}
	body, err := s.requester.Request(ctx, http.MethodPost, "/v1/billing_portal/sessions", strings.NewReader(values.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return nil, err
	}
	var response struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	if response.URL == "" {
		return nil, errors.New("Stripe portal URL not returned")
	}
	return &lpbsv1.BillingPortalResponse{Url: response.URL}, nil
}

func (s *SubscriptionManagementService) log(event string, fields map[string]interface{}) {
	if s.logf != nil {
		s.logf(event, fields)
	}
}
