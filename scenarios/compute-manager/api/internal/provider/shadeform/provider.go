// Package shadeform adapts Shadeform's REST API to Compute Manager's provider
// boundary. Shapes follow https://api.shadeform.ai/v1/openapi.json. It has
// never run against the live service.
//
// Every Shadeform key can do everything, so there is no look-only key to hold.
package shadeform

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"compute-manager/internal/provider"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

const (
	DefaultBaseURL = "https://api.shadeform.ai/v1"
	currency       = "USD"
	gigabyte       = 1 << 30
)

type TokenSource func(context.Context) (string, error)

type Provider struct {
	BaseURL    string
	HTTPClient *http.Client
	Token      TokenSource
	Now        func() time.Time
}

func (*Provider) Name() string { return "shadeform" }

// The documentation gives an hourly price and an end of billing at "deleting",
// but no smallest unit. A minute is the finest this app counts.
func (*Provider) Facts() provider.BillingFacts {
	return provider.BillingFacts{RoundingUnit: time.Minute, MinimumBillable: time.Minute, StoppedStillBills: true}
}
func (*Provider) SupportsExactAbsence() {}

func (p *Provider) api() provider.API {
	base := p.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	return provider.API{Name: "Shadeform", BaseURL: base, HTTPClient: p.HTTPClient, Token: p.Token, Explain: explain,
		SetKey: func(r *http.Request, key string) { r.Header.Set("X-API-KEY", key) }}
}

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func explain(status int, body []byte) provider.Reason {
	var answer struct {
		Error string `json:"error"`
		Code  string `json:"error_code"`
	}
	_ = json.Unmarshal(body, &answer)
	reason := provider.Reason{Code: answer.Code}
	if status == http.StatusForbidden {
		reason.Err = provider.ErrKeyRefused
	}
	said := strings.ToLower(answer.Code + " " + answer.Error)
	if status == http.StatusConflict && (strings.Contains(said, "unavailable") || strings.Contains(said, "not available") || strings.Contains(said, "out of stock")) {
		reason.Err = provider.ErrSoldOut
	}
	return reason
}

type autoDelete struct {
	Date  *string `json:"date_threshold,omitempty"`
	Spend *string `json:"spend_threshold,omitempty"`
}

type machine struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Cents     *int64    `json:"hourly_price"`
	Cloud     string    `json:"cloud"`
	Region    string    `json:"region"`
	Type      string    `json:"shade_instance_type"`
	CreatedAt time.Time `json:"created_at"`
	IP        *string   `json:"ip"`
	SSHUser   *string   `json:"ssh_user"`
	SSHPort   *int      `json:"ssh_port"`
	Tags      []string  `json:"tags"`
	Config    struct {
		OS string `json:"os"`
	} `json:"configuration"`
}

func (m machine) instance() provider.Instance {
	out := provider.Instance{ID: m.ID, Name: m.Name, Region: m.Region, Size: m.Cloud + ":" + m.Type, Image: m.Config.OS, CreatedAt: m.CreatedAt.UTC(), Tags: map[string]string{}}
	if m.Cents != nil {
		out.Hourly = &sharedv1.Money{Currency: "USD", Micros: *m.Cents * 10_000}
	}
	if m.IP != nil {
		out.Address = *m.IP
	}
	if m.SSHUser != nil {
		out.SSHUser = *m.SSHUser
	}
	if m.SSHPort != nil {
		out.SSHPort = *m.SSHPort
	}
	for _, tag := range m.Tags {
		if key, value, ok := strings.Cut(tag, ":"); ok {
			out.Tags[key] = value
		}
	}
	return out
}

func (p *Provider) Create(ctx context.Context, spec provider.Spec) (provider.Instance, error) {
	cloud, kind, ok := strings.Cut(spec.Size, ":")
	if !ok || cloud == "" || kind == "" || spec.Region == "" {
		return provider.Instance{}, errors.New("a Shadeform rental needs a cloud, a type and a region")
	}
	name := "vrooli-compute-" + strconv.FormatInt(p.now().UnixNano(), 10)
	body := map[string]any{"cloud": cloud, "shade_instance_type": kind, "region": spec.Region, "shade_cloud": true, "name": name}
	marks := provider.Marks(spec.Tags)
	tags := make([]string, 0, len(marks))
	for key, value := range marks {
		tags = append(tags, key+":"+value)
	}
	slices.Sort(tags)
	body["tags"] = tags
	if spec.Image != "" {
		body["os"] = spec.Image
	}
	if spec.UserData != "" {
		body["launch_configuration"] = map[string]any{"type": "script", "script_configuration": map[string]string{"base64_script": base64.StdEncoding.EncodeToString([]byte(spec.UserData))}}
	}
	var end autoDelete
	if !spec.EndAt.IsZero() {
		end.Date = date(spec.EndAt)
	}
	if spec.SpendAtMost != nil {
		var err error
		if end.Spend, err = dollars(spec.SpendAtMost); err != nil {
			return provider.Instance{}, err
		}
	}
	if end != (autoDelete{}) {
		body["auto_delete"] = end
	}
	var made struct {
		ID string `json:"id"`
	}
	if err := p.api().Do(ctx, http.MethodPost, "/instances/create", nil, body, &made); err != nil {
		return provider.Instance{}, err
	}
	if !uuid.MatchString(made.ID) {
		return provider.Instance{}, provider.ErrCreateResponseLost
	}
	// The create answer holds only the ID. Losing the read that follows must
	// not lose the server, so what was asked for stands in.
	if found, err := p.Describe(ctx, made.ID); err == nil {
		return found, nil
	}
	return provider.Instance{ID: made.ID, Region: spec.Region, Size: spec.Size, Image: spec.Image, CreatedAt: p.now().UTC(), Tags: marks}, nil
}

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// A missing instance and a missing route both answer 404 in plain words. So
// absence also needs the full list, read with the same key, to lack the ID.
func (p *Provider) machine(ctx context.Context, id string) (machine, error) {
	if !uuid.MatchString(id) {
		return machine{}, errors.New("invalid Shadeform instance ID")
	}
	var out machine
	err := p.api().Get(ctx, "/instances/"+id+"/info", &out)
	if notFound(err) {
		machines, listErr := p.machines(ctx)
		if listErr != nil {
			return machine{}, listErr
		}
		if slices.ContainsFunc(machines, func(m machine) bool { return m.ID == id }) {
			return machine{}, errors.New("Shadeform lists an instance it says it cannot find")
		}
		return machine{}, provider.ErrInstanceNotFound
	}
	if err != nil {
		return machine{}, err
	}
	if out.ID != id {
		return machine{}, errors.New("Shadeform returned a different instance")
	}
	return out, nil
}

func notFound(err error) bool {
	var refused *provider.Refusal
	return errors.As(err, &refused) && refused.Status == http.StatusNotFound
}

func (p *Provider) machines(ctx context.Context) ([]machine, error) {
	var out struct {
		Instances json.RawMessage `json:"instances"`
	}
	if err := p.api().Get(ctx, "/instances", &out); err != nil {
		return nil, err
	}
	if len(out.Instances) == 0 {
		return nil, errors.New("Shadeform list is missing instances")
	}
	// The documentation allows null for an empty list.
	var machines []machine
	if err := json.Unmarshal(out.Instances, &machines); err != nil {
		return nil, err
	}
	return machines, nil
}

func (p *Provider) Describe(ctx context.Context, id string) (provider.Instance, error) {
	found, err := p.machine(ctx, id)
	if err != nil {
		return provider.Instance{}, err
	}
	return found.instance(), nil
}

func (p *Provider) List(ctx context.Context) ([]provider.Instance, error) {
	machines, err := p.machines(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]provider.Instance, 0, len(machines))
	for _, item := range machines {
		out = append(out, item.instance())
	}
	return out, nil
}

func (p *Provider) Destroy(ctx context.Context, id string) error {
	if !uuid.MatchString(id) {
		return errors.New("invalid Shadeform instance ID")
	}
	api := p.api()
	api.Repeatable = true
	return api.Do(ctx, http.MethodPost, "/instances/"+id+"/delete", nil, nil, nil)
}

func date(at time.Time) *string {
	text := at.UTC().Format(time.RFC3339)
	return &text
}

// Rounded down to a cent, so the provider never spends past the amount asked.
func dollars(most *sharedv1.Money) (*string, error) {
	cents := most.GetMicros() / 10_000
	if most.GetCurrency() != currency || cents <= 0 {
		return nil, errors.New("Shadeform ends by spend only in whole US cents")
	}
	text := big.NewRat(cents, 100).FloatString(2)
	return &text, nil
}

func (p *Provider) endBy(ctx context.Context, serverID string, end autoDelete) error {
	if _, err := p.Mark(ctx, serverID); err != nil {
		return err
	}
	api := p.api()
	api.Repeatable = true
	return api.Do(ctx, http.MethodPost, "/instances/"+serverID+"/update", nil, map[string]any{"auto_delete": end}, nil)
}

func (p *Provider) EndAt(ctx context.Context, serverID string, at time.Time) error {
	if !at.After(p.now()) {
		return errors.New("an end time must be in the future")
	}
	return p.endBy(ctx, serverID, autoDelete{Date: date(at)})
}

func (p *Provider) EndAtSpend(ctx context.Context, serverID string, most *sharedv1.Money) error {
	text, err := dollars(most)
	if err != nil {
		return err
	}
	return p.endBy(ctx, serverID, autoDelete{Spend: text})
}

type volume struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Region    string   `json:"region"`
	Size      int64    `json:"size_in_gb"`
	MountedBy []string `json:"mounted_by"`
}

func (p *Provider) volumes(ctx context.Context) ([]volume, error) {
	var out struct {
		Volumes json.RawMessage `json:"volumes"`
	}
	if err := p.api().Get(ctx, "/volumes", &out); err != nil {
		return nil, err
	}
	if len(out.Volumes) == 0 {
		return nil, errors.New("Shadeform list is missing volumes")
	}
	var volumes []volume
	return volumes, json.Unmarshal(out.Volumes, &volumes)
}

func (p *Provider) volume(ctx context.Context, r provider.Resource) (volume, error) {
	if r.Kind != provider.ResourceDisk || !uuid.MatchString(r.ID) {
		return volume{}, errors.New("invalid Shadeform volume ID")
	}
	volumes, err := p.volumes(ctx)
	if err != nil {
		return volume{}, err
	}
	for _, v := range volumes {
		if v.ID == r.ID {
			return v, nil
		}
	}
	// The list left it out. The exact read must agree before it counts as gone.
	if err := p.api().Get(ctx, "/volumes/"+r.ID+"/info", nil); !notFound(err) {
		if err == nil {
			err = errors.New("Shadeform finds a volume it does not list")
		}
		return volume{}, err
	}
	return volume{}, provider.ErrInstanceNotFound
}

// ResourcesOf is the instance alone. Create asks for nothing else, so a volume on
// it is the person's.
func (*Provider) ResourcesOf(_ context.Context, serverID string) ([]provider.Resource, error) {
	return []provider.Resource{{Kind: provider.ResourceServer, ID: serverID}}, nil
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
		return ended(p.Destroy(ctx, r.ID))
	}
	found, err := p.volume(ctx, r)
	if errors.Is(err, provider.ErrInstanceNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(found.MountedBy) > 0 {
		return provider.ErrStillAttached
	}
	api := p.api()
	api.Repeatable = true
	return ended(api.Do(ctx, http.MethodPost, "/volumes/"+r.ID+"/delete", nil, nil, nil))
}

// ended accepts Shadeform's bare 404 to a delete. It is not proof that the
// thing is gone: ConfirmGone still reads both the list and the exact id.
func ended(err error) error {
	if notFound(err) {
		return nil
	}
	return err
}

func (p *Provider) ConfirmGone(ctx context.Context, r provider.Resource) error {
	var err error
	if r.Kind == provider.ResourceServer {
		_, err = p.machine(ctx, r.ID)
	} else {
		_, err = p.volume(ctx, r)
	}
	return provider.GoneFrom(r, err)
}

func (p *Provider) Mark(ctx context.Context, serverID string) (string, error) {
	found, err := p.machine(ctx, serverID)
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
	_, err := p.machine(ctx, serverID)
	if err != nil {
		return nil, err
	}
	all, err := p.extras(ctx)
	return provider.OnServer(all, serverID, nil), err
}

// extras carry no price: the API gives what a volume has cost, not what it
// costs each month.
func (p *Provider) extras(ctx context.Context) ([]provider.Extra, error) {
	volumes, err := p.volumes(ctx)
	if err != nil {
		return nil, err
	}
	var out []provider.Extra
	for _, v := range volumes {
		out = append(out, provider.Extra{On: v.MountedBy, Leftover: provider.Leftover{Resource: provider.Resource{Kind: provider.ResourceDisk, ID: v.ID}, Name: v.Name, Region: v.Region, Bytes: v.Size * gigabyte}})
	}
	return out, nil
}

func (p *Provider) ProbeKey(ctx context.Context) (provider.KeyPowers, error) {
	servers, err := p.List(ctx)
	if err != nil {
		return provider.KeyPowers{}, err
	}
	// https://docs.shadeform.ai/api-reference/authentication: no key is smaller.
	yes := true
	return provider.KeyPowers{Look: &yes, Create: &yes, Delete: &yes, Foreign: provider.Foreign(servers)}, nil
}

// Offers needs no key: Shadeform publishes its list to everyone.
func (p *Provider) Offers(ctx context.Context) ([]provider.Offer, error) {
	api := p.api()
	api.Anonymous = true
	var out struct {
		Types []struct {
			Cloud       string `json:"cloud"`
			Type        string `json:"shade_instance_type"`
			HourlyCents int64  `json:"hourly_price"`
			Kind        string `json:"deployment_type"`
			Config      struct {
				GPU       string `json:"gpu_type"`
				GPUs      int64  `json:"num_gpus"`
				Memory    int64  `json:"memory_in_gb"`
				Storage   int64  `json:"storage_in_gb"`
				Cores     int64  `json:"vcpus"`
				VRAMPerGB int64  `json:"vram_per_gpu_in_gb"`
			} `json:"configuration"`
			Boot struct {
				Max int64 `json:"max_boot_in_sec"`
			} `json:"boot_time"`
			Where []struct {
				Region     string `json:"region"`
				Name       string `json:"display_name"`
				Available  bool   `json:"available"`
				RentalType string `json:"rental_type"`
			} `json:"availability"`
		} `json:"instance_types"`
	}
	if err := api.Get(ctx, "/instances/types", &out); err != nil {
		return nil, err
	}
	now := p.now().UTC()
	var offers []provider.Offer
	for _, t := range out.Types {
		var hourly *sharedv1.Money
		if t.HourlyCents > 0 {
			hourly = &sharedv1.Money{Currency: currency, Micros: t.HourlyCents * 10_000}
		}
		gpu := t.Config.GPU
		if t.Config.GPUs > 1 {
			gpu = strconv.FormatInt(t.Config.GPUs, 10) + "x " + gpu
		}
		for _, at := range t.Where {
			// A spot machine can be taken back at any moment.
			if at.RentalType != "on_demand" {
				continue
			}
			available := at.Available
			offers = append(offers, provider.Offer{
				Region: at.Region, RegionName: at.Name, Size: t.Cloud + ":" + t.Type, Name: t.Type + " at " + t.Cloud, Arch: "amd64",
				Cores: float64(t.Config.Cores), MemoryBytes: t.Config.Memory * gigabyte, DiskBytes: t.Config.Storage * gigabyte,
				GPUName: gpu, GPUMemoryBytes: t.Config.GPUs * t.Config.VRAMPerGB * gigabyte, Hourly: hourly, TaxBasis: "before tax",
				BillingUnit: time.Minute, Available: &available, ObservedAt: now, UsuallyReady: time.Duration(t.Boot.Max) * time.Second,
			})
		}
	}
	return offers, nil
}
