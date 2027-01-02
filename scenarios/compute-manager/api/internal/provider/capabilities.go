package provider

import (
	"context"
	"errors"
	"time"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Every provider offers the four calls of Provider. The interfaces here are
// optional parts, found by type assertion. A caller that finds one missing
// says so to the person. It never assumes the answer.

// ErrNotOurs means a resource does not carry this Compute Manager's mark, so
// nothing may delete it.
var ErrNotOurs = errors.New("provider resource does not carry our mark")

// ErrSoldOut means the provider has none of this size in this region now.
var ErrSoldOut = errors.New("provider has none left")

// ErrKeyRefused means the provider rejected the key. It says nothing about
// whether a resource exists.
var ErrKeyRefused = errors.New("provider refused the key")

// ResourceKind names a kind of thing a provider charges for.
type ResourceKind string

const (
	ResourceServer  ResourceKind = "server"
	ResourceDisk    ResourceKind = "disk"
	ResourceAddress ResourceKind = "address"
	ResourceImage   ResourceKind = "image"
)

// Resource is one billable thing, by the provider's exact ID.
type Resource struct {
	Kind ResourceKind `json:"kind"`
	ID   string       `json:"id"`
}

// ResourceOwner lists and ends what a rental owns.
//
// ResourcesOf returns only what our own create request made: the server, and an
// address the provider made for it. Whatever it lists is deleted with the
// rental, and it may first be asked hours after the start. So it never returns
// something for being attached: a person can attach a disk full of files or an
// address on the provider's own site, and those stay theirs. Once detached they
// show up in LeftoverSource, and only that person ends them, at the provider.
//
// ResourcesOf is asked after the start, when a person may have changed things.
// What only the create answer can tell goes in Instance.Made.
//
// EndResource ends a server only when it carries our mark, and a disk or
// address only when no server uses it. ConfirmGone returns nil only for an
// authoritative "not found" on that exact ID.
type ResourceOwner interface {
	ResourcesOf(ctx context.Context, serverID string) ([]Resource, error)
	EndResource(ctx context.Context, r Resource) error
	ConfirmGone(ctx context.Context, r Resource) error
}

// Marked reports whether a server still carries the mark it was created with.
type Marked interface {
	Mark(ctx context.Context, serverID string) (string, error)
}

// Leftover is something still charged for with no server using it.
type Leftover struct {
	Resource
	Name      string
	Region    string
	Bytes     int64
	CreatedAt time.Time
	Monthly   *sharedv1.Money
}

type LeftoverSource interface {
	Leftovers(ctx context.Context) ([]Leftover, error)
}

// AttachedSource lists the disks and addresses on a server that a person
// attached, which ResourcesOf leaves out. They stay when the rental ends and go
// on charging, so they are named, and never deleted.
type AttachedSource interface {
	Attached(ctx context.Context, serverID string) ([]Leftover, error)
}

// Offer is one size that can be rented in one region, as the provider
// publishes it now. A missing price is nil, never zero. Prices cover the whole
// thing Create makes: the server, its disk and its public address.
type Offer struct {
	Region, RegionName string
	Size, Name         string
	Arch               string
	Cores              float64
	MemoryBytes        int64
	DiskBytes          int64
	GPUName            string
	GPUMemoryBytes     int64
	Hourly, Monthly    *sharedv1.Money
	// The part of Monthly that is a separately charged public address. Nil when
	// the provider includes it.
	AddressMonthly *sharedv1.Money
	TaxBasis       string
	BillingUnit    time.Duration
	// Nil when the provider does not publish stock.
	Available    *bool
	ObservedAt   time.Time
	UsuallyReady time.Duration
	// The provider charges nothing for traffic, however much. Without this,
	// a rental's "at most" is said to leave traffic out.
	TrafficFree bool
}

type OfferSource interface {
	Offers(ctx context.Context) ([]Offer, error)
}

// Charge is the provider's own figure for one resource over one stretch.
type Charge struct {
	Resource
	Name     string
	From, To time.Time
	Amount   *sharedv1.Money
	Basis    sharedv1.Basis
}

type ChargeSource interface {
	Charges(ctx context.Context, from, to time.Time) ([]Charge, error)
}

// KeyPowers is what a key was found able to do, using read-only calls. A nil
// field means the provider gives no way to tell without a write.
type KeyPowers struct {
	Look, Create, Delete *bool
	// The provider can issue a key that looks and deletes but cannot create.
	SmallKeys bool
	// Servers in the key's reach that this Compute Manager did not rent.
	Foreign []Resource
	// The provider's own name for the account the key opens. Empty when it does
	// not say. A key for another account answers "not found" for every server
	// of the first, so a change here must never read as "all gone".
	Account string
}

type KeyProber interface {
	ProbeKey(ctx context.Context) (KeyPowers, error)
}

// SavedImage is a server's disk kept at the provider after the server ended.
type SavedImage struct {
	ID      string
	Bytes   int64
	Ready   bool
	Monthly *sharedv1.Money
}

// ImageKeeper lets a server be parked. A parked computer comes back through
// Create with Spec.Image set to the saved image's ID. Some providers name the
// image only once it is ready, so keep the ID from the latest answer.
type ImageKeeper interface {
	SaveImage(ctx context.Context, serverID, name string) (SavedImage, error)
	Image(ctx context.Context, id string) (SavedImage, error)
	EndImage(ctx context.Context, id string) error
}

// ImagePricer says what an image of this size costs each month, before there is
// one. Without it a computer cannot be parked, because nobody could agree to
// the price.
type ImagePricer interface {
	ImageMonthly(ctx context.Context, bytes int64) (*sharedv1.Money, error)
}

// SelfEnder is a provider that ends a rental by itself at a set time.
type SelfEnder interface {
	EndAt(ctx context.Context, serverID string, at time.Time) error
}

// SpendEnder is a provider that ends a rental by itself once it has cost this
// much.
type SpendEnder interface {
	EndAtSpend(ctx context.Context, serverID string, most *sharedv1.Money) error
}

// Pages links to the provider's own site.
type Pages interface {
	ServerPage(serverID string) string
}

// DefaultImager is a provider that names the system a new server here starts
// with, in its own name for it. Without one, a rental uses the shared default.
type DefaultImager interface {
	DefaultImage() string
}
