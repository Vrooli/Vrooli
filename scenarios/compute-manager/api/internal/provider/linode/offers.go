package linode

import (
	"context"
	"strconv"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/decimal"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// megabyte is Linode's own unit for memory and disk.
const megabyte = 1 << 20

type typePrice struct {
	Hourly  float64 `json:"hourly"`
	Monthly float64 `json:"monthly"`
}

type serverType struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Class  string `json:"class"`
	VCPUs  int    `json:"vcpus"`
	Memory int64  `json:"memory"`
	Disk   int64  `json:"disk"`
	GPUs   int    `json:"gpus"`
	Price  struct {
		Hourly  float64 `json:"hourly"`
		Monthly float64 `json:"monthly"`
	} `json:"price"`
	RegionPrices []struct {
		ID      string  `json:"id"`
		Hourly  float64 `json:"hourly"`
		Monthly float64 `json:"monthly"`
	} `json:"region_prices"`
}

type region struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
}

func money(value float64) *sharedv1.Money {
	if value <= 0 {
		return nil
	}
	return decimal.Money(currency, strconv.FormatFloat(value, 'f', -1, 64))
}

// Offers lists every size Linode sells, in every region it rents in. Linode
// does not publish per-size stock through this endpoint, so a missing stock
// answer is nil rather than "sold out".
func (p *Provider) Offers(ctx context.Context) ([]provider.Offer, error) {
	api := p.api()
	types, err := list(ctx, api, "/linode/types", "data", func(t serverType) string { return t.ID })
	if err != nil {
		return nil, err
	}
	places, err := list(ctx, api, "/regions", "data", func(r region) string { return r.ID })
	if err != nil {
		return nil, err
	}
	now := p.now().UTC()
	var out []provider.Offer
	for _, size := range types {
		byPlace := map[string]typePrice{}
		for _, price := range size.RegionPrices {
			byPlace[price.ID] = typePrice{Hourly: price.Hourly, Monthly: price.Monthly}
		}
		for _, at := range places {
			if at.Status != "" && at.Status != "ok" {
				continue
			}
			price := typePrice{Hourly: size.Price.Hourly, Monthly: size.Price.Monthly}
			if override, ok := byPlace[at.ID]; ok {
				price = override
			}
			offer := provider.Offer{
				Region: at.ID, RegionName: at.Label, Size: size.ID, Name: size.Label, Arch: "amd64",
				Cores: float64(size.VCPUs), MemoryBytes: size.Memory * megabyte, DiskBytes: size.Disk * megabyte,
				Hourly: money(price.Hourly), Monthly: money(price.Monthly),
				TaxBasis: "before tax", BillingUnit: time.Hour, ObservedAt: now,
			}
			if size.GPUs > 0 {
				offer.GPUName = size.Label
			}
			out = append(out, offer)
		}
	}
	return out, nil
}
