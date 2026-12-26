package commerce

import (
	"errors"

	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

func x402Door(door string) bool {
	return door == ServiceOrderDoorAgentRun || door == ServiceOrderDoorX402
}

// X402Receipt is derived from the committed seller-side capture. An authorization
// or an unknown settlement cannot be used as a successful payment response.
func (order ServiceOrder) X402Receipt() (string, error) {
	if !x402Door(order.Door) || !order.acceptedSettlementMode() || order.AuthorizationID == "" ||
		order.VerificationID == "" || order.TreasuryExternalID != "treasury-x402-inflow:"+order.CaptureID ||
		(order.State != ServiceOrderLedgerPending && order.State != ServiceOrderReconciled) {
		return "", errors.New("order has no confirmed x402 settlement")
	}
	return x402order.SettlementHeader(order.CaptureID, order.x402Payer, order.x402Network, order.AmountMinor, order.Currency)
}

func (order ServiceOrder) acceptedSettlementMode() bool {
	return order.Mode == serviceOrderSandboxMode || order.Mode == serviceOrderProductionMode && order.Door == ServiceOrderDoorX402 && order.OfferID == WebsiteVerificationOffer && order.OfferVersion == 1
}
