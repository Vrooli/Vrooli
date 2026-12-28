//go:build lpbs_qualification

package journeytest

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/lpbsidentity"
	billinghttp "landing-page-business-suite-api/handlers/commerce"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
)

func TestJoinedHostedDuplexCreditRecovery(t *testing.T) {
	fixture := newSpineDB(t)
	db := fixture.db
	_, err := db.Exec(`UPDATE subscription_tier_limits SET limit_value=3000,cost_multiplier=10000
		WHERE tier_id='free' AND limit_key='ai_credits'`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO subscription_tier_limits(tier_id,limit_type,limit_key,limit_value,cost_multiplier,app_bundle_key)
		VALUES('free','cost_based','ai_credits',3000,10000,'audio-tools')`)
	require.NoError(t, err)
	live := false
	usage := commerce.NewUsageServiceWithOptions(commerce.UsageServiceOptions{
		DB: db, LimitsService: commerce.NewLimitsService(db, "postgres", nil), Dialect: "postgres", LiveMode: &live,
	})
	accounts := businessaccount.NewSQLRepository(db)
	// The unscoped consumer route funds the personal account. The shared
	// spine fixture seeds its generic wallet in a different workspace.
	fundedAccount, err := accounts.ResolveForUser(t.Context(), "actor", "actor@example.invalid", "")
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE credit_funding_lots SET business_account_id=$1 WHERE business_account_id='account'`, fundedAccount.ID)
	require.NoError(t, err)
	// Interrupt the final lifecycle write after the wallet transaction commits.
	// The client must retain the uncertain operation and LPBS must recover it
	// from the durable debit without asking the provider to charge again.
	_, err = db.Exec(`ALTER TABLE business_account_credit_lifecycle ADD CONSTRAINT interrupt_duplex_receipt CHECK (phase <> 'settled')`)
	require.NoError(t, err)
	router := mux.NewRouter()
	var reserveRefusals, settleRequests atomic.Int32
	billinghttp.RegisterAccountCreditLifecycleRoutes(router, billinghttp.AccountCreditLifecycleDependencies{
		Service:      commerce.NewAccountCreditLifecycleService(usage),
		UserID:       func(*http.Request) string { return "actor" },
		UserIdentity: func(*http.Request) string { return "actor@example.invalid" },
		ResolveAccount: func(r *http.Request, selector string) (string, error) {
			account, err := accounts.ResolveForUser(r.Context(), "actor", "actor@example.invalid", selector)
			return account.ID, err
		},
		AccountTier: func(*http.Request, string, string) (string, error) { return "free", nil },
		ResolveApp: func(r *http.Request) (string, error) {
			if r.Header.Get(lpbsidentity.AccountCreditLifecycleAuthorizationHeader) != "Bearer duplex-fixture-app" {
				return "", errors.New("fixture app capability missing")
			}
			return "audio-tools", nil
		},
		WriteError: func(w http.ResponseWriter, status int, message, _ string) {
			t.Logf("fixture credit refusal %d %s", status, message)
			if status == http.StatusPaymentRequired {
				reserveRefusals.Add(1)
			}
			http.Error(w, message, status)
		},
	}, func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer duplex-fixture-user" {
				http.Error(w, "fixture user capability missing", http.StatusUnauthorized)
				return
			}
			if mux.CurrentRoute(r) != nil {
				template, _ := mux.CurrentRoute(r).GetPathTemplate()
				if template == "/api/v1/account-credits/reservations/{reservationID}/settle-usd-v1" {
					settleRequests.Add(1)
				}
			}
			next(w, r)
		}
	})
	server := httptest.NewServer(router)
	defer server.Close()

	const driver = "TestDuplexRecoveryJourneyClient"
	cmd := exec.CommandContext(t.Context(), "go", "test", "-race", "./internal/duplex", "-run", "^"+driver+"$", "-count=1", "-v")
	cmd.Dir = "../../../audio-tools/api"
	cmd.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_DUPLEX_LPBS="+server.URL)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
	require.Contains(t, string(output), "--- PASS: "+driver+" ", "missing or skipped Audio Tools driver")
	require.EqualValues(t, 2, reserveRefusals.Load())
	require.EqualValues(t, 1, settleRequests.Load())
	var operation, interrupted, status string
	require.NoError(t, db.QueryRow(`SELECT l.reservation_id,l.phase,r.status
		FROM business_account_credit_lifecycle l JOIN business_account_credit_reservations r ON r.id::text=l.reservation_id
		WHERE l.business_account_id=$1 AND l.app_bundle_key='audio-tools'`, fundedAccount.ID).Scan(&operation, &interrupted, &status))
	require.Equal(t, "uncertain", interrupted)
	require.Equal(t, "finalized", status)
	_, err = db.Exec(`ALTER TABLE business_account_credit_lifecycle DROP CONSTRAINT interrupt_duplex_receipt`)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/account-credits/reservations/"+operation+"/recovery", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer duplex-fixture-user")
	req.Header.Set(lpbsidentity.AccountCreditLifecycleAuthorizationHeader, "Bearer duplex-fixture-app")
	res, err := server.Client().Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	var recovered commerce.AccountCreditLifecycle
	require.NoError(t, json.NewDecoder(res.Body).Decode(&recovered))
	require.Equal(t, operation, recovered.ReservationID)
	require.Equal(t, "settled", recovered.Phase)
	require.Equal(t, "synthetic-duplex-final", recovered.ProviderReceiptID)
	var events, credits, cost, holds int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(credits),0),COALESCE(SUM(cost_micros),0)
		FROM business_account_usage_events WHERE business_account_id=$1 AND app_bundle_key='audio-tools'`, fundedAccount.ID).Scan(&events, &credits, &cost))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM business_account_credit_reservations WHERE status='pending'`).Scan(&holds))
	require.Equal(t, 1, events)
	require.Equal(t, 17, credits)
	require.Equal(t, 17, cost)
	require.Zero(t, holds)

	var phase, receipt string
	var actual, reserved int
	require.NoError(t, db.QueryRow(`SELECT l.phase,l.provider_receipt_id,r.actual_amount,r.reserved_amount
		FROM business_account_credit_lifecycle l JOIN business_account_credit_reservations r ON r.id::text=l.reservation_id
		WHERE l.business_account_id=$1 AND l.app_bundle_key='audio-tools'`, fundedAccount.ID).Scan(&phase, &receipt, &actual, &reserved))
	require.Equal(t, "settled", phase)
	require.Equal(t, "synthetic-duplex-final", receipt)
	require.Equal(t, 17, actual)
	require.Equal(t, 3000, reserved)
	t.Log("Consent revocation closed the hosted socket. LPBS refused both competing holds and recovered one 17-credit receipt after the interrupted settlement.")
}
