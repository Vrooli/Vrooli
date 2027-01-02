package costs

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"
	"compute-manager/internal/rental"

	costsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// A week covers a computer that is only used on some weekdays.
	idleAfter = 7
	// Nearly all of 30 days must have readings before their peak says anything.
	enoughDays = 28
	// What the smaller computer must have above the highest use ever seen.
	room = 1.25
	// The provider may change its prices, so an old list never advises.
	freshPrice = 24 * time.Hour
)

// advice lists ways to pay less, and computers to keep because the same one
// costs more today. It is never about a deployment's server, a computer the
// person wants left alone, or a provider that is out of sight.
func (s *Service) advice(ctx context.Context, l *ledger, connected map[string]bool) ([]*costsv1.Saving, []*costsv1.KeepIt, error) {
	quiet := map[string]bool{}
	if s.Preferences != nil {
		var err error
		if quiet, err = s.Preferences.NeverSuggest(ctx); err != nil {
			return nil, nil, err
		}
	}
	deployed := map[string]bool{}
	for _, one := range l.lines {
		if one.rental != nil && one.rental.Deployment {
			deployed[one.rental.ID] = true
		}
	}
	var savings []*costsv1.Saving
	var keep []*costsv1.KeepIt
	for _, one := range l.lines {
		if quiet[one.id] || !connected[one.provider] || !one.cut.IsZero() {
			continue
		}
		var saving *costsv1.Saving
		var err error
		switch {
		case one.state == leftover:
			saving, err = s.leftoverSaving(ctx, l, one, deployed)
		case one.state == running && one.monthly != nil && (one.found != nil || one.rental.Kept && !one.rental.Deployment):
			var worth *costsv1.KeepIt
			saving, worth, err = s.computerAdvice(ctx, l, one)
			if worth != nil {
				keep = append(keep, worth)
			}
		}
		if err != nil {
			return nil, nil, err
		}
		if saving != nil {
			savings = append(savings, saving)
		}
	}
	slices.SortStableFunc(savings, func(a, b *costsv1.Saving) int { return cmp.Compare(b.Monthly.Micros, a.Monthly.Micros) })
	return savings, keep, ctx.Err()
}

// shown is an amount in the person's currency, or in its own when no rate is
// known.
func (s *Service) shown(ctx context.Context, l *ledger, m *sharedv1.Money) (*sharedv1.Money, error) {
	rate, err := s.rate(ctx, l, m.Currency, l.now.In(l.loc))
	if errors.Is(err, errNoRate) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	return limit.Money(l.currency, times(m.Micros, rate)), nil
}

func (s *Service) leftoverSaving(ctx context.Context, l *ledger, one line, deployed map[string]bool) (*costsv1.Saving, error) {
	f := one.found
	// An image may be a backup its owner made on purpose.
	if one.monthly == nil || deployed[f.RentalID] || f.Kind == provider.ResourceImage && f.RentalID == "" {
		return nil, nil
	}
	monthly, err := s.shown(ctx, l, one.monthly)
	if err != nil {
		return nil, err
	}
	out := &costsv1.Saving{Id: "leftover:" + one.id, Kind: "leftover", SubjectId: one.id, SubjectName: one.name, Monthly: monthly}
	if f.RentalID == "" {
		return out, nil
	}
	if rental.Deletable(f.Kind) {
		out.Change = &rentalv1.Change{Action: &rentalv1.Change_DeleteLeftover{DeleteLeftover: &rentalv1.DeleteLeftover{LeftoverId: one.id}}}
	}
	for _, r := range l.lines {
		if r.rental != nil && r.rental.ID == f.RentalID && !r.rental.EndedAt.IsZero() {
			out.Evidence = []*costsv1.Evidence{{Kind: "ended", EndedAt: timestamppb.New(r.rental.EndedAt)}}
		}
	}
	return out, nil
}

// computerAdvice says one thing about a computer at most: nobody uses it, keep
// it, or a smaller one would do.
func (s *Service) computerAdvice(ctx context.Context, l *ledger, one line) (*costsv1.Saving, *costsv1.KeepIt, error) {
	var habit Habit
	if s.Usage != nil {
		// Without an answer there is no evidence, and so no advice from it.
		if known, err := s.Usage.Habit(ctx, one.id); err == nil {
			habit = known
		}
	}
	if habit.IdleDays != nil && *habit.IdleDays >= idleAfter {
		monthly, err := s.shown(ctx, l, one.monthly)
		if err != nil {
			return nil, nil, err
		}
		out := &costsv1.Saving{Id: "unused:" + one.id, Kind: "unused_computer", SubjectId: one.id, SubjectName: one.name, Monthly: monthly,
			Evidence: []*costsv1.Evidence{{Kind: "idle_days", Days: int32(*habit.IdleDays)}}}
		if one.rental != nil {
			out.Change = &rentalv1.Change{ComputerId: one.id, Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{CopyFiles: true}}}
		}
		return out, nil, nil
	}
	offers, err := s.Prices.Offers(ctx, one.provider)
	if err != nil {
		return nil, nil, ctx.Err()
	}
	pays := one.monthly
	today := slices.IndexFunc(offers, func(o provider.Offer) bool { return o.Region == one.offer.Region && o.Size == one.offer.Size })
	if today >= 0 && s.fresh(offers[today]) && offers[today].Monthly.GetCurrency() == pays.Currency && offers[today].Monthly.GetMicros() > pays.Micros {
		return nil, &costsv1.KeepIt{ComputerId: one.id, Name: one.name, Pays: pays, Today: offers[today].Monthly}, nil
	}
	smaller, evidence := s.smaller(one, habit, offers)
	if smaller == nil {
		return nil, nil, nil
	}
	monthly, err := s.shown(ctx, l, limit.Money(pays.Currency, pays.Micros-smaller.Monthly.Micros))
	if err != nil {
		return nil, nil, err
	}
	out := &costsv1.Saving{Id: "smaller:" + one.id, Kind: "smaller", SubjectId: one.id, SubjectName: one.name, Monthly: monthly, Evidence: evidence}
	if one.rental != nil {
		offerID := one.provider + "/" + smaller.Region + "/" + smaller.Size
		out.Change = &rentalv1.Change{ComputerId: one.id, Action: &rentalv1.Change_MoveToSmaller{MoveToSmaller: &rentalv1.MoveToSmaller{OfferId: offerID}}}
	}
	return out, nil, nil
}

func (s *Service) fresh(o provider.Offer) bool {
	return o.Monthly != nil && s.now().Sub(o.ObservedAt) < freshPrice
}

// smaller finds the cheapest computer of the same sort, in the same place,
// that would have carried the busiest moment of 30 days with room to spare.
func (s *Service) smaller(one line, h Habit, offers []provider.Offer) (*provider.Offer, []*costsv1.Evidence) {
	has := one.offer
	if h.Days < enoughDays || h.Cores <= 0 || h.MemoryBytes <= 0 || h.DiskBytes <= 0 || has.Cores <= 0 || has.MemoryBytes <= 0 || (has.GPUName != "" && h.GPUMemoryBytes <= 0) {
		return nil, nil
	}
	fits := func(peak, size float64) bool { return size >= peak*room }
	var best *provider.Offer
	for i := range offers {
		o := &offers[i]
		if o.Region != has.Region || o.Arch != has.Arch || o.GPUName != has.GPUName || (o.Available != nil && !*o.Available) || !s.fresh(*o) ||
			o.Monthly.Currency != one.monthly.Currency || o.Monthly.Micros >= one.monthly.Micros ||
			o.Cores > has.Cores || o.MemoryBytes > has.MemoryBytes || o.GPUMemoryBytes > has.GPUMemoryBytes ||
			!fits(h.Cores, o.Cores) || !fits(float64(h.MemoryBytes), float64(o.MemoryBytes)) || !fits(float64(h.DiskBytes), float64(o.DiskBytes)) || !fits(float64(h.GPUMemoryBytes), float64(o.GPUMemoryBytes)) {
			continue
		}
		if best == nil || o.Monthly.Micros < best.Monthly.Micros {
			best = o
		}
	}
	if best == nil {
		return nil, nil
	}
	days := int32(h.Days)
	evidence := []*costsv1.Evidence{
		{Kind: "cpu", Peak: h.Cores, Has: has.Cores, SmallerHas: best.Cores, Days: days},
		{Kind: "memory", Peak: float64(h.MemoryBytes), Has: float64(has.MemoryBytes), SmallerHas: float64(best.MemoryBytes), Days: days},
	}
	if has.GPUName != "" {
		evidence = append(evidence, &costsv1.Evidence{Kind: "gpu_memory", Peak: float64(h.GPUMemoryBytes), Has: float64(has.GPUMemoryBytes), SmallerHas: float64(best.GPUMemoryBytes), Days: days})
	}
	return best, evidence
}
