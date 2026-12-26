package listing

import (
	"context"
	"errors"
	"reflect"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// Permit checks every requested action against the current Office rules.
type Permit func(context.Context, ...string) error

var (
	ErrRulesUnavailable = errors.New("Could not verify Office rules.")
	ErrHumanAnswers     = errors.New("Only a human can confirm answers and papers.")
	ErrAsk              = errors.New("Check Office before editing this listing. A human decision may be required.")
)

// SaveDelegated compares the proposed draft with the exact revision used
// for the permission decision. Save checks that revision again at commit.
func (s *Service) SaveDelegated(ctx context.Context, input ramp.Listing, permit Permit) (*ramp.Listing, error) {
	if permit == nil {
		return nil, ErrRulesUnavailable
	}
	previous, err := s.Get(ctx, input.App)
	if err != nil {
		return nil, ErrRulesUnavailable
	}
	if previous.Revision != input.Revision {
		return nil, ErrConflict
	}
	actions, err := editActions(*previous, input)
	if err != nil {
		return nil, err
	}
	if err := permit(ctx, actions...); err != nil {
		return nil, ErrAsk
	}
	return s.Save(ctx, input)
}

func editActions(previous, input ramp.Listing) ([]string, error) {
	if !reflect.DeepEqual(input.Facts, previous.Facts) || !reflect.DeepEqual(input.Papers, previous.Papers) {
		return nil, ErrHumanAnswers
	}
	var actions []string
	if input.Price != previous.Price {
		actions = append(actions, "price")
	}
	if !reflect.DeepEqual(input.Pictures, previous.Pictures) {
		actions = append(actions, "pictures")
	}
	previous.Price = input.Price
	previous.Pictures = input.Pictures
	if !reflect.DeepEqual(previous, input) {
		actions = append(actions, "words")
	}
	return actions, nil
}
