package library

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
)

// computer has one app, which a test can stop. It also shows logs.
type computer struct {
	mu    sync.Mutex
	state controlplane.State
	app   string
	// address is where the app says it is.
	address string
}

func (c *computer) set(state controlplane.State) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state = state
}

func (c *computer) Apps(context.Context) ([]controlplane.App, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return []controlplane.App{{ID: "demo", Mode: operatorstate.ModeAlwaysOn, State: c.state, URL: c.address}}, nil
}
func (*computer) Engines(context.Context) ([]controlplane.Engine, error) { return nil, nil }
func (*computer) Library(context.Context) (appinstall.Library, error) {
	return appinstall.Library{}, nil
}
func (c *computer) Wake(_ context.Context, id string) (controlplane.Woken, error) {
	if id != "demo" {
		return controlplane.Woken{}, controlplane.ErrPutAway
	}
	return controlplane.Woken{App: id, State: controlplane.StateRunning, URL: c.address}, nil
}

func serve(t *testing.T, name string, reacher targetproxy.Reacher, set ...func(*library.Library)) (*httptest.Server, *computer) {
	t.Helper()
	service, here, state := deskLibrary(t, name)
	for _, change := range set {
		change(service)
	}
	router := mux.NewRouter()
	Module(service, nil, Others{Reach: reacher, Memory: &library.Remembered{
		Dir: func(context.Context) (string, error) { return state, nil }, Now: func() time.Time { return time.Unix(1_800_000_000, 0) },
	}, Addresses: published(t, nil)}).Mount(router)
	server := httptest.NewServer(signedIn(router))
	t.Cleanup(server.Close)
	return server, here
}

// deskLibrary is the library of a small computer, with the folder it writes in.
func deskLibrary(t *testing.T, name string) (*library.Library, *computer, string) {
	t.Helper()
	root, state := t.TempDir(), t.TempDir()
	app := filepath.Join(root, "scenarios", "demo")
	for path, content := range map[string]string{
		filepath.Join(app, ".vrooli", "service.json"): `{"service":{"name":"demo","displayName":"Demo","pages":{"app_logs":"/logs/{app}"}}}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	id := map[string]string{"attic": "node-1"}[name]
	here := &computer{state: controlplane.StateRunning, app: app, address: "http://demo.test"}
	service := library.New(library.Config{
		Files: &library.Files{Root: root, Home: t.TempDir()}, Control: here, Offers: here,
		House:    &house.Store{Dir: func(context.Context) (string, error) { return state, nil }, Now: time.Now},
		Computer: func() library.Computer { return library.Computer{Name: name, System: "linux", ID: id} },
	})
	return service, here, state
}

// agentHeader says that an agent asks, whoever is signed in.
const agentHeader = "X-Test-Agent"

const owner, guest = "Bearer owner", "Bearer guest"

// signedIn knows the owner, who may change things, and a guest, who may look.
func signedIn(next http.Handler) http.Handler {
	rights := map[string]string{owner: "vrooli-onboarding:write", guest: "vrooli-onboarding:read"}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if right := rights[r.Header.Get("Authorization")]; right != "" {
			r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
				Kind: identity.ActorHuman, Subject: right, Verified: true, Scopes: []string{right}, Source: identity.SourceScenarioAuthenticator,
			}))
		}
		if r.Header.Get(agentHeader) != "" {
			r = r.WithContext(provenance.NewContext(r.Context(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run-1"}))
		}
		next.ServeHTTP(w, r)
	})
}

// relay carries a call to the other computer, as the Bridge does.
type relay struct {
	endpoint string
	// tunnels answers for the app that publishes others there. It may be empty.
	tunnels string
	// as is whom the other computer sees, when it isn't whoever asks here.
	as string
}

func (r relay) CallScenario(ctx context.Context, request nodereach.ScenarioRequest) ([]byte, error) {
	if request.Scenario == publisher {
		r.endpoint = r.tunnels
	}
	ctx, cancel := context.WithTimeout(ctx, request.Timeout)
	defer cancel()
	method, path := http.MethodPost, request.Procedure
	if request.RESTPath != "" {
		method, path = request.HTTPMethod, request.RESTPath
	}
	call, err := http.NewRequestWithContext(ctx, method, r.endpoint+path, bytes.NewReader(request.Body))
	if err != nil {
		return nil, err
	}
	call.Header.Set("Content-Type", "application/proto")
	call.Header.Set("Authorization", cmp.Or(r.as, request.Authorization))
	response, err := http.DefaultClient.Do(call)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New(response.Status)
	}
	return io.ReadAll(response.Body)
}

func TestAwaitChangeHearsAboutAnotherComputer(t *testing.T) {
	attic, there := serve(t, "attic", nil)
	desk, _ := serve(t, "desk", relay{endpoint: attic.URL})
	client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk.URL)
	ctx := context.Background()
	before, err := client.GetOverview(ctx, ask(&libraryv1.GetOverviewRequest{Target: "node-1"}, true))
	if err != nil {
		t.Fatal(err)
	}
	if from := before.Msg.GetComputer(); from.GetName() != "attic" || from.GetTarget() != "node-1" {
		t.Fatalf("the answer came from %v", from)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		there.set(controlplane.StateStopped)
	}()
	started := time.Now()
	news, err := client.AwaitChange(ctx, ask(&libraryv1.AwaitChangeRequest{Target: "node-1", Revision: before.Msg.GetRevision(), WaitSeconds: 10}, true))
	if err != nil || !news.Msg.GetChanged() || news.Msg.GetComputer().GetTarget() != "node-1" {
		t.Fatalf("AwaitChange = %v, %v", news, err)
	}
	if waited := time.Since(started); waited > 10*time.Second {
		t.Errorf("the news took %s", waited)
	}
}

func TestErrorsKeepTheirWordsAndGetACode(t *testing.T) {
	desk, _ := serve(t, "desk", nil)
	client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk.URL)
	ctx := context.Background()
	if _, err := client.GetApp(ctx, connect.NewRequest(&libraryv1.GetAppRequest{Target: "local", AppId: "nobody"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("an app that is not there: %v", err)
	}
	if _, err := client.ListApps(ctx, connect.NewRequest(&libraryv1.ListAppsRequest{Target: "local", PageToken: "?"})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a made-up page: %v", err)
	}
}

func ask[T any](message *T, person bool) *connect.Request[T] {
	request := connect.NewRequest(message)
	if person {
		request.Header().Set("Authorization", "Bearer owner")
	}
	return request
}

// On this computer opening an app takes no sign-in, and changing it does. On
// another computer both do, and so does looking.
func TestWhoMayOpenAndWhoMayChange(t *testing.T) {
	attic, _ := serve(t, "attic", nil)
	desk, _ := serve(t, "desk", relay{endpoint: attic.URL})
	client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk.URL)
	ctx := t.Context()
	opened, err := client.OpenApp(ctx, ask(&libraryv1.OpenAppRequest{Target: "local", AppId: "demo"}, false))
	if err != nil || opened.Msg.Url != "http://demo.test" {
		t.Errorf("OpenApp here = %v, %v", opened, err)
	}
	if _, err := client.OpenApp(ctx, ask(&libraryv1.OpenAppRequest{Target: "node-1", AppId: "demo"}, false)); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("OpenApp there without a person = %v", err)
	}
	if _, err := client.OpenApp(ctx, ask(&libraryv1.OpenAppRequest{Target: "node-1", AppId: "demo"}, true)); err != nil {
		t.Errorf("OpenApp there = %v", err)
	}
	if _, err := client.ApplyChange(ctx, ask(&libraryv1.ApplyChangeRequest{Target: "local", PlanId: "x", PlanDigest: "x", IdempotencyKey: "x"}, false)); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("ApplyChange without a person = %v", err)
	}
	for _, target := range []string{"local", "node-1"} {
		for _, person := range []bool{false, true} {
			answer, err := client.GetOverview(ctx, ask(&libraryv1.GetOverviewRequest{Target: target}, person))
			if target != "local" && !person {
				if connect.CodeOf(err) != connect.CodeUnauthenticated {
					t.Errorf("somebody looks at %s: %v, %v", target, answer, err)
				}
				continue
			}
			if err != nil || answer.Msg.GetComputer().GetCanChange() != person {
				t.Errorf("%s, person %v: %v, %v", target, person, answer, err)
			}
		}
	}
}

// A joined computer says what this one may do there. The buttons for it are live
// only for somebody who may change things here too, and a limit there stays.
func TestWhoMayChangeAnotherComputer(t *testing.T) {
	attic, _ := serve(t, "attic", nil)
	for _, test := range []struct {
		here, there string
		may         bool
	}{{owner, owner, true}, {guest, owner, false}, {owner, guest, false}, {guest, guest, false}} {
		desk, _ := serve(t, "desk", relay{endpoint: attic.URL, as: test.there})
		client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk.URL)
		request := connect.NewRequest(&libraryv1.GetOverviewRequest{Target: "node-1"})
		request.Header().Set("Authorization", test.here)
		answer, err := client.GetOverview(t.Context(), request)
		if err != nil || answer.Msg.GetComputer().GetTarget() != "node-1" || answer.Msg.GetComputer().GetCanChange() != test.may {
			t.Errorf("%s here, %s there: %v, %v", test.here, test.there, answer, err)
		}
	}
}

// A visited computer shows its own questions, also from memory. What it knows of
// further computers leads nowhere from here.
func TestAVisitedComputerShowsOnlyItsOwnQuestions(t *testing.T) {
	open := []library.Question{{Title: "Open the keys"}}
	attic, _ := serve(t, "attic", nil, func(there *library.Library) {
		there.Questions = func() ([]library.Question, error) { return open, nil }
		there.Elsewhere = func() []library.Asking {
			return []library.Asking{{Target: "node-9", Name: "Cellar", Questions: open}}
		}
	})
	desk, _ := serve(t, "desk", relay{endpoint: attic.URL})
	client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk.URL)
	for _, step := range []string{"it answers", "it is silent"} {
		answer, err := client.GetOverview(t.Context(), ask(&libraryv1.GetOverviewRequest{Target: "node-1"}, true))
		if err != nil || len(answer.Msg.Attention) != 1 || answer.Msg.Attention[0].Actions[0].GetHref() != "/computer" {
			t.Errorf("%s: %v, %v", step, answer, err)
		}
		attic.Close()
	}
}

// oneCopy is a computer where a copy of what was made with the app is kept.
type oneCopy struct{}

func (oneCopy) Library(context.Context) (appinstall.Library, error) {
	return appinstall.Library{KeptData: map[string][]appinstall.DataCopy{"demo": {{ID: "k1", Bytes: 5, Folder: "/home/somebody/kept"}}}}, nil
}

// Where a copy lies is for a person who may change that computer. Everybody else
// reads that there is one. An agent stays an agent with a person's sign-in.
func TestOnlyWhoMayChangeAComputerReadsWhereACopyLies(t *testing.T) {
	kept := func(here *library.Library) { here.Offers = oneCopy{} }
	attic, _ := serve(t, "attic", nil, kept)
	desk, _ := serve(t, "desk", relay{endpoint: attic.URL}, kept)
	client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk.URL)
	for _, target := range []string{"local", "node-1"} {
		for who, want := range map[string]string{"a person": "/home/somebody/kept", "somebody": "", "an agent": ""} {
			request := ask(&libraryv1.GetAppRequest{Target: target, AppId: "demo"}, who != "somebody")
			if who == "an agent" {
				request.Header().Set(agentHeader, "yes")
			}
			found, err := client.GetApp(t.Context(), request)
			if who == "somebody" && target != "local" && connect.CodeOf(err) == connect.CodeUnauthenticated {
				continue
			}
			if err != nil {
				t.Fatalf("%s at %s: %v", who, target, err)
			}
			if copies := found.Msg.GetDetail().GetKeptData(); len(copies) != 1 || copies[0].GetId() != "k1" || copies[0].GetFolder() != want {
				t.Errorf("%s at %s reads %v", who, target, copies)
			}
		}
	}
}

func TestAComputerThatDoesNotAnswerIsRemembered(t *testing.T) {
	attic, _ := serve(t, "attic", nil)
	desk, _ := serve(t, "desk", relay{endpoint: attic.URL})
	client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk.URL)
	ctx := t.Context()
	home := &libraryv1.GetOverviewRequest{Target: "node-1"}
	first, err := client.GetOverview(ctx, ask(home, true))
	if err != nil || first.Msg.SeenAt != nil || len(first.Msg.Rooms) != 1 {
		t.Fatalf("while it answers = %v, %v", first, err)
	}
	attic.Close()
	last, err := client.GetOverview(ctx, ask(home, true))
	if err != nil {
		t.Fatal(err)
	}
	if got := last.Msg; got.GetSeenAt().GetSeconds() != 1_800_000_000 || len(got.Rooms) != 1 || got.GetComputer().GetName() != "attic" || got.GetComputer().GetCanChange() {
		t.Errorf("remembered = %v", got)
	}
	// What is remembered was said to a person, and is not for everybody.
	if _, err := client.GetOverview(ctx, ask(home, false)); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("without a person = %v", err)
	}
	if _, err := client.GetOverview(ctx, ask(&libraryv1.GetOverviewRequest{Target: "node-2"}, true)); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("a computer never seen = %v", err)
	}
	if _, err := client.ListApps(ctx, ask(&libraryv1.ListAppsRequest{Target: "node-1"}, true)); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("the whole list = %v", err)
	}
}

func TestAPictureComesFromTheComputerThatHasTheApp(t *testing.T) {
	attic, there := serve(t, "attic", nil)
	picture := append(slices.Clone(pngStart), "attic"...)
	if err := os.MkdirAll(filepath.Join(there.app, "ui", "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(there.app, "ui", "public", "icon-192.png"), picture, 0o644); err != nil {
		t.Fatal(err)
	}
	desk, _ := serve(t, "desk", relay{endpoint: attic.URL})
	client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk.URL)
	list, err := client.ListApps(t.Context(), ask(&libraryv1.ListAppsRequest{Target: "node-1", Shelves: []libraryv1.Shelf{libraryv1.Shelf_SHELF_YOURS}}, true))
	if err != nil || len(list.Msg.Apps) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}
	path := list.Msg.Apps[0].IconPath
	if path != library.IconPath("demo")+"?target=node-1" {
		t.Fatalf("icon path = %q", path)
	}
	for sign, want := range map[string]int{"Bearer owner": http.StatusOK, "": http.StatusServiceUnavailable} {
		request, err := http.NewRequest(http.MethodGet, desk.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", sign)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != want || bytes.Equal(got, picture) != (want == http.StatusOK) {
			t.Errorf("picture for %q = %d, %q", sign, response.StatusCode, got)
		}
	}
}

func TestAnIconIsLookedUpAndNeverAPath(t *testing.T) {
	desk, _ := serve(t, "desk", nil)
	for _, id := range []string{"demo", "nobody", "..%2f..%2fetc%2fpasswd"} {
		response, err := http.Get(desk.URL + library.IconRoute + id)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("icon of %s = %d", id, response.StatusCode)
		}
	}
}
