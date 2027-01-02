//go:build rehearsal && linux

package rehearsal

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access/access_v1connect"
	configv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config"
	routesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
	routesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes/routes_v1connect"
)

const (
	// publicResolver is where Tunnel Manager looks names up as a stranger.
	publicResolver = "1.1.1.1"
	// edgeAddress is where every published name leads. A stranger's request
	// goes there and nowhere on this computer.
	edgeAddress = "198.51.100.7"
	ourSignIn   = "pretend.cloudflareaccess.com"
)

// frontDoor stands in for the other half of Cloudflare: Access with its
// applications, the tunnel's rules, and the edge where strangers arrive.
type frontDoor struct {
	mu      sync.Mutex
	apps    []map[string]any
	ingress []map[string]any
	named   map[string]bool
	made    int
	// refuses makes every change to an application fail.
	refuses bool
}

func rule(id, address, decision string, who map[string]any) map[string]any {
	return map[string]any{"id": id, "name": id, "type": "self_hosted", "domain": address, "aud": "aud-" + id,
		"policies": []any{map[string]any{"id": "p-" + id, "name": decision, "decision": decision, "precedence": 1, "include": []any{who}}}}
}

func forThePerson() map[string]any {
	return map[string]any{"email": map[string]any{"email": "person@example.test"}}
}

// forAGroup is a group the key may not read, as in a real account.
func forAGroup() map[string]any { return map[string]any{"group": map[string]any{"id": "family"}} }

func forEveryone() map[string]any { return map[string]any{"everyone": map[string]any{}} }

// startFrontDoor opens the edge and the public resolver. The rest answers
// through the stand-in that has the DNS records.
func startFrontDoor(t *town, n *names, apps ...map[string]any) *frontDoor {
	t.Helper()
	d := &frontDoor{apps: apps, named: map[string]bool{}}
	n.mu.Lock()
	n.also = d.api
	n.mu.Unlock()
	n.open(t, publicResolver, http.HandlerFunc(d.resolve), "https")
	n.open(t, edgeAddress, http.HandlerFunc(d.arrive), "https")
	return d
}

func (d *frontDoor) set(apps ...map[string]any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.apps = apps
}

func (d *frontDoor) refuse(yes bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.refuses = yes
}

func (d *frontDoor) has() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for _, app := range d.apps {
		out = append(out, app["name"].(string))
	}
	return out
}

// serves is what the tunnel passes on for a name; "" when it has no rule.
func (d *frontDoor) serves(host string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, r := range d.ingress {
		if r["hostname"] == host {
			return r["service"].(string)
		}
	}
	return ""
}

// api answers what the stand-in for DNS doesn't. handled is false for what
// neither knows.
func (d *frontDoor) api(r *http.Request) (handled bool, status int, result any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/client/v4")
	id := strings.TrimPrefix(path, "/accounts/pretend-account/access/apps/")
	at := slices.IndexFunc(d.apps, func(app map[string]any) bool { return app["id"] == id })
	var sent map[string]any
	if r.Body != nil && r.Method != http.MethodGet {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&sent)
	}
	switch {
	case strings.HasSuffix(path, "/configurations"):
		if r.Method == http.MethodPut {
			d.ingress = nil
			for _, one := range sent["config"].(map[string]any)["ingress"].([]any) {
				d.ingress = append(d.ingress, one.(map[string]any))
			}
		}
		return true, http.StatusOK, map[string]any{"config": map[string]any{"ingress": d.ingress}}
	case path == "/zones/pretend-zone/dns_records" && r.Method == http.MethodPost && sent["type"] == "CNAME":
		d.named[sent["name"].(string)] = true
		sent["id"] = "record-" + sent["name"].(string)
		return true, http.StatusOK, sent
	case path == "/accounts/pretend-account/access/organizations":
		return true, http.StatusOK, map[string]any{"auth_domain": ourSignIn}
	case path == "/accounts/pretend-account/access/groups":
		return true, http.StatusForbidden, nil
	case path == "/accounts/pretend-account/access/apps" && r.Method == http.MethodGet:
		if page := r.URL.Query().Get("page"); page != "" && page != "1" {
			return true, http.StatusOK, []any{}
		}
		return true, http.StatusOK, append([]map[string]any{}, d.apps...)
	case strings.HasPrefix(path, "/accounts/pretend-account/access/apps") && r.Method != http.MethodGet && d.refuses:
		return true, http.StatusForbidden, nil
	case path == "/accounts/pretend-account/access/apps" && r.Method == http.MethodPost:
		d.made++
		sent["id"], sent["aud"] = fmt.Sprintf("made-%d", d.made), fmt.Sprintf("aud-made-%d", d.made)
		d.apps = append(d.apps, sent)
		return true, http.StatusOK, sent
	case id != path && at < 0:
		return true, http.StatusNotFound, nil
	case id != path && r.Method == http.MethodGet:
		return true, http.StatusOK, d.apps[at]
	case id != path && r.Method == http.MethodDelete:
		d.apps = slices.Delete(slices.Clone(d.apps), at, at+1)
		return true, http.StatusOK, map[string]any{"id": id}
	}
	return false, 0, nil
}

// resolve answers like a public resolver over HTTPS.
func (d *frontDoor) resolve(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	answer := []any{}
	if d.named[r.URL.Query().Get("name")] && r.URL.Query().Get("type") == "A" {
		answer = append(answer, map[string]any{"type": 1, "data": edgeAddress})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"Status": 0, "Answer": answer})
}

// arrive is the edge: the application for the exact name decides, else the
// wildcard, and whoever gets past it is brought to what the tunnel serves.
func (d *frontDoor) arrive(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cf-Ray", "pretend-ray")
	if r.URL.Path == "/cdn-cgi/trace" {
		_, _ = io.WriteString(w, "warp=off\ngateway=off\n")
		return
	}
	_, parent, _ := strings.Cut(r.Host, ".")
	past := true
	d.mu.Lock()
	for _, address := range []string{r.Host, "*." + parent} {
		if at := slices.IndexFunc(d.apps, func(app map[string]any) bool { return app["domain"] == address }); at >= 0 {
			words, _ := json.Marshal(d.apps[at]["policies"])
			past = strings.Contains(string(words), `"bypass"`)
			break
		}
	}
	d.mu.Unlock()
	if !past {
		http.Redirect(w, r, "https://"+ourSignIn+"/cdn-cgi/access/login/"+r.Host, http.StatusFound)
		return
	}
	to := d.serves(r.Host)
	if to == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	got, err := http.Get(to + r.URL.Path)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer got.Body.Close()
	w.Header().Set("Content-Type", got.Header.Get("Content-Type"))
	w.Header().Set("Cf-Cache-Status", "DYNAMIC")
	w.WriteHeader(got.StatusCode)
	_, _ = io.Copy(w, got.Body)
}

// An application left over from a demo lets everyone into one published
// address. Tunnel Manager finds it by itself, closes it, and says what it did;
// and a new address with the same fault is not published at all.
func TestAnAddressOpenToStrangersIsClosed(real *testing.T) {
	t := buildTown(real, false)
	n, tunnels := t.startNames("example.test")
	all := rule("all", "*.example.test", "allow", forAGroup())
	d := startFrontDoor(t, n, all)
	base := n.base
	access := accessconnect.NewAccessServiceClient(http.DefaultClient, base, t.signedIn())
	routes := routesconnect.NewRoutesServiceClient(http.DefaultClient, base, t.signedIn())

	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "everything the shop knows") }))
	real.Cleanup(shop.Close)
	stranger := func(host string) string {
		t.Helper()
		client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: n.trusted, ServerName: host}, Dial: func(network, _ string) (net.Conn, error) { return net.Dial(network, edgeAddress+":443") }}}
		got := must[*http.Response](t)(client.Get("https://" + host + "/"))
		defer got.Body.Close()
		words := must[[]byte](t)(io.ReadAll(got.Body))
		return got.Header.Get("Location") + string(words)
	}
	publish := func(name string) map[string]string {
		t.Helper()
		must[*connect.Response[routesv1.CreateRouteResponse]](t)(routes.CreateRoute(t.Context(), connect.NewRequest(&routesv1.CreateRouteRequest{
			Subdomain: name, Domain: "example.test", Source: routesv1.RouteSource_ROUTE_SOURCE_EXTERNAL, ServiceTarget: shop.URL})))
		said := must[*connect.Response[configv1.SyncResponse]](t)(tunnels.Sync(t.Context(), connect.NewRequest(&configv1.SyncRequest{})))
		return map[string]string{"message": said.Msg.Message, "added": strings.Join(said.Msg.Added, " ")}
	}
	// Tunnel Manager looks by itself every five minutes, and right after a
	// sync. Nothing in this story asks it to repair.
	sync := func() {
		t.Helper()
		must[*connect.Response[configv1.SyncResponse]](t)(tunnels.Sync(t.Context(), connect.NewRequest(&configv1.SyncRequest{})))
	}
	const first, second = "shop.example.test", "second.example.test"

	if said := publish("shop"); said["added"] != first {
		t.Fatalf("a name that asks for the sign-in was not published: %v", said)
	}
	if got := stranger(first); !strings.Contains(got, ourSignIn) {
		t.Fatalf("a stranger is not led to the sign-in: %q", got)
	}

	d.set(all, rule("demo", first, "bypass", forEveryone()))
	if got := stranger(first); !strings.Contains(got, "everything the shop knows") {
		t.Fatalf("the planted fault does not open the address: %q", got)
	}
	audit := must[*connect.Response[accessv1.AuditAccessResponse]](t)(access.AuditAccess(t.Context(), connect.NewRequest(&accessv1.AuditAccessRequest{}))).Msg
	if audit.OpenCount != 1 || !audit.Findings[0].Proven || audit.Findings[0].Setup.Application.Name != "demo" {
		t.Fatalf("the audit does not name the fault: %v", audit)
	}
	sync()
	time.Sleep(20 * time.Second)
	if got := stranger(first); !strings.Contains(got, "everything the shop knows") {
		t.Fatalf("something was changed after a single look: %q", got)
	}
	t.until("the address asks for the sign-in again", 2*time.Minute, func() bool { return strings.Contains(stranger(first), ourSignIn) })
	if left := d.has(); !slices.Equal(left, []string{"all"}) {
		t.Errorf("the applications are now %q", left)
	}
	if d.serves(first) == "" {
		t.Error("the address was taken off although its setup could be repaired")
	}
	history := must[*connect.Response[accessv1.GetAccessHistoryResponse]](t)(access.GetAccessHistory(t.Context(), connect.NewRequest(&accessv1.GetAccessHistoryRequest{}))).Msg
	for _, saved := range history.Saved {
		if saved.Application.Name != "demo" {
			continue
		}
		if _, err := access.RestoreAccess(t.Context(), connect.NewRequest(&accessv1.RestoreAccessRequest{SavedId: saved.Id})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("putting back what opened the address: %v", err)
		}
	}

	d.set(all, rule("other", second, "bypass", forEveryone()))
	if said := publish("second"); said["added"] != "" || !strings.Contains(said["message"], second) || d.serves(second) != "" {
		t.Errorf("an open name was published: %v", said)
	}

	// Nothing can be repaired now, so the address goes off, and comes back
	// once the wildcard is there again.
	d.refuse(true)
	d.set()
	sync()
	t.until("the address is off", 2*time.Minute, func() bool { return d.serves(first) == "" })
	d.refuse(false)
	d.set(all)
	sync()
	t.until("the address is back", 2*time.Minute, func() bool { return d.serves(first) != "" })
	if got := stranger(first); !strings.Contains(got, ourSignIn) {
		t.Errorf("it came back without the sign-in: %q", got)
	}
}
