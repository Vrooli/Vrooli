// Package hetzner adapts the Hetzner Cloud API to Compute Manager's provider
// boundary. Shapes follow https://docs.hetzner.cloud/cloud.spec.json. The
// provider's service-specific terms must be reviewed separately from its
// general terms before enabling resale.
package hetzner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"compute-manager/internal/provider"
)

const DefaultBaseURL = "https://api.hetzner.cloud/v1"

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
func (*Provider) SupportsExactAbsence() {}

func (p *Provider) api() provider.API {
	base := p.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	return provider.API{Name: "Hetzner", BaseURL: base, HTTPClient: p.HTTPClient, Token: p.Token, Explain: explain}
}

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Codes are from the "Errors" section of https://docs.hetzner.cloud.
func explain(status int, body []byte) provider.Reason {
	var answer struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &answer)
	reason := provider.Reason{Code: answer.Error.Code}
	switch {
	case status == http.StatusNotFound && reason.Code == "not_found":
		reason.Err = provider.ErrInstanceNotFound
	case status == http.StatusForbidden && reason.Code == "forbidden":
		reason.Err = provider.ErrKeyRefused
	case reason.Code == "resource_unavailable":
		reason.Err = provider.ErrSoldOut
	case reason.Code == "maintenance":
		reason.Err = provider.ErrProviderUnavailable
	}
	return reason
}

type server struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Created   time.Time `json:"created"`
	PublicNet struct {
		IPv4 *serverAddress `json:"ipv4"`
	} `json:"public_net"`
	Location   place `json:"location"`
	ServerType struct {
		Name string `json:"name"`
	} `json:"server_type"`
	Image *struct {
		Name string `json:"name"`
	} `json:"image"`
	Labels map[string]string `json:"labels"`
}
type serverAddress struct {
	ID int    `json:"id"`
	IP string `json:"ip"`
}
type place struct {
	Name string `json:"name"`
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
	body.Name = "vrooli-compute-" + strconv.FormatInt(p.now().UnixNano(), 10)
	body.ServerType, body.Image, body.Location, body.UserData = spec.Size, spec.Image, spec.Region, spec.UserData
	body.Labels = provider.Marks(spec.Tags)
	body.PublicNet.EnableIPv4 = spec.IPv4
	var out struct {
		Server server `json:"server"`
	}
	if err := p.api().Do(ctx, http.MethodPost, "/servers", nil, body, &out); err != nil {
		return provider.Instance{}, err
	}
	made := out.Server
	if made.ID <= 0 || made.Created.IsZero() || made.Location.Name != spec.Region || made.ServerType.Name != spec.Size {
		return provider.Instance{}, provider.ErrCreateResponseLost
	}
	for key, value := range body.Labels {
		if made.Labels[key] != value {
			return provider.Instance{}, provider.ErrCreateResponseLost
		}
	}
	created := made.instance()
	if address := made.PublicNet.IPv4; spec.IPv4 && address != nil && address.ID > 0 {
		// Written down now, because it may turn out not to go with its server.
		created.Made = []provider.Resource{{Kind: provider.ResourceAddress, ID: strconv.Itoa(address.ID)}}
	}
	return created, nil
}

func (p *Provider) server(ctx context.Context, id string) (server, error) {
	if !provider.NumericID(id) {
		return server{}, errors.New("invalid Hetzner server ID")
	}
	var out struct {
		Server server `json:"server"`
	}
	if err := p.api().Get(ctx, "/servers/"+id, &out); err != nil {
		return server{}, err
	}
	if strconv.Itoa(out.Server.ID) != id {
		return server{}, errors.New("Hetzner returned a different server")
	}
	return out.Server, nil
}

func (p *Provider) Describe(ctx context.Context, id string) (provider.Instance, error) {
	found, err := p.server(ctx, id)
	if err != nil {
		return provider.Instance{}, err
	}
	return found.instance(), nil
}

func (p *Provider) List(ctx context.Context) ([]provider.Instance, error) {
	servers, err := list[server](ctx, p.api(), "/servers", "servers", func(s server) int { return s.ID })
	if err != nil {
		return nil, err
	}
	items := make([]provider.Instance, 0, len(servers))
	for _, item := range servers {
		items = append(items, item.instance())
	}
	return items, nil
}

func (p *Provider) Destroy(ctx context.Context, id string) error {
	if !provider.NumericID(id) {
		return errors.New("invalid Hetzner server ID")
	}
	return p.api().Do(ctx, http.MethodDelete, "/servers/"+id, nil, nil, nil)
}

func (s server) instance() provider.Instance {
	out := provider.Instance{ID: strconv.Itoa(s.ID), Name: s.Name, Region: s.Location.Name, Size: s.ServerType.Name, CreatedAt: s.Created.UTC(), Tags: s.Labels}
	if s.Image != nil {
		out.Image = s.Image.Name
	}
	if s.PublicNet.IPv4 != nil {
		out.Address = s.PublicNet.IPv4.IP
	}
	return out
}

// list reads every page or fails. A resource can be on any page after a lost
// create reply, so a partial list must never pass for the whole.
func list[T any](ctx context.Context, api provider.API, path, field string, id func(T) int) ([]T, error) {
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	seen := map[int]bool{}
	items := []T{}
	for page := 1; page <= 256; page++ {
		var raw map[string]json.RawMessage
		if err := api.Get(ctx, fmt.Sprintf("%s%sper_page=50&page=%d", path, separator, page), &raw); err != nil {
			return nil, err
		}
		var rows []T
		if err := json.Unmarshal(raw[field], &rows); err != nil || rows == nil {
			return nil, fmt.Errorf("Hetzner list is missing %s", field)
		}
		for _, row := range rows {
			if id(row) <= 0 || seen[id(row)] {
				return nil, fmt.Errorf("Hetzner %s changed while being read", field)
			}
			seen[id(row)] = true
			items = append(items, row)
		}
		var meta struct {
			Pagination *struct {
				Page int `json:"page"`
				Next int `json:"next_page"`
				Last int `json:"last_page"`
			} `json:"pagination"`
		}
		if len(raw["meta"]) > 0 {
			if err := json.Unmarshal(raw["meta"], &meta); err != nil {
				return nil, fmt.Errorf("decode Hetzner page: %w", err)
			}
		}
		at := meta.Pagination
		if at == nil && page == 1 {
			return items, nil
		}
		if at == nil || at.Page != page || (at.Last > 0 && at.Last < page) {
			return nil, errors.New("inconsistent Hetzner page")
		}
		if at.Next == 0 && at.Last <= page {
			return items, nil
		}
		if at.Next != page+1 || at.Last == page {
			return nil, errors.New("incomplete Hetzner list")
		}
	}
	return nil, errors.New("Hetzner list exceeded the page bound")
}
