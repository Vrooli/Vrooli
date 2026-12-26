package hetzner

import (
	"context"
	"errors"
	"math/big"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/decimal"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

type amount struct {
	Net string `json:"net"`
}
type termPrice struct {
	Location string `json:"location"`
	Hourly   amount `json:"price_hourly"`
	Monthly  amount `json:"price_monthly"`
}
type priceList struct {
	Currency   string `json:"currency"`
	PrimaryIPs []struct {
		Type   string      `json:"type"`
		Prices []termPrice `json:"prices"`
	} `json:"primary_ips"`
	FloatingIPs []struct {
		Type   string      `json:"type"`
		Prices []termPrice `json:"prices"`
	} `json:"floating_ips"`
	Image struct {
		PerGB amount `json:"price_per_gb_month"`
	} `json:"image"`
	Volume struct {
		PerGB amount `json:"price_per_gb_month"`
	} `json:"volume"`
}

func (l priceList) net(a amount) *sharedv1.Money { return decimal.Money(l.Currency, a.Net) }

func (l priceList) primaryIPv4(location string) (hourly, monthly *sharedv1.Money) {
	for _, kind := range l.PrimaryIPs {
		for _, price := range kind.Prices {
			if kind.Type == "ipv4" && price.Location == location {
				return l.net(price.Hourly), l.net(price.Monthly)
			}
		}
	}
	return nil, nil
}

func (l priceList) floatingIP(kind, location string) *sharedv1.Money {
	for _, entry := range l.FloatingIPs {
		for _, price := range entry.Prices {
			if entry.Type == kind && price.Location == location {
				return l.net(price.Monthly)
			}
		}
	}
	return nil
}

func (l priceList) image(i image) *sharedv1.Money {
	if i.ImageSize == nil {
		return nil
	}
	return decimal.Scale(l.net(l.Image.PerGB), new(big.Rat).SetFloat64(*i.ImageSize))
}

// ImageMonthly prices an image of this size.
func (p *Provider) ImageMonthly(ctx context.Context, bytes int64) (*sharedv1.Money, error) {
	prices, err := p.pricing(ctx)
	if err != nil {
		return nil, err
	}
	return decimal.Scale(prices.net(prices.Image.PerGB), big.NewRat(bytes, gigabyte)), nil
}

func (p *Provider) pricing(ctx context.Context) (priceList, error) {
	var out struct {
		Pricing priceList `json:"pricing"`
	}
	if err := p.api().Get(ctx, "/pricing", &out); err != nil {
		return priceList{}, err
	}
	if out.Pricing.Currency == "" {
		return priceList{}, errors.New("Hetzner prices carry no currency")
	}
	return out.Pricing, nil
}

type serverType struct {
	ID           int         `json:"id"`
	Name         string      `json:"name"`
	Cores        float64     `json:"cores"`
	Memory       float64     `json:"memory"`
	Disk         int64       `json:"disk"`
	Architecture string      `json:"architecture"`
	Prices       []termPrice `json:"prices"`
	Locations    []struct {
		Name        string `json:"name"`
		Available   *bool  `json:"available"`
		Deprecation *struct {
			UnavailableAfter time.Time `json:"unavailable_after"`
		} `json:"deprecation"`
	} `json:"locations"`
}

// Offers prices a server together with the public IPv4 address it is made
// with, because Hetzner charges for that address separately.
func (p *Provider) Offers(ctx context.Context) ([]provider.Offer, error) {
	prices, err := p.pricing(ctx)
	if err != nil {
		return nil, err
	}
	api := p.api()
	types, err := list[serverType](ctx, api, "/server_types", "server_types", func(t serverType) int { return t.ID })
	if err != nil {
		return nil, err
	}
	type location struct {
		ID      int    `json:"id"`
		Name    string `json:"name"`
		City    string `json:"city"`
		Country string `json:"country"`
	}
	places, err := list[location](ctx, api, "/locations", "locations", func(l location) int { return l.ID })
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(places))
	for _, at := range places {
		names[at.Name] = at.City + ", " + at.Country
	}
	now := p.now().UTC()
	var out []provider.Offer
	for _, size := range types {
		byPlace := make(map[string]termPrice, len(size.Prices))
		for _, price := range size.Prices {
			byPlace[price.Location] = price
		}
		for _, at := range size.Locations {
			price, priced := byPlace[at.Name]
			if !priced || (at.Deprecation != nil && !now.Before(at.Deprecation.UnavailableAfter)) {
				continue
			}
			ipHour, ipMonth := prices.primaryIPv4(at.Name)
			arch := size.Architecture
			if arch == "x86" {
				arch = "amd64"
			} else if arch == "arm" {
				arch = "arm64"
			}
			out = append(out, provider.Offer{
				Region: at.Name, RegionName: names[at.Name], Size: size.Name, Name: size.Name, Arch: arch,
				Cores: size.Cores, MemoryBytes: int64(size.Memory * gigabyte), DiskBytes: size.Disk * gigabyte,
				Hourly: decimal.Sum(prices.net(price.Hourly), ipHour), Monthly: decimal.Sum(prices.net(price.Monthly), ipMonth),
				AddressMonthly: ipMonth,
				TaxBasis:       "before tax", BillingUnit: time.Hour, Available: at.Available, ObservedAt: now,
			})
		}
	}
	return out, nil
}
