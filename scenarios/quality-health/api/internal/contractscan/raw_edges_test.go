package contractscan

import (
	"strings"
	"testing"
)

func TestRawEdgeExtractorFindsOnlyDirectCrossScenarioAddresses(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{}}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{"ports":{"api":{"port":18234}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import "net/http"
func calls() {
 http.Get("http://127.0.0.1:18234/api/v1")
 http.Post("https://third-party.example/v1", "application/json", nil)
 http.NewRequest("GET", "http://localhost:18123/own", nil)
 http.Get(destination)
}`)
	edges, err := rawEdgeExtractor(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 {
		t.Fatalf("edges = %+v, want only the peer-addressed direct call", edges)
	}
	if edges[0].Target != "peer" || edges[0].Transport != "http" || edges[0].Dependency != "declared" {
		t.Fatalf("edge = %+v", edges[0])
	}
}

func TestRawEdgeExtractorScopesLocalStringEvidenceToItsCallFunction(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{"ports":{"api":{"port":18234}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import "net/http"
const destination = "http://127.0.0.1:18234/from-package"
func unrelated() {
	destination := "http://127.0.0.1:18234/from-unrelated-function"
	_ = destination
}
func directLocalEvidence() {
	destination := "http://127.0.0.1:18234/from-call-function"
	http.Get(destination)
}
func parameterShadowsGlobal(destination string) {
	http.Get(destination)
}
func reassignmentInvalidatesStaticEvidence() {
	destination := "http://127.0.0.1:18234/from-first-write"
	destination = "http://third-party.example/after-reassignment"
	http.Get(destination)
}
`)
	edges, err := rawEdgeExtractor(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" {
		t.Fatalf("edges = %+v, want only the same-function literal flow", edges)
	}
}

func TestRawEdgeExtractorLeavesResolverCallsitesToResolverInventory(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{"ports":{"api":{"port":18234}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import "context"
func calls(ctx context.Context) { resolver.ResolveScenarioURLDefault(ctx, "peer") }`)
	edges, err := rawEdgeExtractor(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("resolver-owned edges duplicated: %+v", edges)
	}
}

func TestRawEdgeExtractorFindsExplicitEventsAndScenarioRunners(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{}}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{"ports":{"api":{"port":18234}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import "os/exec"
type Event struct { TargetScenario string }
func calls() {
 bus.Publish(Event{TargetScenario: "peer"})
	bus.Publish(Event{TargetScenario: "caller"})
 runner.RunScenario("peer")
 exec.Command("vrooli", "scenario", "run", "peer")
	exec.Command("vrooli", "scenario", "port", "peer")
 exec.Command("python", "peer")
 bus.Publish(Event{})
}`)
	edges, err := rawEdgeExtractor(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 4 {
		t.Fatalf("edges = %+v, want explicit event, runner, CLI invocation, and CLI port lookup targets", edges)
	}
	want := map[string]bool{"event": false, "runner": false, "subprocess": false}
	for _, edge := range edges {
		if edge.Target != "peer" {
			t.Fatalf("unexpected target: %+v", edge)
		}
		if _, ok := want[edge.Transport]; ok {
			want[edge.Transport] = true
		} else {
			t.Fatalf("unexpected transport: %+v", edge)
		}
	}
	for transport, found := range want {
		if !found {
			t.Errorf("missing %s edge: %+v", transport, edges)
		}
	}
}

func TestRawEdgeExtractorRecognizesSubprocessURLs(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{"ports":{"api":{"port":18234}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/runner.go", `package api
import "os/exec"
func call() { exec.Command("curl", "http://localhost:18234/api/v1") }`)
	edges, err := rawEdgeExtractor(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Transport != "subprocess" || edges[0].Dependency != "missing" {
		t.Fatalf("edges = %+v", edges)
	}
}

func TestRawEdgeExtractorFindsScenarioPortLookupWrappedInShellCommand(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/runner.go", `package api
import "os/exec"
func call() {
	command := "vrooli scenario port research-assistant api 2>/dev/null"
	exec.Command("bash", "-c", command)
}`)
	edges, err := rawEdgeExtractor(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "research-assistant" || edges[0].Transport != "subprocess" || edges[0].Dependency != "missing" {
		t.Fatalf("shell-wrapped scenario port lookup edges = %+v", edges)
	}
}

func TestDeclaredScenarioAPIPortsRejectAmbiguousOwners(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/alpha/.vrooli/service.json", `{"ports":{"api":{"port":18234}}}`)
	writeScanFixture(t, root, "scenarios/beta/.vrooli/service.json", `{"ports":{"api":{"port":18234}}}`)
	if _, err := declaredAPIPorts(root); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("duplicate port error = %v", err)
	}
}

func TestRawAddressesResolveOnlyWithinTheCallScope(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{}}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{"ports":{"api":{"port":18234}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/calls.go", `package caller
 const addr="http://localhost:18234"
 func run(){
   unused.Show(addr)
   for _,addr:=range incoming {http.Get(addr)}
   func(addr string) { http.Get(addr) }("external")
   http.NewRequestWithContext(ctx, "GET", addr, nil)
   shell := "vrooli scenario port first"
   exec.CommandContext(ctx, "tool", shell, addr)
   exec.CommandContext()
   exec.Command("vrooli","scenario","run")
   exec.CommandContext(ctx,"vrooli","scenario","call")
 }`)
	edges, err := rawEdgeExtractor(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 2 {
		t.Fatalf("want the direct address and subprocess only, got %+v", edges)
	}
	byTransport := map[string]string{}
	for _, edge := range edges {
		byTransport[edge.Transport] = edge.Target
	}
	if byTransport["subprocess"] != "peer" || byTransport["http"] != "peer" {
		t.Fatalf("wrong targets %+v", byTransport)
	}
}
