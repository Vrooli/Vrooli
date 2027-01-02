package server

import (
	"bytes"
	"cmp"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/platform-go/nodestate"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers/computersv1connect"
	credentialconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials/credentialsv1connect"
	houseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house/housev1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/signin"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"google.golang.org/protobuf/proto"
)

const (
	overview = "/vrooli.vrooli_onboarding.v1.library.LibraryService/GetOverview"
	ownName  = "cepheus.example.test"
	evil     = "evil.example"
)

// access stands in for Cloudflare Access: it signs for people who signed in at the
// owner's own address.
type access struct{ key *rsa.PrivateKey }

func newAccess(t *testing.T) access {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	number := base64.RawURLEncoding.EncodeToString
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kty": "RSA", "alg": "RS256", "kid": "k", "n": number(key.N.Bytes()), "e": number([]byte{1, 0, 1})}}})
	}))
	t.Cleanup(server.Close)
	t.Setenv("VROOLI_AUTH_PROVIDERS", "cloudflare_access")
	t.Setenv("VROOLI_CLOUDFLARE_ACCESS_TEAM_DOMAIN", "https://team.example.test")
	t.Setenv("VROOLI_CLOUDFLARE_ACCESS_AUDIENCE", "cepheus")
	t.Setenv("VROOLI_CLOUDFLARE_ACCESS_JWKS_URL", server.URL)
	t.Setenv("VROOLI_AUTH_OWNER_BINDINGS", `[{"source":"cloudflare_access","subject":"owner","canonical_subject":"person","scopes":["*"]}]`)
	return access{key}
}

func (a access) proof(t *testing.T, subject string) string {
	t.Helper()
	part := func(value map[string]any) string {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(data)
	}
	signed := part(map[string]any{"alg": "RS256", "kid": "k"}) + "." + part(map[string]any{
		"iss": "https://team.example.test", "aud": []string{"cepheus"}, "sub": subject, "email": subject + "@example.test",
		"type": "app", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	})
	digest := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature)
}

// pageFolder holds the page server of this app with the shared part of today. The
// installed copy beside it is as old as the last start of the app, and would be
// tested in its place.
func pageFolder(t *testing.T) string {
	t.Helper()
	dir, shared := t.TempDir(), filepath.Join(testutil.Checkout(), "packages", "api-base")
	for _, name := range []string{"server.js", "package.json"} {
		data, err := os.ReadFile(filepath.Join(testutil.Checkout(), "scenarios", "vrooli-onboarding", "ui", name))
		if err != nil {
			t.Fatal(err)
		}
		testutil.Write(t, filepath.Join(dir, name), string(data))
	}
	built, err := os.ReadFile(filepath.Join(shared, "dist", "server", "client-address.js"))
	if err != nil || !bytes.Contains(built, []byte("setForwardedHost")) {
		t.Fatalf("packages/api-base is not built from its source: %v. Run `vrooli package build api-base`", err)
	}
	modules := filepath.Join(dir, "node_modules", "@vrooli")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(modules, "api-base")); err != nil {
		t.Fatal(err)
	}
	return dir
}

// pageServer runs the real page server of this app in front of an API, and returns
// its port. It listens on every address of this computer, as it does for people.
func pageServer(t *testing.T, api string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("the page server needs node")
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(free.Addr().(*net.TCPAddr).Port)
	_ = free.Close()
	_, apiPort, err := net.SplitHostPort(strings.TrimPrefix(api, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	said := &bytes.Buffer{}
	command := exec.Command(node, "server.js")
	command.Dir = pageFolder(t)
	command.Env = append(os.Environ(), "NODE_ENV=test", "UI_PORT="+port, "API_PORT="+apiPort)
	command.Stdout, command.Stderr = said, said
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	over := make(chan struct{})
	go func() { _ = command.Wait(); close(over) }()
	stop := func() { _ = command.Process.Kill(); <-over }
	t.Cleanup(stop)
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(50 * time.Millisecond) {
		if open, err := net.Dial("tcp", "127.0.0.1:"+port); err == nil {
			_ = open.Close()
			return port
		}
		died := false
		select {
		case <-over:
			died = true
		default:
		}
		if died || time.Now().After(deadline) {
			stop()
			t.Fatalf("the page server does not answer: %s", said)
		}
	}
}

// homeAddress is the address of this computer in the home network. A connection to
// it comes from it, as one from a phone comes from the phone.
func homeAddress(t *testing.T) string {
	t.Helper()
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.To4() != nil && network.IP.IsGlobalUnicast() {
			return network.IP.String()
		}
	}
	return ""
}

// atHome runs a test in a home network. A computer without one gets one of its own,
// for this test alone, so that a phone at home is always tried on Linux. It reports
// whether the test ran that way and is over.
func atHome(t *testing.T) bool {
	t.Helper()
	const inside = "WHO_ASKS_AT_HOME"
	if homeAddress(t) != "" || runtime.GOOS != "linux" {
		return false
	}
	if os.Getenv(inside) != "" {
		t.Fatal("the network made for this test has no address")
	}
	command := exec.Command("unshare", "--user", "--map-root-user", "--net", "sh", "-c",
		`ip link set lo up && ip addr add 192.168.77.5/24 dev lo && exec "$0" "$@"`, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1")
	command.Env = append(os.Environ(), inside+"=1")
	if said, err := command.CombinedOutput(); err != nil {
		t.Fatalf("in a home network of its own: %v\n%s", err, said)
	}
	return true
}

// joined makes this computer one that the first computer runs, and returns what
// the agent here puts on a request that it brings from there.
func joined(t *testing.T) func(t *testing.T, procedure, body string) http.Header {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := installation.AgentStateDir()
	testutil.Write(t, nodestate.ControlPlaneKeyPath(dir), base64.StdEncoding.EncodeToString(public))
	testutil.Write(t, nodestate.NodeIDPath(dir), "office")
	return func(t *testing.T, procedure, body string) http.Header {
		t.Helper()
		caller, err := nodecaller.Sign(firstComputer{private}, "office", installation.ScenarioName, procedure, "person", []byte(body), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		data, err := proto.Marshal(caller)
		if err != nil {
			t.Fatal(err)
		}
		marks := http.Header{}
		marks.Set(nodestate.CarriedHeader, "1")
		marks.Set(nodestate.CallerHeader, base64.RawURLEncoding.EncodeToString(data))
		return marks
	}
}

type firstComputer struct{ ed25519.PrivateKey }

func (k firstComputer) Sign(data []byte) []byte { return ed25519.Sign(k.PrivateKey, data) }

// visitor is somebody who asks, and the way their request takes.
type visitor struct {
	// to is the address they connect to. host is what they call it, and origin the
	// page that asks. Left out, both are that address.
	to, host, origin string
	headers          map[string]string
	carried          func(t *testing.T, procedure, body string) http.Header
	withoutOrigin    bool
	denied           bool
	change, others   bool
}

func (v visitor) identify(request *http.Request) {
	request.Host = cmp.Or(v.host, v.to)
	if !v.withoutOrigin {
		request.Header.Set("Origin", cmp.Or(v.origin, "http://"+request.Host))
	}
	for name, value := range v.headers {
		request.Header.Set(name, value)
	}
}

func (v visitor) ask(t *testing.T, path, kind, body string) (int, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, "http://"+v.to+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if v.carried != nil {
		request.Header = v.carried(t, path, body)
	}
	v.identify(request)
	request.Header.Set("Content-Type", kind)
	answer, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: time.Minute}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()
	said, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer.StatusCode, string(said)
}

// reads is a plain look at an address, such as a picture.
func (v visitor) reads(t *testing.T, path string) *http.Request {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, "http://"+v.to+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	v.identify(request)
	return request
}

// visitors are all who come to the page server at port, and to the API itself.
func visitors(t *testing.T, port, api string, signs access) map[string]visitor {
	t.Helper()
	page, owner, guest := "127.0.0.1:"+port, signs.proof(t, "owner"), signs.proof(t, "guest")
	tunnel := func(proof string) map[string]string {
		headers := map[string]string{"X-Forwarded-For": "203.0.113.9", "Cf-Connecting-Ip": "203.0.113.9", "X-Forwarded-Proto": "https"}
		if proof != "" {
			headers["Cf-Access-Jwt-Assertion"] = proof
		}
		return headers
	}
	all := map[string]visitor{
		"this computer by number":          {to: page, change: true, others: true},
		"this computer by name":            {to: page, host: "localhost:" + port, change: true, others: true},
		"this computer by its new number":  {to: page, host: "[::1]:" + port, change: true, others: true},
		"a program here":                   {to: api, withoutOrigin: true, change: true, others: true},
		"a website that points at us":      {to: page, host: evil + ":" + port, denied: true},
		"a website without an origin":      {to: page, host: evil, withoutOrigin: true, denied: true},
		"a website that claims localhost":  {to: page, host: evil, headers: map[string]string{"X-Forwarded-Host": "localhost"}, denied: true},
		"a website that posts to the API":  {to: api, origin: "https://" + evil, denied: true},
		"a website at the API itself":      {to: api, host: evil, withoutOrigin: true, denied: true},
		"a website behind a second relay":  {to: api, withoutOrigin: true, headers: map[string]string{"X-Forwarded-Host": "localhost, " + evil}, denied: true},
		"a page without a name":            {to: api, origin: "null", denied: true},
		"the owner through the tunnel":     {to: page, host: ownName, origin: "https://" + ownName, headers: tunnel(owner), change: true, others: true},
		"a guest through the tunnel":       {to: page, host: ownName, origin: "https://" + ownName, headers: tunnel(guest)},
		"nobody through the tunnel":        {to: page, host: ownName, origin: "https://" + ownName, headers: tunnel(""), denied: true},
		"a made-up proof in the tunnel":    {to: page, host: ownName, origin: "https://" + ownName, headers: tunnel(owner[:len(owner)-8] + "AAAAAAAA"), denied: true},
		"an agent":                         {to: page, headers: map[string]string{cliutil.HeaderAgentIdentityToken: "agent"}, others: true},
		"an agent with the owner's proof":  {to: page, host: ownName, origin: "https://" + ownName, headers: map[string]string{cliutil.HeaderAgentIdentityToken: "agent", "Cf-Access-Jwt-Assertion": owner, "X-Forwarded-For": "203.0.113.9"}, others: true},
		"the first computer":               {to: api, carried: joined(t), change: true, others: true},
		"a program that says it is joined": {to: api, headers: map[string]string{nodestate.CarriedHeader: "1", nodestate.CallerHeader: "x"}},
	}
	home := homeAddress(t)
	if home == "" {
		t.Log("not tried: the home network, because this computer is in none") // Never on Linux: see atHome.
		return all
	}
	phone := net.JoinHostPort(home, port)
	all["a phone at home"] = visitor{to: phone}
	all["a phone that says it is here"] = visitor{to: phone, host: page, headers: map[string]string{
		"X-Forwarded-For": "127.0.0.1", "X-Forwarded-Host": "localhost", "X-Real-Ip": "127.0.0.1", "Cf-Connecting-Ip": "127.0.0.1", "Forwarded": "for=127.0.0.1",
	}}
	all["a phone with a made-up proof"] = visitor{to: phone, headers: map[string]string{"Cf-Connecting-Ip": "127.0.0.1", "Cf-Access-Jwt-Assertion": "e30.e30.e30"}}
	all["a phone that says it is joined"] = visitor{to: phone, carried: all["the first computer"].carried}
	return all
}

// identified checks agents as the real server does, with one agent that is known.
func identified(next http.Handler) http.Handler {
	return provenance.Middleware(provenance.VerifierFunc(func(string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "run-1"}}, nil
	}))(next)
}

// Whoever comes through the page server arrives from this computer. Only the person
// at it, the owner at their own address and the first computer may change something
// or see a key. Guests and home devices can look. Other websites see nothing.
func TestWhoMayChangeThisComputer(t *testing.T) {
	if atHome(t) {
		return
	}
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("XDG_STATE_HOME", "")
	computersFixture(t)
	signs := newAccess(t)
	var opened atomic.Int32
	testutil.Swap(t, &keystore.Authority, func() (*credentialauthority.Authority, error) {
		opened.Add(1)
		return nil, credentialauthority.ErrProviderAbsent
	})
	api := httptest.NewServer(identified(New(signin.Config()).Handler()))
	t.Cleanup(api.Close)
	port := pageServer(t, api.URL)
	everybody := visitors(t, port, strings.TrimPrefix(api.URL, "http://"), signs)
	refused := func(code int) bool { return code == http.StatusUnauthorized || code == http.StatusForbidden }

	for name, who := range everybody {
		t.Run(name, func(t *testing.T) {
			code, said := who.ask(t, overview, "application/json", `{"target":"local"}`)
			var home struct{ Computer struct{ CanChange bool } }
			if who.denied {
				if code != http.StatusUnauthorized || strings.Contains(said, `"computer"`) {
					t.Errorf("unexpected overview: %d %.300s", code, said)
				}
				req := who.reads(t, library.IconRoute+"base")
				answer, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				_ = answer.Body.Close()
				if answer.StatusCode != http.StatusUnauthorized || answer.Header.Get("Cache-Control") != "no-store" {
					t.Errorf("icon: %d %s", answer.StatusCode, answer.Header.Get("Cache-Control"))
				}
			} else if err := json.Unmarshal([]byte(said), &home); err != nil || code != http.StatusOK || home.Computer.CanChange != who.change {
				t.Errorf("looking: %d, may change %v, %v: %.300s", code, home.Computer.CanChange, err, said)
			}
			code, said = who.ask(t, houseconnect.HouseServiceSetWorldProcedure, "application/json", `{"target":"local","world":{"house":"town","place":"hills","light":"LIGHT_DAY"}}`)
			if (code == http.StatusOK) != who.change || refused(code) == who.change {
				t.Errorf("changing: %d %s", code, said)
			}
			opened.Store(0)
			code, said = who.ask(t, credentialconnect.CredentialsServiceRevealCredentialProcedure, "application/json", `{"target":"local","logicalId":"vrooli/demo","confirmReveal":true}`)
			if (opened.Load() > 0) != who.change || refused(code) == who.change {
				t.Errorf("seeing a key: %d, the key store was opened %d times: %s", code, opened.Load(), said)
			}
			code, said = who.ask(t, houseconnect.HouseServiceGetHouseProcedure, "application/json", `{"target":"node-1"}`)
			if refused(code) == who.others {
				t.Errorf("looking at another computer: %d %s", code, said)
			}
		})
	}
	for name, sentence := range map[string]error{"a website that points at us": signin.ErrUnknownAddress, "nobody through the tunnel": signin.ErrUnknownAddress, "a program that says it is joined": authz.ErrOnlyLook, "an agent": authz.ErrNeedsPerson} {
		for _, procedure := range everyChange(t) {
			if code, said := everybody[name].ask(t, procedure, "application/json", `{}`); !refused(code) || !strings.Contains(said, sentence.Error()) {
				t.Errorf("%s asks for %s: %d %s", name, procedure, code, said)
			}
		}
	}
}

// Every way through the page server says where a request comes from, not only the
// one for ordinary calls.
func TestEveryWayThroughThePageServerSaysWhoAsks(t *testing.T) {
	if atHome(t) {
		return
	}
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", "")
	signs := newAccess(t)
	api := httptest.NewServer(identified(authn.Middleware(signin.Config())(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strconv.FormatBool(authz.RequireMutation(r.Context()) == nil))
	}))))
	t.Cleanup(api.Close)
	port := pageServer(t, api.URL)
	for name, who := range visitors(t, port, strings.TrimPrefix(api.URL, "http://"), signs) {
		for path, kinds := range map[string][]string{
			computersconnect.ComputersServiceListComputersProcedure: {"application/json", "application/proto", "application/connect+json", "application/connect+proto", "application/grpc-web+proto"},
			"/api/v2/handoff":          {"application/json", "text/plain", "application/octet-stream"},
			library.IconRoute + "base": {"application/json"},
		} {
			for _, kind := range kinds {
				if code, said := who.ask(t, path, kind, "{}"); code != http.StatusOK || said != strconv.FormatBool(who.change) {
					t.Errorf("%s at %s with %s: %d %s", name, path, kind, code, said)
				}
			}
		}
	}
}
