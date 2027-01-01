package commerce

import (
	"context"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

// Exercise the real checkout owner and a disposable Postgres database. A
// local provider stub captures the request but never contacts a processor.
func TestCheckoutPlacementSurvivesRetryAndRefusal(t *testing.T) {
	db, _ := newCommercePostgres(t)
	ctx := t.Context()
	const price = "price_monthly_fixture"
	const key = "pl_G8MumkG3LARfD_rvhou7yA"
	claim := Attribution{VisitorID: "local-person", SessionID: "local-session", UTMSource: "youtube",
		UTMMedium: "organic_social", UTMCampaign: "aquila-first-customers", UTMContent: key, LandingPath: "/apps/aquila"}
	plans := createTestPlanService(t, testBundle("business_suite", "test"), []planFileFormat{{
		StripePriceID: price, PlanName: "Aquila", PlanTier: "pro", Kind: "subscription",
		BillingInterval: "month", Currency: "usd", AmountCents: 1000, DisplayEnabled: true,
	}})
	item := CheckoutItem{PriceID: price}
	id := "cs_test_first"
	requester := providerRequesterFunc(func(_ context.Context, method, path string, body io.Reader, _ string) ([]byte, error) {
		if method != "POST" || path != "/v1/checkout/sessions" {
			return nil, fmt.Errorf("unexpected private request %s %s", method, path)
		}
		payload, err := io.ReadAll(body)
		require.NoError(t, err)
		for _, forbidden := range []string{"utm_", key, "local-session", "local-person", "organic_social"} {
			require.NotContains(t, string(payload), forbidden)
		}
		return []byte(fmt.Sprintf(`{"id":%q,"livemode":false,"currency":"usd","status":"open","amount_total":1000}`, id)), nil
	})
	service := NewCheckoutService(CheckoutServiceOptions{Store: db, Plans: plans, Requester: requester})
	_, err := service.CreateForBusinessAccountWithAttribution(ctx, item, "", "", "", "acct_fixture", claim)
	require.NoError(t, err)
	altered := claim
	altered.UTMContent = "pl_jf_p2PhRlg36FCJW10UiqA"
	altered.SessionID = "later"
	_, err = service.CreateWithAttribution(ctx, item, "", "", "", altered)
	require.NoError(t, err)
	var account, content, session, metadata, live string
	err = db.QueryRowContext(ctx, `SELECT business_account_id,utm_content,attribution_session_id,metadata->>'utm_content',metadata->>'stripe_live'
       FROM checkout_sessions WHERE session_id=$1`, id).Scan(&account, &content, &session, &metadata, &live)
	require.NoError(t, err)
	require.Equal(t, "acct_fixture", account)
	require.Equal(t, key, content)
	require.Equal(t, key, metadata)
	require.Equal(t, "local-session", session)
	require.Equal(t, "false", live)
	for name, a := range map[string]Attribution{"refused": {}, "invalid": {UTMContent: "https://unrelated.invalid/?private"}} {
		id = "cs_test_" + name
		_, err = service.CreateWithAttribution(ctx, item, "", "", "", a)
		require.NoError(t, err)
		_, err = service.CreateWithAttribution(ctx, item, "", "", "", claim)
		require.NoError(t, err)
		var excluded bool
		err = db.QueryRowContext(ctx, `SELECT utm_content IS NULL AND NOT (metadata?'utm_content') AND business_account_id IS NULL
          FROM checkout_sessions WHERE session_id=$1`, id).Scan(&excluded)
		require.NoError(t, err)
		require.True(t, excluded)
	}
}
