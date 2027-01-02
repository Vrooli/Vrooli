package lifecycle

import (
	"hash/crc32"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
)

// reserveFixtureAPIPort keeps a cross-process reservation through build, stop
// and replacement. The TCP socket must be released for the real launcher, so
// cooperating tests hold its UDP counterpart until cleanup. The kernel also
// releases the reservation if a test process dies.
func reserveFixtureAPIPort(t *testing.T, root string) int {
	t.Helper()
	const first, count = 15000, 5000
	seed := int(crc32.ChecksumIEEE([]byte(root)) % count)
	for offset := range count {
		port := first + (seed+offset)%count
		address := "127.0.0.1:" + strconv.Itoa(port)
		lease, err := net.ListenPacket("udp4", address)
		if err != nil {
			continue
		}
		probe, err := net.Listen("tcp4", address)
		if err != nil {
			_ = lease.Close()
			continue
		}
		t.Cleanup(func() { _ = lease.Close() })
		if err := probe.Close(); err != nil {
			t.Fatal(err)
		}
		return port
	}
	t.Fatal("no free lifecycle fixture API port")
	return 0
}

func writeLifecycleFixture(t *testing.T, root, name string) {
	t.Helper()
	writeLifecycleFixtureManifest(t, root, lifecycleFixtureManifest(name))
}

func cleanupRunner(t *testing.T, runner *Runner, name string, opts StopOptions) {
	t.Helper()
	t.Cleanup(func() {
		if err := runner.Stop(name, opts); err != nil {
			t.Errorf("Stop(%q, %#v) during cleanup: %v", name, opts, err)
		}
	})
}

func writeLifecycleFixtureManifest(t *testing.T, root string, manifest scenario.ServiceManifest) {
	t.Helper()

	if strings.TrimSpace(manifest.Service.Name) == "" {
		t.Fatalf("fixture manifest is missing service name")
	}
	if apiPort, ok := manifest.Ports["api"]; ok && apiPort.Port == nil && apiPort.Range == "22000-22010" {
		port := reserveFixtureAPIPort(t, root)
		apiPort.Range = ""
		apiPort.Port = &port
		manifest.Ports["api"] = apiPort
		// Keep ${API_PORT} as the health target: the lifecycle expands it from
		// each variant's resolved ports. Pinning the literal port here would make
		// a second variant probe the first variant's listener.
	}

	testresource.WritePortRegistry(t, root, nil)
	// Smoke tests construct a real Runner, which loads the root manifest during
	// host-requirement resolution. Write an empty project manifest so resolution
	// succeeds with an empty scope; tests that exercise host requirements can
	// overwrite this fixture.
	testscenario.WriteProjectService(t, root, testscenario.ProjectServiceManifest())
	// Fixture repositories live under the OS temp dir, outside any checkout.
	// Go's VCS stamping would probe whatever ancestor .git it finds (a stray
	// /tmp/.git or ~/.git fails every build with "error obtaining VCS
	// status"), so fixture scenario builds never stamp.
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "repo-contract.json"), []byte(`{"build.go_flags":{"develop":["-trimpath","-buildvcs=false"],"distribution":["-trimpath","-buildvcs=false"],"scenario":["-trimpath","-buildvcs=false"]}}`), 0o644); err != nil {
		t.Fatalf("write build flag policy: %v", err)
	}
	testscenario.WriteScenarioService(t, root, manifest.Service.Name, manifest)
	for _, component := range manifest.Components {
		if component.Build.Kind != "go_module" || component.Build.Output != "api/mock-api" {
			continue
		}
		apiDir := filepath.Join(root, "scenarios", manifest.Service.Name, "api")
		if err := os.MkdirAll(apiDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_, helperFile, _, ok := runtime.Caller(0)
		if !ok {
			t.Fatal("resolve lifecycle fixture module path")
		}
		repoRoot := filepath.Clean(filepath.Join(filepath.Dir(helperFile), "../.."))
		fixtureProtoRoot := filepath.Join(apiDir, ".fixture-proto")
		copyFixtureProtoSources(t, filepath.Join(repoRoot, "packages", "proto"), fixtureProtoRoot)
		fixtureModule := "module fixture\n\ngo 1.25.0\n\nrequire (\n\tconnectrpc.com/connect v1.19.2\n\tgithub.com/vrooli/vrooli/packages/proto v0.0.0\n)\n\nreplace github.com/vrooli/vrooli/packages/proto => ./.fixture-proto\n"
		if err := os.WriteFile(filepath.Join(apiDir, "go.mod"), []byte(fixtureModule), 0o600); err != nil {
			t.Fatal(err)
		}
		fixtureSums := map[string]struct{}{}
		for _, sumPath := range []string{filepath.Join(repoRoot, "go.sum"), filepath.Join(repoRoot, "packages", "proto", "go.sum")} {
			data, err := os.ReadFile(sumPath)
			if err != nil {
				t.Fatalf("read fixture module sums %q: %v", sumPath, err)
			}
			for _, line := range strings.Split(string(data), "\n") {
				if strings.TrimSpace(line) != "" {
					fixtureSums[line] = struct{}{}
				}
			}
		}
		sumLines := make([]string, 0, len(fixtureSums))
		for line := range fixtureSums {
			sumLines = append(sumLines, line)
		}
		sort.Strings(sumLines)
		if err := os.WriteFile(filepath.Join(apiDir, "go.sum"), []byte(strings.Join(sumLines, "\n")+"\n"), 0o600); err != nil {
			t.Fatalf("write fixture module sums: %v", err)
		}
		// The embedded fixture root survives replacement and frozen source
		// builds while keeping another test's launch home out of fence storage.
		mainSource := `package main
import (
 "context"
 "encoding/json"
 "fmt"
 "net/http"
 "os"
 "path/filepath"
 "sync"
 "connectrpc.com/connect"
 commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
 commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)
const fixtureMaintenanceRoot = ` + strconv.Quote(filepath.Join(root, ".vrooli", "fixture-maintenance")) + `
type maintenance struct { commonv1connect.UnimplementedLifecycleMaintenanceServiceHandler; mu sync.Mutex; op string; closed, drained bool; statePath string }
type maintenanceState struct { OperationID string ` + "`json:\"operation_id\"`" + `; Closed bool ` + "`json:\"closed\"`" + `; Drained bool ` + "`json:\"drained\"`" + ` }
func newMaintenance() *maintenance { dir:=filepath.Join(fixtureMaintenanceRoot,os.Getenv("VROOLI_VARIANT")); _=os.MkdirAll(dir,0700); s:=&maintenance{statePath:filepath.Join(dir,os.Getenv("VROOLI_SCENARIO")+".json")}; if data,err:=os.ReadFile(s.statePath); err==nil { var state maintenanceState; if json.Unmarshal(data,&state)==nil { s.op=state.OperationID; s.closed=state.Closed; s.drained=state.Drained } }; return s }
func (s *maintenance) persist() error { data,err:=json.Marshal(maintenanceState{OperationID:s.op,Closed:s.closed,Drained:s.drained}); if err!=nil{return err}; return os.WriteFile(s.statePath,data,0600) }
func (s *maintenance) standing() *commonv1.LifecycleStanding { return &commonv1.LifecycleStanding{Provider: os.Getenv("VROOLI_SCENARIO"), ProviderInstanceId: "fixture-provider", OperationId: s.op, FenceToken: "fixture-fence", Revision: 1, Interlock: "fixture-store", FencePersistence: commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE, AdmissionClosed: s.closed, InventoryComplete: true, Drained: s.drained, ComponentStopReady: s.drained} }
func (s *maintenance) Status(context.Context, *connect.Request[commonv1.LifecycleStatusRequest]) (*connect.Response[commonv1.LifecycleStatusResponse], error) { s.mu.Lock(); defer s.mu.Unlock(); return connect.NewResponse(&commonv1.LifecycleStatusResponse{Standing:s.standing()}),nil }
func (s *maintenance) Prepare(_ context.Context, r *connect.Request[commonv1.LifecyclePrepareRequest]) (*connect.Response[commonv1.LifecyclePrepareResponse], error) { s.mu.Lock(); defer s.mu.Unlock(); s.op=r.Msg.GetOperationId(); s.closed=true; if err:=s.persist(); err!=nil{return nil,connect.NewError(connect.CodeInternal,err)}; return connect.NewResponse(&commonv1.LifecyclePrepareResponse{Standing:s.standing()}),nil }
func (s *maintenance) Drain(_ context.Context, r *connect.Request[commonv1.LifecycleDrainRequest]) (*connect.Response[commonv1.LifecycleDrainResponse], error) { s.mu.Lock(); defer s.mu.Unlock(); if r.Msg.GetOperationId()!=s.op || r.Msg.GetFenceToken()!="fixture-fence" || r.Msg.GetRevision()!=1 { return nil, connect.NewError(connect.CodeAborted, fmt.Errorf("unexpected fixture fence identity")) }; s.drained=true; if err:=s.persist(); err!=nil{return nil,connect.NewError(connect.CodeInternal,err)}; return connect.NewResponse(&commonv1.LifecycleDrainResponse{Standing:s.standing()}),nil }
func (s *maintenance) Resume(_ context.Context, r *connect.Request[commonv1.LifecycleResumeRequest]) (*connect.Response[commonv1.LifecycleResumeResponse], error) { s.mu.Lock(); defer s.mu.Unlock(); if r.Msg.GetOperationId()!=s.op || r.Msg.GetFenceToken()!="fixture-fence" || r.Msg.GetRevision()!=1 { return nil, connect.NewError(connect.CodeAborted, fmt.Errorf("unexpected fixture fence identity")) }; s.closed=false; s.drained=false; if err:=s.persist(); err!=nil{return nil,connect.NewError(connect.CodeInternal,err)}; return connect.NewResponse(&commonv1.LifecycleResumeResponse{Standing:s.standing()}),nil }
func main() {
 mux := http.NewServeMux()
 mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
  _, _ = fmt.Fprintf(w, "{\"status\":\"healthy\",\"service\":\"fixture\",\"timestamp\":\"2026-05-08T12:00:00Z\",\"readiness\":true,\"build_identity\":\"%s\",\"runtime_release_id\":\"%s\",\"runtime_release_operation_id\":\"%s\",\"start_operation_id\":\"%s\"}", os.Getenv("VROOLI_BUILD_IDENTITY"), os.Getenv("VROOLI_RUNTIME_RELEASE_ID"), os.Getenv("VROOLI_RUNTIME_RELEASE_OPERATION_ID"), os.Getenv("VROOLI_START_OPERATION_ID"))
 })
 _, handler := commonv1connect.NewLifecycleMaintenanceServiceHandler(newMaintenance())
 mux.Handle("/common.v1.LifecycleMaintenanceService/", handler)
 _ = http.ListenAndServe("127.0.0.1:"+os.Getenv("API_PORT"), mux)
}

`
		if err := os.WriteFile(filepath.Join(apiDir, "main.go"), []byte(mainSource), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", "mod", "tidy")
		cmd.Dir = apiDir
		// A made-up app needs nobody to vouch for its modules, and a test asks no
		// service for it.
		cmd.Env = append(os.Environ(), "GOSUMDB=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture dependency resolution: %v\n%s", err, out)
		}
	}
}

// copyFixtureProtoSources gives lifecycle fixtures a self-contained local
// replacement. Pointing fixtures at the operator's checkout made a temporary
// repository appear to depend on a source tree outside its freeze boundary.
func copyFixtureProtoSources(t *testing.T, sourceRoot, fixtureRoot string) {
	t.Helper()
	testkitgo.WriteFile(t, filepath.Join(fixtureRoot, "go.mod"), "module github.com/vrooli/vrooli/packages/proto\n\ngo 1.25.0\n\nrequire (\n\tbuf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.11-20251209175733-2a1774d88802.1\n\tconnectrpc.com/connect v1.19.2\n\tgoogle.golang.org/protobuf v1.36.11\n)\n")
	data, err := os.ReadFile(filepath.Join(sourceRoot, "go.sum"))
	if err != nil {
		t.Fatalf("read proto fixture checksums: %v", err)
	}
	testkitgo.WriteFile(t, filepath.Join(fixtureRoot, "go.sum"), string(data))
	source := filepath.Join(sourceRoot, "gen", "go", "common", "v1")
	err = filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" {
			return nil
		}
		rel, err := filepath.Rel(sourceRoot, path)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		testkitgo.WriteFile(t, filepath.Join(fixtureRoot, rel), string(content))
		return nil
	})
	if err != nil {
		t.Fatalf("copy generated proto fixture: %v", err)
	}
}

func lifecycleFixtureManifest(name string) scenario.ServiceManifest {
	return scenario.ServiceManifest{
		Version: "1.0.0",
		Service: scenario.ServiceMetadata{
			Name:        name,
			DisplayName: "Lifecycle " + name,
			Description: "Lifecycle validation fixture",
			Version:     "0.1.0",
		},
		Ports: map[string]scenario.Port{
			"api": {
				EnvVar: "API_PORT",
				Range:  "22000-22010",
			},
		},
		Components: map[string]scenario.Component{
			"api": {
				Role:  "api",
				Build: scenario.ComponentBuild{Kind: "go_module", Dir: "api", Output: "api/mock-api"},
				Run:   scenario.ComponentRun{Argv: []string{"{{bin.api}}"}, CWD: "api", Port: "api"},
			},
		},
		Lifecycle: scenario.Lifecycle{
			Version: "2.0.0",
			Health: &scenario.HealthConfig{
				Checks: []scenario.HealthCheck{
					{
						Name:     "api",
						Type:     "http",
						Target:   "http://127.0.0.1:${API_PORT}/health",
						Critical: true,
						Timeout:  1000,
					},
				},
				StartupGracePeriod: 250,
				Timeout:            5000,
				Interval:           250,
			},
			Setup:   scenario.Phase{},
			Develop: scenario.Phase{},
		},
	}
}
