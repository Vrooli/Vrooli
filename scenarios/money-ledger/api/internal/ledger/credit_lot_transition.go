package ledger

import (
	"context"
	"database/sql"
	"errors"

	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/proto"
)

var ErrCreditLotTransitionReplay = errors.New("credit-lot transition identity already belongs to another posting")

func insertCreditLotTransition(ctx context.Context, tx *sql.Tx, event *sharedpb.MoneyEvent, postingID string) error {
	transition := event.GetCreditLotTransition()
	if transition == nil {
		return nil
	}
	payload, err := (proto.MarshalOptions{Deterministic: true}).Marshal(transition)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO credit_lot_transitions(transition_id,posting_id,credit_lot_id,credit_lot_owner,rail,recourse,kind,origin_payment_id,source_event_id,source_event_type,amount_minor,currency,atomic_delta,asset_id,decimals,livemode,payload) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		transition.GetTransitionId(), postingID, transition.GetCreditLotId(), transition.GetCreditLotOwner(), int32(transition.GetRail()), int32(transition.GetRecourse()), int32(transition.GetKind()), transition.GetOriginPaymentId(), transition.GetSourceEventId(), transition.GetSourceEventType(), event.GetAmountMinor(), event.GetCurrency(), transition.GetAtomicDelta(), transition.GetAssetId(), transition.GetDecimals(), transition.GetLivemode(), payload)
	if err != nil {
		return errors.Join(ErrCreditLotTransitionReplay, err)
	}
	return nil
}
