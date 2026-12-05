package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"landing-page-business-suite-api/internal/commerce"
)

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

	// The row predates scope-safe checkout. A known cross-account history
	// prevents this provider customer from opening anyone's billing portal.
	_, err := db.ExecContext(ctx, `INSERT INTO checkout_sessions (session_id,customer_id,customer_email,business_account_id,status,session_type)
		VALUES ('cs_scope_old','cus_scope_personal',$1,$2,'open','subscription')`, email, workspace)
	require.NoError(t, err)
	check(email, personal, "")
	check(email, "", "")
	check(email, workspace, "cus_scope_workspace")
}
