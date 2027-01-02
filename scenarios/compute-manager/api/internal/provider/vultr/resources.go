package vultr

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/decimal"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// The listed prices: https://www.vultr.com/pricing/.
var (
	// Charged only while nothing uses it.
	reservedIPMonthly = &sharedv1.Money{Currency: currency, Micros: 3_000_000}
	snapshotPerGB     = &sharedv1.Money{Currency: currency, Micros: 50_000}
)

type block struct {
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	SizeGB      int64     `json:"size_gb"`
	Region      string    `json:"region"`
	Cost        float64   `json:"cost"`
	AttachedTo  string    `json:"attached_to_instance"`
	DateCreated time.Time `json:"date_created"`
}

type snapshot struct {
	ID          string    `json:"id"`
	Description string    `json:"description"`
	Size        int64     `json:"size"`
	Status      string    `json:"status"`
	DateCreated time.Time `json:"date_created"`
}

type reservedIP struct {
	ID         string `json:"id"`
	IP         string `json:"ip"`
	Region     string `json:"region"`
	InstanceID string `json:"instance_id"`
}

// ResourcesOf is the instance alone. Vultr's create makes no other billable
// thing, and the address that comes with it is included in the price.
func (*Provider) ResourcesOf(_ context.Context, serverID string) ([]provider.Resource, error) {
	return []provider.Resource{{Kind: provider.ResourceServer, ID: serverID}}, nil
}

// read fetches one resource by exact ID and says whether a server uses it.
func (p *Provider) read(ctx context.Context, r provider.Resource) (path string, attached bool, err error) {
	if !uuid.MatchString(r.ID) {
		return "", false, fmt.Errorf("invalid Vultr %s ID", r.Kind)
	}
	same := func(id string) error {
		if id != r.ID {
			return errors.New("Vultr returned a different resource")
		}
		return nil
	}
	switch r.Kind {
	case provider.ResourceDisk:
		var out struct {
			Block block `json:"block"`
		}
		path = "/blocks/" + r.ID
		if err = p.api().Get(ctx, path, &out); err == nil {
			attached, err = out.Block.AttachedTo != "", same(out.Block.ID)
		}
	case provider.ResourceImage:
		var out struct {
			Snapshot snapshot `json:"snapshot"`
		}
		path = "/snapshots/" + r.ID
		if err = p.api().Get(ctx, path, &out); err == nil {
			err = same(out.Snapshot.ID)
		}
	case provider.ResourceAddress:
		var out struct {
			IP reservedIP `json:"reserved_ip"`
		}
		path = "/reserved-ips/" + r.ID
		if err = p.api().Get(ctx, path, &out); err == nil {
			attached, err = out.IP.InstanceID != "", same(out.IP.ID)
		}
	default:
		err = fmt.Errorf("Vultr has no %s to end", r.Kind)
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
	if _, err := p.find(ctx, serverID); err != nil {
		return nil, err
	}
	all, err := p.extras(ctx)
	return provider.OnServer(all, serverID, nil), err
}

func (p *Provider) extras(ctx context.Context) ([]provider.Extra, error) {
	api := p.api()
	blocks, err := list(ctx, api, "/blocks", "blocks", func(b block) string { return b.ID })
	if err != nil {
		return nil, err
	}
	snapshots, err := list(ctx, api, "/snapshots", "snapshots", func(s snapshot) string { return s.ID })
	if err != nil {
		return nil, err
	}
	addresses, err := list(ctx, api, "/reserved-ips", "reserved_ips", func(a reservedIP) string { return a.ID })
	if err != nil {
		return nil, err
	}
	var out []provider.Extra
	for _, b := range blocks {
		x := provider.Extra{Leftover: provider.Leftover{
			Resource: provider.Resource{Kind: provider.ResourceDisk, ID: b.ID}, Name: b.Label, Region: b.Region,
			Bytes: b.SizeGB << 30, CreatedAt: b.DateCreated.UTC(), Monthly: money(b.Cost),
		}}
		if b.AttachedTo != "" {
			x.On = []string{b.AttachedTo}
		}
		out = append(out, x)
	}
	for _, s := range snapshots {
		out = append(out, provider.Extra{Leftover: provider.Leftover{
			Resource: provider.Resource{Kind: provider.ResourceImage, ID: s.ID}, Name: s.Description,
			Bytes: s.Size << 30, CreatedAt: s.DateCreated.UTC(), Monthly: decimal.Scale(snapshotPerGB, big.NewRat(s.Size, 1)),
		}})
	}
	for _, a := range addresses {
		x := provider.Extra{Leftover: provider.Leftover{
			Resource: provider.Resource{Kind: provider.ResourceAddress, ID: a.ID}, Name: a.IP, Region: a.Region, Monthly: reservedIPMonthly,
		}}
		if a.InstanceID != "" {
			x.On = []string{a.InstanceID}
		}
		out = append(out, x)
	}
	return out, nil
}

// ProbeKey reads the instances. A Vultr key can always do everything, so
// looking is the only power this can tell apart.
func (p *Provider) ProbeKey(ctx context.Context) (provider.KeyPowers, error) {
	servers, err := p.List(ctx)
	if err != nil {
		return provider.KeyPowers{}, err
	}
	yes := true
	return provider.KeyPowers{Look: &yes, Create: &yes, Delete: &yes, Foreign: provider.Foreign(servers)}, nil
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
	if err := p.api().Do(ctx, http.MethodPost, "/instances/"+serverID+"/snapshot", nil, map[string]string{"description": name}, nil); err != nil {
		return provider.SavedImage{}, err
	}
	return provider.SavedImage{ID: strings.Join([]string{pending, serverID, name}, ":")}, nil
}

func (p *Provider) Image(ctx context.Context, id string) (provider.SavedImage, error) {
	if parts := strings.Split(id, ":"); len(parts) == 3 && parts[0] == pending {
		return p.pendingImage(ctx, parts[1], parts[2])
	}
	if !uuid.MatchString(id) {
		return provider.SavedImage{}, errors.New("invalid Vultr snapshot ID")
	}
	var out struct {
		Snapshot snapshot `json:"snapshot"`
	}
	if err := p.api().Get(ctx, "/snapshots/"+id, &out); err != nil {
		return provider.SavedImage{}, err
	}
	if out.Snapshot.ID != id {
		return provider.SavedImage{}, errors.New("Vultr returned a different snapshot")
	}
	return p.saved(out.Snapshot), nil
}

func (p *Provider) saved(s snapshot) provider.SavedImage {
	return provider.SavedImage{ID: s.ID, Bytes: s.Size << 30, Ready: s.Status == "complete", Monthly: decimal.Scale(snapshotPerGB, big.NewRat(s.Size, 1))}
}

func (p *Provider) pendingImage(ctx context.Context, serverID, name string) (provider.SavedImage, error) {
	if !uuid.MatchString(serverID) {
		return provider.SavedImage{}, errors.New("invalid Vultr snapshot ID")
	}
	snapshots, err := list(ctx, p.api(), "/snapshots", "snapshots", func(s snapshot) string { return s.ID })
	if err != nil {
		return provider.SavedImage{}, err
	}
	var found *snapshot
	for i := range snapshots {
		if snapshots[i].Description == name {
			if found != nil {
				return provider.SavedImage{}, errors.New("two Vultr snapshots carry this name")
			}
			found = &snapshots[i]
		}
	}
	if found == nil {
		return provider.SavedImage{ID: pending + ":" + serverID + ":" + name}, nil
	}
	return p.saved(*found), nil
}

// ImageMonthly prices a snapshot of this size.
func (*Provider) ImageMonthly(_ context.Context, bytes int64) (*sharedv1.Money, error) {
	return decimal.Scale(snapshotPerGB, big.NewRat(bytes, 1<<30)), nil
}

func (p *Provider) EndImage(ctx context.Context, id string) error {
	return p.EndResource(ctx, provider.Resource{Kind: provider.ResourceImage, ID: id})
}
