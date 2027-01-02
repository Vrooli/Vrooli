//go:build rehearsal && linux

package rehearsal

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	configv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
)

// cloudflareToken is the only key the stand-in takes. It opens nothing else.
const cloudflareToken = "a-pretend-cloudflare-token"

// proxy is where every website is whose record goes through Cloudflare's proxy.
const proxy = "127.0.0.54"

// automatic is how long an answer may be kept when a record leaves it open.
const automatic = 300 * time.Second

// names stands in for Cloudflare: the calls that change DNS records, at its own
// address, and the name server that answers from them.
type names struct {
	mu      sync.Mutex
	zone    string
	records []*record
	// changes is every change that was asked for here, with what was there.
	changes []change
	trouble trouble
	// stale is what name servers still answer after a late change.
	stale map[string]string
	// own is a certificate for every name in here, and trusted its authority.
	own     tls.Certificate
	trusted *x509.CertPool
	// strange is every request this stand-in does not know.
	strange []string
	// also answers what a story adds to this stand-in.
	also func(*http.Request) (handled bool, status int, result any)
	// base is where the real Tunnel Manager answers.
	base string
}

type record struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
	Proxied bool   `json:"proxied"`
}

// trouble is what goes wrong with the next changes.
type trouble int

const (
	// refuses answers that it cannot do it now.
	refuses trouble = iota + 1
	// forgets says yes to a change and keeps the old value.
	forgets
	// late keeps the change, and name servers go on with the old value until
	// they catch up.
	late
)

type change struct {
	name, from, to string
	proxied        bool
}

// startNames answers for one zone, and starts the real Tunnel Manager with the
// pretend token. Only that program trusts the certificate made here, and it
// trusts no other.
func (t *town) startNames(zone string) (*names, configconnect.ConfigServiceClient) {
	t.Helper()
	if err := onlyPretend(); err != nil {
		t.Fatalf("this could change real DNS records: %v", err)
	}
	at, err := net.LookupHost("api.cloudflare.com")
	if err != nil || !slices.Equal(at, []string{cloudflare}) {
		t.Fatalf("api.cloudflare.com is at %v here: %v", at, err)
	}
	n := &names{zone: zone, stale: map[string]string{}, trusted: x509.NewCertPool()}
	trusted, own := certificate(t, "api.cloudflare.com", "*."+zone, publicResolver)
	n.own = own
	n.trusted.AppendCertsFromPEM(trusted)
	n.open(t, cloudflare, n, "https")
	for _, scheme := range []string{"http", "https"} {
		n.open(t, proxy, n.passOn(scheme), scheme)
	}
	questions := must[net.PacketConn](t)(net.ListenPacket("udp", cloudflare+":53"))
	t.Cleanup(func() { questions.Close() })
	go n.serve(questions)

	store := must[*credentialauthority.Authority](t)(storeAt(t.home("home")))
	identity := must[credentialauthority.Identity](t)(credentialauthority.ParseIdentity("vrooli/tunnel-manager"))
	for field, value := range map[string]string{"api-token": cloudflareToken, "account-id": "pretend-account", "tunnel-id": uuid.NewString(), "connector-token": "pretend-connector"} {
		check(t, store.Put(identity, "cloudflare-"+field, value))
	}
	bundle := filepath.Join(t.home("home"), "pretend-authority.pem")
	check(t, os.WriteFile(bundle, trusted, 0o600))
	port := freePort(t)
	n.base = fmt.Sprintf("http://127.0.0.1:%d", port)
	env := append(append(t.common("home", port), t.packaged()...), "SSL_CERT_FILE="+bundle, "SSL_CERT_DIR=/nowhere",
		"TUNNEL_MANAGER_EXPOSURE_SCHEDULER_DISABLED=true", "TUNNEL_MANAGER_PROBE_SCHEDULER_DISABLED=true", "TUNNEL_MANAGER_RECOVERY_SCHEDULER_DISABLED=true")
	p := t.start("Tunnel Manager", filepath.Join(t.home("home"), "tunnel-manager"), env, bin+"/tunnel-manager-api")
	t.healthy(p, n.base)
	t.publish("home", "tunnel-manager", p.cmd.Process.Pid, map[string]int{"api": port})
	return n, configconnect.NewConfigServiceClient(http.DefaultClient, n.base, t.signedIn())
}

// open serves websites at one address.
func (n *names) open(t *town, address string, website http.Handler, scheme string) {
	t.Helper()
	port := map[string]string{"http": ":80", "https": ":443"}[scheme]
	on := must[net.Listener](t)(net.Listen("tcp", address+port))
	if scheme == "https" {
		on = tls.NewListener(on, &tls.Config{Certificates: []tls.Certificate{n.own}, MinVersion: tls.VersionTLS12})
	}
	web := &http.Server{Handler: website, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = web.Serve(on) }()
	t.Cleanup(func() { web.Close() })
}

// passOn is Cloudflare's proxy. It brings a visitor to the address in the
// record as it is at that moment, and says who they are.
func (n *names) passOn(scheme string) http.Handler {
	way := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: n.trusted, MinVersion: tls.VersionTLS12}, DisableKeepAlives: true}
	way.DialContext = func(ctx context.Context, network, name string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(name)
		if err != nil {
			return nil, err
		}
		n.mu.Lock()
		at, goes := n.leads(host)
		n.mu.Unlock()
		if at == nil || !at.Proxied {
			return nil, errors.New("no proxied record for " + host)
		}
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, net.JoinHostPort(goes, port))
	}
	return &httputil.ReverseProxy{Transport: way, Rewrite: func(r *httputil.ProxyRequest) {
		r.Out.URL.Scheme, r.Out.URL.Host = scheme, r.In.Host
		r.SetXForwarded()
		visitor, _, _ := net.SplitHostPort(r.In.RemoteAddr)
		r.Out.Header.Set("CF-Connecting-IP", visitor)
	}}
}

// leads is a name's record and the address it has for visitors now.
func (n *names) leads(name string) (*record, string) {
	at := slices.IndexFunc(n.records, func(have *record) bool { return have.Name == name })
	if at < 0 {
		return nil, ""
	}
	if old := n.stale[name]; old != "" {
		return n.records[at], old
	}
	return n.records[at], n.records[at].Content
}

// certificate makes an authority and one certificate from it.
func certificate(t *town, hosts ...string) ([]byte, tls.Certificate) {
	t.Helper()
	root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Rehearsal"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	rootKey := must[*ecdsa.PrivateKey](t)(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	signed := must[[]byte](t)(x509.CreateCertificate(rand.Reader, root, root, &rootKey.PublicKey, rootKey))
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: hosts[0]}, NotBefore: root.NotBefore, NotAfter: root.NotAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	for _, host := range hosts {
		if ip := net.ParseIP(host); ip != nil {
			leaf.IPAddresses = append(leaf.IPAddresses, ip)
		} else {
			leaf.DNSNames = append(leaf.DNSNames, host)
		}
	}
	key := must[*ecdsa.PrivateKey](t)(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	made := must[[]byte](t)(x509.CreateCertificate(rand.Reader, leaf, root, &key.PublicKey, rootKey))
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: signed}), tls.Certificate{Certificate: [][]byte{made}, PrivateKey: key}
}

// ServeHTTP is the part of Cloudflare's API that Tunnel Manager uses for DNS.
func (n *names) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	answer := func(status int, result any, problem string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		errs := []map[string]any{}
		if problem != "" {
			errs = append(errs, map[string]any{"code": status, "message": problem})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": problem == "", "errors": errs, "messages": []string{}, "result": result})
	}
	if r.Header.Get("Authorization") != "Bearer "+cloudflareToken {
		answer(http.StatusForbidden, nil, "Authentication error")
		return
	}
	path, asked := strings.TrimPrefix(r.URL.Path, "/client/v4"), r.URL.Query()
	if n.also != nil {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if handled, status, result := n.also(r); handled {
			problem := ""
			if status >= http.StatusBadRequest {
				problem = "refused"
			}
			answer(status, result, problem)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
	}
	records := "/zones/pretend-zone/dns_records"
	switch id := strings.TrimPrefix(path, records+"/"); {
	case r.Method == http.MethodGet && path == "/zones":
		found := []map[string]string{}
		if asked.Get("name") == n.zone {
			found = append(found, map[string]string{"id": "pretend-zone", "name": n.zone, "status": "active"})
		}
		answer(http.StatusOK, found, "")
	case r.Method == http.MethodGet && path == records:
		found := []*record{}
		for _, have := range n.records {
			if (asked.Get("type") == "" || asked.Get("type") == have.Type) && (asked.Get("name") == "" || asked.Get("name") == have.Name) {
				found = append(found, have)
			}
		}
		answer(http.StatusOK, found, "")
	// Tunnel Manager looks after the sign-in of its addresses by itself. Here
	// is an account without any application, and a tunnel without a rule.
	case r.Method == http.MethodGet && (path == "/accounts/pretend-account/access/apps" || path == "/accounts/pretend-account/access/groups"):
		answer(http.StatusOK, []any{}, "")
	case r.Method == http.MethodGet && path == "/accounts/pretend-account/access/organizations":
		answer(http.StatusOK, map[string]any{"auth_domain": "pretend.cloudflareaccess.com"}, "")
	case r.Method == http.MethodGet && strings.HasSuffix(path, "/configurations"):
		answer(http.StatusOK, map[string]any{"config": map[string]any{"ingress": []any{}}}, "")
	case n.trouble == refuses && r.Method != http.MethodGet:
		answer(http.StatusServiceUnavailable, nil, "try again later")
	case r.Method == http.MethodPost && path == records, r.Method == http.MethodPut && id != path:
		var want record
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&want); err != nil {
			answer(http.StatusBadRequest, nil, "the record cannot be read")
			return
		}
		if want.Type != "A" || net.ParseIP(want.Content).To4() == nil || want.Name != n.zone && !strings.HasSuffix(want.Name, "."+n.zone) || want.TTL != 1 && (want.TTL < 60 || want.TTL > 86400) {
			answer(http.StatusBadRequest, nil, "DNS Validation Error")
			return
		}
		if want.Proxied {
			want.TTL = 1 // Cloudflare decides there.
		}
		at := slices.IndexFunc(n.records, func(have *record) bool { return have.ID == id })
		if r.Method == http.MethodPost {
			want.ID = strings.ReplaceAll(uuid.NewString(), "-", "")
			n.changes = append(n.changes, change{name: want.Name, to: want.Content, proxied: want.Proxied})
			n.records = append(n.records, &want)
		} else if at < 0 {
			answer(http.StatusNotFound, nil, "Record does not exist.")
			return
		} else {
			want.ID = id
			n.changes = append(n.changes, change{want.Name, n.records[at].Content, want.Content, want.Proxied})
			if n.trouble == late {
				n.stale[want.Name] = n.records[at].Content
			}
			if n.trouble != forgets {
				n.records[at] = &want
			}
		}
		answer(http.StatusOK, want, "")
	default:
		n.strange = append(n.strange, r.Method+" "+path)
		answer(http.StatusNotFound, nil, "not part of the rehearsal")
	}
}

// set changes a record behind Tunnel Manager's back, as a person does on
// Cloudflare's own page.
func (n *names) set(name, address string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for i, have := range n.records {
		if have.Name == name {
			other := *have
			other.Content = address
			n.records[i] = &other
		}
	}
}

func (n *names) goesWrong(how trouble) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.trouble = how
}

// catchUp lets name servers answer with what is written down.
func (n *names) catchUp() {
	n.mu.Lock()
	defer n.mu.Unlock()
	clear(n.stale)
}

func (n *names) asked() []change {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.changes)
}

func (n *names) unknown() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.strange)
}

// serve answers questions for an address (RFC 1035), one packet each.
func (n *names) serve(on net.PacketConn) {
	packet := make([]byte, 1500)
	for {
		size, from, err := on.ReadFrom(packet)
		if err != nil {
			return
		}
		if reply := n.reply(packet[:size]); reply != nil {
			_, _ = on.WriteTo(reply, from)
		}
	}
}

func (n *names) reply(question []byte) []byte {
	name, end := nameIn(question)
	if end == 0 || len(question) < end+4 {
		return nil
	}
	kind := binary.BigEndian.Uint16(question[end:])
	n.mu.Lock()
	defer n.mu.Unlock()
	at, address := n.leads(name)
	reply := make([]byte, 12, 512)
	copy(reply, question[:2])
	// An answer from the server that owns the name, or "no such name".
	binary.BigEndian.PutUint16(reply[2:], 0x8580)
	if at == nil {
		binary.BigEndian.PutUint16(reply[2:], 0x8583)
	}
	binary.BigEndian.PutUint16(reply[4:], 1)
	reply = append(reply, question[12:end+4]...)
	if at != nil && kind == 1 {
		kept := automatic
		if at.TTL != 1 {
			kept = time.Duration(at.TTL) * time.Second
		}
		if at.Proxied {
			address = proxy
		}
		binary.BigEndian.PutUint16(reply[6:], 1)
		// The name of the question, an address, on the internet.
		reply = append(reply, 0xc0, 12, 0, 1, 0, 1)
		reply = binary.BigEndian.AppendUint32(reply, uint32(kept/time.Second))
		reply = append(append(reply, 0, 4), net.ParseIP(address).To4()...)
	}
	return reply
}

// nameIn reads the name a packet asks for, and where it ends.
func nameIn(packet []byte) (string, int) {
	var labels []string
	for at := 12; at < len(packet); {
		size := int(packet[at])
		if at++; size == 0 {
			return strings.ToLower(strings.Join(labels, ".")), at
		}
		if size > 63 || at+size > len(packet) {
			break
		}
		labels = append(labels, string(packet[at:at+size]))
		at += size
	}
	return "", 0
}

// visitor is somebody's browser. It keeps an address as long as the answer
// allows, and until then does not notice that a website moved.
type visitor struct {
	// ahead moves this visitor's clock on, so that nobody waits for it.
	ahead time.Duration
	kept  map[string]kept
}

type kept struct {
	address string
	until   time.Time
}

func (v *visitor) finds(name string) (string, error) {
	now := time.Now().Add(v.ahead)
	if have, ok := v.kept[name]; ok && now.Before(have.until) {
		return have.address, nil
	}
	question := []byte{0, 7, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for label := range strings.SplitSeq(name, ".") {
		question = append(append(question, byte(len(label))), label...)
	}
	question = append(question, 0, 0, 1, 0, 1)
	line, err := net.Dial("udp", cloudflare+":53")
	if err != nil {
		return "", err
	}
	defer line.Close()
	_ = line.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := line.Write(question); err != nil {
		return "", err
	}
	packet := make([]byte, 512)
	size, err := line.Read(packet)
	if err != nil {
		return "", err
	}
	if size != len(question)+16 {
		return "", errors.New("no address for " + name)
	}
	found := packet[len(question):size]
	if v.kept == nil {
		v.kept = map[string]kept{}
	}
	v.kept[name] = kept{net.IP(found[12:16]).String(), now.Add(time.Duration(binary.BigEndian.Uint32(found[6:])) * time.Second)}
	return v.kept[name].address, nil
}

// Tunnel Manager points a website's name at a computer, then at another one.
// Who asked before the change goes on to the old one until their answer is too
// old, and everybody else comes to the new one at once.
func TestAWebsitesNameMoves(real *testing.T) {
	t := buildTown(real, false)
	const shop, first, second, elsewhere = "shop.example.test", "127.0.1.10", "127.0.1.20", "127.0.1.30"
	n, tunnels := t.startNames("example.test")
	_, err := tunnels.EnsureDNSRecord(t.Context(), connect.NewRequest(&configv1.EnsureDNSRecordRequest{ProviderProfile: "cloudflare", Hostname: shop, Type: "A", Content: first, Ttl: 60, Owner: "scenario-to-cloud"}))
	check(t, err)
	regular, newcomer := &visitor{}, &visitor{}
	at := func(who *visitor) string { return must[string](t)(who.finds(shop)) }
	if at(regular) != first {
		t.Fatalf("before the change the website is at %s", at(regular))
	}
	move := connect.NewRequest(&configv1.UpdateDNSRecordRequest{ProviderProfile: "cloudflare", Hostname: shop, Type: "A", Content: second, Ttl: 60, Owner: "scenario-to-cloud"})
	_, err = tunnels.UpdateDNSRecord(t.Context(), move)
	check(t, err)
	if at(regular) != first || at(newcomer) != second {
		t.Errorf("after the change one visitor is at %s and a new one at %s", at(regular), at(newcomer))
	}
	// A program's own way to look a name up agrees.
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	if found := must[[]string](t)(net.DefaultResolver.LookupHost(ctx, shop)); !slices.Equal(found, []string{second}) {
		t.Errorf("a program finds it at %v", found)
	}
	regular.ahead = 61 * time.Second
	if at(regular) != second {
		t.Errorf("a minute later the first visitor is still at %s", at(regular))
	}
	if want := []change{{shop, "", first, false}, {shop, first, second, false}}; !slices.Equal(n.asked(), want) {
		t.Errorf("Cloudflare was asked for %v, not %v", n.asked(), want)
	}
	back := connect.NewRequest(&configv1.UpdateDNSRecordRequest{ProviderProfile: "cloudflare", Hostname: shop, Type: "A", Content: first, Ttl: 60, Owner: "scenario-to-cloud"})
	n.goesWrong(refuses)
	if _, err := tunnels.UpdateDNSRecord(t.Context(), back); err == nil || at(&visitor{}) != second {
		t.Errorf("Cloudflare refused the change, Tunnel Manager says %v, and the website is at %s", err, at(&visitor{}))
	}
	n.goesWrong(late)
	_, err = tunnels.UpdateDNSRecord(t.Context(), back)
	check(t, err)
	if at(&visitor{}) != second {
		t.Errorf("name servers are late, and a new visitor is already at %s", at(&visitor{}))
	}
	n.catchUp()
	if at(&visitor{}) != first {
		t.Errorf("name servers caught up, and a new visitor is at %s", at(&visitor{}))
	}
	n.set(shop, elsewhere)
	if at(&visitor{}) != elsewhere {
		t.Errorf("changed by hand, and it is still at %s", at(&visitor{}))
	}
	t.skip("a change is refused when the name points somewhere unexpected", "Tunnel Manager cannot be told yet what it should find")
	n.goesWrong(forgets)
	_, _ = tunnels.UpdateDNSRecord(t.Context(), move)
	if at(&visitor{}) != elsewhere {
		t.Errorf("a change that was not kept is answered with %s", at(&visitor{}))
	}
	t.skip("a change that was not kept is noticed", "Tunnel Manager does not read a record back yet")
	if other := n.unknown(); len(other) > 0 {
		t.Errorf("Tunnel Manager also asked for %q", other)
	}
}

// reads opens a website where a lookup says it is, and gives back its words.
func (v *visitor) reads(n *names, scheme, name string) (string, error) {
	way := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: n.trusted, MinVersion: tls.VersionTLS12}, DisableKeepAlives: true}
	way.DialContext = func(ctx context.Context, network, to string) (net.Conn, error) {
		at, err := v.finds(name)
		if err != nil {
			return nil, err
		}
		_, port, _ := net.SplitHostPort(to)
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, net.JoinHostPort(at, port))
	}
	answer, err := (&http.Client{Transport: way, Timeout: 10 * time.Second}).Get(scheme + "://" + name + "/")
	if err != nil {
		return "", err
	}
	defer answer.Body.Close()
	words, err := io.ReadAll(io.LimitReader(answer.Body, 1<<16))
	return string(words), err
}

// Behind Cloudflare's proxy a lookup says the same before and after a move.
// Only the website's own words show which computer answers.
func TestAWebsiteBehindAProxyMoves(real *testing.T) {
	t := buildTown(real, false)
	const shop, first, second = "shop.example.test", "127.0.1.10", "127.0.1.20"
	n, tunnels := t.startNames("example.test")
	for address, words := range map[string]string{first: "the old computer", second: "the new computer"} {
		for _, scheme := range []string{"http", "https"} {
			n.open(t, address, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, words) }), scheme)
		}
	}
	_, err := tunnels.EnsureDNSRecord(t.Context(), connect.NewRequest(&configv1.EnsureDNSRecordRequest{ProviderProfile: "cloudflare", Hostname: shop, Type: "A", Content: first, Ttl: 60, Proxied: true, Owner: "scenario-to-cloud"}))
	check(t, err)
	regular := &visitor{}
	sees := func(words string) {
		t.Helper()
		if at := must[string](t)(regular.finds(shop)); at != proxy {
			t.Errorf("a lookup gives %s, not the proxy", at)
		}
		for _, scheme := range []string{"http", "https"} {
			if got := must[string](t)(regular.reads(n, scheme, shop)); got != words {
				t.Errorf("by %s a visitor reads %q, not %q", scheme, got, words)
			}
		}
	}
	sees("the old computer")
	n.goesWrong(late)
	_, err = tunnels.UpdateDNSRecord(t.Context(), connect.NewRequest(&configv1.UpdateDNSRecordRequest{ProviderProfile: "cloudflare", Hostname: shop, Type: "A", Content: second, Ttl: 60, Proxied: true, Owner: "scenario-to-cloud"}))
	check(t, err)
	sees("the old computer")
	n.catchUp()
	sees("the new computer")
	if want := []change{{shop, "", first, true}, {shop, first, second, true}}; !slices.Equal(n.asked(), want) {
		t.Errorf("Cloudflare was asked for %v, not %v", n.asked(), want)
	}
}
