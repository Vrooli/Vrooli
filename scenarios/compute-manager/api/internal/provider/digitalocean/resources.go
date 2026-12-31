package digitalocean

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/decimal"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

const (
	currency = "USD"
	gibibyte = 1 << 30
)

// The API publishes no price for storage or addresses. These are the listed
// ones: https://docs.digitalocean.com/products/volumes/details/pricing/,
// https://docs.digitalocean.com/products/snapshots/details/pricing/ and
// https://docs.digitalocean.com/products/networking/reserved-ips/details/pricing/.
var (
	volumePerGB   = &sharedv1.Money{Currency: currency, Micros: 100_000}
	snapshotPerGB = &sharedv1.Money{Currency: currency, Micros: 60_000}
	// Charged only while no Droplet uses the address.
	idleAddress = &sharedv1.Money{Currency: currency, Micros: 5_000_000}
)

type volume struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	DropletIDs []int     `json:"droplet_ids"`
	Size       int64     `json:"size_gigabytes"`
	CreatedAt  time.Time `json:"created_at"`
	Region     region    `json:"region"`
}
type reservedIP struct {
	IP      string `json:"ip"`
	Region  region `json:"region"`
	Droplet *struct {
		ID int `json:"id"`
	} `json:"droplet"`
}
type snapshot struct {
	// A number for a Droplet's own list, text everywhere else.
	ID        json.RawMessage `json:"id"`
	Name      string          `json:"name"`
	CreatedAt time.Time       `json:"created_at"`
	Regions   []string        `json:"regions"`
	Size      json.Number     `json:"size_gigabytes"`
}

func (s snapshot) id() string { return strings.Trim(string(s.ID), `"`) }
func (s snapshot) saved() provider.SavedImage {
	size, _ := new(big.Rat).SetString(s.Size.String())
	out := provider.SavedImage{ID: s.id(), Ready: true, Monthly: decimal.Scale(snapshotPerGB, size)}
	if gigabytes, err := s.Size.Float64(); err == nil {
		out.Bytes = int64(gigabytes * gibibyte)
	}
	return out
}

// ImageMonthly prices a snapshot of this size.
func (p *Provider) ImageMonthly(_ context.Context, bytes int64) (*sharedv1.Money, error) {
	return decimal.Scale(snapshotPerGB, big.NewRat(bytes, gibibyte)), nil
}

var resourceID = regexp.MustCompile(`^[0-9A-Za-z-]{1,64}$`)

func pathOf(r provider.Resource) (string, error) {
	switch r.Kind {
	case provider.ResourceDisk:
		if resourceID.MatchString(r.ID) {
			return "/volumes/" + r.ID, nil
		}
	case provider.ResourceImage:
		if resourceID.MatchString(r.ID) {
			return "/snapshots/" + r.ID, nil
		}
	case provider.ResourceAddress:
		if address, err := netip.ParseAddr(r.ID); err == nil && address.Is4() && address.String() == r.ID {
			return "/reserved_ips/" + r.ID, nil
		}
	}
	return "", fmt.Errorf("invalid DigitalOcean %s ID", r.Kind)
}

// ResourcesOf is the Droplet alone. Create asks for nothing else, so a volume or reserved IP on
// it is the person's.
func (*Provider) ResourcesOf(_ context.Context, serverID string) ([]provider.Resource, error) {
	return []provider.Resource{{Kind: provider.ResourceServer, ID: serverID}}, nil
}

func (p *Provider) read(ctx context.Context, r provider.Resource) (path string, attached bool, err error) {
	path, err = pathOf(r)
	if err != nil {
		return "", false, err
	}
	var out struct {
		Volume   volume     `json:"volume"`
		Address  reservedIP `json:"reserved_ip"`
		Snapshot snapshot   `json:"snapshot"`
	}
	if err = p.api().Get(ctx, path, &out); err != nil {
		return path, false, err
	}
	got := map[provider.ResourceKind]string{provider.ResourceDisk: out.Volume.ID, provider.ResourceAddress: out.Address.IP, provider.ResourceImage: out.Snapshot.id()}[r.Kind]
	if got != r.ID {
		return path, false, errors.New("DigitalOcean returned a different resource")
	}
	return path, len(out.Volume.DropletIDs) > 0 || out.Address.Droplet != nil, nil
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
		_, err := p.droplet(ctx, r.ID)
		return provider.GoneFrom(r, err)
	}
	_, _, err := p.read(ctx, r)
	return provider.GoneFrom(r, err)
}

func (p *Provider) Mark(ctx context.Context, serverID string) (string, error) {
	found, err := p.droplet(ctx, serverID)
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
	_, err := p.droplet(ctx, serverID)
	if err != nil {
		return nil, err
	}
	all, err := p.extras(ctx)
	return provider.OnServer(all, serverID, nil), err
}

func (p *Provider) extras(ctx context.Context) ([]provider.Extra, error) {
	api := p.api()
	volumes, err := list(ctx, api, "/volumes", "volumes", func(v volume) string { return v.ID })
	if err != nil {
		return nil, err
	}
	addresses, err := list(ctx, api, "/reserved_ips", "reserved_ips", func(a reservedIP) string { return a.IP })
	if err != nil {
		return nil, err
	}
	snapshots, err := list(ctx, api, "/snapshots", "snapshots", snapshot.id)
	if err != nil {
		return nil, err
	}
	var out []provider.Extra
	for _, v := range volumes {
		x := provider.Extra{Leftover: provider.Leftover{Resource: provider.Resource{Kind: provider.ResourceDisk, ID: v.ID}, Name: v.Name, Region: v.Region.Slug, Bytes: v.Size * gibibyte, CreatedAt: v.CreatedAt.UTC(), Monthly: decimal.Scale(volumePerGB, big.NewRat(v.Size, 1))}}
		for _, id := range v.DropletIDs {
			x.On = append(x.On, strconv.Itoa(id))
		}
		out = append(out, x)
	}
	for _, a := range addresses {
		// It costs nothing while it is on a Droplet. This is what it costs after.
		x := provider.Extra{Leftover: provider.Leftover{Resource: provider.Resource{Kind: provider.ResourceAddress, ID: a.IP}, Name: a.IP, Region: a.Region.Slug, Monthly: idleAddress}}
		if a.Droplet != nil {
			x.On = []string{strconv.Itoa(a.Droplet.ID)}
		}
		out = append(out, x)
	}
	for _, s := range snapshots {
		saved := s.saved()
		at := ""
		if len(s.Regions) > 0 {
			at = s.Regions[0]
		}
		out = append(out, provider.Extra{Leftover: provider.Leftover{Resource: provider.Resource{Kind: provider.ResourceImage, ID: saved.ID}, Name: s.Name, Region: at, Bytes: saved.Bytes, CreatedAt: s.CreatedAt.UTC(), Monthly: saved.Monthly}})
	}
	return out, nil
}

// ProbeKey reads the Droplets. DigitalOcean issues keys by scope, and nothing
// readable says whether this one can create or delete.
func (p *Provider) ProbeKey(ctx context.Context) (provider.KeyPowers, error) {
	servers, err := p.List(ctx)
	if err != nil {
		return provider.KeyPowers{}, err
	}
	look := true
	powers := provider.KeyPowers{Look: &look, SmallKeys: true, Foreign: provider.Foreign(servers)}
	var out struct {
		Account struct {
			UUID string `json:"uuid"`
			Team struct {
				UUID string `json:"uuid"`
			} `json:"team"`
		} `json:"account"`
	}
	// Reading the account needs a scope of its own. A key without it still works.
	switch err := p.api().Get(ctx, "/account", &out); {
	case err == nil && out.Account.Team.UUID != "":
		powers.Account = out.Account.Team.UUID
	case err == nil:
		powers.Account = out.Account.UUID
	case !errors.Is(err, provider.ErrKeyRefused):
		return provider.KeyPowers{}, err
	}
	return powers, nil
}

// An image being made has no number yet. Until it has one, its ID names the
// Droplet, the action making it and the name it will carry.
const pending = "making"

func (p *Provider) SaveImage(ctx context.Context, serverID, name string) (provider.SavedImage, error) {
	if name == "" || strings.Contains(name, ":") {
		return provider.SavedImage{}, errors.New("a saved image needs a name without a colon")
	}
	if _, err := p.Mark(ctx, serverID); err != nil {
		return provider.SavedImage{}, err
	}
	var out struct {
		Action struct {
			ID int `json:"id"`
		} `json:"action"`
	}
	if err := p.api().Do(ctx, http.MethodPost, "/droplets/"+serverID+"/actions", nil, map[string]string{"type": "snapshot", "name": name}, &out); err != nil {
		return provider.SavedImage{}, err
	}
	if out.Action.ID <= 0 {
		return provider.SavedImage{}, provider.ErrCreateResponseLost
	}
	return provider.SavedImage{ID: strings.Join([]string{pending, serverID, strconv.Itoa(out.Action.ID), name}, ":")}, nil
}

func (p *Provider) Image(ctx context.Context, id string) (provider.SavedImage, error) {
	if parts := strings.Split(id, ":"); len(parts) == 4 && parts[0] == pending {
		return p.pendingImage(ctx, id, parts[1], parts[2], parts[3])
	}
	path, err := pathOf(provider.Resource{Kind: provider.ResourceImage, ID: id})
	if err != nil {
		return provider.SavedImage{}, err
	}
	var out struct {
		Snapshot snapshot `json:"snapshot"`
	}
	if err := p.api().Get(ctx, path, &out); err != nil {
		return provider.SavedImage{}, err
	}
	if out.Snapshot.id() != id {
		return provider.SavedImage{}, errors.New("DigitalOcean returned a different snapshot")
	}
	return out.Snapshot.saved(), nil
}

func (p *Provider) pendingImage(ctx context.Context, id, serverID, actionID, name string) (provider.SavedImage, error) {
	if !provider.NumericID(serverID) || !provider.NumericID(actionID) {
		return provider.SavedImage{}, errors.New("invalid DigitalOcean snapshot ID")
	}
	var made struct {
		Action struct {
			Status string `json:"status"`
		} `json:"action"`
	}
	if err := p.api().Get(ctx, "/droplets/"+serverID+"/actions/"+actionID, &made); err != nil {
		return provider.SavedImage{}, err
	}
	switch made.Action.Status {
	case "completed":
	case "errored":
		return provider.SavedImage{}, errors.New("DigitalOcean could not make the snapshot")
	default:
		return provider.SavedImage{ID: id}, nil
	}
	snapshots, err := list(ctx, p.api(), "/droplets/"+serverID+"/snapshots", "snapshots", snapshot.id)
	if err != nil {
		return provider.SavedImage{}, err
	}
	var found *snapshot
	for i := range snapshots {
		if snapshots[i].Name == name {
			if found != nil {
				return provider.SavedImage{}, errors.New("two DigitalOcean snapshots carry this name")
			}
			found = &snapshots[i]
		}
	}
	if found == nil {
		return provider.SavedImage{ID: id}, nil
	}
	return found.saved(), nil
}

func (p *Provider) EndImage(ctx context.Context, id string) error {
	return p.EndResource(ctx, provider.Resource{Kind: provider.ResourceImage, ID: id})
}

func (*Provider) ServerPage(serverID string) string {
	return "https://cloud.digitalocean.com/droplets/" + serverID
}
