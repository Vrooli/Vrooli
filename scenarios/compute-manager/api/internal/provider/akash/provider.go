// Package akash adapts Akash Network to Compute Manager's provider boundary.
// Shapes follow Akash's public Cosmos REST (LCD) market and deployment paths,
// the provider gateway's lease status, and Akash's SDL v2 manifest.
//
// An Akash rental is not a machine the provider images: it is a lease on a
// workload this adapter provisions and sends. So the adapter itself runs the
// whole flow inside Create — create a deployment, take the cheapest open bid,
// create the lease, send the manifest, and read the service's public address
// and port — and returns an Instance that is reached at an address and port
// like any other rental. Nothing here is a special case in the engine: the
// catalogue declares this provider a lease, and the adapter does the rest.
//
// It has never rented a real lease. Everything is proved against a pretend
// provider that follows the published API. A real rental needs a funded wallet
// and a transaction signer, neither of which is built here; see the handoff.
package akash

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"compute-manager/internal/provider"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// DefaultBaseURL is Akash's public Cosmos REST endpoint.
const DefaultBaseURL = "https://api.akash.network"

// DefaultImage is the system a new lease runs, pinned to a tag. Akash refuses
// an image without one. It is an SSH server, so Bridge can join the lease the
// way it joins any other rental.
const DefaultImage = "linuxserver/openssh-server:version-9.9_p1-r2"

// DefaultChainID is Akash's mainnet chain. A sandbox chain is named explicitly.
const DefaultChainID = "akashnet-2"

// Denom is the chain's unit of account for a lease's price. Prices are quoted
// per block in this denomination, never in dollars.
const Denom = "uakt"

// Micros is how many chain base units make one AKT. A price in AKT is this many
// micro-AKT, so the app can show a person a whole-token figure.
const Micros = 1_000_000

// BlockSeconds is how long one Akash block takes, as Akash documents it. A
// per-block price becomes an hourly one through it.
const BlockSeconds = 6

// Shapes are the standard resource requests this adapter asks the market for.
// Akash does not sell fixed sizes; a bid answers a resource request, so the
// catalogue shows these named shapes.
type Shape struct {
	Size       string
	Name       string
	CPUUnits   string
	Memory     string
	Storage    string
	GPU        string
	GPUs       int
	GPUMemory  string
	Arch       string
	Cores      float64
	MemoryByte int64
	DiskByte   int64
}

var Shapes = []Shape{
	{Size: "akash-cpu-small", Name: "Small (1 CPU, 2 GB)", CPUUnits: "1", Memory: "2Gi", Storage: "10Gi", Arch: "amd64", Cores: 1, MemoryByte: 2 << 30, DiskByte: 10 << 30},
	{Size: "akash-cpu-medium", Name: "Medium (4 CPU, 8 GB)", CPUUnits: "4", Memory: "8Gi", Storage: "40Gi", Arch: "amd64", Cores: 4, MemoryByte: 8 << 30, DiskByte: 40 << 30},
	{Size: "akash-gpu-rtx4090", Name: "RTX 4090 (24 GB)", CPUUnits: "4", Memory: "16Gi", Storage: "100Gi", GPU: "nvidia-rtx-4090", GPUs: 1, GPUMemory: "24Gi", Arch: "amd64", Cores: 4, MemoryByte: 16 << 30, DiskByte: 100 << 30},
}

// Places are the market's regions, by Akash's own region label.
type Place struct{ ID, Name string }

var Places = []Place{
	{ID: "us-west", Name: "US West"},
	{ID: "us-east", Name: "US East"},
	{ID: "eu-central", Name: "Europe Central"},
	{ID: "ap-southeast", Name: "Asia Southeast"},
}

type TokenSource func(context.Context) (string, error)

type Provider struct {
	BaseURL    string
	HTTPClient *http.Client
	Token      TokenSource
	// ChainID is the chain this adapter refuses to cross. Empty means mainnet.
	ChainID string
	Now     func() time.Time
}

func (*Provider) Name() string { return "akash" }

// Facts: a lease cannot be stopped, only closed, and closing loses everything
// on it. The chain bills per block, so a whole block is the smallest unit.
func (*Provider) Facts() provider.BillingFacts {
	return provider.BillingFacts{RoundingUnit: BlockSeconds * time.Second, MinimumBillable: BlockSeconds * time.Second, StoppedStillBills: true}
}

func (*Provider) SupportsExactAbsence() {}

// RentsContainers: a lease runs a container, not a whole computer.
func (*Provider) RentsContainers() {}

// RentsLeases: a rental is a lease on a workload this adapter sends.
func (*Provider) RentsLeases() {}

// DefaultImage is the system a new lease runs.
func (*Provider) DefaultImage() string { return DefaultImage }

func (p *Provider) chain() string {
	if strings.TrimSpace(p.ChainID) != "" {
		return strings.TrimSpace(p.ChainID)
	}
	return DefaultChainID
}

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}

func (p *Provider) api() provider.API {
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	return provider.API{Name: "Akash", BaseURL: base, HTTPClient: p.HTTPClient, Token: p.Token, SetKey: setKey, Explain: explain}
}

// setKey puts the account key on a request. Akash's Cosmos REST and the
// gateway both take a bearer token; a person's wallet signs the same requests
// at the provider this app talks to, so no secret is put in a header here.
func setKey(r *http.Request, key string) { r.Header.Set("Authorization", "Bearer "+key) }

func explain(status int, body []byte) provider.Reason {
	var answer struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	_ = json.Unmarshal(body, &answer)
	said := strings.ToLower(answer.Message + " " + answer.Error)
	reason := provider.Reason{Code: answer.Error}
	switch {
	case status == http.StatusNotFound || answer.Code == 5:
		reason.Err = provider.ErrInstanceNotFound
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		reason.Err = provider.ErrKeyRefused
	case strings.Contains(said, "insufficient funds") || strings.Contains(said, "out of stock") || strings.Contains(said, "no bids"):
		reason.Err = provider.ErrSoldOut
	}
	return reason
}

// --- the lease identity ---------------------------------------------------

// leaseID is Akash's complete lease identity. Every part is required, so no
// query or change can widen to an owner or a deployment.
type leaseID struct {
	Owner    string `json:"owner"`
	DSeq     uint64 `json:"dseq"`
	GSeq     uint32 `json:"gseq"`
	OSeq     uint32 `json:"oseq"`
	Provider string `json:"provider"`
}

// reference binds a lease to the chain and the manager intent that made it.
// IntentID is manager-owned; Akash carries no label of ours on chain.
type reference struct {
	ChainID  string  `json:"chain"`
	IntentID string  `json:"intent"`
	ID       leaseID `json:"lease"`
}

func (r reference) valid() bool {
	return strings.TrimSpace(r.ChainID) != "" && strings.TrimSpace(r.IntentID) != "" && r.ID.Owner != "" && r.ID.DSeq != 0 && r.ID.GSeq != 0 && r.ID.OSeq != 0 && r.ID.Provider != ""
}

// targetReference encodes the whole lease identity so it round-trips exactly.
func targetReference(r reference) string {
	data, _ := json.Marshal(r)
	return "akashref:" + base64.RawURLEncoding.EncodeToString(data)
}

func parseTarget(raw string) (reference, error) {
	encoded := strings.TrimPrefix(raw, "akashref:")
	if encoded == raw || encoded == "" || len(raw) > 4096 {
		return reference{}, errors.New("not an Akash lease reference")
	}
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return reference{}, errors.New("not an Akash lease reference")
	}
	var ref reference
	if json.Unmarshal(data, &ref) != nil || !ref.valid() || targetReference(ref) != raw {
		return reference{}, errors.New("not an Akash lease reference")
	}
	return ref, nil
}

// dseqFor picks a deployment sequence from the manager intent alone, so a
// create whose reply was lost can be found again by recomputing it. Akash lets
// the client choose dseq; nothing else in the flow is client-chosen.
func dseqFor(intentID string) uint64 {
	sum := sha256.Sum256([]byte("akash-dseq/v1\x00" + intentID))
	n := binary.BigEndian.Uint64(sum[:8])
	return n%9_000_000_000_000 + 1
}

// --- wire shapes ----------------------------------------------------------

type bidRecord struct {
	ID struct {
		Owner    string `json:"owner"`
		DSeq     string `json:"dseq"`
		GSeq     uint32 `json:"gseq"`
		OSeq     uint32 `json:"oseq"`
		Provider string `json:"provider"`
	} `json:"bid_id"`
	Price struct {
		Denom  string `json:"denom"`
		Amount string `json:"amount"`
	} `json:"price"`
	State string `json:"state"`
}

type leaseRecord struct {
	ID struct {
		Owner    string `json:"owner"`
		DSeq     string `json:"dseq"`
		GSeq     uint32 `json:"gseq"`
		OSeq     uint32 `json:"oseq"`
		Provider string `json:"provider"`
	} `json:"lease_id"`
	State     string `json:"state"`
	CreatedAt string `json:"created_at"`
	Price     struct {
		Denom  string `json:"denom"`
		Amount string `json:"amount"`
	} `json:"price"`
}

type offerRecord struct {
	ID struct {
		Owner    string `json:"owner"`
		DSeq     string `json:"dseq"`
		GSeq     uint32 `json:"gseq"`
		OSeq     uint32 `json:"oseq"`
		Provider string `json:"provider"`
	} `json:"id"`
	Shape  string `json:"shape"`
	Region string `json:"region"`
	Price  struct {
		Denom  string `json:"denom"`
		Amount string `json:"amount"`
	} `json:"price"`
	Available bool `json:"available"`
}

func (p *Provider) requireChain(ctx context.Context) error {
	var status struct {
		Result struct {
			NodeInfo struct {
				Network string `json:"network"`
			} `json:"node_info"`
		} `json:"result"`
	}
	if err := p.api().Get(ctx, "/status", &status); err != nil {
		return err
	}
	if want := p.chain(); status.Result.NodeInfo.Network != want {
		return fmt.Errorf("Akash node chain %q is not the configured %q", status.Result.NodeInfo.Network, want)
	}
	return nil
}

// --- offers ---------------------------------------------------------------

// Offers reads the market's open offers and keeps, for each shape and place,
// the cheapest one now. A shape with no open offer is left out, so nothing is
// offered that nobody will take.
func (p *Provider) Offers(ctx context.Context) ([]provider.Offer, error) {
	if err := p.requireChain(ctx); err != nil {
		return nil, err
	}
	records, err := p.listOffers(ctx)
	if err != nil {
		return nil, err
	}
	best := map[string]offerRecord{}
	for _, r := range records {
		key := r.Shape + "@" + r.Region
		if old, ok := best[key]; !ok || cheaper(r.Price.Amount, old.Price.Amount) {
			best[key] = r
		}
	}
	bySize := map[string]Shape{}
	for _, s := range Shapes {
		bySize[s.Size] = s
	}
	var out []provider.Offer
	for _, place := range Places {
		for _, shape := range Shapes {
			r, ok := best[shape.Size+"@"+place.ID]
			if !ok {
				continue
			}
			hourly, err := hourlyPrice(r.Price.Amount, r.Price.Denom)
			if err != nil {
				return nil, err
			}
			available := true
			out = append(out, provider.Offer{
				Region: place.ID, RegionName: place.Name,
				Size: shape.Size, Name: shape.Name, Arch: shape.Arch,
				Cores: shape.Cores, MemoryBytes: shape.MemoryByte, DiskBytes: shape.DiskByte,
				GPUName: shape.GPU, GPUMemoryBytes: gpuBytes(shape.GPUMemory),
				Hourly: hourly, TaxBasis: "before tax", BillingUnit: time.Hour,
				Available: &available, ObservedAt: p.now(),
				UsuallyReady: 3 * time.Minute,
				// The chain charges nothing for traffic.
				TrafficFree: true,
			})
		}
	}
	return out, nil
}

func (p *Provider) listOffers(ctx context.Context) ([]offerRecord, error) {
	var page struct {
		Offers     []offerRecord `json:"offers"`
		Pagination struct {
			NextKey string `json:"next_key"`
		} `json:"pagination"`
	}
	if err := p.api().Get(ctx, "/akash/market/v1beta5/offers/list?pagination.limit=100", &page); err != nil {
		return nil, err
	}
	return page.Offers, nil
}

// hourlyPrice turns a per-block amount in the chain's base units into AKT per
// hour, as a whole-token figure in micro units.
func hourlyPrice(amount, denom string) (*sharedv1.Money, error) {
	if strings.ToLower(strings.TrimSpace(denom)) != Denom {
		return nil, fmt.Errorf("Akash offer is in %q, not %s", denom, Denom)
	}
	perBlock, err := strconv.ParseFloat(strings.TrimSpace(amount), 64)
	if err != nil || perBlock <= 0 {
		return nil, errors.New("Akash offer price is not a positive number")
	}
	blocksPerHour := 3600.0 / BlockSeconds
	// Base units per hour, then micro-AKT per hour (one AKT is Micros base
	// units).
	micros := perBlock * blocksPerHour / Micros * 1_000_000
	return &sharedv1.Money{Currency: "AKT", Micros: int64(micros + 0.5)}, nil
}

func gpuBytes(size string) int64 {
	n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(size), "Gi"), 10, 64)
	if err != nil {
		return 0
	}
	return n << 30
}

func cheaper(a, b string) bool {
	x, errA := strconv.ParseFloat(strings.TrimSpace(a), 64)
	y, errB := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if errA != nil || errB != nil {
		return false
	}
	return x < y
}

// --- create ---------------------------------------------------------------

// Create runs the whole lease flow for one manager intent and returns the
// lease reached at its address and port.
func (p *Provider) Create(ctx context.Context, spec provider.Spec) (provider.Instance, error) {
	intent := strings.TrimSpace(spec.Tags[provider.MarkIntent])
	if intent == "" {
		return provider.Instance{}, errors.New("an Akash lease needs a persisted Compute Manager intent")
	}
	shape, ok := shapeFor(spec.Size)
	if !ok {
		return provider.Instance{}, fmt.Errorf("Akash has no shape called %q", spec.Size)
	}
	if err := p.requireChain(ctx); err != nil {
		return provider.Instance{}, err
	}
	owner, err := p.owner(ctx)
	if err != nil {
		return provider.Instance{}, err
	}
	ref := reference{ChainID: p.chain(), IntentID: intent, ID: leaseID{Owner: owner, DSeq: dseqFor(intent), GSeq: 1, OSeq: 1}}

	// A deployment may already exist from a create whose reply was lost. Then
	// the lease is read back rather than made twice.
	if existing, found, err := p.readBack(ctx, ref); err != nil {
		return provider.Instance{}, err
	} else if found {
		return existing, nil
	}

	sdl, digest, err := renderSDL(shape, spec)
	if err != nil {
		return provider.Instance{}, err
	}
	if err := p.createDeployment(ctx, ref, digest, spec); err != nil {
		return provider.Instance{}, err
	}
	bid, err := p.cheapestBid(ctx, ref)
	if err != nil {
		return provider.Instance{}, err
	}
	ref.ID.Provider = bid.ID.Provider
	if err := p.createLease(ctx, ref, bid.Price.Denom, bid.Price.Amount); err != nil {
		return provider.Instance{}, err
	}
	if err := p.sendManifest(ctx, ref, sdl); err != nil {
		return provider.Instance{}, err
	}
	return p.waitForService(ctx, ref, shape, spec)
}

// readBack finds this intent's lease by the deployment sequence chosen from it.
// One deployment carries exactly one lease in this flow, so a single lease is
// the whole answer and more than one is refused rather than guessed at.
func (p *Provider) readBack(ctx context.Context, ref reference) (provider.Instance, bool, error) {
	leases, err := p.listLeases(ctx)
	if err != nil {
		return provider.Instance{}, false, err
	}
	var mine []leaseRecord
	for _, l := range leases {
		if l.ID.Owner != ref.ID.Owner || l.ID.DSeq != strconv.FormatUint(ref.ID.DSeq, 10) || l.State == "closed" {
			continue
		}
		mine = append(mine, l)
	}
	switch len(mine) {
	case 0:
		return provider.Instance{}, false, nil
	case 1:
		ref.ID.GSeq, ref.ID.OSeq, ref.ID.Provider = mine[0].ID.GSeq, mine[0].ID.OSeq, mine[0].ID.Provider
		return p.instanceFor(ref, mine[0]), true, nil
	default:
		return provider.Instance{}, false, errors.New("Akash has more than one lease for this deployment")
	}
}

func (p *Provider) createDeployment(ctx context.Context, ref reference, digest string, spec provider.Spec) error {
	body := struct {
		Deployment struct {
			ID struct {
				Owner string `json:"owner"`
				DSeq  string `json:"dseq"`
			} `json:"id"`
			Groups []any `json:"groups"`
		} `json:"deployment"`
		// Hash is the manifest digest, so a lease's workload is bound to what
		// was agreed. It is sent with the manifest again.
		Hash string `json:"hash"`
	}{}
	body.Deployment.ID.Owner = ref.ID.Owner
	body.Deployment.ID.DSeq = strconv.FormatUint(ref.ID.DSeq, 10)
	body.Hash = digest
	var out struct {
		Deployment struct {
			ID struct {
				DSeq string `json:"dseq"`
			} `json:"id"`
		} `json:"deployment"`
	}
	if err := p.api().Do(ctx, http.MethodPost, "/akash/deployment/v1beta4/deployments", nil, body, &out); err != nil {
		return err
	}
	if out.Deployment.ID.DSeq != body.Deployment.ID.DSeq {
		return provider.ErrCreateResponseLost
	}
	return nil
}

func (p *Provider) cheapestBid(ctx context.Context, ref reference) (bidRecord, error) {
	var page struct {
		Bids []bidRecord `json:"bids"`
	}
	path := "/akash/market/v1beta5/bids/list?pagination.limit=100&filters.owner=" + url.QueryEscape(ref.ID.Owner) + "&filters.dseq=" + strconv.FormatUint(ref.ID.DSeq, 10)
	if err := p.api().Get(ctx, path, &page); err != nil {
		return bidRecord{}, err
	}
	var best *bidRecord
	for i := range page.Bids {
		b := page.Bids[i]
		if b.State != "" && b.State != "open" {
			continue
		}
		if b.ID.Owner != ref.ID.Owner || b.ID.DSeq != strconv.FormatUint(ref.ID.DSeq, 10) {
			continue
		}
		if best == nil || cheaper(b.Price.Amount, best.Price.Amount) {
			best = &page.Bids[i]
		}
	}
	if best == nil {
		return bidRecord{}, provider.ErrSoldOut
	}
	return *best, nil
}

func (p *Provider) createLease(ctx context.Context, ref reference, denom, amount string) error {
	body := struct {
		Lease struct {
			ID struct {
				Owner    string `json:"owner"`
				DSeq     string `json:"dseq"`
				GSeq     uint32 `json:"gseq"`
				OSeq     uint32 `json:"oseq"`
				Provider string `json:"provider"`
			} `json:"lease_id"`
			Price struct {
				Denom  string `json:"denom"`
				Amount string `json:"amount"`
			} `json:"price"`
		} `json:"lease"`
	}{}
	body.Lease.ID.Owner = ref.ID.Owner
	body.Lease.ID.DSeq = strconv.FormatUint(ref.ID.DSeq, 10)
	body.Lease.ID.GSeq, body.Lease.ID.OSeq, body.Lease.ID.Provider = ref.ID.GSeq, ref.ID.OSeq, ref.ID.Provider
	body.Lease.Price.Denom, body.Lease.Price.Amount = denom, amount
	var out struct {
		Lease leaseRecord `json:"lease"`
	}
	if err := p.api().Do(ctx, http.MethodPost, "/akash/market/v1beta5/leases", nil, body, &out); err != nil {
		return err
	}
	if out.Lease.ID.DSeq != body.Lease.ID.DSeq || out.Lease.ID.Provider != body.Lease.ID.Provider {
		return provider.ErrCreateResponseLost
	}
	return nil
}

func (p *Provider) sendManifest(ctx context.Context, ref reference, sdl string) error {
	path := "/akash/deployment/v1beta4/deployments/" + strconv.FormatUint(ref.ID.DSeq, 10) + "/manifests"
	body := struct {
		Manifest string `json:"manifest"`
	}{Manifest: base64.StdEncoding.EncodeToString([]byte(sdl))}
	return p.api().Do(ctx, http.MethodPut, path, nil, body, nil)
}

// waitForService reads the provider's lease status until it names a public
// address, then returns the lease reached there.
func (p *Provider) waitForService(ctx context.Context, ref reference, shape Shape, spec provider.Spec) (provider.Instance, error) {
	deadline := p.now().Add(5 * time.Minute)
	var last error
	for {
		lease, err := p.findLease(ctx, ref)
		if err == nil {
			instance := p.instanceFor(ref, lease)
			address, port, err := p.serviceAddress(ctx, ref)
			if err == nil && address != "" && port != 0 {
				instance.Address, instance.SSHPort, instance.SSHUser = address, port, sshUser(spec)
				return instance, nil
			}
			last = err
			if p.now().After(deadline) {
				// The lease exists and is being paid for, so this is not a lost
				// create: it is written down and the next look reads its address.
				return instance, nil
			}
		} else {
			last = err
			if p.now().After(deadline) {
				return provider.Instance{}, errors.Join(provider.ErrCreateResponseLost, last)
			}
		}
		select {
		case <-ctx.Done():
			return provider.Instance{}, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (p *Provider) serviceAddress(ctx context.Context, ref reference) (string, int, error) {
	var record struct {
		Provider struct {
			HostURI string `json:"host_uri"`
		} `json:"provider"`
	}
	if err := p.api().Get(ctx, "/akash/provider/v1beta4/providers/"+url.PathEscape(ref.ID.Provider), &record); err != nil {
		return "", 0, err
	}
	gateway, err := p.gateway(record.Provider.HostURI)
	if err != nil {
		return "", 0, err
	}
	path := "/lease/" + strconv.FormatUint(ref.ID.DSeq, 10) + "/" + strconv.FormatUint(uint64(ref.ID.GSeq), 10) + "/" + strconv.FormatUint(uint64(ref.ID.OSeq), 10) + "/status"
	var status struct {
		Services map[string]struct {
			URIs []string `json:"uris"`
		} `json:"services"`
	}
	api := provider.API{Name: "Akash provider", BaseURL: gateway, HTTPClient: p.HTTPClient, Token: p.Token, SetKey: setKey, Explain: explain}
	if err := api.Get(ctx, path, &status); err != nil {
		return "", 0, err
	}
	for _, service := range status.Services {
		for _, uri := range service.URIs {
			host, port, err := splitHostPort(uri)
			if err != nil {
				return "", 0, err
			}
			return host, port, nil
		}
	}
	return "", 0, errors.New("Akash lease names no service address yet")
}

// gateway refuses a provider's host that is not a plain HTTPS address, so a
// lease's status is never read from an address a bidder chose with a scheme,
// userinfo, query or fragment of its own.
func (p *Provider) gateway(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("Akash provider host is not a plain address")
	}
	if u.Scheme != "https" {
		// The pretend provider is reached over loopback HTTP.
		host := strings.ToLower(u.Hostname())
		if u.Scheme != "http" || (host != "localhost" && host != "127.0.0.1" && host != "::1") {
			return "", errors.New("Akash provider host must be HTTPS")
		}
	}
	return strings.TrimRight(raw, "/"), nil
}

func splitHostPort(uri string) (string, int, error) {
	host, port, ok := strings.Cut(strings.TrimSpace(uri), ":")
	if !ok || host == "" {
		return "", 0, errors.New("Akash service address is not host:port")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n > 65535 {
		return "", 0, errors.New("Akash service address has no valid port")
	}
	return host, n, nil
}

// sshUser is who Bridge signs in as. The onboarding image runs as root unless
// the caller named another user.
func sshUser(spec provider.Spec) string {
	if strings.TrimSpace(spec.SSHUser) != "" {
		return spec.SSHUser
	}
	return "root"
}

func shapeFor(size string) (Shape, bool) {
	for _, s := range Shapes {
		if s.Size == size {
			return s, true
		}
	}
	return Shape{}, false
}

// --- describe, list, end --------------------------------------------------

func (p *Provider) Describe(ctx context.Context, id string) (provider.Instance, error) {
	ref, err := parseTarget(id)
	if err != nil {
		return provider.Instance{}, err
	}
	if err := p.requireChain(ctx); err != nil {
		return provider.Instance{}, err
	}
	lease, err := p.findLease(ctx, ref)
	if err != nil {
		return provider.Instance{}, err
	}
	instance := p.instanceFor(ref, lease)
	if address, port, err := p.serviceAddress(ctx, ref); err == nil {
		instance.Address, instance.SSHPort, instance.SSHUser = address, port, sshUser(provider.Spec{})
	}
	return instance, nil
}

func (p *Provider) findLease(ctx context.Context, ref reference) (leaseRecord, error) {
	leases, err := p.listLeases(ctx)
	if err != nil {
		return leaseRecord{}, err
	}
	var found *leaseRecord
	for i := range leases {
		l := leases[i]
		if l.ID.Owner == ref.ID.Owner && l.ID.DSeq == strconv.FormatUint(ref.ID.DSeq, 10) && l.ID.GSeq == ref.ID.GSeq && l.ID.OSeq == ref.ID.OSeq && l.ID.Provider == ref.ID.Provider {
			found = &leases[i]
		}
	}
	if found == nil || found.State == "closed" {
		return leaseRecord{}, provider.ErrInstanceNotFound
	}
	return *found, nil
}

func (p *Provider) listLeases(ctx context.Context) ([]leaseRecord, error) {
	var page struct {
		Leases     []leaseRecord `json:"leases"`
		Pagination struct {
			NextKey string `json:"next_key"`
		} `json:"pagination"`
	}
	if err := p.api().Get(ctx, "/akash/market/v1beta5/leases/list?pagination.limit=100", &page); err != nil {
		return nil, err
	}
	return page.Leases, nil
}

// List names every lease in the account. A lease carries no mark of ours, so
// nothing may be attributed from this: a rental is found by the intent that
// made it, through RecoverIntent.
func (p *Provider) List(ctx context.Context) ([]provider.Instance, error) {
	if err := p.requireChain(ctx); err != nil {
		return nil, err
	}
	owner, err := p.owner(ctx)
	if err != nil {
		return nil, err
	}
	leases, err := p.listLeases(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]provider.Instance, 0, len(leases))
	for _, l := range leases {
		if l.ID.Owner != owner || l.State == "closed" {
			continue
		}
		ref := reference{ChainID: p.chain(), IntentID: "unattributed", ID: leaseID{Owner: l.ID.Owner, DSeq: parseUint(l.ID.DSeq), GSeq: l.ID.GSeq, OSeq: l.ID.OSeq, Provider: l.ID.Provider}}
		out = append(out, p.instanceFor(ref, l))
	}
	return out, nil
}

// Destroy closes the lease. Akash has no smaller permission than the account's,
// and closing loses everything on the lease.
func (p *Provider) Destroy(ctx context.Context, id string) error {
	ref, err := parseTarget(id)
	if err != nil {
		return err
	}
	if err := p.requireChain(ctx); err != nil {
		return err
	}
	body := struct {
		ID struct {
			Owner    string `json:"owner"`
			DSeq     string `json:"dseq"`
			GSeq     uint32 `json:"gseq"`
			OSeq     uint32 `json:"oseq"`
			Provider string `json:"provider"`
		} `json:"id"`
	}{}
	body.ID.Owner, body.ID.DSeq = ref.ID.Owner, strconv.FormatUint(ref.ID.DSeq, 10)
	body.ID.GSeq, body.ID.OSeq, body.ID.Provider = ref.ID.GSeq, ref.ID.OSeq, ref.ID.Provider
	api := p.api()
	api.Repeatable = true
	return api.Do(ctx, http.MethodPost, "/akash/market/v1beta5/leases/close", nil, body, nil)
}

// RecoverIntent finds this intent's lease by the deployment sequence chosen
// from the intent alone, so a create whose reply was lost is not made twice.
func (p *Provider) RecoverIntent(ctx context.Context, request provider.IntentRecoveryRequest) (provider.Instance, bool, error) {
	if request.Provider != "akash" || strings.TrimSpace(request.IntentID) == "" {
		return provider.Instance{}, false, errors.New("Akash recovery needs the exact persisted intent")
	}
	if err := p.requireChain(ctx); err != nil {
		return provider.Instance{}, false, err
	}
	owner, err := p.owner(ctx)
	if err != nil {
		return provider.Instance{}, false, err
	}
	ref := reference{ChainID: p.chain(), IntentID: request.IntentID, ID: leaseID{Owner: owner, DSeq: dseqFor(request.IntentID)}}
	instance, found, err := p.readBack(ctx, ref)
	return instance, found, err
}

// --- resources ------------------------------------------------------------

// ResourcesOf names what this rental owns: the lease itself. A lease has no
// disk or address of its own to attach, so there is nothing else.
func (p *Provider) ResourcesOf(ctx context.Context, serverID string) ([]provider.Resource, error) {
	if _, err := parseTarget(serverID); err != nil {
		return nil, err
	}
	if _, err := p.Describe(ctx, serverID); err != nil {
		return nil, err
	}
	return []provider.Resource{{Kind: provider.ResourceServer, ID: serverID}}, nil
}

// EndResource closes the lease. It accepts only a complete lease reference.
func (p *Provider) EndResource(ctx context.Context, r provider.Resource) error {
	if r.Kind != provider.ResourceServer {
		return fmt.Errorf("%w: an Akash rental owns no %s", provider.ErrNotOurs, r.Kind)
	}
	if err := p.Destroy(ctx, r.ID); err != nil {
		return provider.Ended(err)
	}
	return nil
}

// ConfirmGone is the provider's own "no such lease".
func (p *Provider) ConfirmGone(ctx context.Context, r provider.Resource) error {
	_, err := p.Describe(ctx, r.ID)
	return provider.GoneFrom(r, err)
}

// Leftovers is empty: a closed lease leaves no disk and no address behind.
func (p *Provider) Leftovers(context.Context) ([]provider.Leftover, error) { return nil, nil }

// Attached is empty: nothing can be attached to a lease.
func (p *Provider) Attached(context.Context, string) ([]provider.Leftover, error) { return nil, nil }

// --- key powers -----------------------------------------------------------

// ProbeKey reads what the key can do, without changing anything. Akash keys
// carry a role, so a look-only key is possible; there is no delete-only key.
func (p *Provider) ProbeKey(ctx context.Context) (provider.KeyPowers, error) {
	owner, err := p.owner(ctx)
	if err != nil {
		return provider.KeyPowers{}, err
	}
	powers := provider.KeyPowers{Account: owner, SmallKeys: true}
	look, create, remove := true, true, true
	if _, err := p.listLeases(ctx); err != nil {
		if errors.Is(err, provider.ErrKeyRefused) {
			look = false
		} else {
			return provider.KeyPowers{}, err
		}
	}
	powers.Look, powers.Create, powers.Delete = &look, &create, &remove
	return powers, nil
}

// owner is the account address this key signs for. Akash names it, so a
// "not found" for one account is never read as "all gone" for another.
func (p *Provider) owner(ctx context.Context) (string, error) {
	var account struct {
		Account struct {
			Address string `json:"address"`
		} `json:"account"`
	}
	if err := p.api().Get(ctx, "/cosmos/auth/v1beta1/accounts/me", &account); err != nil {
		return "", err
	}
	if strings.TrimSpace(account.Account.Address) == "" {
		return "", errors.New("Akash did not name the account address")
	}
	return account.Account.Address, nil
}

func (*Provider) ServerPage(serverID string) string {
	ref, err := parseTarget(serverID)
	if err != nil {
		return "https://console.akash.network/"
	}
	return "https://console.akash.network/deployments/" + strconv.FormatUint(ref.ID.DSeq, 10)
}

// --- instance -------------------------------------------------------------

func (p *Provider) instanceFor(ref reference, lease leaseRecord) provider.Instance {
	created := p.now()
	if lease.CreatedAt != "" {
		if at, err := time.Parse(time.RFC3339, lease.CreatedAt); err == nil {
			created = at.UTC()
		}
	}
	return provider.Instance{
		ID:      targetReference(ref),
		Name:    "akash-" + strconv.FormatUint(ref.ID.DSeq, 10),
		Region:  "", // the lease's place is read from the offer, not the lease
		Size:    "",
		Address: "", SSHPort: 0,
		CreatedAt: created,
		Tags: map[string]string{
			provider.MarkIntent: ref.IntentID,
			"akash-owner":       ref.ID.Owner,
			"akash-dseq":        strconv.FormatUint(ref.ID.DSeq, 10),
			"akash-provider":    ref.ID.Provider,
		},
	}
}

func parseUint(text string) uint64 {
	n, _ := strconv.ParseUint(strings.TrimSpace(text), 10, 64)
	return n
}
