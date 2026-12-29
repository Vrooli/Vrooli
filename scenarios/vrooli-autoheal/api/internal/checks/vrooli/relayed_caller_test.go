package vrooli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/peerrecord"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks"
)

// The two paths under which page servers show other apps (packages/api-base).
const (
	embedded = "/embedded/vrooli-autoheal/api/v1/health"
	inApps   = "/apps/vrooli-autoheal/proxy/api/v1/health"
)

func healthSaying(caller string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"service":%q,"caller":%q}`, HealthService, caller)
	}
}

func at(path string, h http.HandlerFunc) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(path, h)
	return mux
}

// serving starts an app's page server and notes every request it gets.
func serving(t *testing.T, name string, secure bool, h http.Handler, asked *[]*http.Request) pageServer {
	t.Helper()
	start := httptest.NewServer
	if secure {
		start = httptest.NewTLSServer
	}
	server := start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked != nil {
			*asked = append(*asked, r)
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	at, _ := url.Parse(server.URL)
	port, _ := strconv.Atoi(at.Port())
	return pageServer{Name: name, Port: port}
}

func gone(t *testing.T, name string) pageServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return pageServer{Name: name, Port: listener.Addr().(*net.TCPAddr).Port}
}

// Loopback stands in for the network address: what the check does with an
// answer does not depend on which address gave it.
func here() networkCaller {
	return networkCaller{func() ([]string, error) { return []string{"127.0.0.1"}, nil }}
}

func relayCheck(servers ...pageServer) *RelayedCallerCheck {
	return &RelayedCallerCheck{
		servers: func() ([]pageServer, []string, error) { return slices.Clone(servers), nil, nil },
		network: here(),
	}
}

func TestAnAppThatHidesItsCallerIsNamed(t *testing.T) {
	own := serving(t, ownScenario, false, at(ownHealth, healthSaying(CallerElsewhere)), nil)
	result := relayCheck(own,
		serving(t, "opens-embedded", false, at(embedded, healthSaying(CallerThisComputer)), nil),
		serving(t, "opens-apps", false, at(inApps, healthSaying(CallerThisComputer)), nil),
		serving(t, "opens-over-https", true, at(inApps, healthSaying(CallerThisComputer)), nil),
		serving(t, "right", false, at(embedded, healthSaying(CallerElsewhere)), nil),
	).Run(context.Background())
	if result.Status != checks.StatusCritical || !strings.HasPrefix(result.Message, "restart opens-apps, opens-embedded, opens-over-https: ") || strings.Contains(result.Message, "right") {
		t.Fatalf("%s: %s", result.Status, result.Message)
	}
}

func TestAppsThatShowNoOthersAreFine(t *testing.T) {
	page := func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<!doctype html><title>An app</title>") }
	refuses := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }
	other := func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"service":"another","caller":"this_computer"}`)
	}
	result := relayCheck(
		serving(t, ownScenario, false, at(ownHealth, healthSaying(CallerElsewhere)), nil),
		serving(t, "answers-everything-with-its-page", false, http.HandlerFunc(page), nil),
		serving(t, "refuses", false, http.HandlerFunc(refuses), nil),
		serving(t, "knows-no-such-path", false, http.NotFoundHandler(), nil),
		serving(t, "another-service", false, http.HandlerFunc(other), nil),
		gone(t, "not-on-the-network"),
	).Run(context.Background())
	if result.Status != checks.StatusOK {
		t.Fatalf("%s: %s", result.Status, result.Message)
	}
}

// Silence is not a pass.
func TestWithoutAClearAnswerTheAppIsNamedAsUnclear(t *testing.T) {
	own := serving(t, ownScenario, false, at(ownHealth, healthSaying(CallerElsewhere)), nil)
	broken := serving(t, "broken", false, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }), nil)
	hangsUp := serving(t, "hangs-up", false, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }), nil)
	silent := serving(t, "says-nothing-of-the-caller", false, at(embedded, healthSaying("")), nil)
	check := relayCheck(own, broken, hangsUp, silent)
	result := check.Run(context.Background())
	if want := "can't tell for broken, hangs-up, says-nothing-of-the-caller"; result.Status != checks.StatusUndetermined || result.Message != want {
		t.Fatalf("%s: %s", result.Status, result.Message)
	}
	check.servers = func() ([]pageServer, []string, error) { return []pageServer{own}, []string{"unreadable"}, nil }
	if result := check.Run(context.Background()); result.Status != checks.StatusUndetermined || !strings.Contains(result.Message, "unreadable") {
		t.Fatalf("%s: %s", result.Status, result.Message)
	}
	check.servers = func() ([]pageServer, []string, error) { return nil, nil, errors.New("no list") }
	if result := check.Run(context.Background()); result.Status != checks.StatusUndetermined {
		t.Fatalf("%s: %s", result.Status, result.Message)
	}
}

// Every relay ends at this app's own page server. If that one hides the
// caller, the others would all be blamed for it.
func TestItsOwnPageServerIsJudgedFirst(t *testing.T) {
	blameless := serving(t, "blameless", false, at(embedded, healthSaying(CallerThisComputer)), nil)
	result := relayCheck(blameless, serving(t, ownScenario, false, at(ownHealth, healthSaying(CallerThisComputer)), nil)).Run(context.Background())
	if result.Status != checks.StatusCritical || !strings.HasPrefix(result.Message, "restart "+ownScenario+":") || strings.Contains(result.Message, "blameless") {
		t.Fatalf("%s: %s", result.Status, result.Message)
	}
	for name, servers := range map[string][]pageServer{
		"not running":  {blameless},
		"says nothing": {blameless, serving(t, ownScenario, false, http.NotFoundHandler(), nil)},
	} {
		if result := relayCheck(servers...).Run(context.Background()); result.Status != checks.StatusUndetermined {
			t.Errorf("%s: %s: %s", name, result.Status, result.Message)
		}
	}
}

// It reads, claims to be this computer as a liar in the network would, and
// repeats nothing an app said.
func TestItOnlyReadsAndClaimsToBeThisComputer(t *testing.T) {
	var asked []*http.Request
	own := serving(t, ownScenario, false, at(ownHealth, healthSaying(CallerElsewhere)), &asked)
	app := serving(t, "app", false, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, "a private word")
	}), &asked)
	result := relayCheck(own, app).Run(context.Background())
	if len(asked) != 3 {
		t.Fatalf("%d requests", len(asked))
	}
	for _, r := range asked {
		if host, _, _ := net.SplitHostPort(r.Host); r.Method != http.MethodGet || host != "localhost" {
			t.Errorf("%s with Host %s", r.Method, r.Host)
		}
	}
	if said := fmt.Sprint(result); strings.Contains(said, "private") {
		t.Errorf("it repeats an app's answer: %s", said)
	}
}

func TestOnlyAppsThatRunAreAsked(t *testing.T) {
	home := t.TempDir()
	for _, record := range []peerrecord.Record{
		{Scenario: "with-pages", OwnerPID: os.Getpid(), Ports: map[string]int{"api": 4001, "ui": 4002}},
		{Scenario: "without-pages", OwnerPID: os.Getpid(), Ports: map[string]int{"api": 4003}},
		{Scenario: "stopped", OwnerPID: os.Getpid(), Ports: map[string]int{"ui": 4004}},
	} {
		if err := peerrecord.Write(home, record); err != nil {
			t.Fatal(err)
		}
	}
	stopped := peerrecord.Path(home, "stopped")
	raw, err := os.ReadFile(stopped)
	if err != nil {
		t.Fatal(err)
	}
	ended := strings.Replace(string(raw), strconv.Itoa(os.Getpid()), "999999999", 1)
	if err := errors.Join(os.WriteFile(stopped, []byte(ended), 0o600), os.WriteFile(filepath.Join(filepath.Dir(stopped), "spoiled.json"), []byte("{"), 0o600)); err != nil {
		t.Fatal(err)
	}
	servers, unread, err := runningPageServers(home)
	if err != nil || !slices.Equal(servers, []pageServer{{"with-pages", 4002}}) || !slices.Equal(unread, []string{"spoiled"}) {
		t.Fatalf("%v, unread %v, %v", servers, unread, err)
	}
}

func TestNobodyRestartsAnAppForThis(t *testing.T) {
	if _, acts := any(NewRelayedCallerCheck()).(checks.HealableCheck); acts {
		t.Fatal("a restart ends what people have open, so it is a person's to make")
	}
}
