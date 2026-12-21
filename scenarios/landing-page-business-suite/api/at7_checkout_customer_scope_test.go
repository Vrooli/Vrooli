package main

import (
	"context"
	"io"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"landing-page-business-suite-api/internal/commerce"
)

type portalFixture struct {
	t        *testing.T
	requests []url.Values
}

func (f *portalFixture) Request(_ context.Context, method, path string, body io.Reader, _ string) ([]byte, error) {
	require.Equal(f.t, "POST", method)
	require.Equal(f.t, "/v1/billing_portal/sessions", path)
	data, err := io.ReadAll(body)
	require.NoError(f.t, err)
	values, err := url.ParseQuery(string(data))
	require.NoError(f.t, err)
	f.requests = append(f.requests, values)
	return []byte(`{"url":"https://billing.example.test/portal"}`), nil
}

func TestCheckoutProviderCustomerRequiresSameCommercialAccount(t *testing.T) {
	db := setupTestDB(t)
	ctx := t.Context()
	const email = "scope-probe@example.invalid"
	const personal = "personal:scope-owner"
	const workspace = "acct:scope-workspace"
	for _, seed := range []struct{ sub, customer, scope string }{
		{"sub_scope_personal", "cus_scope_personal", personal},
		{"sub_scope_workspace", "cus_scope_workspace", workspace},
		{"sub_scope_workspace_only", "cus_scope_workspace_only", "acct:workspace-only"},
	} {
		user := email
		if seed.sub == "sub_scope_workspace_only" {
			user = "workspace-only@example.invalid"
		}
		_, err := db.ExecContext(ctx, `INSERT INTO subscriptions (subscription_id,customer_id,customer_email,business_account_id,status)
			VALUES ($1,$2,$3,$4,'active')`, seed.sub, seed.customer, user, seed.scope)
		require.NoError(t, err)
	}
	_, seedErr := db.ExecContext(ctx, `INSERT INTO subscriptions(subscription_id,customer_id,customer_email,business_account_id,status,source,updated_at)
 VALUES('store_customer','not-a-stripe-customer',$1,$2,'active','google',NOW()+INTERVAL '1 hour')`, email, personal)
	require.NoError(t, seedErr)
	lookup := commerce.NewAccountLinkService(db)
	check := func(user, account, expected string) {
		t.Helper()
		customer, err := lookup.LookupCheckoutCustomer(ctx, user, account)
		require.NoError(t, err)
		require.Equal(t, expected, customer)
	}
	check(email, personal, "cus_scope_personal")
	check(email, workspace, "cus_scope_workspace")
	check(email, "acct:scope-empty", "")
	check(email, "", "cus_scope_personal")
	check("workspace-only@example.invalid", "", "")

	provider := &portalFixture{t: t}
	portal := commerce.NewSubscriptionManagementService(db, provider, nil)
	const destination = "https://app.example.test/account"
	result, err := portal.CreateBillingPortalSessionForBusinessAccount(ctx, email, personal, destination)
	require.NoError(t, err)
	require.Equal(t, "https://billing.example.test/portal", result.Url)
	require.Equal(t, []url.Values{{"customer": {"cus_scope_personal"}, "return_url": {destination}}}, provider.requests)

	// The row predates scope-safe checkout. A known cross-account history
	// prevents this provider customer from opening anyone's billing portal.
	_, err = db.ExecContext(ctx, `INSERT INTO checkout_sessions (session_id,customer_id,customer_email,business_account_id,status,session_type)
		VALUES ('cs_scope_old','cus_scope_personal',$1,$2,'open','subscription')`, email, workspace)
	require.NoError(t, err)
	check(email, personal, "")
	check(email, "", "")
	check(email, workspace, "cus_scope_workspace")
	for _, scope := range []string{"", personal, "acct:scope-empty"} {
		_, err = portal.CreateBillingPortalSessionForBusinessAccount(ctx, email, scope, destination)
		require.Error(t, err)
	}
	require.Len(t, provider.requests, 1, "no provider call may follow an ambiguous or missing account")
}
