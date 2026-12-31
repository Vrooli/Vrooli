package vultr

import (
	"context"
	"strconv"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/decimal"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

type plan struct {
	ID          string   `json:"id"`
	VCPUCount   int      `json:"vcpu_count"`
	RAM         int64    `json:"ram"`
	Disk        int64    `json:"disk"`
	MonthlyCost float64  `json:"monthly_cost"`
	HourlyCost  float64  `json:"hourly_cost"`
	Type        string   `json:"type"`
	Locations   []string `json:"locations"`
	GPUType     string   `json:"gpu_type"`
	GPURAM      int64    `json:"gpu_ram"`
}

type region struct {
	ID      string `json:"id"`
	City    string `json:"city"`
	Country string `json:"country"`
}

func money(value float64) *sharedv1.Money {
	if value <= 0 {
		return nil
	}
	return decimal.Money(currency, strconv.FormatFloat(value, 'f', -1, 64))
}

// Offers lists every plan Vultr sells, in each region it says it can make one.
// A plan names the regions it is offered in, but not whether it has stock
// right now, so a missing stock answer is nil rather than "sold out".
func (p *Provider) Offers(ctx context.Context) ([]provider.Offer, error) {
	api := p.api()
	plans, err := list(ctx, api, "/plans", "plans", func(pl plan) string { return pl.ID })
	if err != nil {
		return nil, err
	}
	places, err := list(ctx, api, "/regions", "regions", func(r region) string { return r.ID })
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(places))
	for _, at := range places {
		name := at.City
		if at.Country != "" {
			name += ", " + at.Country
		}
		names[at.ID] = name
	}
	now := p.now().UTC()
	var out []provider.Offer
	for _, pl := range plans {
		for _, at := range pl.Locations {
			offer := provider.Offer{
				Region: at, RegionName: names[at], Size: pl.ID, Name: pl.ID, Arch: "amd64",
				Cores: float64(pl.VCPUCount), MemoryBytes: pl.RAM << 20, DiskBytes: pl.Disk << 30,
				Hourly: money(pl.HourlyCost), Monthly: money(pl.MonthlyCost),
				TaxBasis: "before tax", BillingUnit: time.Hour, ObservedAt: now,
			}
			if pl.GPUType != "" {
				offer.GPUName = pl.GPUType
				offer.GPUMemoryBytes = pl.GPURAM << 20
			}
			out = append(out, offer)
		}
	}
	return out, nil
}
