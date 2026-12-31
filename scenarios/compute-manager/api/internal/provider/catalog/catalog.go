// Package catalog is the one declarative table of the providers Compute
// Manager can connect to. One row is everything about a provider: what it
// sells, the pages a person visits, the keys it can issue, how it bills, what
// it can do, and the one adapter that speaks its wire format.
//
// Nothing outside this table and that adapter's own folder decides by a
// provider's name. A new provider is one row here and one adapter, and every
// consumer — the API, the watcher, the pages and the CLI — reads the same row.
package catalog

import (
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/akash"
	"compute-manager/internal/provider/digitalocean"
	"compute-manager/internal/provider/hetzner"
	"compute-manager/internal/provider/linode"
	"compute-manager/internal/provider/runpod"
	"compute-manager/internal/provider/shadeform"
	"compute-manager/internal/provider/vultr"

	effectgate "github.com/vrooli/vrooli/packages/provider-effect-gate"
)

// CredentialID is where every provider key lives in the credential authority.
const CredentialID = "vrooli/compute-manager"

// KeyPageRoot is where a person types a key. The key itself never passes
// through this app's API.
const KeyPageRoot = "/embedded/vrooli-onboarding/keys"

// Conn is what an adapter needs from the program it runs in. It is the shared
// provider.Conn, named here so a row reads as one declarative unit.
type Conn = provider.Conn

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
func (k Key) Prompt() string { return KeyPageRoot + "/" + CredentialID + "/" + k.Field }

// Billing is how the provider charges, with the page that says so.
type Billing struct {
	Unit, Minimum string
	// Off is what a computer costs while it is switched off.
	Off string
	// LeftBehind names what can go on charging after the server is gone.
	LeftBehind string
	Source     string
}

// Scope is what a provider can do, declared so a consumer never guesses from
// its name. A test proves each declaration matches the adapter's behaviour.
type Scope struct {
	// Monthly and Graphics say what it sells.
	Monthly, Graphics bool
	// Containers means it rents containers rather than whole computers. It is
	// what is sold; whether a rental can be reached is Joinable.
	Containers bool
	// Joinable means Bridge can reach a rental here and join it. A provider
	// whose rentals cannot be joined is refused before anything is rented.
	Joinable bool
	// Lease means a rental here is a lease on a workload the adapter provisions
	// and sends, not a machine the provider images. It is reached at an address
	// and port like any other, but it owns no disk or address of its own, a
	// closed lease leaves nothing behind, and its inventory carries no mark of
	// ours, so a rental is attributed by persisted coordinates.
	Lease bool
	// SelfEnds means the provider ends a rental by itself at a set time, so no
	// watcher key is needed.
	SelfEnds bool
	// SmallKeys means it can issue a key that only looks.
	SmallKeys bool
	// FullKeyOnly means the watcher's key cannot be smaller than the renting
	// key, so the watcher must be trusted with the same reach.
	FullKeyOnly bool
}

// Descriptor is everything Compute Manager knows about one provider.
type Descriptor struct {
	ID, Name string

	// DefaultBaseURL is the provider's own API address.
	DefaultBaseURL string
	// DefaultImage is the system a new server here starts with, in this
	// provider's own name for it.
	DefaultImage string

	Scope Scope

	// Regions shown before the account was read.
	Regions []Region

	ConsoleURL, KeysURL, PaymentURL string
	// LeftoverURLs are the pages that list each kind of thing a server can
	// leave behind. A kind without one opens ConsoleURL.
	LeftoverURLs map[provider.ResourceKind]string

	// Look can only read. Field is empty when there is no such key, and then
	// the full one is held and used only for what the person allowed.
	Look Key
	// Rent can look, rent and end.
	Rent Key
	// Watch is the watcher's own key. Empty when the provider ends rentals
	// itself.
	Watch Key

	Billing Billing
	// PriceSource is where the prices are read.
	PriceSource string
	// Effects says whether changes may reach the provider. Stub means its
	// adapter has not run against the live service.
	Effects effectgate.Mode
	// Unproven says in one sentence what has not been tried. Empty when the
	// provider was used for real.
	Unproven string
	// Recommended is the one a bare `compute-manager setup` connects.
	Recommended bool

	// Adapter builds the provider. Nil when the row is declared but has no
	// adapter yet: such a row is listed and refused, and never registered.
	Adapter func(Conn) provider.Provider
}

// Implemented reports whether this provider has an adapter to talk to.
func (d Descriptor) Implemented() bool { return d.Adapter != nil }

// New builds the adapter from the connection parts. A row without an adapter
// returns nil, so nothing can register it.
func (d Descriptor) New(c Conn) provider.Provider {
	if d.Adapter == nil {
		return nil
	}
	return d.Adapter(c)
}

// rows is the table. Best supported first: a person meets the ones proven
// against the live service before the ones that are not.
var rows = []Descriptor{
	{
		ID: "digitalocean", Name: "DigitalOcean", Recommended: true,
		DefaultBaseURL: digitalocean.DefaultBaseURL, DefaultImage: "ubuntu-24-04-x64",
		Scope:      Scope{Monthly: true, SelfEnds: false, SmallKeys: true, Joinable: true},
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
		Adapter: func(c Conn) provider.Provider {
			return &digitalocean.Provider{BaseURL: c.BaseURL, HTTPClient: c.HTTPClient, Token: c.Token, Now: c.Now}
		},
	},
	{
		ID: "hetzner", Name: "Hetzner",
		DefaultBaseURL: hetzner.DefaultBaseURL, DefaultImage: "ubuntu-24.04",
		Scope:      Scope{Monthly: true, SelfEnds: false, SmallKeys: true, FullKeyOnly: true, Joinable: true},
		Regions:    []Region{{"nbg1", "Nuremberg, DE"}, {"fsn1", "Falkenstein, DE"}, {"hel1", "Helsinki, FI"}, {"ash", "Ashburn, US"}, {"hil", "Hillsboro, US"}, {"sin", "Singapore, SG"}},
		ConsoleURL: "https://console.hetzner.cloud/", KeysURL: "https://docs.hetzner.com/cloud/api/getting-started/generating-api-token/", PaymentURL: "https://accounts.hetzner.com/",
		Look:        Key{Field: "hetzner-look-token", How: "In your project, open Security, then API tokens, and generate one with Read permission."},
		Rent:        Key{Field: "hetzner-api-token", How: "In the same project, generate a second token with Read & Write permission."},
		Watch:       Key{Field: "hetzner-watch-token", How: "Hetzner has no key that can only delete. Generate a Read & Write token in a project that holds nothing but your rentals."},
		Billing:     Billing{Unit: "hour", Minimum: "one hour", Off: "the full price", LeftBehind: "volumes, snapshots and addresses", Source: "https://docs.hetzner.com/cloud/billing/faq/"},
		PriceSource: "https://api.hetzner.cloud/v1/pricing",
		Effects:     effectgate.Live,
		Adapter: func(c Conn) provider.Provider {
			return &hetzner.Provider{BaseURL: c.BaseURL, HTTPClient: c.HTTPClient, Token: c.Token, Now: c.Now}
		},
	},
	{
		ID: "linode", Name: "Linode (Akamai)",
		DefaultBaseURL: linode.DefaultBaseURL, DefaultImage: linode.DefaultImage,
		Scope:      Scope{Monthly: true, SmallKeys: true, FullKeyOnly: true, Joinable: true},
		Regions:    []Region{{"us-east", "Newark, NJ"}, {"us-west", "Fremont, CA"}, {"us-central", "Dallas, TX"}, {"ca-central", "Toronto, CA"}, {"eu-west", "London, UK"}, {"eu-central", "Frankfurt, DE"}, {"ap-south", "Singapore, SG"}, {"ap-northeast", "Tokyo, JP"}, {"ap-southeast", "Sydney, AU"}},
		ConsoleURL: "https://cloud.linode.com/", KeysURL: "https://cloud.linode.com/profile/tokens", PaymentURL: "https://cloud.linode.com/account/billing",
		LeftoverURLs: map[provider.ResourceKind]string{
			provider.ResourceDisk:  "https://cloud.linode.com/volumes",
			provider.ResourceImage: "https://cloud.linode.com/images",
		},
		Look: Key{
			Field: "linode-look-token", How: "Add a Personal Access Token, choose Scopes, and tick only these.",
			Scopes: []string{"account:read_only", "linodes:read_only", "volumes:read_only", "images:read_only", "ips:read_only", "regions:read_only", "linode_types:read_only"},
		},
		Rent: Key{
			Field: "linode-api-token", How: "Add a second Personal Access Token and tick these.",
			Scopes: []string{"account:read_only", "linodes:read_write", "volumes:read_write", "images:read_write", "ips:read_write", "sshkeys:read_write", "regions:read_only", "linode_types:read_only"},
		},
		Watch: Key{
			Field: "linode-watch-token", How: "Linode has no token that can only delete. Add one that can read and write Linodes, and keep it in an account that holds nothing but your rentals.",
		},
		Billing:     Billing{Unit: "hour", Minimum: "not published", Off: "the full price", LeftBehind: "volumes, images and additional addresses", Source: "https://www.linode.com/pricing/"},
		PriceSource: "https://api.linode.com/v4/linode/types",
		Effects:     effectgate.Stub,
		Unproven:    "Built from Linode's published API. It has never rented a real computer there.",
		Adapter: func(c Conn) provider.Provider {
			return &linode.Provider{BaseURL: c.BaseURL, HTTPClient: c.HTTPClient, Token: c.Token, Now: c.Now}
		},
	},
	{
		ID: "vultr", Name: "Vultr",
		DefaultBaseURL: vultr.DefaultBaseURL, DefaultImage: vultr.DefaultImage,
		Scope:      Scope{Monthly: true, FullKeyOnly: true, Joinable: true},
		Regions:    []Region{{"ewr", "New Jersey, US"}, {"lax", "Los Angeles, US"}, {"ord", "Chicago, US"}, {"yyz", "Toronto, CA"}, {"ams", "Amsterdam, NL"}, {"fra", "Frankfurt, DE"}, {"lhr", "London, UK"}, {"sgp", "Singapore, SG"}, {"nrt", "Tokyo, JP"}, {"syd", "Sydney, AU"}},
		ConsoleURL: "https://my.vultr.com/", KeysURL: "https://my.vultr.com/settings/#settingsapi", PaymentURL: "https://my.vultr.com/billing/",
		LeftoverURLs: map[provider.ResourceKind]string{
			provider.ResourceDisk:    "https://my.vultr.com/blockstorage/",
			provider.ResourceImage:   "https://my.vultr.com/snapshots/",
			provider.ResourceAddress: "https://my.vultr.com/reservedip/",
		},
		Rent: Key{Field: "vultr-api-key", How: "Add an API key. A Vultr key can always do everything."},
		// Vultr ends nothing by itself, so the watcher needs its own key, and
		// no Vultr key can be smaller than the renting one.
		Watch:       Key{Field: "vultr-watch-token", How: "Add a second API key for the watcher. It can do everything, so keep the account holding nothing but your rentals."},
		Billing:     Billing{Unit: "hour", Minimum: "not published", Off: "the full price", LeftBehind: "block storage, snapshots and reserved addresses", Source: "https://www.vultr.com/pricing/"},
		PriceSource: "https://api.vultr.com/v2/plans",
		Effects:     effectgate.Stub,
		Unproven:    "Built from Vultr's published API. It has never rented a real computer there.",
		Adapter: func(c Conn) provider.Provider {
			return &vultr.Provider{BaseURL: c.BaseURL, HTTPClient: c.HTTPClient, Token: c.Token, Now: c.Now}
		},
	},
	{
		ID: "runpod", Name: "RunPod",
		DefaultBaseURL: runpod.DefaultBaseURL,
		Scope:          Scope{Graphics: true, Containers: true, Joinable: false, SmallKeys: true, FullKeyOnly: true},
		ConsoleURL:     "https://console.runpod.io/", KeysURL: "https://console.runpod.io/user/settings", PaymentURL: "https://console.runpod.io/user/billing",
		LeftoverURLs: map[provider.ResourceKind]string{provider.ResourceDisk: "https://www.console.runpod.io/user/storage"},
		Look:         Key{Field: "runpod-look-key", How: "In Settings, open API keys and create one with Read only permission."},
		Rent:         Key{Field: "runpod-api-key", How: "Create a second key with Restricted permission and allow these.", Scopes: []string{"account:read", "billing:read", "catalog:read", "pods:read", "pods:write", "volumes:read", "volumes:write"}},
		Watch:        Key{Field: "runpod-watch-key", How: "RunPod has no key that can only delete. Create a Restricted key with these.", Scopes: []string{"pods:read", "pods:write", "volumes:read", "volumes:write"}},
		Billing:      Billing{Unit: "second", Minimum: "none", Off: "its disk, at twice the usual price", LeftBehind: "network volumes", Source: "https://docs.runpod.io/pods/pricing"},
		PriceSource:  "https://api.runpod.io/v2/catalog/gpus",
		Effects:      effectgate.Stub,
		Unproven:     "Built from RunPod's documentation. It has never rented a real computer there.",
		Adapter: func(c Conn) provider.Provider {
			return &runpod.Provider{BaseURL: c.BaseURL, HTTPClient: c.HTTPClient, Token: c.Token, Now: c.Now}
		},
	},
	{
		ID: "shadeform", Name: "Shadeform",
		DefaultBaseURL: shadeform.DefaultBaseURL,
		Scope:          Scope{Graphics: true, SelfEnds: true, Joinable: true},
		ConsoleURL:     "https://platform.shadeform.ai/", KeysURL: "https://platform.shadeform.ai/settings/api", PaymentURL: "https://platform.shadeform.ai/settings/billing",
		Rent: Key{Field: "shadeform-api-key", How: "Create an API key. Shadeform keys can always do everything."},
		// Shadeform ends rentals by itself at the time it was given, so the
		// watcher needs no key there.
		Billing:     Billing{Unit: "not published", Minimum: "not published", Off: "not offered", LeftBehind: "volumes", Source: "https://docs.shadeform.ai/api-reference/instances/instances-types"},
		PriceSource: "https://api.shadeform.ai/v1/instances/types",
		Effects:     effectgate.Stub,
		Unproven:    "Built from Shadeform's documentation. It has never rented a real computer there.",
		Adapter: func(c Conn) provider.Provider {
			return &shadeform.Provider{BaseURL: c.BaseURL, HTTPClient: c.HTTPClient, Token: c.Token, Now: c.Now}
		},
	},

	// Akash is a decentralized market: a rental is a lease on a workload the
	// adapter provisions and sends, reached at an address and port, and paid
	// for from a wallet in the chain's own token. It is joinable like any other
	// rental, so nothing in the engine treats it specially; the row says what it
	// is and the adapter does the rest.
	{
		ID: "akash", Name: "Akash Network",
		DefaultBaseURL: akash.DefaultBaseURL, DefaultImage: akash.DefaultImage,
		Scope:      Scope{Monthly: true, Graphics: true, Containers: true, Joinable: true, Lease: true, SmallKeys: true, FullKeyOnly: true},
		Regions:    []Region{{"us-west", "US West"}, {"us-east", "US East"}, {"eu-central", "Europe Central"}, {"ap-southeast", "Asia Southeast"}},
		ConsoleURL: "https://console.akash.network/", KeysURL: "https://console.akash.network/settings/api-keys", PaymentURL: "https://console.akash.network/",
		Look: Key{Field: "akash-look-key", How: "In the Akash Console, open Settings, then API Keys, and create a read-only key."},
		Rent: Key{Field: "akash-wallet", How: "Create or import a wallet in the Akash Console and copy its signing credential. A lease is paid from this wallet's escrow."},
		// Akash has no key that can only close a lease, so the watcher holds
		// one that can do everything. Keep it in a wallet that holds only what
		// this manager rents.
		Watch:       Key{Field: "akash-watch-wallet", How: "Create a second wallet for the watcher and fund it. It can do everything, so let it hold only this manager's leases."},
		Billing:     Billing{Unit: "block", Minimum: "one block", Off: "there is no off: a lease runs until it is closed, and closing loses its data", LeftBehind: "nothing: a closed lease leaves no disk and no address", Source: "https://akash.network/docs/getting-started/how-funding-works/"},
		PriceSource: akash.DefaultBaseURL + "/akash/market/v1beta5/offers/list",
		Effects:     effectgate.Stub,
		Unproven:    "Built from Akash's published market, lease and manifest API. It has never rented a real lease: that needs a funded wallet and a transaction signer.",
		Adapter: func(c Conn) provider.Provider {
			return &akash.Provider{BaseURL: c.BaseURL, HTTPClient: c.HTTPClient, Token: c.Token, Now: c.Now}
		},
	},

	// Declared but not yet implemented. A row here is groundwork: it carries
	// the scope, the billing shape and the credential a person will need, and
	// it is listed and refused until an adapter speaks its wire format. Adding
	// the adapter is the whole remaining change.
	{
		ID: "aws", Name: "Amazon Web Services",
		Scope:      Scope{Monthly: true, Joinable: true},
		ConsoleURL: "https://console.aws.amazon.com/", KeysURL: "https://console.aws.amazon.com/iam/home#/users", PaymentURL: "https://console.aws.amazon.com/billing/",
		Billing:     Billing{Unit: "second", Minimum: "60 seconds", Off: "the full price unless the instance is stopped", LeftBehind: "EBS volumes, snapshots and Elastic IPs", Source: "https://aws.amazon.com/ec2/pricing/on-demand/"},
		PriceSource: "https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonEC2/current/index.json",
		Effects:     effectgate.Stub,
		Unproven:    "Declared for groundwork. No adapter yet: an AWS key needs an access key id and a secret, which this app's key store does not carry as one.",
	},
	{
		ID: "gcp", Name: "Google Cloud",
		Scope:      Scope{Monthly: true, Joinable: true},
		ConsoleURL: "https://console.cloud.google.com/", KeysURL: "https://console.cloud.google.com/iam-admin/serviceaccounts", PaymentURL: "https://console.cloud.google.com/billing",
		Billing:     Billing{Unit: "second", Minimum: "60 seconds", Off: "the full price unless the instance is stopped", LeftBehind: "persistent disks, snapshots and reserved addresses", Source: "https://cloud.google.com/compute/pricing"},
		PriceSource: "https://cloud.google.com/compute/docs/machine-resource",
		Effects:     effectgate.Stub,
		Unproven:    "Declared for groundwork. No adapter yet: a GCP key is a whole service-account JSON file, which this app's key store does not carry as one.",
	},
	{
		ID: "azure", Name: "Microsoft Azure",
		Scope:      Scope{Monthly: true, Joinable: true},
		ConsoleURL: "https://portal.azure.com/", KeysURL: "https://portal.azure.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade", PaymentURL: "https://portal.azure.com/#view/Microsoft_Azure_Billing",
		Billing:     Billing{Unit: "second", Minimum: "60 seconds", Off: "the full price unless the virtual machine is deallocated", LeftBehind: "managed disks, snapshots and public IPs", Source: "https://azure.microsoft.com/pricing/details/virtual-machines/linux/"},
		PriceSource: "https://prices.azure.com/api/retail/prices",
		Effects:     effectgate.Stub,
		Unproven:    "Declared for groundwork. No adapter yet: an Azure key is a client id, a client secret and a tenant, which this app's key store does not carry as one.",
	},
}

// All returns every row, best supported first.
func All() []Descriptor { return append([]Descriptor(nil), rows...) }

// Implemented returns the rows that have an adapter to talk to.
func Implemented() []Descriptor {
	out := make([]Descriptor, 0, len(rows))
	for _, d := range rows {
		if d.Implemented() {
			out = append(out, d)
		}
	}
	return out
}

// Get finds a row by provider ID.
func Get(id string) (Descriptor, bool) {
	for _, d := range rows {
		if d.ID == id {
			return d, true
		}
	}
	return Descriptor{}, false
}

// Recommended is the row a bare setup connects. A row may say so itself;
// otherwise the first implemented one is used.
func Recommended() (Descriptor, bool) {
	for _, d := range rows {
		if d.Recommended && d.Implemented() {
			return d, true
		}
	}
	for _, d := range rows {
		if d.Implemented() {
			return d, true
		}
	}
	return Descriptor{}, false
}
