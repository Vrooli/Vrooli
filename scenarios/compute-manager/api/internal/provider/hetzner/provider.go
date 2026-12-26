// Package hetzner adapts the Hetzner Cloud API to Compute Manager's narrow
// provider boundary. The provider's service-specific terms must be reviewed
// separately from its general terms before enabling resale.
package hetzner

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"compute-manager/internal/provider"
)

type TokenSource func(context.Context) (string, error)

type Provider struct {
	BaseURL    string
	HTTPClient *http.Client
	Token      TokenSource
	Now        func() time.Time
}

func (p *Provider) Name() string { return "hetzner" }
func (*Provider) Facts() provider.BillingFacts {
	return provider.BillingFacts{RoundingUnit: time.Hour, MinimumBillable: time.Hour, StoppedStillBills: true, InboundCountsToward: false}
}

type serverResponse struct {
	Server server `json:"server"`
}
type listResponse struct {
	Servers []server `json:"servers"`
	Meta    struct {
		Pagination *struct {
			Page int `json:"page"`
			Next int `json:"next_page"`
			Last int `json:"last_page"`
		} `json:"pagination"`
	} `json:"meta"`
}
type server struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	Created   time.Time `json:"created"`
	PublicNet struct {
		IPv4 struct {
			IP string `json:"ip"`
		} `json:"ipv4"`
	} `json:"public_net"`
	Datacenter struct {
		Location struct {
			Name string `json:"name"`
		} `json:"location"`
	} `json:"datacenter"`
	ServerType struct {
		Name string `json:"name"`
	} `json:"server_type"`
	Image struct {
		Name string `json:"name"`
	} `json:"image"`
	Labels map[string]string `json:"labels"`
}

func (p *Provider) Create(ctx context.Context, spec provider.Spec) (provider.Instance, error) {
	var body struct {
		Name       string `json:"name"`
		ServerType string `json:"server_type"`
		Image      string `json:"image"`
		Location   string `json:"location"`
		PublicNet  struct {
			EnableIPv4 bool `json:"enable_ipv4"`
			EnableIPv6 bool `json:"enable_ipv6"`
		} `json:"public_net"`
		UserData string            `json:"user_data,omitempty"`
		Labels   map[string]string `json:"labels,omitempty"`
	}
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	body.Name = "vrooli-compute-" + strconv.FormatInt(now().UnixNano(), 10)
	body.ServerType, body.Image, body.Location, body.UserData = spec.Size, spec.Image, spec.Region, spec.UserData
	// Labels are visible outside the account. Keep the local subject,
	// idempotency key and internal expiration timestamp in the journal.
	if id := spec.Tags["vrooli-intent-id"]; id != "" {
		body.Labels = map[string]string{"vrooli-managed": "compute-manager", "vrooli-intent-id": id, "vrooli-binding": provider.RentalBinding(id, spec.Tags["vrooli-tenant"], spec.Tags["vrooli-request"])}
	}
	body.PublicNet.EnableIPv4, body.PublicNet.EnableIPv6 = spec.IPv4, false
	var out serverResponse
	if err := p.do(ctx, http.MethodPost, "/servers", body, &out); err != nil {
		return provider.Instance{}, err
	}
	if out.Server.ID <= 0 || out.Server.Created.IsZero() || out.Server.Datacenter.Location.Name != spec.Region || out.Server.ServerType.Name != spec.Size {
		return provider.Instance{}, provider.ErrCreateResponseLost
	}
	for key, value := range body.Labels {
		if out.Server.Labels[key] != value {
			return provider.Instance{}, provider.ErrCreateResponseLost
		}
	}
	return p.mapServer(out.Server), nil
}

func (p *Provider) Describe(ctx context.Context, id string) (provider.Instance, error) {
	if n, err := strconv.ParseUint(id, 10, 64); err != nil || n == 0 || strconv.FormatUint(n, 10) != id {
		return provider.Instance{}, errors.New("invalid Hetzner server ID")
	}
	var out serverResponse
	if err := p.do(ctx, http.MethodGet, "/servers/"+id, nil, &out); err != nil {
		var missing *provider.HTTPNotFound
		var response struct{ Error struct{ Code string } }
		if errors.As(err, &missing) && json.Unmarshal(missing.Body, &response) == nil && response.Error.Code == "not_found" {
			return provider.Instance{}, provider.ErrInstanceNotFound
		}
		return provider.Instance{}, err
	}
	if strconv.Itoa(out.Server.ID) != id {
		return provider.Instance{}, errors.New("provider readback returned another instance")
	}
	return p.mapServer(out.Server), nil
}

func (p *Provider) List(ctx context.Context) ([]provider.Instance, error) {
	// A resource can be on any page after a lost create reply. Never return
	// a partial list as an authoritative inventory.
	seen := map[int]bool{}
	var items []provider.Instance
	for page := 1; page <= 256; page++ {
		path := "/servers"
		if page > 1 {
			path += "?page=" + strconv.Itoa(page)
		}
		var out listResponse
		if err := p.do(ctx, http.MethodGet, path, nil, &out); err != nil {
			return nil, err
		}
		if out.Servers == nil {
			return nil, errors.New("Hetzner inventory missing servers")
		}
		for _, item := range out.Servers {
			if item.ID <= 0 || seen[item.ID] {
				return nil, errors.New("Hetzner inventory changed or returned an invalid ID")
			}
			seen[item.ID] = true
			items = append(items, p.mapServer(item))
		}
		pagination := out.Meta.Pagination
		if pagination == nil && page == 1 {
			return items, nil
		}
		if pagination == nil || pagination.Page != page || (pagination.Last > 0 && pagination.Last < page) {
			return nil, errors.New("inconsistent Hetzner inventory page")
		}
		if pagination.Next == 0 && pagination.Last <= page {
			return items, nil
		}
		if pagination.Next != page+1 || pagination.Last == page {
			return nil, errors.New("incomplete Hetzner inventory")
		}
	}
	return nil, errors.New("Hetzner inventory exceeded bounded page count")
}

func (p *Provider) Destroy(ctx context.Context, id string) error {
	if n, err := strconv.ParseUint(id, 10, 64); err != nil || n == 0 || strconv.FormatUint(n, 10) != id {
		return errors.New("invalid Hetzner server ID")
	}
	return p.do(ctx, http.MethodDelete, "/servers/"+id, nil, nil)
}

func (p *Provider) mapServer(s server) provider.Instance {
	return provider.Instance{ID: strconv.Itoa(s.ID), Region: s.Datacenter.Location.Name, Size: s.ServerType.Name, Image: s.Image.Name, Address: s.PublicNet.IPv4.IP, CreatedAt: s.Created.UTC(), Tags: s.Labels}
}

func (p *Provider) do(ctx context.Context, method, path string, payload, out any) error {
	return provider.DoJSONRequest(ctx, p.Token, p.HTTPClient, p.BaseURL, "https://api.hetzner.cloud/v1", "Hetzner", method, path, payload, out)
}
func (*Provider) SupportsExactAbsence() {}
