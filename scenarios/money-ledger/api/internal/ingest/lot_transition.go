package ingest

import (
	"errors"
	"math/big"
	"strings"

	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
)

func validateCreditLotTransition(event *sharedpb.MoneyEvent) error {
	transition := event.GetCreditLotTransition()
	if transition == nil {
		return nil
	}
	for label, value := range map[string]string{
		"credit lot id": transition.GetCreditLotId(), "credit lot owner": transition.GetCreditLotOwner(),
		"origin payment id": transition.GetOriginPaymentId(), "source event id": transition.GetSourceEventId(),
		"source event type": transition.GetSourceEventType(), "transition id": transition.GetTransitionId(),
	} {
		if strings.TrimSpace(value) == "" || strings.TrimSpace(value) != value || len(value) > 1024 || strings.ContainsAny(value, "\r\n\x00") {
			return errors.New("credit-lot transition requires a bounded " + label)
		}
	}
	if transition.GetKind() < sharedpb.CreditLotTransition_KIND_ORIGIN || transition.GetKind() > sharedpb.CreditLotTransition_KIND_SPEND_ALLOCATION {
		return errors.New("credit-lot transition kind is required")
	}
	switch transition.GetRail() {
	case sharedpb.CreditLotRail_CREDIT_LOT_RAIL_STRIPE:
		if transition.GetRecourse() != sharedpb.CreditLotRecourse_CREDIT_LOT_RECOURSE_CHARGEBACK {
			return errors.New("Stripe lots must declare chargeback recourse")
		}
		if transition.GetAtomicDelta() != "" || transition.GetAssetId() != "" || transition.GetDecimals() != 0 {
			return errors.New("Stripe transitions cannot carry token quantity metadata")
		}
	case sharedpb.CreditLotRail_CREDIT_LOT_RAIL_CRYPTO:
		if transition.GetRecourse() != sharedpb.CreditLotRecourse_CREDIT_LOT_RECOURSE_NO_CHARGEBACK {
			return errors.New("crypto lots must declare no chargeback recourse")
		}
		if (transition.GetAssetId() == "") != (transition.GetDecimals() == 0) {
			return errors.New("crypto asset and decimals must be supplied together")
		}
		if transition.GetDecimals() > 255 {
			return errors.New("crypto decimals exceed the supported range")
		}
		if transition.GetAtomicDelta() != "" {
			quantity, ok := new(big.Int).SetString(transition.GetAtomicDelta(), 10)
			if !ok || quantity.String() != transition.GetAtomicDelta() {
				return errors.New("crypto atomic delta must be a canonical integer")
			}
		}
	default:
		return errors.New("credit-lot rail is required")
	}
	return nil
}
