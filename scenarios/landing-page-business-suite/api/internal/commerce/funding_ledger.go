package commerce

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	ingestconnect "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest/ingest_v1connect"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// FundingLedgerConnection resolves the trusted origin and scoped writer from
// the runtime. The stored sink supplies routing, never authority for a token.
type FundingLedgerConnection func(context.Context) (endpoint string, tokens MoneyLedgerServiceOrderTokenSource, err error)

// dispatchFundingLedger drains committed, mode-matched funding postings through
// Money Ledger's canonical ingestion edge. Source-attributed rows carry a typed
// lot transition; older pending rows keep their original event shape for exact
// replay. A failed or uncertain delivery remains retryable under the same ID.
func dispatchFundingLedger(ctx context.Context, db UsageStore, live bool, connectLedger FundingLedgerConnection) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT o.id,o.lot_id,o.category,o.amount_minor,o.currency,o.created_at,o.source_event_id,o.source_event_type,l.source_kind,l.provider,l.provider_ref,COALESCE(l.money_ledger_receipt_id,''),COALESCE(l.crypto_network,''),COALESCE(l.crypto_asset_id,''),COALESCE(l.crypto_atomic_amount::text,''),COALESCE(l.crypto_no_chargeback,FALSE),l.livemode,COALESCE(s.endpoint,''),COALESCE(s.adapter_id,''),COALESCE(s.book_id,''),COALESCE(CASE o.category WHEN 'loss' THEN s.loss_account_id WHEN 'fee' THEN s.fee_account_id ELSE s.refund_account_id END,'') FROM funding_ledger_outbox o JOIN credit_funding_lots l ON l.id=o.lot_id LEFT JOIN funding_ledger_sinks s ON s.livemode=l.livemode WHERE o.delivered_at IS NULL AND l.livemode=$1 ORDER BY o.id LIMIT 100`, live)
	if err != nil {
		return 0, err
	}
	type posting struct {
		id, amount                                                                                                                                                          int64
		lot, category, currency, source, provider, providerRef, receiptID, network, assetID, atomicAmount, sourceEventID, sourceEventType, endpoint, adapter, book, account string
		noChargeback                                                                                                                                                        bool
		live                                                                                                                                                                bool
		at                                                                                                                                                                  time.Time
	}
	var pending []posting
	for rows.Next() {
		var p posting
		if err := rows.Scan(&p.id, &p.lot, &p.category, &p.amount, &p.currency, &p.at, &p.sourceEventID, &p.sourceEventType, &p.source, &p.provider, &p.providerRef, &p.receiptID, &p.network, &p.assetID, &p.atomicAmount, &p.noChargeback, &p.live, &p.endpoint, &p.adapter, &p.book, &p.account); err != nil {
			rows.Close()
			return 0, err
		}
		pending = append(pending, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	if len(pending) == 0 {
		return 0, nil
	}
	if connectLedger == nil {
		return 0, fmt.Errorf("funding Ledger connection is unavailable")
	}
	endpoint, tokens, err := connectLedger(ctx)
	if err != nil {
		return 0, err
	}
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" || tokens == nil {
		return 0, fmt.Errorf("funding Ledger connection requires an origin and scoped token source")
	}
	for _, p := range pending {
		if p.endpoint == "" || p.adapter == "" || p.book == "" || p.account == "" {
			return 0, fmt.Errorf("funding Ledger sink is not configured for livemode=%t", p.live)
		}
		if strings.TrimRight(strings.TrimSpace(p.endpoint), "/") != endpoint {
			return 0, fmt.Errorf("funding Ledger sink origin does not match the runtime binding")
		}
	}
	token, err := tokens.Token(ctx)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(token) == "" {
		return 0, fmt.Errorf("funding Ledger token is empty")
	}
	sent := 0
	client := ingestconnect.NewIngestServiceClient(&http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, endpoint)
	for _, p := range pending {
		// Rows created before source-event attribution was added can still be
		// pending after a crash or uncertain delivery. Replay those with the
		// original payload so Money Ledger's exact idempotency check still holds.
		legacy := strings.TrimSpace(p.sourceEventID) == "" && strings.TrimSpace(p.sourceEventType) == ""
		if (strings.TrimSpace(p.sourceEventID) == "") != (strings.TrimSpace(p.sourceEventType) == "") {
			return sent, fmt.Errorf("funding Ledger outbox row has incomplete source event identity")
		}
		var transition *sharedpb.CreditLotTransition
		if !legacy {
			transition = &sharedpb.CreditLotTransition{
				CreditLotId: p.lot, CreditLotOwner: "landing-page-business-suite", OriginPaymentId: p.providerRef,
				SourceEventId: p.sourceEventID, SourceEventType: p.sourceEventType,
				TransitionId: fmt.Sprintf("lpbs-funding:%s:%d", p.lot, p.id), Livemode: p.live,
			}
		}
		description := "LPBS attributed funding transition"
		if legacy {
			description = "LPBS attributed funding reversal"
		} else {
			if p.provider == "stripe" {
				transition.Rail = sharedpb.CreditLotRail_CREDIT_LOT_RAIL_STRIPE
				transition.Recourse = sharedpb.CreditLotRecourse_CREDIT_LOT_RECOURSE_CHARGEBACK
			} else if p.provider == "money-ledger" {
				transition.Rail = sharedpb.CreditLotRail_CREDIT_LOT_RAIL_CRYPTO
				if !p.noChargeback || p.receiptID == "" || p.assetID == "" || p.atomicAmount == "" || p.network == "" {
					return sent, fmt.Errorf("crypto funding lot lacks accepted receipt or no-chargeback attribution")
				}
				transition.Recourse = sharedpb.CreditLotRecourse_CREDIT_LOT_RECOURSE_NO_CHARGEBACK
				transition.OriginPaymentId = p.receiptID
				// These outbox rows carry USD exposure or reversal postings, not token
				// transfers. The accepted origin receipt remains the authority for
				// exact asset quantity; do not invent a token delta here.
			} else {
				return sent, fmt.Errorf("unsupported credit-lot payment rail %q", p.provider)
			}
			switch p.category {
			case "refund":
				transition.Kind = sharedpb.CreditLotTransition_KIND_REFUND
			case "dispute":
				transition.Kind = sharedpb.CreditLotTransition_KIND_DISPUTE
			case "fee":
				transition.Kind = sharedpb.CreditLotTransition_KIND_FEE
			case "loss":
				if strings.HasPrefix(p.sourceEventType, "charge.dispute.") {
					transition.Kind = sharedpb.CreditLotTransition_KIND_DISPUTE_SETTLEMENT
				} else {
					transition.Kind = sharedpb.CreditLotTransition_KIND_CORRECTION
				}
			default:
				return sent, fmt.Errorf("unsupported funding transition category %q", p.category)
			}
		}
		event := &sharedpb.MoneyEvent{ExternalId: fmt.Sprintf("lpbs-funding:%s:%d", p.lot, p.id), AdapterId: p.adapter, BookId: p.book, AccountId: p.account, AmountMinor: p.amount, Currency: p.currency, OccurredAt: timestamppb.New(p.at.UTC()), FetchedAt: timestamppb.New(p.at.UTC()), Basis: sharedpb.Basis_BASIS_DERIVED, Category: "funding." + p.source + "." + p.category, Description: description, CreditLotTransition: transition}
		request := connect.NewRequest(&ingestpb.IngestEventRequest{Event: event})
		request.Header().Set("Authorization", "Bearer "+token)
		response, err := client.IngestEvent(ctx, request)
		if err != nil {
			return sent, err
		}
		posting, receipt := response.Msg.GetPosting(), response.Msg.GetReceipt()
		accepted := posting.GetEvent()
		if posting.GetId() == "" || receipt.GetId() == "" || receipt.GetStatus() != "succeeded" ||
			accepted.GetExternalId() != event.GetExternalId() || accepted.GetBookId() != event.GetBookId() || accepted.GetAccountId() != event.GetAccountId() ||
			accepted.GetAdapterId() != event.GetAdapterId() || accepted.GetAmountMinor() != event.GetAmountMinor() || accepted.GetCurrency() != event.GetCurrency() || accepted.GetCategory() != event.GetCategory() || !proto.Equal(accepted.GetCreditLotTransition(), transition) {
			return sent, fmt.Errorf("funding Ledger did not return the matching accepted posting and receipt")
		}
		if _, err = db.ExecContext(ctx, `UPDATE funding_ledger_outbox SET delivered_at=NOW() WHERE id=$1 AND delivered_at IS NULL`, p.id); err != nil {
			return sent, err
		}
		sent++
	}
	return sent, nil
}
