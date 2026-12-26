package digitalocean

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/decimal"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

type size struct {
	Slug         string      `json:"slug"`
	Memory       int64       `json:"memory"`
	VCPUs        float64     `json:"vcpus"`
	Disk         int64       `json:"disk"`
	PriceMonthly json.Number `json:"price_monthly"`
	PriceHourly  json.Number `json:"price_hourly"`
	Regions      []string    `json:"regions"`
	Available    bool        `json:"available"`
	Description  string      `json:"description"`
	GPU          *struct {
		Count int64  `json:"count"`
		Model string `json:"model"`
		VRAM  struct {
			Amount int64  `json:"amount"`
			Unit   string `json:"unit"`
		} `json:"vram"`
	} `json:"gpu_info"`
}

// Offers lists each size where it can be made. A Droplet's price already holds
// its disk and its public address.
func (p *Provider) Offers(ctx context.Context) ([]provider.Offer, error) {
	api := p.api()
	sizes, err := list(ctx, api, "/sizes", "sizes", func(s size) string { return s.Slug })
	if err != nil {
		return nil, err
	}
	regions, err := list(ctx, api, "/regions", "regions", func(r region) string { return r.Slug })
	if err != nil {
		return nil, err
	}
	places := make(map[string]region, len(regions))
	for _, at := range regions {
		places[at.Slug] = at
	}
	now := p.now().UTC()
	var out []provider.Offer
	for _, s := range sizes {
		for _, slug := range s.Regions {
			at, known := places[slug]
			if !known {
				continue
			}
			available := s.Available && at.Available
			offer := provider.Offer{
				Region: slug, RegionName: at.Name, Size: s.Slug, Name: s.Slug, Arch: "amd64",
				Cores: s.VCPUs, MemoryBytes: s.Memory << 20, DiskBytes: s.Disk * gibibyte,
				Hourly: decimal.Money(currency, s.PriceHourly.String()), Monthly: decimal.Money(currency, s.PriceMonthly.String()),
				TaxBasis: "before tax", BillingUnit: time.Second, Available: &available, ObservedAt: now,
			}
			if s.GPU != nil {
				offer.GPUName = s.GPU.Model
				if strings.EqualFold(s.GPU.VRAM.Unit, "gib") {
					offer.GPUMemoryBytes = s.GPU.VRAM.Amount * gibibyte
				}
			}
			out = append(out, offer)
		}
	}
	return out, nil
}

type invoiceSummary struct {
	UUID   string `json:"invoice_uuid"`
	Period string `json:"invoice_period"`
}

type invoiceItem struct {
	Amount      string `json:"amount"`
	Product     string `json:"product"`
	ResourceID  string `json:"resource_id"`
	Resource    string `json:"resource_uuid"`
	Description string `json:"description"`
	StartTime   string `json:"start_time"`
	EndTime     string `json:"end_time"`
}

// Charges reads each invoice whose month touches the range, and the preview of
// the month still running. A line is never cut: its own dates come with it.
func (p *Provider) Charges(ctx context.Context, from, to time.Time) ([]provider.Charge, error) {
	if !from.Before(to) {
		return nil, fmt.Errorf("a charge range must end after it starts")
	}
	api := p.api()
	invoices, err := list(ctx, api, "/customers/my/invoices", "invoices", func(i invoiceSummary) string { return i.UUID })
	if err != nil {
		return nil, err
	}
	var current struct {
		Preview *invoiceSummary `json:"invoice_preview"`
	}
	if err := api.Get(ctx, "/customers/my/invoices?per_page=1&page=1", &current); err != nil {
		return nil, err
	}
	var out []provider.Charge
	read := func(invoice invoiceSummary, basis sharedv1.Basis) error {
		if !invoice.touches(from, to) {
			return nil
		}
		items, err := list[invoiceItem](ctx, api, "/customers/my/invoices/"+url.PathEscape(invoice.UUID), "invoice_items", nil)
		if err != nil {
			return err
		}
		for _, item := range items {
			charge, ours, err := item.charge(basis)
			if err != nil {
				return err
			}
			if ours && charge.To.After(from) && charge.From.Before(to) {
				out = append(out, charge)
			}
		}
		return nil
	}
	for _, invoice := range invoices {
		if err := read(invoice, sharedv1.Basis_BASIS_INVOICE); err != nil {
			return nil, err
		}
	}
	if preview := current.Preview; preview != nil && preview.UUID != "" && !slices.ContainsFunc(invoices, func(i invoiceSummary) bool { return i.UUID == preview.UUID }) {
		if err := read(*preview, sharedv1.Basis_BASIS_PROVIDER_USAGE); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// touches keeps an invoice whose month cannot be read, because skipping it
// would hide its lines.
func (i invoiceSummary) touches(from, to time.Time) bool {
	month, err := time.Parse("2006-01", i.Period)
	return err != nil || (month.Before(to) && month.AddDate(0, 1, 0).After(from))
}

// Only lines for things a rental can have are charges here. Other products on
// the same account belong to no computer.
var products = []struct {
	word string
	kind provider.ResourceKind
}{
	{"snapshot", provider.ResourceImage},
	{"droplet", provider.ResourceServer},
	{"volume", provider.ResourceDisk},
	{"block storage", provider.ResourceDisk},
	{"reserved ip", provider.ResourceAddress},
	{"floating ip", provider.ResourceAddress},
}

func (i invoiceItem) charge(basis sharedv1.Basis) (provider.Charge, bool, error) {
	var kind provider.ResourceKind
	for _, product := range products {
		if strings.Contains(strings.ToLower(i.Product), product.word) {
			kind = product.kind
			break
		}
	}
	if kind == "" {
		return provider.Charge{}, false, nil
	}
	// Droplets go by number. A volume's own ID is its UUID.
	id := i.ResourceID
	if i.Resource != "" && (id == "" || kind == provider.ResourceDisk) {
		id = i.Resource
	}
	amount := decimal.Money(currency, i.Amount)
	start, startErr := time.Parse(time.RFC3339, i.StartTime)
	end, endErr := time.Parse(time.RFC3339, i.EndTime)
	if id == "" || amount == nil || startErr != nil || endErr != nil || !end.After(start) {
		return provider.Charge{}, false, fmt.Errorf("a DigitalOcean %s line cannot be read", kind)
	}
	return provider.Charge{Resource: provider.Resource{Kind: kind, ID: id}, Name: i.Description, From: start.UTC(), To: end.UTC(), Amount: amount, Basis: basis}, true, nil
}
