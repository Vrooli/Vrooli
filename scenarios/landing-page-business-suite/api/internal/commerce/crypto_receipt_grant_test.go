package commerce

import (
	"context"
	"database/sql"
	"encoding/json"
	neturl "net/url"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/vrooli/api-core/database"
	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
	"landing-page-business-suite-api/internal/businessaccount"
)

type cryptoGrantPlanReader struct{ rate int64 }

func (r cryptoGrantPlanReader) GetBundleProduct() (*BundleProduct, error) {
	return &BundleProduct{CreditsPerUsd: r.rate}, nil
}

func TestAcceptedCryptoReceiptCreatesAndReplaysActualCreditLot(t *testing.T) {
	fixtureBytes, err := os.ReadFile("testdata/cf9/crypto-no-chargeback.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Receipt struct {
			ID                  string `json:"id"`
			PostingID           string `json:"posting_id"`
			AcceptedBy          string `json:"accepted_by"`
			AtomicDelta         string `json:"atomic_delta"`
			ValuationDeltaMinor int64  `json:"valuation_delta_minor"`
			ValuationCurrency   string `json:"valuation_currency"`
			Network             string `json:"network"`
			AssetID             string `json:"asset_id"`
			PayerIdentity       string `json:"payer_identity"`
			PayerAddress        string `json:"payer_address"`
			NoChargeback        bool   `json:"no_chargeback"`
		} `json:"accepted_receipt"`
	}
	if err := json.Unmarshal(fixtureBytes, &fixture); err != nil {
		t.Fatal(err)
	}
	if !fixture.Receipt.NoChargeback || fixture.Receipt.ID == "" || fixture.Receipt.AtomicDelta == "" {
		t.Fatal("CF9 crypto fixture must identify an accepted no-chargeback receipt")
	}
	ctx := context.Background()
	container, err := postgres.Run(ctx, "postgres:16-alpine", postgres.WithDatabase("commerce"), postgres.WithUsername("commerce"), postgres.WithPassword("commerce"))
	if err != nil {
		t.Fatalf("start postgres testcontainer: %v", err)
	}
	t.Cleanup(func() { _ = container.Terminate(ctx) })
	url, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	primary, err := database.Open(ctx, database.Config{Driver: database.DriverPostgres, DSN: url})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = primary.Close() })
	deadline := time.Now().Add(10 * time.Second)
	for {
		if err := primary.PingContext(ctx); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("postgres testcontainer did not accept connections")
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, schema := range []string{businessaccount.Schema(), FinancialSchema(), OperationsSchema()} {
		if _, err := primary.ExecContext(ctx, schema); err != nil {
			t.Fatalf("apply owner schema: %v", err)
		}
	}
	admin, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE commerce_test`); err != nil {
		t.Fatal(err)
	}
	testURL, err := neturl.Parse(url)
	if err != nil {
		t.Fatal(err)
	}
	testURL.Path = "/commerce_test"
	routed := primary
	routed.SetTestPoolInitializer(func(ctx context.Context, testDB *sql.DB) error {
		for _, schema := range []string{businessaccount.Schema(), FinancialSchema(), OperationsSchema()} {
			if _, err := testDB.ExecContext(ctx, schema); err != nil {
				return err
			}
		}
		if _, err := testDB.ExecContext(ctx, `INSERT INTO business_accounts(id,display_name,billing_email) VALUES('acct-crypto','Crypto test','buyer@example.test')`); err != nil {
			return err
		}
		if _, err := testDB.ExecContext(ctx, `INSERT INTO crypto_payer_customer_bindings(payer_identity,payer_address,business_account_id,customer_email) VALUES($1,$2,$3,$4)`, fixture.Receipt.PayerIdentity, fixture.Receipt.PayerAddress, "acct-crypto", "buyer@example.test"); err != nil {
			return err
		}
		_, err := testDB.ExecContext(ctx, `INSERT INTO funding_source_policies(id,provider,source_kind,young_account_seconds,young_hold_seconds,young_cap_credits,mature_cap_credits) VALUES('cf9-test-crypto-policy','money-ledger','crypto_topup',3600,3600,1000,10000)`)
		return err
	})
	if err := routed.InstallTestPool(ctx, testURL.String(), "crypto-receipt-lease", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = routed.ClearTestPool("crypto-receipt-lease") })
	testCtx := database.WithTestMode(ctx)
	grant := &CryptoReceiptGrantService{DB: routed, Plans: cryptoGrantPlanReader{rate: 1000}, Wallet: NewCreditWalletService(routed)}
	receipt := &ingestpb.AcceptedCryptoReceipt{
		Id: fixture.Receipt.ID, PostingId: fixture.Receipt.PostingID, AcceptedBy: fixture.Receipt.AcceptedBy, AcceptedAt: timestamppb.Now(), Action: ingestpb.CryptoReceiptAction_CRYPTO_RECEIPT_ACTION_ORIGINAL,
		Source: &ingestpb.TreasuryReceiptLink{OperatorIdentity: "operator"}, AtomicDelta: fixture.Receipt.AtomicDelta, NoChargeback: fixture.Receipt.NoChargeback,
		Observation: &ingestpb.PreviewCryptoObservationRequest{Network: fixture.Receipt.Network, AssetId: fixture.Receipt.AssetID, AtomicAmount: fixture.Receipt.AtomicDelta, Decimals: 6, State: ingestpb.CryptoObservationState_CRYPTO_OBSERVATION_STATE_FINALIZED},
		Valuation:   &ingestpb.CryptoValuation{AmountMinor: fixture.Receipt.ValuationDeltaMinor, Currency: fixture.Receipt.ValuationCurrency, Basis: sharedpb.Basis_BASIS_OPERATOR_ASSERTED, BasisReference: "test-explicit-valuation", ValuedAt: timestamppb.Now()},
		Attribution: &ingestpb.CryptoPayerAttribution{PayerAddress: fixture.Receipt.PayerAddress, PayerIdentity: fixture.Receipt.PayerIdentity},
	}
	lot, err := grant.GrantAcceptedReceipt(testCtx, receipt)
	if err != nil {
		t.Fatal(err)
	}
	if lot.ID == "" || lot.ReceiptID != receipt.Id || lot.Credits != 2500 {
		t.Fatalf("LPBS lot grant=%+v; want actual lot, receipt link and policy-derived credits", lot)
	}
	var network, asset, atomicAmount, payerAddress, payerIdentity, receiptID string
	var granted, paidMinor int64
	var noChargeback bool
	if err := routed.QueryRowContext(testCtx, `SELECT crypto_network,crypto_asset_id,crypto_atomic_amount::text,crypto_payer_address,crypto_payer_identity,money_ledger_receipt_id,crypto_no_chargeback,granted,paid_amount_minor FROM credit_funding_lots WHERE id=$1`, lot.ID).Scan(&network, &asset, &atomicAmount, &payerAddress, &payerIdentity, &receiptID, &noChargeback, &granted, &paidMinor); err != nil {
		t.Fatal(err)
	}
	if network != receipt.Observation.Network || asset != receipt.Observation.AssetId || atomicAmount != fixture.Receipt.AtomicDelta || payerAddress != fixture.Receipt.PayerAddress || payerIdentity != fixture.Receipt.PayerIdentity || receiptID != receipt.Id || !noChargeback || granted != 2500 || paidMinor != fixture.Receipt.ValuationDeltaMinor {
		t.Fatalf("LPBS lot receipt attribution network=%s asset=%s atoms=%s payer=%s identity=%s receipt=%s no_chargeback=%t granted=%d paid_minor=%d", network, asset, atomicAmount, payerAddress, payerIdentity, receiptID, noChargeback, granted, paidMinor)
	}
	// No-chargeback must not bypass the independently configured local hold.
	var spendableAfter sql.NullTime
	if err := routed.QueryRowContext(testCtx, `SELECT spendable_after FROM credit_funding_lots WHERE id=$1`, lot.ID).Scan(&spendableAfter); err != nil || !spendableAfter.Valid {
		t.Fatalf("crypto lot hold missing: value=%v error=%v", spendableAfter, err)
	}
	live := false
	usage := NewBusinessAccountUsageService(BusinessAccountUsageOptions{DB: routed, Limits: fixedAccountLimits{value: 10000}, Dialect: "postgres", LiveMode: &live})
	if _, err := usage.ReserveCredits(testCtx, lot.BusinessAccountID, lot.CustomerEmail, "pro", "ai_credits", 10); err == nil {
		t.Fatal("crypto no-chargeback lot bypassed its separate hold")
	}
	if _, err := routed.ExecContext(testCtx, `UPDATE credit_funding_lots SET spendable_after=NOW()-INTERVAL '1 second' WHERE id=$1`, lot.ID); err != nil {
		t.Fatal(err)
	}
	reservation, err := usage.ReserveCredits(testCtx, lot.BusinessAccountID, lot.CustomerEmail, "pro", "ai_credits", 10)
	if err != nil {
		t.Fatalf("reserve after local hold expires: %v", err)
	}
	if err := usage.FinalizeReservationWithCost(testCtx, lot.BusinessAccountID, reservation, 10, "fixture", "model", 12345, 1, 1, "fixture"); err != nil {
		t.Fatalf("settle crypto lot spend: %v", err)
	}
	var allocatedLot string
	var spendCost int64
	if err := routed.QueryRowContext(testCtx, `SELECT lot_id,cost_micros FROM credit_lot_allocations WHERE operation_id=$1`, reservation).Scan(&allocatedLot, &spendCost); err != nil || allocatedLot != lot.ID || spendCost != 12345 {
		t.Fatalf("crypto lot spend exposure lot=%s cost=%d error=%v", allocatedLot, spendCost, err)
	}
	var stripeMatches int
	if err := routed.QueryRowContext(testCtx, `SELECT COUNT(*) FROM credit_funding_lots WHERE provider='stripe' AND livemode=FALSE AND provider_ref=$1`, receipt.Id).Scan(&stripeMatches); err != nil || stripeMatches != 0 {
		t.Fatalf("crypto receipt was attributed as Stripe recourse: matches=%d error=%v", stripeMatches, err)
	}
	replay, err := grant.GrantAcceptedReceipt(testCtx, receipt)
	if err != nil || replay.ID != lot.ID {
		t.Fatalf("accepted receipt replay lot=%+v error=%v; want same lot %s", replay, err, lot.ID)
	}
	var lotCount int
	if err := routed.QueryRowContext(testCtx, `SELECT COUNT(*) FROM credit_funding_lots WHERE money_ledger_receipt_id=$1`, receipt.Id).Scan(&lotCount); err != nil || lotCount != 1 {
		t.Fatalf("accepted receipt lot count=%d error=%v; want exactly one", lotCount, err)
	}
	var primaryLotCount int
	if err := primary.QueryRowContext(ctx, `SELECT COUNT(*) FROM credit_funding_lots WHERE money_ledger_receipt_id=$1`, receipt.Id).Scan(&primaryLotCount); err != nil || primaryLotCount != 0 {
		t.Fatalf("test-mode receipt leaked %d credit lots into primary database (error=%v)", primaryLotCount, err)
	}
}
