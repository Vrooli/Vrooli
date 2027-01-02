package linode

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

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

const gibibyte = 1 << 30

// The listed price of a volume: https://www.linode.com/pricing/.
var volumePerGB = &sharedv1.Money{Currency: currency, Micros: 100_000}

type volume struct {
	ID       int       `json:"id"`
	Label    string    `json:"label"`
	Status   string    `json:"status"`
	Size     int64     `json:"size"`
	Region   string    `json:"region"`
	LinodeID *int      `json:"linode_id"`
	Tags     []string  `json:"tags"`
	Created  time.Time `json:"created"`
}

func (v volume) attached() bool { return v.LinodeID != nil }

type image struct {
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	Description string    `json:"description"`
	Type        string    `json:"type"`
	Status      string    `json:"status"`
	Size        int64     `json:"size"`
	Created     time.Time `json:"created"`
	IsPublic    bool      `json:"is_public"`
}

func (i image) saved() provider.SavedImage {
	// Linode stores images free of charge, so an image costs nothing each month.
	return provider.SavedImage{ID: i.ID, Bytes: i.Size * megabyte, Ready: i.Status == "available", Monthly: &sharedv1.Money{Currency: currency}}
}

// ResourcesOf is the instance alone. Linode's create makes no other billable
// thing, and the address that comes with it is included in the price.
func (*Provider) ResourcesOf(_ context.Context, serverID string) ([]provider.Resource, error) {
	return []provider.Resource{{Kind: provider.ResourceServer, ID: serverID}}, nil
}

// read fetches one resource by exact ID and says whether a server uses it.
func (p *Provider) read(ctx context.Context, r provider.Resource) (path string, attached bool, err error) {
	switch r.Kind {
	case provider.ResourceDisk:
		if !provider.NumericID(r.ID) {
			return "", false, fmt.Errorf("invalid Linode %s ID", r.Kind)
		}
		var out volume
		path = "/volumes/" + r.ID
		if err = p.api().Get(ctx, path, &out); err == nil {
			if strconv.Itoa(out.ID) != r.ID {
				return path, false, errors.New("Linode returned a different resource")
			}
			attached = out.attached()
		}
	case provider.ResourceImage:
		var out image
		path = "/images/" + r.ID
		if err = p.api().Get(ctx, path, &out); err == nil {
			if out.ID != r.ID {
				return path, false, errors.New("Linode returned a different resource")
			}
			if out.Type != "manual" {
				err = provider.ErrNotOurs
			}
		}
	default:
		err = fmt.Errorf("Linode has no %s to end", r.Kind)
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
		_, err := p.find(ctx, r.ID)
		return provider.GoneFrom(r, err)
	}
	_, _, err := p.read(ctx, r)
	return provider.GoneFrom(r, err)
}

func (p *Provider) Mark(ctx context.Context, serverID string) (string, error) {
	found, err := p.find(ctx, serverID)
	if err != nil {
		return "", err
	}
	return provider.MarkOf(provider.ParseTags(found.Tags))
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
	if _, err := p.find(ctx, serverID); err != nil {
		return nil, err
	}
	all, err := p.extras(ctx)
	return provider.OnServer(all, serverID, own), err
}

func (p *Provider) extras(ctx context.Context) ([]provider.Extra, error) {
	api := p.api()
	volumes, err := list(ctx, api, "/volumes", "data", func(v volume) string { return strconv.Itoa(v.ID) })
	if err != nil {
		return nil, err
	}
	images, err := list(ctx, api, "/images?type=manual", "data", func(i image) string { return i.ID })
	if err != nil {
		return nil, err
	}
	var out []provider.Extra
	for _, v := range volumes {
		x := provider.Extra{Leftover: provider.Leftover{
			Resource: provider.Resource{Kind: provider.ResourceDisk, ID: strconv.Itoa(v.ID)}, Name: v.Label, Region: v.Region,
			Bytes: v.Size * gibibyte, CreatedAt: v.Created.UTC(), Monthly: decimal.Scale(volumePerGB, big.NewRat(v.Size, 1)),
		}}
		if v.LinodeID != nil {
			x.On = []string{strconv.Itoa(*v.LinodeID)}
		}
		out = append(out, x)
	}
	for _, i := range images {
		out = append(out, provider.Extra{Leftover: provider.Leftover{
			Resource: provider.Resource{Kind: provider.ResourceImage, ID: i.ID}, Name: strings.TrimSpace(i.Label + " " + i.Description),
			Bytes: i.Size * megabyte, CreatedAt: i.Created.UTC(), Monthly: &sharedv1.Money{Currency: currency},
		}})
	}
	return out, nil
}

// ProbeKey reads the instances. A Linode token says its scopes on the profile,
// but nothing readable says whether this one can create or delete, so only
// looking is known.
func (p *Provider) ProbeKey(ctx context.Context) (provider.KeyPowers, error) {
	servers, err := p.List(ctx)
	if err != nil {
		return provider.KeyPowers{}, err
	}
	look := true
	return provider.KeyPowers{Look: &look, SmallKeys: true, Foreign: provider.Foreign(servers)}, nil
}

// An image being made has no name of its own yet, so its ID names the instance
// it came from and the label it will carry.
const pending = "making"

func (p *Provider) SaveImage(ctx context.Context, serverID, name string) (provider.SavedImage, error) {
	if name == "" || strings.Contains(name, ":") {
		return provider.SavedImage{}, errors.New("a saved image needs a name without a colon")
	}
	if _, err := p.Mark(ctx, serverID); err != nil {
		return provider.SavedImage{}, err
	}
	if err := p.api().Do(ctx, http.MethodPost, "/linode/instances/"+serverID+"/snapshot", nil, map[string]string{"label": name}, nil); err != nil {
		return provider.SavedImage{}, err
	}
	return provider.SavedImage{ID: strings.Join([]string{pending, serverID, name}, ":")}, nil
}

func (p *Provider) Image(ctx context.Context, id string) (provider.SavedImage, error) {
	if parts := strings.Split(id, ":"); len(parts) == 3 && parts[0] == pending {
		return p.pendingImage(ctx, parts[1], parts[2])
	}
	var out image
	if err := p.api().Get(ctx, "/images/"+id, &out); err != nil {
		return provider.SavedImage{}, err
	}
	if out.ID != id || out.Type != "manual" {
		return provider.SavedImage{}, errors.New("Linode returned a different image")
	}
	return out.saved(), nil
}

func (p *Provider) pendingImage(ctx context.Context, serverID, name string) (provider.SavedImage, error) {
	if !provider.NumericID(serverID) {
		return provider.SavedImage{}, errors.New("invalid Linode snapshot ID")
	}
	images, err := list(ctx, p.api(), "/images?type=manual", "data", func(i image) string { return i.ID })
	if err != nil {
		return provider.SavedImage{}, err
	}
	var found *image
	for i := range images {
		if images[i].Label == name {
			if found != nil {
				return provider.SavedImage{}, errors.New("two Linode images carry this name")
			}
			found = &images[i]
		}
	}
	if found == nil {
		return provider.SavedImage{ID: pending + ":" + serverID + ":" + name}, nil
	}
	return found.saved(), nil
}

// ImageMonthly prices an image of this size. Linode stores images free of
// charge, so the answer is zero.
func (*Provider) ImageMonthly(_ context.Context, _ int64) (*sharedv1.Money, error) {
	return &sharedv1.Money{Currency: currency}, nil
}

func (p *Provider) EndImage(ctx context.Context, id string) error {
	return p.EndResource(ctx, provider.Resource{Kind: provider.ResourceImage, ID: id})
}
