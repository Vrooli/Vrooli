package hetzner

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/decimal"
)

// Primary and floating IPs are numbered separately, so a floating one carries
// this prefix in its resource ID.
const floating = "floating:"

type primaryIP struct {
	ID         int       `json:"id"`
	Name       string    `json:"name"`
	Type       string    `json:"type"`
	Created    time.Time `json:"created"`
	Location   place     `json:"location"`
	AssigneeID *int      `json:"assignee_id"`
	AutoDelete bool      `json:"auto_delete"`
}
type floatingIP struct {
	ID           int       `json:"id"`
	Name         string    `json:"name"`
	Type         string    `json:"type"`
	Created      time.Time `json:"created"`
	HomeLocation place     `json:"home_location"`
	Server       *int      `json:"server"`
}
type volume struct {
	ID       int       `json:"id"`
	Name     string    `json:"name"`
	Created  time.Time `json:"created"`
	Location place     `json:"location"`
	Size     int64     `json:"size"`
	Server   *int      `json:"server"`
	Assignee *struct {
		ID int `json:"id"`
	} `json:"assignee"`
}

func (v volume) on() *int {
	if v.Server == nil && v.Assignee != nil {
		return &v.Assignee.ID
	}
	return v.Server
}

func (v volume) attached() bool { return v.on() != nil }

type image struct {
	ID          int       `json:"id"`
	Type        string    `json:"type"`
	Status      string    `json:"status"`
	Description string    `json:"description"`
	Created     time.Time `json:"created"`
	ImageSize   *float64  `json:"image_size"`
}

func (i image) bytes() int64 {
	if i.ImageSize == nil {
		return 0
	}
	return int64(*i.ImageSize * gigabyte)
}

const gigabyte = 1 << 30

// ResourcesOf is the server and an IPv4 address that is set to go with it. By
// now one that is not may be the person's own, so it stays out. Create names the
// address it made whatever that is set to.
func (p *Provider) ResourcesOf(ctx context.Context, serverID string) ([]provider.Resource, error) {
	found, err := p.server(ctx, serverID)
	if err != nil {
		return nil, err
	}
	out := []provider.Resource{{Kind: provider.ResourceServer, ID: serverID}}
	if found.PublicNet.IPv4 == nil || found.PublicNet.IPv4.ID <= 0 {
		return out, nil
	}
	id := strconv.Itoa(found.PublicNet.IPv4.ID)
	var answer struct {
		IP primaryIP `json:"primary_ip"`
	}
	switch err := p.api().Get(ctx, "/primary_ips/"+id, &answer); {
	case errors.Is(err, provider.ErrInstanceNotFound):
		// It went since the server was read. The server itself is still there.
		return out, nil
	case err != nil:
		return nil, err
	case strconv.Itoa(answer.IP.ID) != id:
		return nil, errors.New("Hetzner returned a different resource")
	}
	if answer.IP.AutoDelete {
		out = append(out, provider.Resource{Kind: provider.ResourceAddress, ID: id})
	}
	return out, nil
}

// read fetches one resource by exact ID and says whether a server uses it.
func (p *Provider) read(ctx context.Context, r provider.Resource) (path string, attached bool, err error) {
	number := strings.TrimPrefix(r.ID, floating)
	if !provider.NumericID(number) || (number != r.ID && r.Kind != provider.ResourceAddress) {
		return "", false, fmt.Errorf("invalid Hetzner %s ID", r.Kind)
	}
	same := func(id int) error {
		if strconv.Itoa(id) != number {
			return errors.New("Hetzner returned a different resource")
		}
		return nil
	}
	switch {
	case r.Kind == provider.ResourceDisk:
		var out struct {
			Volume volume `json:"volume"`
		}
		path = "/volumes/" + number
		if err = p.api().Get(ctx, path, &out); err == nil {
			attached, err = out.Volume.attached(), same(out.Volume.ID)
		}
	case number != r.ID:
		var out struct {
			IP floatingIP `json:"floating_ip"`
		}
		path = "/floating_ips/" + number
		if err = p.api().Get(ctx, path, &out); err == nil {
			attached, err = out.IP.Server != nil, same(out.IP.ID)
		}
	case r.Kind == provider.ResourceAddress:
		var out struct {
			IP primaryIP `json:"primary_ip"`
		}
		path = "/primary_ips/" + number
		if err = p.api().Get(ctx, path, &out); err == nil {
			attached, err = out.IP.AssigneeID != nil, same(out.IP.ID)
		}
	case r.Kind == provider.ResourceImage:
		var out struct {
			Image image `json:"image"`
		}
		path = "/images/" + number
		if err = p.api().Get(ctx, path, &out); err == nil {
			if err = same(out.Image.ID); err == nil && out.Image.Type != "snapshot" {
				err = provider.ErrNotOurs
			}
		}
	default:
		err = fmt.Errorf("Hetzner has no %s to end", r.Kind)
	}
	return path, attached, err
}

func (p *Provider) EndResource(ctx context.Context, r provider.Resource) error {
	if r.Kind == provider.ResourceServer {
		_, err := p.Mark(ctx, r.ID)
		if errors.Is(err, provider.ErrInstanceNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return provider.Ended(p.Destroy(ctx, r.ID))
	}
	path, attached, err := p.read(ctx, r)
	if errors.Is(err, provider.ErrInstanceNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if attached {
		return provider.ErrStillAttached
	}
	return provider.Ended(p.api().Do(ctx, http.MethodDelete, path, nil, nil, nil))
}

func (p *Provider) ConfirmGone(ctx context.Context, r provider.Resource) error {
	if r.Kind == provider.ResourceServer {
		_, err := p.server(ctx, r.ID)
		return provider.GoneFrom(r, err)
	}
	_, _, err := p.read(ctx, r)
	return provider.GoneFrom(r, err)
}

func (p *Provider) Mark(ctx context.Context, serverID string) (string, error) {
	found, err := p.server(ctx, serverID)
	if err != nil {
		return "", err
	}
	return provider.MarkOf(found.Labels)
}

func (p *Provider) Leftovers(ctx context.Context) ([]provider.Leftover, error) {
	all, err := p.extras(ctx)
	return provider.Loose(all), err
}

// Attached reads the server first: a server that is gone has nothing on it.
func (p *Provider) Attached(ctx context.Context, serverID string) ([]provider.Leftover, error) {
	own, err := p.ResourcesOf(ctx, serverID)
	if err != nil {
		return nil, err
	}
	all, err := p.extras(ctx)
	return provider.OnServer(all, serverID, own), err
}

func (p *Provider) extras(ctx context.Context) ([]provider.Extra, error) {
	prices, err := p.pricing(ctx)
	if err != nil {
		return nil, err
	}
	api := p.api()
	volumes, err := list[volume](ctx, api, "/volumes", "volumes", func(v volume) int { return v.ID })
	if err != nil {
		return nil, err
	}
	addresses, err := list[primaryIP](ctx, api, "/primary_ips", "primary_ips", func(a primaryIP) int { return a.ID })
	if err != nil {
		return nil, err
	}
	floats, err := list[floatingIP](ctx, api, "/floating_ips", "floating_ips", func(a floatingIP) int { return a.ID })
	if err != nil {
		return nil, err
	}
	images, err := list[image](ctx, api, "/images?type=snapshot", "images", func(i image) int { return i.ID })
	if err != nil {
		return nil, err
	}
	var out []provider.Extra
	add := func(on *int, one provider.Leftover) {
		x := provider.Extra{Leftover: one}
		if on != nil {
			x.On = []string{strconv.Itoa(*on)}
		}
		out = append(out, x)
	}
	for _, v := range volumes {
		add(v.on(), provider.Leftover{Resource: provider.Resource{Kind: provider.ResourceDisk, ID: strconv.Itoa(v.ID)}, Name: v.Name, Region: v.Location.Name, Bytes: v.Size * gigabyte, CreatedAt: v.Created.UTC(), Monthly: decimal.Scale(prices.net(prices.Volume.PerGB), big.NewRat(v.Size, 1))})
	}
	for _, a := range addresses {
		// IPv6 is free, so an unused one costs nothing.
		if a.Type == "ipv4" {
			_, monthly := prices.primaryIPv4(a.Location.Name)
			add(a.AssigneeID, provider.Leftover{Resource: provider.Resource{Kind: provider.ResourceAddress, ID: strconv.Itoa(a.ID)}, Name: a.Name, Region: a.Location.Name, CreatedAt: a.Created.UTC(), Monthly: monthly})
		}
	}
	for _, a := range floats {
		add(a.Server, provider.Leftover{Resource: provider.Resource{Kind: provider.ResourceAddress, ID: floating + strconv.Itoa(a.ID)}, Name: a.Name, Region: a.HomeLocation.Name, CreatedAt: a.Created.UTC(), Monthly: prices.floatingIP(a.Type, a.HomeLocation.Name)})
	}
	for _, i := range images {
		add(nil, provider.Leftover{Resource: provider.Resource{Kind: provider.ResourceImage, ID: strconv.Itoa(i.ID)}, Name: i.Description, Bytes: i.bytes(), CreatedAt: i.Created.UTC(), Monthly: prices.image(i)})
	}
	return out, nil
}

// ProbeKey reads the servers. Hetzner keys are "Read" or "Read & Write" for a
// whole project, and nothing readable says which, so only looking is known.
func (p *Provider) ProbeKey(ctx context.Context) (provider.KeyPowers, error) {
	servers, err := p.List(ctx)
	if err != nil {
		return provider.KeyPowers{}, err
	}
	look := true
	return provider.KeyPowers{Look: &look, Foreign: provider.Foreign(servers)}, nil
}

func (p *Provider) SaveImage(ctx context.Context, serverID, name string) (provider.SavedImage, error) {
	if _, err := p.Mark(ctx, serverID); err != nil {
		return provider.SavedImage{}, err
	}
	body := map[string]any{"type": "snapshot", "description": name, "labels": map[string]string{provider.MarkManaged: "compute-manager"}}
	var out struct {
		Image image `json:"image"`
	}
	if err := p.api().Do(ctx, http.MethodPost, "/servers/"+serverID+"/actions/create_image", nil, body, &out); err != nil {
		return provider.SavedImage{}, err
	}
	if out.Image.ID <= 0 {
		return provider.SavedImage{}, provider.ErrCreateResponseLost
	}
	return p.saved(ctx, out.Image), nil
}

func (p *Provider) Image(ctx context.Context, id string) (provider.SavedImage, error) {
	if !provider.NumericID(id) {
		return provider.SavedImage{}, errors.New("invalid Hetzner image ID")
	}
	var out struct {
		Image image `json:"image"`
	}
	if err := p.api().Get(ctx, "/images/"+id, &out); err != nil {
		return provider.SavedImage{}, err
	}
	if strconv.Itoa(out.Image.ID) != id || out.Image.Type != "snapshot" {
		return provider.SavedImage{}, errors.New("Hetzner returned a different image")
	}
	return p.saved(ctx, out.Image), nil
}

func (p *Provider) saved(ctx context.Context, i image) provider.SavedImage {
	out := provider.SavedImage{ID: strconv.Itoa(i.ID), Bytes: i.bytes(), Ready: i.Status == "available"}
	// A missing price leaves the price unknown. The image itself is still good.
	if prices, err := p.pricing(ctx); err == nil {
		out.Monthly = prices.image(i)
	}
	return out
}

func (p *Provider) EndImage(ctx context.Context, id string) error {
	return p.EndResource(ctx, provider.Resource{Kind: provider.ResourceImage, ID: id})
}
