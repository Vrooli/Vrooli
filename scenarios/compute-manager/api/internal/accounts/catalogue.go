// Package accounts owns what Compute Manager may do at each provider: which
// ones are connected, what the person allowed there, which key serves it, and
// what the provider sells and at what price.
package accounts

import (
	"slices"

	"compute-manager/internal/provider"

	"github.com/vrooli/vrooli/packages/provider-effect-gate"
)

// CredentialID is where every provider key lives in the credential authority.
const CredentialID = "vrooli/compute-manager"

// keyPages is where a person types a key. It never passes through here.
const keyPages = "/embedded/vrooli-onboarding/keys"

// Region is a place a provider rents in.
type Region struct{ ID, Name string }

// Key is one credential a provider can issue for one purpose.
type Key struct {
	// Field is its name in the credential authority.
	Field string
	// How says how to make it on the provider's site.
	How string
	// Scopes to tick there. Empty when the provider has only broad kinds.
	Scopes []string
}

// Prompt is the page for this key and no other. A caller may add
// ?from=compute-manager&back=<path of its own> to get the person back, with
// ?key= saying how it went. That is a hint: only a check says whether the key
// works.
func (k Key) Prompt() string { return keyPages + "/" + CredentialID + "/" + k.Field }

// Provider is everything Compute Manager knows about one provider before it is
// connected. Adding a provider is one row here and one adapter.
type Provider struct {
	ID, Name string
	// Computers by the month, and graphics computers.
	Monthly, Graphics bool
	// Regions shown before the account was read.
	Regions []Region

	ConsoleURL, KeysURL, PaymentURL string
	// LeftoverURLs are the pages that list each kind of thing a server can leave
	// behind. A kind without one opens ConsoleURL.
	LeftoverURLs map[provider.ResourceKind]string
	// Look can only read. Its Field is empty when there is no such key, and
	// then the full one is held and used only for what the person allowed.
	Look Key
	// Rent can look, rent and end.
	Rent Key
	// Watch is the watcher's own key. FullKeyOnly means it cannot be smaller
	// than Rent.
	Watch       Key
	FullKeyOnly bool

	Billing Billing
	// PriceSource is where the prices are read.
	PriceSource string
	// Effects says whether changes may reach the provider. Stub means its
	// adapter has not run against the live service.
	Effects effectgate.Mode
	// Unproven says in one sentence what has not been tried. Empty when the
	// provider was used for real.
	Unproven string
}

// Billing is how the provider charges, with the page that says so.
type Billing struct {
	Unit, Minimum string
	// Off is what a computer costs while it is switched off.
	Off string
	// LeftBehind names what can go on charging after the server is gone.
	LeftBehind string
	Source     string
}

var catalogue = []Provider{
	{
		ID: "digitalocean", Name: "DigitalOcean", Monthly: true,
		Regions:    []Region{{"nyc3", "New York 3"}, {"sfo3", "San Francisco 3"}, {"tor1", "Toronto 1"}, {"ams3", "Amsterdam 3"}, {"fra1", "Frankfurt 1"}, {"lon1", "London 1"}, {"sgp1", "Singapore 1"}, {"blr1", "Bangalore 1"}, {"syd1", "Sydney 1"}},
		ConsoleURL: "https://cloud.digitalocean.com/", KeysURL: "https://cloud.digitalocean.com/account/api/tokens", PaymentURL: "https://cloud.digitalocean.com/account/billing",
		LeftoverURLs: map[provider.ResourceKind]string{
			provider.ResourceDisk:    "https://cloud.digitalocean.com/volumes",
			provider.ResourceAddress: "https://cloud.digitalocean.com/networking/reserved_ips",
			provider.ResourceImage:   "https://cloud.digitalocean.com/images/snapshots",
		},
		Look: Key{
			Field: "digitalocean-look-token", How: "Generate a token with custom scopes and tick only these.",
			Scopes: []string{"account:read", "actions:read", "billing:read", "block_storage:read", "droplet:read", "image:read", "regions:read", "reserved_ip:read", "sizes:read", "snapshot:read", "tag:read", "vpc:read"},
		},
		Rent: Key{
			Field: "digitalocean-api-token", How: "Generate a second token with custom scopes and tick these.",
			Scopes: []string{"account:read", "actions:read", "billing:read", "block_storage:delete", "block_storage:read", "droplet:create", "droplet:delete", "droplet:read", "droplet:update", "image:create", "image:delete", "image:read", "regions:read", "reserved_ip:delete", "reserved_ip:read", "sizes:read", "snapshot:delete", "snapshot:read", "ssh_key:create", "ssh_key:read", "tag:create", "tag:read", "vpc:read"},
		},
		Watch: Key{
			Field: "digitalocean-watch-token", How: "Generate a token that can look and delete, and cannot create.",
			Scopes: []string{"block_storage:delete", "block_storage:read", "droplet:delete", "droplet:read", "reserved_ip:delete", "reserved_ip:read", "tag:read"},
		},
		Billing:     Billing{Unit: "second", Minimum: "60 seconds or $0.01, whichever is more", Off: "the full price", LeftBehind: "disks, snapshots and reserved addresses", Source: "https://docs.digitalocean.com/products/droplets/details/pricing/"},
		PriceSource: "https://api.digitalocean.com/v2/sizes",
		Effects:     effectgate.Live,
	},
	{
		ID: "hetzner", Name: "Hetzner", Monthly: true,
		Regions:    []Region{{"nbg1", "Nuremberg, DE"}, {"fsn1", "Falkenstein, DE"}, {"hel1", "Helsinki, FI"}, {"ash", "Ashburn, US"}, {"hil", "Hillsboro, US"}, {"sin", "Singapore, SG"}},
		ConsoleURL: "https://console.hetzner.cloud/", KeysURL: "https://docs.hetzner.com/cloud/api/getting-started/generating-api-token/", PaymentURL: "https://accounts.hetzner.com/",
		Look:        Key{Field: "hetzner-look-token", How: "In your project, open Security, then API tokens, and generate one with Read permission."},
		Rent:        Key{Field: "hetzner-api-token", How: "In the same project, generate a second token with Read & Write permission."},
		Watch:       Key{Field: "hetzner-watch-token", How: "Hetzner has no key that can only delete. Generate a Read & Write token in a project that holds nothing but your rentals."},
		FullKeyOnly: true,
		Billing:     Billing{Unit: "hour", Minimum: "one hour", Off: "the full price", LeftBehind: "volumes, snapshots and addresses", Source: "https://docs.hetzner.com/cloud/billing/faq/"},
		PriceSource: "https://api.hetzner.cloud/v1/pricing",
		Effects:     effectgate.Live,
	},
	{
		ID: "runpod", Name: "RunPod", Graphics: true,
		ConsoleURL: "https://console.runpod.io/", KeysURL: "https://console.runpod.io/user/settings", PaymentURL: "https://console.runpod.io/user/billing",
		LeftoverURLs: map[provider.ResourceKind]string{provider.ResourceDisk: "https://www.console.runpod.io/user/storage"},
		Look:         Key{Field: "runpod-look-key", How: "In Settings, open API keys and create one with Read only permission."},
		Rent:         Key{Field: "runpod-api-key", How: "Create a second key with Restricted permission and allow these.", Scopes: []string{"account:read", "billing:read", "catalog:read", "pods:read", "pods:write", "volumes:read", "volumes:write"}},
		Watch:        Key{Field: "runpod-watch-key", How: "RunPod has no key that can only delete. Create a Restricted key with these.", Scopes: []string{"pods:read", "pods:write", "volumes:read", "volumes:write"}},
		FullKeyOnly:  true,
		Billing:      Billing{Unit: "second", Minimum: "none", Off: "its disk, at twice the usual price", LeftBehind: "network volumes", Source: "https://docs.runpod.io/pods/pricing"},
		PriceSource:  "https://api.runpod.io/v2/catalog/gpus",
		Effects:      effectgate.Stub,
		Unproven:     "Built from RunPod's documentation. It has never rented a real computer there.",
	},
	{
		ID: "shadeform", Name: "Shadeform", Graphics: true,
		ConsoleURL: "https://platform.shadeform.ai/", KeysURL: "https://platform.shadeform.ai/settings/api", PaymentURL: "https://platform.shadeform.ai/settings/billing",
		Rent: Key{Field: "shadeform-api-key", How: "Create an API key. Shadeform keys can always do everything."},
		// Shadeform ends rentals by itself at the time it was given, so the
		// watcher needs no key there.
		FullKeyOnly: true,
		Billing:     Billing{Unit: "not published", Minimum: "not published", Off: "not offered", LeftBehind: "volumes", Source: "https://docs.shadeform.ai/api-reference/instances/instances-types"},
		PriceSource: "https://api.shadeform.ai/v1/instances/types",
		Effects:     effectgate.Stub,
		Unproven:    "Built from Shadeform's documentation. It has never rented a real computer there.",
	},
}

// Catalogue lists every provider that can be connected, best supported first.
func Catalogue() []Provider { return slices.Clone(catalogue) }

// LeftoverPage is where a person finds and deletes a leftover on the provider's
// own site. The IDs its API gives open no page of their own there.
func LeftoverPage(providerID string, kind provider.ResourceKind) string {
	p, _ := find(providerID)
	if page := p.LeftoverURLs[kind]; page != "" {
		return page
	}
	return p.ConsoleURL
}

func find(id string) (Provider, bool) {
	i := slices.IndexFunc(catalogue, func(p Provider) bool { return p.ID == id })
	if i < 0 {
		return Provider{}, false
	}
	return catalogue[i], true
}

// Fields lists the credential fields in the order a read may use them.
func (p Provider) fields(allowed bool) []string {
	fields := []string{p.Look.Field, p.Rent.Field}
	if allowed {
		slices.Reverse(fields)
	}
	return slices.DeleteFunc(fields, func(f string) bool { return f == "" })
}
