package provider

import (
	"context"
	"errors"
	"maps"
	"strconv"
	"strings"
	"sync"
	"time"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Fake is a whole provider in memory for tests. It charges for what it holds
// until a test looks, keeps disks and addresses after their server like real
// ones do, and fails the way a test asks it to.
type Fake struct {
	mu sync.Mutex
	// ID is its name. Empty means "fake".
	ID        string
	Instances map[string]Instance
	NextID    int
	Now       func() time.Time

	Sells []Offer
	// WithDisk gives each new server a disk and an address of its own.
	WithDisk bool
	Account  string

	LoseCreateResponse bool
	// Fail answers one kind of call with an error: create, list, describe, end,
	// confirm, probe, offers or image.
	Fail map[string]error
	// Lingers accepts an end and does not carry it out.
	Lingers bool
	// ImageReady is false while a saved image is still being written.
	ImageReady bool

	CreateCalls, DestroyCalls, ImageCalls int
	Specs                                 []Spec
	attached                              map[Resource]string
	theirs                                map[Resource]bool
	images                                map[string]SavedImage
}

func (f *Fake) Name() string {
	if f.ID != "" {
		return f.ID
	}
	return "fake"
}

func (*Fake) Facts() BillingFacts {
	return BillingFacts{RoundingUnit: time.Hour, MinimumBillable: time.Hour, StoppedStillBills: true}
}

func (f *Fake) now() time.Time {
	if f.Now != nil {
		return f.Now().UTC()
	}
	return time.Now().UTC()
}

// Set changes how it behaves while something may be calling it.
func (f *Fake) Set(change func(*Fake)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

// Attach gives a server something its create request did not make, as a person
// can on the provider's own site.
func (f *Fake) Attach(serverID string, r Resource) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attached[r] = serverID
	if f.theirs == nil {
		f.theirs = map[Resource]bool{}
	}
	f.theirs[r] = true
}

// LoseImages forgets every saved image, as if none was ever made.
func (f *Fake) LoseImages() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.images = nil
}

func (f *Fake) FailWith(call string, err error) {
	f.Set(func(f *Fake) {
		if f.Fail == nil {
			f.Fail = map[string]error{}
		}
		f.Fail[call] = err
	})
}

func (f *Fake) Create(_ context.Context, spec Spec) (Instance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.CreateCalls++
	f.Specs = append(f.Specs, spec)
	if err := f.Fail["create"]; err != nil {
		return Instance{}, err
	}
	for _, o := range f.Sells {
		if o.Size == spec.Size && o.Region == spec.Region && o.Available != nil && !*o.Available {
			return Instance{}, ErrSoldOut
		}
	}
	if f.Instances == nil {
		f.Instances = map[string]Instance{}
	}
	f.NextID++
	n := strconv.Itoa(f.NextID)
	tags := maps.Clone(spec.Tags)
	for k, v := range Marks(spec.Tags) {
		tags[k] = v
	}
	server := Instance{ID: f.Name() + "-" + n, Region: spec.Region, Size: spec.Size, Image: spec.Image, Address: "198.51.100." + n, SSHUser: spec.SSHUser, SSHPort: 22, CreatedAt: f.now(), Tags: tags}
	f.Instances[server.ID] = server
	if f.WithDisk {
		if f.attached == nil {
			f.attached = map[Resource]string{}
		}
		f.attached[Resource{ResourceDisk, "disk-" + n}] = server.ID
		f.attached[Resource{ResourceAddress, "address-" + n}] = server.ID
	}
	if f.LoseCreateResponse {
		return Instance{}, ErrCreateResponseLost
	}
	return server, nil
}

func (f *Fake) Describe(_ context.Context, id string) (Instance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.Fail["describe"]; err != nil {
		return Instance{}, err
	}
	server, ok := f.Instances[id]
	if !ok {
		return Instance{}, ErrInstanceNotFound
	}
	return server, nil
}

func (f *Fake) List(context.Context) ([]Instance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.Fail["list"]; err != nil {
		return nil, err
	}
	out := make([]Instance, 0, len(f.Instances))
	for _, server := range f.Instances {
		out = append(out, server)
	}
	return out, nil
}

func (f *Fake) Destroy(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.destroy(id)
}

func (f *Fake) destroy(id string) error {
	f.DestroyCalls++
	if err := f.Fail["end"]; err != nil {
		return err
	}
	if _, ok := f.Instances[id]; !ok {
		return ErrInstanceNotFound
	}
	if !f.Lingers {
		delete(f.Instances, id)
	}
	return nil
}

func (*Fake) SupportsExactAbsence() {}

func (f *Fake) ResourcesOf(_ context.Context, serverID string) ([]Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.Fail["describe"]; err != nil {
		return nil, err
	}
	if _, ok := f.Instances[serverID]; !ok {
		return nil, ErrInstanceNotFound
	}
	out := []Resource{{ResourceServer, serverID}}
	for r, server := range f.attached {
		if server == serverID && !f.theirs[r] {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *Fake) Attached(_ context.Context, serverID string) ([]Leftover, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.Fail["describe"]; err != nil {
		return nil, err
	}
	if _, ok := f.Instances[serverID]; !ok {
		return nil, ErrInstanceNotFound
	}
	var out []Leftover
	for r, server := range f.attached {
		if server == serverID && f.theirs[r] {
			out = append(out, left(r))
		}
	}
	return out, nil
}

func left(r Resource) Leftover {
	return Leftover{Resource: r, Name: r.ID, Bytes: 1 << 30, Monthly: &sharedv1.Money{Currency: "USD", Micros: 1_000_000}}
}

func (f *Fake) EndResource(_ context.Context, r Resource) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Kind == ResourceServer {
		if server, ok := f.Instances[r.ID]; ok {
			if _, err := MarkOf(server.Tags); err != nil {
				return err
			}
		}
		return f.destroy(r.ID)
	}
	if err := f.Fail["end"]; err != nil {
		return err
	}
	server, ok := f.attached[r]
	if !ok {
		return ErrInstanceNotFound
	}
	if _, on := f.Instances[server]; on {
		return ErrStillAttached
	}
	if !f.Lingers {
		delete(f.attached, r)
	}
	return nil
}

func (f *Fake) ConfirmGone(_ context.Context, r Resource) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.Fail["confirm"]; err != nil {
		return err
	}
	_, there := f.attached[r]
	if r.Kind == ResourceServer {
		_, there = f.Instances[r.ID]
	}
	if there {
		return GoneFrom(r, nil)
	}
	return nil
}

func (f *Fake) Leftovers(context.Context) ([]Leftover, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Leftover
	for r, server := range f.attached {
		if _, on := f.Instances[server]; !on {
			out = append(out, left(r))
		}
	}
	for id, image := range f.images {
		out = append(out, Leftover{Resource: Resource{ResourceImage, id}, Name: strings.TrimPrefix(id, "image-"), Bytes: image.Bytes, Monthly: image.Monthly})
	}
	return out, nil
}

func (f *Fake) Offers(context.Context) ([]Offer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.Fail["offers"]; err != nil {
		return nil, err
	}
	return append([]Offer(nil), f.Sells...), nil
}

func (f *Fake) ProbeKey(context.Context) (KeyPowers, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.Fail["probe"]; err != nil {
		return KeyPowers{}, err
	}
	return KeyPowers{Account: f.Account}, nil
}

func (f *Fake) SaveImage(_ context.Context, serverID, name string) (SavedImage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ImageCalls++
	if _, ok := f.Instances[serverID]; !ok {
		return SavedImage{}, ErrInstanceNotFound
	}
	if f.images == nil {
		f.images = map[string]SavedImage{}
	}
	image := SavedImage{ID: "image-" + name, Bytes: 5 << 30, Monthly: &sharedv1.Money{Currency: "USD", Micros: 600_000}}
	f.images[image.ID] = image
	if err := f.Fail["image"]; err != nil {
		return SavedImage{}, err
	}
	image.Ready = f.ImageReady
	return image, nil
}

// ImageMonthly charges the same for each gigabyte as SaveImage.
func (f *Fake) ImageMonthly(_ context.Context, bytes int64) (*sharedv1.Money, error) {
	return &sharedv1.Money{Currency: "USD", Micros: (bytes >> 30) * 120_000}, nil
}

func (f *Fake) Image(_ context.Context, id string) (SavedImage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	image, ok := f.images[id]
	if !ok {
		return SavedImage{}, ErrInstanceNotFound
	}
	image.Ready = f.ImageReady
	return image, nil
}

func (f *Fake) EndImage(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.Fail["end"]; err != nil {
		return err
	}
	if _, ok := f.images[id]; !ok {
		return ErrInstanceNotFound
	}
	delete(f.images, id)
	return nil
}

// Charging is everything it would still send a bill for.
func (f *Fake) Charging() []Resource {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Resource
	for id := range f.Instances {
		out = append(out, Resource{ResourceServer, id})
	}
	for r := range f.attached {
		out = append(out, r)
	}
	for id := range f.images {
		out = append(out, Resource{ResourceImage, id})
	}
	return out
}

// ErrFakeOffline is a failure that says nothing about what exists.
var ErrFakeOffline = errors.Join(ErrProviderUnavailable, errors.New("the fake is offline"))
