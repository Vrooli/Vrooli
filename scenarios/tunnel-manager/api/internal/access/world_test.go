package access

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
)

const (
	testTeam   = "https://ours.cloudflareaccess.com"
	testMadeUp = "/made-up"
)

type object = map[string]any

func everyone() []object { return []object{{"everyone": object{}}} }
func person() []object   { return []object{{"email": object{"email": "a@example.com"}}} }

func policy(decision string, include []object) object {
	return object{"id": decision, "name": decision + " rule", "decision": decision, "include": include}
}

func application(name, address string, policies ...object) object {
	return object{"id": "id-" + name, "name": name, "type": "self_hosted", "domain": address, "policies": append([]object{}, policies...)}
}

func wildcard() object {
	return application("all", "*.example.com", policy("allow", person()))
}

// account plays the part of the Cloudflare API that the check uses: it lists a
// page at a time, and what is removed or written is so afterwards.
type account struct {
	apps, groups []object
	serverLimit  int
	fail         map[string]int
	single       map[string]object
	asked        []string
	// refuses holds the status for a method that changes something.
	refuses map[string]int
	made    int
	lock    sync.Mutex
}

// changes lists the requests that change something.
func (a *account) changes() []string {
	a.lock.Lock()
	defer a.lock.Unlock()
	var out []string
	for _, asked := range a.asked {
		if !strings.HasPrefix(asked, "GET ") {
			out = append(out, strings.Replace(asked, "/accounts/acct/access/", "", 1))
		}
	}
	return out
}

func (a *account) names() []string {
	a.lock.Lock()
	defer a.lock.Unlock()
	out := []string{}
	for _, app := range a.apps {
		out = append(out, app["name"].(string))
	}
	return out
}

func (a *account) set(apps ...object) {
	a.lock.Lock()
	defer a.lock.Unlock()
	a.apps = apps
}

func (a *account) index(id string) int {
	at := -1
	for i, app := range a.apps {
		if app["id"] == id {
			at = i
		}
	}
	return at
}

// change removes, replaces or adds an application.
func (a *account) change(r *http.Request, id string) *http.Response {
	if status := a.refuses[r.Method]; status != 0 {
		return reply(status, "")
	}
	at := a.index(id)
	if id != "" && at < 0 {
		return reply(404, "")
	}
	if r.Method == http.MethodDelete {
		a.apps = append(append([]object{}, a.apps[:at]...), a.apps[at+1:]...)
		return reply(202, encode(object{"success": true, "result": object{"id": id}}))
	}
	var written object
	if err := json.NewDecoder(r.Body).Decode(&written); err != nil || written["id"] != nil || written["aud"] != nil {
		return reply(400, "")
	}
	if at < 0 {
		a.made++
		written["id"] = fmt.Sprintf("made-%d", a.made)
		a.apps = append(a.apps, written)
	} else {
		written["id"] = id
		a.apps[at] = written
	}
	return reply(200, encode(object{"success": true, "result": written}))
}

// passes plays Access itself, by a simpler reading than the judge's: the
// application for the exact name decides, else the wildcard, else nobody asks.
func (a *account) passes(host string) bool {
	a.lock.Lock()
	defer a.lock.Unlock()
	_, parent, _ := strings.Cut(host, ".")
	for _, address := range []string{host, "*." + parent} {
		for _, app := range a.apps {
			if app["domain"] == address {
				return strings.Contains(encode(app["policies"]), `"bypass"`)
			}
		}
	}
	return true
}

func (a *account) Do(r *http.Request) (*http.Response, error) {
	a.lock.Lock()
	defer a.lock.Unlock()
	a.asked = append(a.asked, r.Method+" "+r.URL.Path)
	if r.Header.Get("Authorization") != "Bearer token" {
		return reply(http.StatusForbidden, ""), nil
	}
	what := strings.TrimPrefix(r.URL.Path, "/accounts/acct/access/")
	if status := a.fail[what]; status == -1 {
		return nil, errors.New("connection reset")
	} else if status != 0 {
		return reply(status, ""), nil
	}
	resource, id, _ := strings.Cut(what, "/")
	switch {
	case r.Method != http.MethodGet && resource == "apps":
		return a.change(r, id), nil
	case what == "apps":
		return a.page(r, a.apps), nil
	case what == "groups":
		return a.page(r, a.groups), nil
	case what == "organizations":
		return reply(200, encode(object{"success": true, "result": object{"auth_domain": "ours.cloudflareaccess.com"}})), nil
	case resource == "apps":
		return a.readApplication(id), nil
	}
	return reply(404, ""), nil
}

func (a *account) readApplication(id string) *http.Response {
	if one, ok := a.single[id]; ok {
		return reply(200, encode(object{"success": true, "result": one}))
	}
	for _, app := range a.apps {
		if app["policies"] != nil && app["id"] == id {
			return reply(200, encode(object{"success": true, "result": app}))
		}
	}
	return reply(404, "")
}

func (a *account) page(r *http.Request, all []object) *http.Response {
	size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	number, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if a.serverLimit > 0 {
		size = min(size, a.serverLimit)
	}
	from := min((number-1)*size, len(all))
	to := min(from+size, len(all))
	return reply(200, encode(object{"success": true, "result": append([]object{}, all[from:to]...), "result_info": object{"total_count": len(all)}}))
}

// edge plays Cloudflare as a visitor meets it, over real TLS. An entry is
// "host/path"; a missing one is led to our own sign-in.
type edge struct {
	answers map[string]*page
	trace   string
	noRay   bool
	// down makes the connection fail.
	down bool
	// live, when set, answers everything that has no fixed answer.
	live func(host, path string) *page

	server *httptest.Server
	lock   sync.Mutex
	asked  []*http.Request
	dialed []string
}

const strangerTrace = "fl=1\nwarp=off\ngateway=off\n"

func newEdge(t *testing.T) *edge {
	e := &edge{answers: map[string]*page{}, trace: strangerTrace}
	e.server = httptest.NewTLSServer(e)
	t.Cleanup(e.server.Close)
	return e
}

func (e *edge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.lock.Lock()
	e.asked = append(e.asked, r)
	e.lock.Unlock()
	if !e.noRay {
		w.Header().Set("Cf-Ray", "ray-1")
	}
	if r.URL.Path == "/cdn-cgi/trace" {
		_, _ = io.WriteString(w, e.trace)
		return
	}
	p := e.answers[r.Host+r.URL.Path]
	if p == nil && e.live != nil {
		p = e.live(r.Host, r.URL.Path)
	}
	if p == nil {
		p = to(testTeam + "/cdn-cgi/access/login/" + r.Host)
	}
	p.write(w)
}

func (e *edge) dial(ctx context.Context, network, address string) (net.Conn, error) {
	e.lock.Lock()
	e.dialed = append(e.dialed, address)
	e.lock.Unlock()
	if e.down {
		return nil, errors.New("network is unreachable")
	}
	var d net.Dialer
	return d.DialContext(ctx, network, e.server.Listener.Addr().String())
}

// page is one answer, of the edge or of the app.
type page struct {
	status         int
	location, body string
	// own marks an answer that Cloudflare makes itself, with the challenge
	// header or without.
	own, challenge bool
}

func cloudflares(status int, body string) *page { return &page{status: status, body: body, own: true} }

func shows(status int, body string) *page { return &page{status: status, body: body} }
func to(where string) *page               { return &page{status: 302, location: where} }

func (p *page) write(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if p.challenge {
		w.Header().Set("Cf-Mitigated", "challenge")
	}
	if p.location != "" {
		w.Header().Set("Location", p.location)
	} else if !p.own {
		w.Header().Set("Cf-Cache-Status", "DYNAMIC")
	}
	w.WriteHeader(p.status)
	_, _ = io.WriteString(w, p.body)
}

// resolver answers like a public one over HTTPS.
type resolver struct {
	address string
	down    bool
	asked   []string
	lock    sync.Mutex
}

func (d *resolver) Do(r *http.Request) (*http.Response, error) {
	d.lock.Lock()
	defer d.lock.Unlock()
	d.asked = append(d.asked, r.URL.Host)
	if d.down {
		return nil, errors.New("network is unreachable")
	}
	return reply(200, encode(object{"Answer": []object{
		{"type": 5, "data": "alias.example.net."}, {"type": 1, "data": d.address}}})), nil
}

// app is the scenario on this computer: a page that greets with the time, and
// its own error for everything else.
type app struct {
	down bool
	// always, when set, is its answer to everything.
	always *page
}

func (a *app) pageAt(path string) *page {
	if a.always != nil {
		return a.always
	}
	if path == "/" || path == "/health" {
		return shows(200, "<title>Shop</title> welcome to the shop, it is "+strconv.FormatInt(time.Now().UnixNano(), 10))
	}
	return shows(404, "the shop has no such page")
}

func (a *app) Do(r *http.Request) (*http.Response, error) {
	if a.down {
		return nil, errors.New("connection refused")
	}
	rec := httptest.NewRecorder()
	a.pageAt(r.URL.Path).write(rec)
	resp := rec.Result()
	resp.Request = r
	return resp, nil
}

func reply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func encode(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprint(err))
	}
	return string(b)
}

type world struct {
	cloudflare *account
	edge       *edge
	dns        *resolver
	app        *app
	addresses  []Address
	teamByHand string
	connected  bool

	clock  *schedule.Fake
	store  *Store
	tunnel *served
	// one is the service a test keeps for several rounds.
	one *service
}

// served is the tunnel: the names it serves, and whether it takes a change.
type served struct {
	lock   sync.Mutex
	on     map[string]bool
	calls  []string
	refuse error
}

func (s *served) Serve(_ context.Context, host string, on bool) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.calls = append(s.calls, fmt.Sprintf("%s %t", host, on))
	if s.refuse != nil {
		return s.refuse
	}
	s.on[host] = on
	return nil
}

func (s *served) serves(host string) bool {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.on[host]
}

const shop = "shop.example.com"

func newWorld(t *testing.T, apps ...object) *world {
	return &world{
		cloudflare: &account{apps: apps, fail: map[string]int{}, single: map[string]object{}},
		edge:       newEdge(t),
		dns:        &resolver{address: "198.51.100.7"},
		app:        &app{},
		addresses:  []Address{{Host: shop, Scenario: "shop", Target: "http://localhost:4000", HealthPath: "/health", Published: true, InManifest: true}},
		connected:  true,
		clock:      schedule.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
		store:      newStore(t),
		tunnel:     &served{on: map[string]bool{}},
	}
}

func newStore(t *testing.T) *Store {
	db := databasetest.NewSQLite(t)
	db.SetMaxOpenConns(1) // as in the running program
	require.NoError(t, apidb.EnsureSchemas(context.Background(), db, apidb.SchemaProviderFunc(Schema)))
	return NewStore(db)
}

// liveWorld is one whose edge follows the account and the tunnel: whoever
// Access lets past gets the app when the tunnel serves the name.
func liveWorld(t *testing.T, apps ...object) *world {
	w := newWorld(t, apps...)
	w.addresses = nil
	w.publish(shop)
	w.edge.live = func(host, path string) *page {
		switch {
		case !w.cloudflare.passes(host):
			return nil
		case !w.tunnel.serves(host):
			return shows(404, "")
		case w.app.down:
			return shows(502, "Bad gateway: unable to reach the origin")
		}
		return w.app.pageAt(path)
	}
	return w
}

// publish adds names with a route that is on.
func (w *world) publish(hosts ...string) {
	for _, host := range hosts {
		w.addresses = append(w.addresses, Address{Host: host, Scenario: "shop", Target: "http://localhost:4000",
			HealthPath: "/health", Published: true, Enabled: true, InManifest: true})
		w.tunnel.on[host] = true
	}
}

// book lists the addresses with what the tunnel serves at the moment.
type book struct{ w *world }

func (b book) Addresses(context.Context) ([]Address, error) {
	b.w.tunnel.lock.Lock()
	defer b.w.tunnel.lock.Unlock()
	out := append([]Address{}, b.w.addresses...)
	for i := range out {
		if on, known := b.w.tunnel.on[out[i].Host]; known {
			out[i].OnTunnel = on
		}
	}
	return out, nil
}

func (w *world) round(t *testing.T, order Order) Round {
	t.Helper()
	r, err := w.service().Repair(context.Background(), order)
	require.NoError(t, err)
	return r
}

// twice makes a round, and another after the minute a second look needs.
func (w *world) twice(t *testing.T) Round {
	t.Helper()
	w.round(t, Order{})
	w.clock.Advance(secondLook)
	return w.round(t, Order{})
}

// told are the notices waiting for the person.
func (w *world) told(t *testing.T) []Notice {
	t.Helper()
	n, err := w.store.waitingNotices(context.Background())
	require.NoError(t, err)
	return n
}

func (w *world) closed(t *testing.T) []string {
	t.Helper()
	c, err := w.store.Closures(context.Background())
	require.NoError(t, err)
	out := []string{}
	for _, closure := range sorted(c) {
		out = append(out, closure.Host)
	}
	return out
}

func did(r Round) []string {
	out := []string{}
	for _, s := range r.Steps {
		out = append(out, strings.TrimSpace(fmt.Sprintf("%s %s %s", s.Action, s.Outcome, s.Host)))
	}
	return out
}

// letIn makes the edge pass the shop's own pages on at these paths.
func (w *world) letIn(paths ...string) *world {
	for _, path := range paths {
		w.edge.answers[shop+path] = w.app.pageAt(path)
	}
	return w
}

func (w *world) service() *service {
	if w.one == nil {
		w.one = w.newService()
	}
	return w.one
}

func (w *world) newService() *service {
	roots := x509.NewCertPool()
	roots.AddCert(w.edge.server.Certificate())
	return NewService(Deps{
		Addresses: book{w},
		Store:     w.store,
		Tunnel:    w.tunnel,
		Clock:     w.clock,
		Pause:     func(_ context.Context, d time.Duration) error { w.clock.Advance(d); return nil },
		Setup: NewCloudflare(CloudflareOptions{
			Doer: w.cloudflare, BaseURL: "https://api.invalid", TeamOrigin: w.teamByHand,
			Credentials: func(context.Context) (Credentials, error) {
				if !w.connected {
					return Credentials{}, nil
				}
				return Credentials{Token: "token", AccountID: "acct"}, nil
			},
		}),
		Stranger: NewStranger(StrangerOptions{ResolverDoer: w.dns, Dial: w.edge.dial, Roots: roots, OwnNetworks: func() []netip.Prefix {
			return []netip.Prefix{netip.MustParsePrefix("2001:db8:1::/64"), netip.MustParsePrefix("192.0.2.0/24")}
		}}),
		Local:      w.app,
		MadeUpPath: func() string { return testMadeUp },
	})
}

func (w *world) audit(t *testing.T) Report {
	t.Helper()
	report, err := w.service().Audit(context.Background())
	require.NoError(t, err)
	require.Len(t, report.Findings, len(w.addresses))
	return report
}

func (w *world) finding(t *testing.T) Finding {
	t.Helper()
	return w.audit(t).Findings[0]
}
