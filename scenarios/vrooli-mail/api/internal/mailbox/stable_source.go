package mailbox

import (
	"context"
	"errors"
	"reflect"

	"vrooli-mail/internal/accounts"
)

var ErrStableSourceUnavailable = errors.New("captured source unavailable")

type SourceAccountReader interface {
	Get(context.Context, string) (accounts.Account, error)
}
type CapturedSourceReader interface {
	Get(context.Context, string, string) (CapturedMessage, error)
}

// LoadStableSource reads the authorized captured message and its active account binding.
func LoadStableSource(ctx context.Context, messages CapturedSourceReader, accountReader SourceAccountReader, accountID, messageID string) (CapturedMessage, accounts.Account, error) {
	message, err := messages.Get(ctx, accountID, messageID)
	if err != nil || message.AccountID != accountID || message.Message.ID != messageID {
		return CapturedMessage{}, accounts.Account{}, ErrStableSourceUnavailable
	}
	account, err := accountReader.Get(ctx, accountID)
	if err != nil || account.ID != accountID || account.BindingID == "" {
		return CapturedMessage{}, accounts.Account{}, ErrStableSourceUnavailable
	}
	return message, account, nil
}

// RecheckStableSource repeats both reads after preparation and before the draft write.
func RecheckStableSource(ctx context.Context, messages CapturedSourceReader, accountReader SourceAccountReader, accountID, messageID string, original CapturedMessage, account accounts.Account) error {
	again, err := messages.Get(ctx, accountID, messageID)
	if err != nil || !reflect.DeepEqual(original, again) {
		return ErrStableSourceUnavailable
	}
	current, err := accountReader.Get(ctx, accountID)
	if err != nil || current != account {
		return ErrStableSourceUnavailable
	}
	return nil
}
