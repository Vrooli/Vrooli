package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers/computersv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/modules"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/signin"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/wiring"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// listeningBridge is a Bridge that runs on this computer, with one joined computer
// that is awake. It takes whoever asks and writes down every question.
type listeningBridge struct {
	registryconnect.UnimplementedNodeRegistryServiceHandler
	mu    sync.Mutex
	asked []string
}

func (b *listeningBridge) ListNodes(context.Context, *connect.Request[registryv1.ListNodesRequest]) (*connect.Response[registryv1.ListNodesResponse], error) {
	return connect.NewResponse(&registryv1.ListNodesResponse{Nodes: []*registryv1.Node{{Id: "node-1", Name: "attic", Os: "linux", Online: true, Scopes: []string{"*"}}}}), nil
}

// questions gives what was asked since the last time.
func (b *listeningBridge) questions() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	asked := b.asked
	b.asked = nil
	return asked
}

func newListeningBridge(t *testing.T) *listeningBridge {
	t.Helper()
	bridge := &listeningBridge{}
	_, registry := registryconnect.NewNodeRegistryServiceHandler(bridge)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bridge.mu.Lock()
		bridge.asked = append(bridge.asked, r.URL.Path)
		bridge.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/"+registryconnect.NodeRegistryServiceName) {
			registry.ServeHTTP(w, r)
			return
		}
		http.Error(w, "not today", http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	// The real way finds it, by the record that the lifecycle writes.
	home := t.TempDir()
	t.Setenv("VROOLI_HOME", home)
	testutil.Write(t, filepath.Join(home, "peers", "vrooli-bridge.json"), `{"schema_version":1,"scenario":"vrooli-bridge","instance":"live","owner_pid":`+strconv.Itoa(os.Getpid())+`,"ports":{"api":`+port+`}}`)
	t.Setenv("VROOLI_BRIDGE_API_TOKEN", "the owner's")
	return bridge
}

// about fills a request. Every field that can name a computer names one of these in
// turn, and every other text is a word.
func about(method protoreflect.MethodDescriptor, computers ...string) string {
	message := dynamicpb.NewMessage(method.Input())
	fields := method.Input().Fields()
	named := 0
	for index := range fields.Len() {
		field := fields.Get(index)
		if field.Kind() != protoreflect.StringKind || field.Cardinality() == protoreflect.Repeated {
			continue
		}
		word := "demo"
		if slices.Contains([]string{"target", "from", "to"}, string(field.Name())) {
			word = computers[named%len(computers)]
			named++
		}
		message.Set(field, protoreflect.ValueOfString(word))
	}
	return protojson.Format(message)
}

// Bridge does what this computer asks, so nobody whom this computer does not know
// may make it ask anything, through whichever call.
func TestNobodyMakesThisComputerAskAnother(t *testing.T) {
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("XDG_STATE_HOME", "")
	libraryFixture(t)
	answerProbes(t)
	testutil.Swap(t, &wiring.NeighbourAddress, func(context.Context, string) (string, error) { return "", errors.New("it does not run") })
	signs, bridge := newAccess(t), newListeningBridge(t)
	here := New(signin.Config())
	here.computers.Questions = func(context.Context, string) ([]library.Question, error) {
		return []library.Question{{Title: "Open the keys"}}, nil
	}
	api := httptest.NewServer(identified(here.Handler()))
	t.Cleanup(api.Close)
	all := visitors(t, "1", strings.TrimPrefix(api.URL, "http://"), signs)
	direct := func(name string) visitor {
		who := all[name]
		who.to = strings.TrimPrefix(api.URL, "http://")
		return who
	}
	const (
		list = computersconnect.ComputersServiceListComputersProcedure
		look = `{"target":"local"}`
	)

	// Without this the test would also pass where Bridge cannot be found.
	for _, call := range [][2]string{{list, `{}`}, {overview, `{"target":"node-1"}`}, {computersconnect.ComputersServicePlanBringProcedure, `{"from":"node-1"}`}} {
		if _, said := direct("a program here").ask(t, call[0], "application/json", call[1]); len(bridge.questions()) == 0 {
			t.Fatalf("the person here reaches no other computer with %s: %s", call[0], said)
		}
	}
	if _, said := direct("a program here").ask(t, overview, "application/json", look); !strings.Contains(said, "attic") {
		t.Fatalf("the person here does not hear what the other computer asks: %s", said)
	}
	bridge.questions()

	for _, name := range []string{"a website that points at us", "a page without a name", "a guest through the tunnel", "nobody through the tunnel", "a made-up proof in the tunnel", "a program that says it is joined"} {
		t.Run(name, func(t *testing.T) {
			who := direct(name)
			for _, entry := range modules.AllProtoFiles() {
				services := entry.File.Services()
				for index := range services.Len() {
					for at := range services.Get(index).Methods().Len() {
						method := services.Get(index).Methods().Get(at)
						path := "/" + string(services.Get(index).FullName()) + "/" + string(method.Name())
						for _, body := range []string{"{}", about(method, "node-1"), about(method, "local", "node-1"), about(method, "node-1", "local")} {
							_, said := who.ask(t, path, "application/json", body)
							if asked := bridge.questions(); len(asked) != 0 || strings.Contains(said, "attic") {
								t.Errorf("%s %s asked %v: %.200s", path, body, asked, said)
							}
						}
					}
				}
			}
			for _, path := range []string{library.IconRoute + "demo?target=node-1", "/api/v2/handoff?target=node-1"} {
				answer, err := http.DefaultClient.Do(who.reads(t, path))
				if err != nil {
					t.Fatal(err)
				}
				_ = answer.Body.Close()
				if asked := bridge.questions(); len(asked) != 0 {
					t.Errorf("%s asked %v", path, asked)
				}
			}
			code, said := who.ask(t, list, "application/json", `{}`)
			if who.denied {
				if code != http.StatusUnauthorized || strings.Contains(said, `"computers"`) {
					t.Errorf("unexpected list: %d %.200s", code, said)
				}
				return
			}
			var alone computersv1.ListComputersResponse
			if err := protojson.Unmarshal([]byte(said), &alone); err != nil || code != http.StatusOK || len(alone.GetComputers()) != 1 || alone.GetComputers()[0].GetTarget() != "local" || !strings.Contains(alone.GetUnavailable(), "not shown here") {
				t.Errorf("the list: %d %s, %v", code, said, err)
			}
		})
	}
}
