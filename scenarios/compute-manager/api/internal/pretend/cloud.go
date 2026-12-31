// Package pretend stands in for real providers. Each server speaks one
// provider's published wire format over real HTTP and keeps state, so the real
// adapters, the rental engine and the watcher can run against it and nothing
// is ever rented.
//
// Every behaviour names the page it comes from. Sizes and prices are examples,
// except where a page is named. What only a live account can show is not here.
package pretend

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"

	"compute-manager/internal/provider/rentable"
)

// Key is what one API key may do.
type Key struct {
	Look, Create, Delete bool
	Account              string
}

// The keys every pretend provider starts with. A key added later needs the same
// beginning, or no adapter sends it.
const (
	FullKey  = rentable.PretendKey + "full"
	LookKey  = rentable.PretendKey + "look"
	WatchKey = rentable.PretendKey + "watch"
)

type Machine struct {
	ID, Name, Size, Region, Image string
	Labels                        map[string]string
	Tags                          []string
	Env                           map[string]string
	UserData                      string
	Created                       time.Time
	// Set when a delete is accepted. The machine is gone from GoneAt.
	GoneAt time.Time
	// Shadeform's own end, by date or by spend in cents.
	EndAt      time.Time
	SpendCents int64
}

type Disk struct {
	ID, Name, Region, On string
	GB                   int64
	Created, GoneAt      time.Time
}

type Address struct {
	ID, IP, Region, On string
	Floating           bool
	AutoDelete         bool
	Created, GoneAt    time.Time
}

type Image struct {
	ID, Name, From, Region string
	GB                     float64
	Created, Ready, GoneAt time.Time
	Action                 string
}

// SSHKey is one public key registered on a provider account. A provider that
// injects the key at create needs it here, so a rental is reachable from boot.
type SSHKey struct {
	ID          int
	Name        string
	PublicKey   string
	Fingerprint string
}

// Size is one thing for rent. Prices are decimal text in the provider's
// currency, so a test can read them as a person would.
type Size struct {
	Name            string
	Cores           int
	MemoryGB        float64
	DiskGB          int64
	GPU             string
	GPUs            int
	GPUMemoryGB     int64
	Hourly, Monthly string
	Regions         []string
}

// Fault changes how matching requests are answered. Method and Path narrow it;
// Path matches any part of the request path.
type Fault struct {
	Method, Path string
	// Times it applies. Zero means every time, until faults are cleared.
	Times int
	// Status answers with this code instead of doing the work.
	Status int
	// LoseReply does the work, then drops the connection.
	LoseReply bool
}

type Request struct{ Method, Path string }

// Cloud is one pretend provider.
type Cloud struct {
	Provider string

	mu       sync.Mutex
	clock    func() time.Time
	offset   time.Duration
	next     int
	keys     map[string]Key
	machines map[string]*Machine
	disks    map[string]*Disk
	ips      map[string]*Address
	images   map[string]*Image
	sizes    []Size
	soldOut  map[string]bool
	sshKeys  []SSHKey
	faults   []*Fault
	requests []Request
	// How long a delete and a snapshot take.
	deleteTakes, imageTakes time.Duration
	addressStays            bool
	wire                    wire

	// Akash's own state: which deployments exist, when a lease's service comes
	// up, and the address this server is reached at.
	akashDeployments map[string]bool
	akashReady       time.Duration
	akashSoldOut     bool
	publicURL        string
}

// wire is one provider's own format.
type wire struct {
	key    func(*http.Request) string
	fail   func(status int, code, message string) (contentType string, body []byte)
	routes func(*Cloud, *http.ServeMux)
	id     func(n int) string
	// How a disk is numbered, where that differs from everything else.
	disk func(n int) string
	// What it charges, and in what.
	currency string
	cost     costs
}

var wires = map[string]struct {
	wire  wire
	sizes []Size
}{
	"hetzner":      {hetznerWire, hetznerSizes},
	"digitalocean": {digitalOceanWire, digitalOceanSizes},
	"linode":       {linodeWire, linodeSizes},
	"vultr":        {vultrWire, vultrSizes},
	"runpod":       {runPodWire, runPodSizes},
	"shadeform":    {shadeformWire, shadeformSizes},
	"akash":        {akashWire, akashSizes},
}

// Providers lists the pretend providers by name.
func Providers() []string { return slices.Sorted(maps.Keys(wires)) }

// New makes one pretend provider. A nil clock means the real one.
func New(provider string, clock func() time.Time) (*Cloud, error) {
	spec, ok := wires[provider]
	if !ok {
		return nil, fmt.Errorf("no pretend provider called %q", provider)
	}
	if clock == nil {
		clock = time.Now
	}
	account := "account-1"
	return &Cloud{
		Provider: provider, clock: clock, next: 1000, wire: spec.wire, sizes: slices.Clone(spec.sizes),
		keys: map[string]Key{
			FullKey:  {Look: true, Create: true, Delete: true, Account: account},
			LookKey:  {Look: true, Account: account},
			WatchKey: {Look: true, Delete: true, Account: account},
		},
		machines: map[string]*Machine{}, disks: map[string]*Disk{}, ips: map[string]*Address{}, images: map[string]*Image{}, soldOut: map[string]bool{},
		imageTakes:       time.Minute,
		akashDeployments: map[string]bool{},
	}, nil
}

func (c *Cloud) now() time.Time { return c.clock().Add(c.offset).UTC().Truncate(time.Second) }

// Now is the pretend provider's own time.
func (c *Cloud) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now()
}

// Advance moves this provider's clock on.
func (c *Cloud) Advance(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset += by
}

func (c *Cloud) AddFault(f Fault) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.faults = append(c.faults, &f)
}

func (c *Cloud) ClearFaults() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.faults = nil
}

// SetKey adds or changes a key. A zero Key is refused.
func (c *Cloud) SetKey(value string, key Key) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keys[value] = key
}

func (c *Cloud) SellOut(size, region string, soldOut bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.soldOut[size+"@"+region] = soldOut
}

func (c *Cloud) DeletesTake(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deleteTakes = d
}

// KeepAddresses makes the address that comes with a new Hetzner server stay
// behind when the server goes. Hetzner's reference does not say how it is set.
func (c *Cloud) KeepAddresses() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.addressStays = true
}

// SetPrice changes what a size costs from now on.
func (c *Cloud) SetPrice(size, hourly, monthly string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.sizes {
		if c.sizes[i].Name == size {
			c.sizes[i].Hourly, c.sizes[i].Monthly = hourly, monthly
		}
	}
}

// PlantKey registers a public key on the account, as if it were entered on the
// provider's own site before anything was rented.
func (c *Cloud) PlantKey(name, publicKey string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	k := SSHKey{ID: c.next, Name: name, PublicKey: publicKey, Fingerprint: fmt.Sprintf("pretend:%d", c.next)}
	c.sshKeys = append(c.sshKeys, k)
	return k.ID
}

// Keys are the public keys registered on the account.
func (c *Cloud) Keys() []SSHKey {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sshKeys)
}

// Plant puts something at the provider that nobody rented through this app.
func (c *Cloud) Plant(m Machine) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.add(m).ID
}

// PlantDisk adds a volume someone made themselves. On attaches it to a machine.
func (c *Cloud) PlantDisk(d Disk) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	d.ID = c.newID()
	if c.wire.disk != nil {
		d.ID = c.wire.disk(c.next)
	}
	if d.Created.IsZero() {
		d.Created = c.now()
	}
	c.disks[d.ID] = &d
	return d.ID
}

// PlantAddress adds an address someone made themselves.
func (c *Cloud) PlantAddress(a Address) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.addAddress(a).ID
}

func (c *Cloud) PlantImage(i Image) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	i.ID = c.newID()
	if i.Created.IsZero() {
		i.Created = c.now()
	}
	i.Ready = i.Created
	c.images[i.ID] = &i
	return i.ID
}

// Machines, Disks, Addresses and Images are what exists now, by ID.
func (c *Cloud) Machines() []Machine {
	c.mu.Lock()
	defer c.mu.Unlock()
	return present(c, c.machines, func(m *Machine) time.Time { return m.GoneAt })
}
func (c *Cloud) Disks() []Disk {
	c.mu.Lock()
	defer c.mu.Unlock()
	return present(c, c.disks, func(d *Disk) time.Time { return d.GoneAt })
}
func (c *Cloud) Addresses() []Address {
	c.mu.Lock()
	defer c.mu.Unlock()
	return present(c, c.ips, func(a *Address) time.Time { return a.GoneAt })
}
func (c *Cloud) Images() []Image {
	c.mu.Lock()
	defer c.mu.Unlock()
	return present(c, c.images, func(i *Image) time.Time { return i.GoneAt })
}

// Writes are the requests that asked for a change, in order.
func (c *Cloud) Writes() []Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(c.requests), func(r Request) bool { return r.Method == http.MethodGet })
}

func present[T any](c *Cloud, all map[string]*T, gone func(*T) time.Time) []T {
	c.settle()
	out := []T{}
	for _, id := range slices.Sorted(maps.Keys(all)) {
		if at := gone(all[id]); at.IsZero() || c.now().Before(at) {
			out = append(out, *all[id])
		}
	}
	return out
}

// find returns one thing that exists now.
func find[T any](c *Cloud, all map[string]*T, id string, gone func(*T) time.Time) *T {
	item := all[id]
	if item == nil {
		return nil
	}
	if at := gone(item); !at.IsZero() && !c.now().Before(at) {
		return nil
	}
	return item
}
func (c *Cloud) machine(id string) *Machine {
	return find(c, c.machines, id, func(m *Machine) time.Time { return m.GoneAt })
}
func (c *Cloud) disk(id string) *Disk {
	return find(c, c.disks, id, func(d *Disk) time.Time { return d.GoneAt })
}
func (c *Cloud) address(id string) *Address {
	return find(c, c.ips, id, func(a *Address) time.Time { return a.GoneAt })
}
func (c *Cloud) image(id string) *Image {
	return find(c, c.images, id, func(i *Image) time.Time { return i.GoneAt })
}

func (c *Cloud) newID() string {
	c.next++
	return c.wire.id(c.next)
}

func (c *Cloud) add(m Machine) *Machine {
	m.ID = c.newID()
	if m.Created.IsZero() {
		m.Created = c.now()
	}
	c.machines[m.ID] = &m
	return &m
}

func (c *Cloud) addAddress(a Address) *Address {
	a.ID = c.newID()
	if a.IP == "" {
		// https://www.rfc-editor.org/rfc/rfc5737: addresses for examples only.
		a.IP = fmt.Sprintf("203.0.113.%d", c.next%250+1)
	}
	if a.Created.IsZero() {
		a.Created = c.now()
	}
	c.ips[a.ID] = &a
	return &a
}

func (c *Cloud) end(m *Machine) {
	if m.GoneAt.IsZero() {
		m.GoneAt = c.now().Add(c.deleteTakes)
	}
}

// settle carries out what follows from time passing: a machine that is gone
// lets go of its disks and addresses, and one with an end of its own ends.
func (c *Cloud) settle() {
	now := c.now()
	for _, m := range c.machines {
		if m.GoneAt.IsZero() {
			if at := c.ownEnd(m); !at.IsZero() && !now.Before(at) {
				m.GoneAt = at
			}
		}
		if m.GoneAt.IsZero() || now.Before(m.GoneAt) {
			continue
		}
		for _, d := range c.disks {
			if d.On == m.ID {
				d.On = ""
			}
		}
		for _, a := range c.ips {
			if a.On == m.ID {
				a.On = ""
				if a.AutoDelete {
					a.GoneAt = m.GoneAt
				}
			}
		}
	}
}

func (c *Cloud) ownEnd(m *Machine) time.Time {
	at := m.EndAt
	if m.SpendCents > 0 {
		if size := c.size(m.Size); size != nil {
			hours := float64(m.SpendCents) / 100 / number(size.Hourly)
			if spent := m.Created.Add(time.Duration(hours * float64(time.Hour))); at.IsZero() || spent.Before(at) {
				at = spent
			}
		}
	}
	return at
}

func (c *Cloud) size(name string) *Size {
	for i := range c.sizes {
		if c.sizes[i].Name == name {
			return &c.sizes[i]
		}
	}
	return nil
}

func (c *Cloud) inStock(size, region string) bool { return !c.soldOut[size+"@"+region] }

// need says which power a request takes.
type need int

const (
	look need = iota
	create
	remove
	nothing
)

type handler func(w *reply, r *http.Request)

// reply collects an answer, so it can be thrown away after the work is done.
type reply struct {
	cloud  *Cloud
	status int
	kind   string
	body   []byte
	header http.Header
}

func (w *reply) json(status int, value any) {
	w.status, w.kind = status, "application/json"
	if value != nil {
		w.body, _ = json.Marshal(value)
	}
}

func (w *reply) fail(status int, code, message string) {
	w.status = status
	w.kind, w.body = w.cloud.wire.fail(status, code, message)
}

func (c *Cloud) handle(mux *http.ServeMux, pattern string, needs need, do handler) {
	mux.HandleFunc(pattern, func(raw http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		w := &reply{cloud: c}
		c.requests = append(c.requests, Request{r.Method, r.URL.Path})
		fault := c.fault(r)
		key, known := c.keys[c.wire.key(r)]
		allowed := map[need]bool{look: key.Look, create: key.Create, remove: key.Delete, nothing: true}[needs]
		switch {
		case fault != nil && fault.Status != 0:
			w.fail(fault.Status, "pretend_fault", "a pretend failure")
		case needs != nothing && (!known || key == Key{}):
			w.fail(http.StatusUnauthorized, "unauthorized", "unable to authenticate")
		case !allowed:
			w.fail(http.StatusForbidden, "forbidden", "insufficient permissions")
		default:
			c.settle()
			do(w, r)
		}
		// A provider dates its replies by its own clock, which a rehearsal may
		// have moved.
		raw.Header().Set("Date", c.now().UTC().Format(http.TimeFormat))
		c.mu.Unlock()
		if fault != nil && fault.LoseReply {
			// Aborting closes the connection with nothing sent.
			panic(http.ErrAbortHandler)
		}
		for name, values := range w.header {
			raw.Header()[name] = values
		}
		if w.kind != "" {
			raw.Header().Set("Content-Type", w.kind)
		}
		raw.WriteHeader(w.status)
		_, _ = raw.Write(w.body)
	})
}

func (c *Cloud) fault(r *http.Request) *Fault {
	for i, f := range c.faults {
		if (f.Method != "" && f.Method != r.Method) || !strings.Contains(r.URL.Path, f.Path) {
			continue
		}
		if f.Times > 0 {
			if f.Times--; f.Times == 0 {
				c.faults = slices.Delete(c.faults, i, i+1)
			}
		}
		return f
	}
	return nil
}

// Handler serves the provider's API at the same paths as the real one.
func (c *Cloud) Handler() http.Handler {
	mux := http.NewServeMux()
	c.wire.routes(c, mux)
	return mux
}

// Serve starts a provider for a test and gives the base URL its adapter takes.
func Serve(provider string, clock func() time.Time) (*Cloud, string, func()) {
	cloud, err := New(provider, clock)
	if err != nil {
		panic(err)
	}
	server := httptest.NewServer(cloud.Handler())
	cloud.publicURL = server.URL
	return cloud, server.URL + BasePath(provider), server.Close
}

// BasePath is the part of the real base URL after the host.
func BasePath(provider string) string {
	return map[string]string{"hetzner": "/v1", "digitalocean": "/v2", "linode": "/v4", "vultr": "/v2", "shadeform": "/v1", "akash": ""}[provider]
}

func decode(r *http.Request, out any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// keyBlob is the key material of an authorized-key line, without its type,
// options or comment: two keys are the same exactly when it matches.
func keyBlob(line string) string {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 {
		return ""
	}
	return fields[1]
}

func number(text string) float64 {
	var value float64
	_, _ = fmt.Sscanf(text, "%g", &value)
	return value
}

// page cuts one page out of a list, numbered from 1.
func page[T any](r *http.Request, items []T, normal, most int) (rows []T, at, last int) {
	size, at := normal, 1
	_, _ = fmt.Sscanf(r.URL.Query().Get("per_page"), "%d", &size)
	_, _ = fmt.Sscanf(r.URL.Query().Get("page"), "%d", &at)
	size, at = min(max(size, 1), most), max(at, 1)
	last = max((len(items)+size-1)/size, 1)
	from := min((at-1)*size, len(items))
	return items[from:min(from+size, len(items))], at, last
}
