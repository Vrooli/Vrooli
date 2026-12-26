package x402

import (
	"context"
	"errors"
	"strings"

	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
	"treasury/internal/baseusdc"
)

// A facilitator can report the original broadcast before finality. Such a
// payment may already have moved funds. Only the observed transaction may be
// checked on retries. An unrelated refusal or missing receipt proves nothing.
const settlementPending = "settlement_pending"

type BroadcastVerifier interface {
	LocalOnly() bool
	VerifyExactAuthorization(context.Context, baseusdc.ExactAuthorization) error
}

func (g *Gate) SetLocalBroadcastVerifier(verifier BroadcastVerifier) error {
	if g.mode != "local-fork" || verifier == nil || !verifier.LocalOnly() {
		return errors.New("sandbox settlement recovery requires an explicit loopback fork")
	}
	g.broadcast = verifier
	return nil
}

func (g *Gate) settleResource(ctx context.Context, claim Admission, price Price, payment inboundPayment) (string, SettleResult) {
	if claim.Detail == settlementPending {
		result := SettleResult{Transaction: claim.TransactionID, Network: claim.Network, Payer: claim.Payer, Reason: settlementPending}
		if g.mode != "local-fork" || price.deferredResource == "" || g.broadcast == nil || !g.broadcast.LocalOnly() ||
			!x402order.CanonicalTransactionHash(claim.TransactionID) || claim.Network != price.Network ||
			!strings.EqualFold(payment.payer, claim.Payer) {
			return "unknown", result
		}
		want := baseusdc.ExactAuthorization{Network: claim.Network, Asset: price.Asset, TransactionHash: claim.TransactionID,
			Payer: claim.Payer, PayTo: price.PayTo, AtomicAmount: price.Amount, Nonce: payment.nonce}
		if err := g.broadcast.VerifyExactAuthorization(ctx, want); err != nil {
			return "unknown", result
		}
		result.Success = true
		result.Reason = ""
		return "settled", result
	}
	result, err := g.facilitator.Settle(ctx, payment.payload, payment.expected)
	return settlementOutcome(result, err, claim.Payer, price.Network, claim.Recovery)
}
