package rental

import (
	"context"
	"errors"
	"slices"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// OfferQuery is what someone needs, and for how long.
type OfferQuery struct {
	Need     *rentalv1.Need
	Duration time.Duration
	Keep     bool
	// ForTasks prices it as the rent for these tasks would be, instead of
	// Duration.
	ForTasks *rentalv1.ForTasks
	// StartAt is when it is needed. Absent means now.
	StartAt *timestamppb.Timestamp
	// Include providers that are not connected.
	Unconnected bool
}

// ListOffers says what can be rented now, best first. One provider that does
// not answer never hides the others.
func (e *Engine) ListOffers(ctx context.Context, q OfferQuery) (*rentalv1.ListOffersResponse, error) {
	if q.Duration <= 0 {
		q.Duration = time.Hour
	}
	now := e.now()
	asked, err := e.startAt(q.StartAt)
	if err != nil {
		return nil, err
	}
	month, err := e.Limit.Due(ctx)
	if err != nil && !errors.Is(err, limit.ErrNoRate) {
		return nil, err
	}
	noRate := err != nil
	out := &rentalv1.ListOffersResponse{}
	type ranked struct {
		offer *rentalv1.Offer
		cost  int64
	}
	var all []ranked
	var oldest time.Time
	for _, id := range e.Providers.Names() {
		from, err := e.provider(id)
		if err != nil {
			return nil, err
		}
		if _, ok := from.(provider.OfferSource); !ok {
			continue
		}
		account, err := e.account(ctx, id)
		if err != nil {
			out.Problems = append(out.Problems, &computersv1.SourceProblem{Source: id, Reason: "Its account cannot be read."})
			continue
		}
		refusal := account.mayRent()
		if refusal != nil && refusal.Gate == rentalv1.Gate_GATE_NOT_CONNECTED && !q.Unconnected {
			continue
		}
		offers, at, err := e.offers(ctx, id, browseAge)
		if err != nil {
			problem := &computersv1.SourceProblem{Source: id, Reason: because(err).Reason}
			if !at.IsZero() {
				problem.LastGoodAt = timestamppb.New(at)
			}
			out.Problems = append(out.Problems, problem)
		}
		if len(offers) > 0 && (oldest.IsZero() || at.Before(oldest)) {
			oldest = at
		}
		for _, o := range offers {
			if !fits(o, q.Need) {
				continue
			}
			price, err := priceOf(from, o)
			if err != nil {
				continue
			}
			start, t := asked, forever
			switch {
			case q.Keep:
			case q.ForTasks != nil:
				if start, t, err = tasksTerm(q.ForTasks, asked, now, o, price); err != nil {
					return nil, err
				}
			default:
				t = forTime(start, q.Duration, price)
			}
			r := &Rental{StartsAt: start}
			r.Price = price
			t.on(r)
			offer := offerProto(id, account.Name, o, at)
			look := r.outlook(now)
			offer.About = limit.Money(price.Currency, look.about)
			if !look.kept {
				offer.AtMost = limit.Money(price.Currency, look.most)
			}
			adds, err := e.Limit.Adds(ctx, r.commitment(), month.Due.GetCurrency())
			tasks := true
			if q.ForTasks != nil {
				_, tasks = e.takesTasks(ctx, o)
			}
			_, container := from.(provider.ContainerHost)
			switch {
			case !tasks, container:
				offer.Gate = rentalv1.Gate_GATE_CANNOT
			case refusal != nil:
				offer.Gate = refusal.Gate
			case month.Limit == nil && !price.Free && !noRate:
				offer.Gate = rentalv1.Gate_GATE_NO_LIMIT_SET
			case noRate || err != nil:
				offer.Gate = rentalv1.Gate_GATE_CANNOT
			case month.Due.GetMicros()+adds.GetMicros() > month.Limit.GetMicros() && adds.GetMicros() > 0:
				offer.Gate = rentalv1.Gate_GATE_OVER_LIMIT
			}
			rank := look.most
			if look.kept {
				rank = look.monthly
			}
			if converted, err := e.Limit.Convert(ctx, limit.Money(price.Currency, rank), month.Due.GetCurrency()); err == nil {
				rank = converted.Micros
			}
			all = append(all, ranked{offer, rank})
		}
	}
	order := func(o *rentalv1.Offer) int {
		switch {
		case o.Stock == rentalv1.Stock_STOCK_SOLD_OUT:
			return 2
		case o.Gate != rentalv1.Gate_GATE_UNSPECIFIED:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(all, func(a, b ranked) int {
		if d := order(a.offer) - order(b.offer); d != 0 {
			return d
		}
		return int(max(-1, min(1, a.cost-b.cost)))
	})
	for _, r := range all {
		out.Offers = append(out.Offers, r.offer)
	}
	if !oldest.IsZero() {
		out.PricesCheckedAt = timestamppb.New(oldest)
	}
	return out, nil
}

func fits(o provider.Offer, need *rentalv1.Need) bool {
	return o.Cores >= need.GetCores() && o.MemoryBytes >= need.GetMemoryBytes() && o.GPUMemoryBytes >= need.GetGpuMemoryBytes() && o.DiskBytes >= need.GetDiskBytes()
}

func offerProto(providerID, providerName string, o provider.Offer, at time.Time) *rentalv1.Offer {
	out := &rentalv1.Offer{Id: offerID(providerID, o), ProviderId: providerID, ProviderName: providerName, Region: o.Region, RegionName: o.RegionName, Size: o.Size, Name: o.Name, Hardware: hardware(o), Price: PriceProto(o), Stock: rentalv1.Stock_STOCK_UNKNOWN}
	if o.Available != nil {
		out.Stock, out.StockCheckedAt = rentalv1.Stock_STOCK_AVAILABLE, timestamppb.New(at)
		if !*o.Available {
			out.Stock = rentalv1.Stock_STOCK_SOLD_OUT
		}
	}
	if o.UsuallyReady > 0 {
		out.UsuallyReadyIn = durationpb.New(o.UsuallyReady)
	}
	return out
}

func hardware(o provider.Offer) *computersv1.Hardware {
	picture := "rack"
	if o.GPUMemoryBytes > 0 || o.GPUName != "" {
		picture = "gpu"
	}
	return &computersv1.Hardware{Os: "linux", Arch: o.Arch, Cores: o.Cores, MemoryBytes: o.MemoryBytes, GpuName: o.GPUName, GpuMemoryBytes: o.GPUMemoryBytes, DiskBytes: o.DiskBytes, Picture: picture}
}

// Hardware is what this rental has, as it was offered.
func (r *Rental) Hardware() *computersv1.Hardware { return hardware(r.Offer) }

func PriceProto(o provider.Offer) *computersv1.Price {
	out := &computersv1.Price{Hourly: o.Hourly, Monthly: o.Monthly, TaxBasis: o.TaxBasis}
	if o.BillingUnit > 0 {
		out.BillingUnit = durationpb.New(o.BillingUnit)
	}
	if !o.ObservedAt.IsZero() {
		out.ObservedAt = timestamppb.New(o.ObservedAt)
	}
	return out
}

// SoFar is what a rental has cost until now, and what this month's part is.
func (e *Engine) SoFar(ctx context.Context, r *Rental) (total, month *sharedv1.Money, err error) {
	if r.Cost != nil {
		total = r.Cost
	} else if total, err = e.settled(ctx, e.DB, r); err != nil {
		return nil, nil, err
	}
	rows, err := e.Limit.Of(ctx, e.DB, r.ID)
	if err != nil {
		return nil, nil, err
	}
	now := e.now()
	month = limit.Money(r.Price.Currency, 0)
	for _, row := range rows {
		if row.Until.IsZero() || row.Until.After(now) {
			row.Until, row.Open = now, false
		}
		if part := row.In(limit.MonthOf(now), now); part.Currency == month.Currency {
			month.Micros += part.Micros
		}
	}
	return total, month, nil
}
