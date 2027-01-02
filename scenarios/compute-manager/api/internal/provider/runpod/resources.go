package runpod

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/url"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/decimal"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

const (
	currency = "USD"
	gigabyte = 1 << 30
)

type volume struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Center string `json:"dataCenter"`
	Type   string `json:"type"`
}

type center struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	VolumePrice struct {
		Standard json.Number `json:"standardPerGbMonth"`
		High     json.Number `json:"highPerformancePerGbMonth"`
	} `json:"networkVolumePrice"`
	DiskPrice struct {
		Container json.Number `json:"containerDiskPerGbMonth"`
	} `json:"podDiskPrice"`
}

func (p *Provider) centers(ctx context.Context) (map[string]center, error) {
	var out struct {
		Centers []center `json:"dataCenters"`
	}
	if err := p.api().Get(ctx, "/v2/catalog/datacenters", &out); err != nil {
		return nil, err
	}
	byID := make(map[string]center, len(out.Centers))
	for _, at := range out.Centers {
		byID[at.ID] = at
	}
	return byID, nil
}

// ResourcesOf is the pod alone. Create asks for nothing else, so a volume on
// it is the person's.
func (*Provider) ResourcesOf(_ context.Context, serverID string) ([]provider.Resource, error) {
	return []provider.Resource{{Kind: provider.ResourceServer, ID: serverID}}, nil
}

func (p *Provider) volume(ctx context.Context, r provider.Resource) error {
	if r.Kind != provider.ResourceDisk || !plainID.MatchString(r.ID) {
		return errors.New("invalid RunPod volume ID")
	}
	var out volume
	if err := p.api().Get(ctx, "/v2/network-volumes/"+r.ID, &out); err != nil {
		return err
	}
	if out.ID != r.ID {
		return errors.New("RunPod returned a different volume")
	}
	return nil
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
	if err := p.volume(ctx, r); errors.Is(err, provider.ErrInstanceNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	used, err := p.volumesInUse(ctx)
	if err != nil {
		return err
	}
	if len(used[r.ID]) > 0 {
		return provider.ErrStillAttached
	}
	return provider.Ended(p.api().Do(ctx, http.MethodDelete, "/v2/network-volumes/"+r.ID, nil, nil, nil))
}

// volumesInUse names the pods on each volume.
func (p *Provider) volumesInUse(ctx context.Context) (map[string][]string, error) {
	pods, err := p.pods(ctx)
	if err != nil {
		return nil, err
	}
	used := map[string][]string{}
	for _, item := range pods {
		for _, mount := range item.Mounts.Network {
			used[mount.VolumeID] = append(used[mount.VolumeID], item.ID)
		}
	}
	return used, nil
}

func (p *Provider) ConfirmGone(ctx context.Context, r provider.Resource) error {
	if r.Kind == provider.ResourceServer {
		_, err := p.pod(ctx, r.ID)
		return provider.GoneFrom(r, err)
	}
	return provider.GoneFrom(r, p.volume(ctx, r))
}

func (p *Provider) Mark(ctx context.Context, serverID string) (string, error) {
	found, err := p.pod(ctx, serverID)
	if err != nil {
		return "", err
	}
	return provider.MarkOf(found.instance().Tags)
}

func (p *Provider) Leftovers(ctx context.Context) ([]provider.Leftover, error) {
	all, err := p.extras(ctx)
	return provider.Loose(all), err
}

// Attached reads the server first: a server that is gone has nothing on it.
func (p *Provider) Attached(ctx context.Context, serverID string) ([]provider.Leftover, error) {
	_, err := p.pod(ctx, serverID)
	if err != nil {
		return nil, err
	}
	all, err := p.extras(ctx)
	return provider.OnServer(all, serverID, nil), err
}

func (p *Provider) extras(ctx context.Context) ([]provider.Extra, error) {
	volumes, err := list(ctx, p.api(), "/v2/network-volumes", "networkVolumes", func(v volume) string { return v.ID })
	if err != nil {
		return nil, err
	}
	used, err := p.volumesInUse(ctx)
	if err != nil {
		return nil, err
	}
	centers, err := p.centers(ctx)
	if err != nil {
		return nil, err
	}
	var out []provider.Extra
	for _, v := range volumes {
		perGB := centers[v.Center].VolumePrice.Standard
		if v.Type == "HIGH_PERFORMANCE" {
			perGB = centers[v.Center].VolumePrice.High
		}
		out = append(out, provider.Extra{On: used[v.ID], Leftover: provider.Leftover{Resource: provider.Resource{Kind: provider.ResourceDisk, ID: v.ID}, Name: v.Name, Region: v.Center, Bytes: v.Size * gigabyte, Monthly: decimal.Scale(decimal.Money(currency, perGB.String()), big.NewRat(v.Size, 1))}})
	}
	return out, nil
}

// ProbeKey reads the pods. RunPod keys can be read-only, but nothing readable
// says whether this one is.
func (p *Provider) ProbeKey(ctx context.Context) (provider.KeyPowers, error) {
	servers, err := p.List(ctx)
	if err != nil {
		return provider.KeyPowers{}, err
	}
	look := true
	powers := provider.KeyPowers{Look: &look, Foreign: provider.Foreign(servers)}
	var account struct {
		ID string `json:"id"`
	}
	if err := p.api().Get(ctx, "/v2/account", &account); err == nil {
		powers.Account = account.ID
	} else if !errors.Is(err, provider.ErrKeyRefused) {
		return provider.KeyPowers{}, err
	}
	return powers, nil
}

type gpuType struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Memory int64  `json:"memory"`
	Secure bool   `json:"secure"`
	Price  struct {
		Secure json.Number `json:"secure"`
	} `json:"price"`
	Max struct {
		Secure int `json:"secure"`
	} `json:"maxCount"`
	Cores   int64 `json:"minVcpuCount"`
	RAM     int64 `json:"minRam"`
	Centers []struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Availability string `json:"availability"`
	} `json:"dataCenters"`
}

// Hours in an average month, for turning a monthly disk price into an hour's.
const monthHours = 730

// Offers asks once for each count, because stock and host memory depend on it.
// Only RunPod's own data centers are offered, never community hosts.
func (p *Provider) Offers(ctx context.Context) ([]provider.Offer, error) {
	centers, err := p.centers(ctx)
	if err != nil {
		return nil, err
	}
	now := p.now().UTC()
	var out []provider.Offer
	for _, count := range []int{1, 2, 4} {
		var types struct {
			GPUs []gpuType `json:"gpus"`
		}
		query := url.Values{"include": {"AVAILABILITY"}, "product": {"POD"}, "cloud": {"SECURE"}, "count": {big.NewInt(int64(count)).String()}}
		if err := p.api().Get(ctx, "/v2/catalog/gpus?"+query.Encode(), &types); err != nil {
			return nil, err
		}
		for _, gpu := range types.GPUs {
			if !gpu.Secure || gpu.Max.Secure < count {
				continue
			}
			graphics := decimal.Scale(decimal.Money(currency, gpu.Price.Secure.String()), big.NewRat(int64(count), 1))
			for _, at := range gpu.Centers {
				disk := decimal.Scale(decimal.Money(currency, centers[at.ID].DiskPrice.Container.String()), big.NewRat(diskGB, monthHours))
				available := at.Availability != "NONE"
				out = append(out, provider.Offer{
					Region: at.ID, RegionName: at.Name, Size: sizeName(gpu.ID, count), Name: sizeName(gpu.Name, count), Arch: "amd64",
					Cores: float64(gpu.Cores), MemoryBytes: gpu.RAM * gigabyte, DiskBytes: diskGB * gigabyte,
					GPUName: sizeName(gpu.Name, count), GPUMemoryBytes: gpu.Memory * gigabyte * int64(count),
					Hourly: decimal.Sum(graphics, disk), TaxBasis: "before tax", BillingUnit: time.Second, Available: &available, ObservedAt: now,
					// https://docs.runpod.io/pods/pricing: no data transfer fees.
					TrafficFree: true,
				})
			}
		}
	}
	return out, nil
}

type usage struct {
	From   time.Time   `json:"startTime"`
	To     time.Time   `json:"endTime"`
	Pod    string      `json:"podId"`
	Volume string      `json:"networkVolumeId"`
	Total  json.Number `json:"totalAmount"`
}

// Charges reads usage by the hour, so a day in any time zone adds up. The hour
// still running is included and grows.
func (p *Provider) Charges(ctx context.Context, from, to time.Time) ([]provider.Charge, error) {
	if !from.Before(to) {
		return nil, errors.New("a charge range must end after it starts")
	}
	query := url.Values{"startTime": {from.UTC().Format(time.RFC3339)}, "endTime": {to.UTC().Format(time.RFC3339)}, "bucketSize": {"hour"}}.Encode()
	var out []provider.Charge
	for _, source := range []struct {
		path string
		kind provider.ResourceKind
	}{{"/v2/billing/pods?", provider.ResourceServer}, {"/v2/billing/network-volumes?", provider.ResourceDisk}} {
		var answer struct {
			Records []usage `json:"records"`
		}
		if err := p.api().Get(ctx, source.path+query, &answer); err != nil {
			return nil, err
		}
		if answer.Records == nil {
			return nil, errors.New("RunPod usage is missing its records")
		}
		for _, record := range answer.Records {
			id := record.Pod
			if source.kind == provider.ResourceDisk {
				id = record.Volume
			}
			value, ok := new(big.Rat).SetString(record.Total.String())
			if id == "" || !ok || !record.To.After(record.From) {
				return nil, errors.New("a RunPod usage record cannot be read")
			}
			out = append(out, provider.Charge{Resource: provider.Resource{Kind: source.kind, ID: id}, From: record.From.UTC(), To: record.To.UTC(), Amount: decimal.FromRat(currency, value), Basis: sharedv1.Basis_BASIS_PROVIDER_USAGE})
		}
	}
	return out, nil
}
