package contractscan

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func writeScanFixture(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasCode(findings []Finding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestContractScanPositiveFixture(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/clean/clean.go", "package clean\n")
	findings, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("clean fixture findings = %+v", findings)
	}
}

func TestPersonalAbsolutePathNegativeFixture(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/drift/drift.go", "package drift\nconst path = \"/home/alice/Vrooli\"\n")
	findings, _ := Scan(root)
	if !hasCode(findings, "QUALITY_PERSONAL_ABSOLUTE_PATHS") {
		t.Fatalf("expected personal path finding, got %+v", findings)
	}
}

func TestRuntimeHomeNegativeAndAnnotationFixture(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/drift/drift.go", "package drift\nimport \"path/filepath\"\nfunc f(home string) string { return filepath.Join(home, \".vrooli\", \"logs\") }\n")
	findings, _ := Scan(root)
	if !hasCode(findings, "QUALITY_NO_RUNTIME_HOME_LITERALS") {
		t.Fatalf("expected runtime-home finding, got %+v", findings)
	}
	writeScanFixture(t, root, "internal/drift/ok.go", "package drift\nimport \"path/filepath\"\nfunc f(home string) string { return filepath.Join(home, \".vrooli\") // repo-contract:project-config\n}\n")
}

func TestAdoptionNegativeFixture(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/drift/drift.go", "package drift\nfunc findRepoRoot(path string) string { return path }\n")
	findings, _ := Scan(root)
	if !hasCode(findings, "QUALITY_ADOPTION_RULES_ALIGNMENT") {
		t.Fatalf("expected adoption finding, got %+v", findings)
	}
}

func TestHostInventoryNegativeFixture(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/drift/drift.go", "package drift\nimport \"os\"\nfunc f() []byte { data, _ := os.ReadFile(\"/proc/meminfo\"); return data }\n")
	findings, _ := Scan(root)
	if !hasCode(findings, "QUALITY_HOST_INVENTORY_AUTHORITY") {
		t.Fatalf("expected host inventory finding, got %+v", findings)
	}
}

func TestBoundaryGraphTracksCrossScenarioAndDynamicTargets(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{}}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import "context"
func call(ctx context.Context) {
 resolver.ResolveScenarioURLDefault(ctx, "peer")
 resolver.ResolveScenarioURLDefault(ctx, target)
 resolver.ResolveScenarioURLDefault(ctx, "caller")
}`)
	writeScanFixture(t, root, "scenarios/caller/api/generated/generated.go", `package generated
import "context"
func generated(ctx context.Context) { resolver.ResolveScenarioURLDefault(ctx, "generated-peer") }`)
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 2 {
		t.Fatalf("edges = %+v, want literal peer and visible dynamic target only", graph.Edges)
	}
	if graph.Edges[0].Target != "peer" || graph.Edges[0].Dependency != "declared" {
		t.Fatalf("literal edge = %+v", graph.Edges[0])
	}
	if graph.Edges[1].TargetKind != "dynamic" || graph.Edges[1].Target != "unknown" {
		t.Fatalf("dynamic edge = %+v", graph.Edges[1])
	}
	if len(graph.Cohorts) == 0 || graph.Cohorts[0].Owner != "caller" {
		t.Fatalf("expected owner-grouped migration cohorts, got %+v", graph.Cohorts)
	}
	findings, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_DYNAMIC_TARGET_UNKNOWN") {
		t.Fatalf("expected dynamic target finding, got %+v", findings)
	}
}

func TestBoundaryGraphFlagsUndeclaredPeerAndIgnoresTests(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import "context"
func call(ctx context.Context) { resolver.ResolveScenarioURLDefault(ctx, "peer") }`)
	writeScanFixture(t, root, "scenarios/caller/api/client_test.go", `package api
func test() { resolver.ResolveScenarioURLDefault(ctx, "test-peer") }`)
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 1 || graph.Edges[0].Target != "peer" || graph.Edges[0].Dependency != "missing" {
		t.Fatalf("graph = %+v", graph)
	}
	findings, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_UNDECLARED_SCENARIO_DEPENDENCY") {
		t.Fatalf("expected dependency finding, got %+v", findings)
	}
}

func TestManifestDependencyModeRequiresExplicitBoolean(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"required-peer":{"required":true},"optional-peer":{"required":false},"legacy-peer":{}}}}`)
	for target, want := range map[string]string{"required-peer": "required", "optional-peer": "optional", "legacy-peer": "unknown", "missing-peer": "unknown"} {
		if got := manifestDependencyMode(root, "caller", target); got != want {
			t.Errorf("manifestDependencyMode(%q) = %q, want %q", target, got, want)
		}
	}
	if !manifestDeclares(root, "caller", "legacy-peer") {
		t.Fatal("legacy key is declared even without required/optional semantics")
	}
}

func TestBoundaryGraphRecordsSingleTargetStaticOverrideFallback(t *testing.T) {
	for _, tc := range []struct {
		name      string
		calls     string
		wantEnv   string
		wantMode  string
		wantEdges int
	}{
		{
			name:      "one logical target",
			calls:     `resolver.ResolveScenarioURLDefault(ctx, "offer-desk")`,
			wantEnv:   "OFFER_DESK_API_BASE_URL",
			wantMode:  "resolver-static-override-fallback",
			wantEdges: 1,
		},
		{
			name:      "same static resolver used for another target",
			calls:     "resolver.ResolveScenarioURLDefault(ctx, \"offer-desk\")\nresolver.ResolveScenarioURLDefault(ctx, \"other-peer\")",
			wantEnv:   "",
			wantMode:  "resolver-default",
			wantEdges: 2,
		},
		{
			name:      "resolver escapes to an untracked helper",
			calls:     "consumeResolver(resolver)\nresolver.ResolveScenarioURLDefault(ctx, \"offer-desk\")",
			wantEnv:   "",
			wantMode:  "resolver-default",
			wantEdges: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"offer-desk":{"required":false},"other-peer":{"required":false}}}}`)
			writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import "context"
import "os"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
func call(ctx context.Context) {
	resolver := discovery.NewResolverWithOptionalStaticOverride(os.Getenv("OFFER_DESK_API_BASE_URL"))
	`+tc.calls+`
}`)
			graph, err := BuildBoundaryGraph(root)
			if err != nil {
				t.Fatal(err)
			}
			if len(graph.Edges) != tc.wantEdges {
				t.Fatalf("edges = %+v, want %d", graph.Edges, tc.wantEdges)
			}
			for _, edge := range graph.Edges {
				if edge.StaticOverrideEnv != tc.wantEnv || edge.AddressingMode != tc.wantMode {
					t.Fatalf("edge addressing = %q env=%q, want %q env=%q", edge.AddressingMode, edge.StaticOverrideEnv, tc.wantMode, tc.wantEnv)
				}
			}
		})
	}
}

func TestBoundaryGraphMapsResolverURLIntoGeneratedConnectClient(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{}}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import (
 "context"
 peerconnect "github.com/vrooli/proto/gen/go/peer/v1/peer_connect"
)
func call(ctx context.Context) {
 baseURL, _ := resolver.ResolveScenarioURLDefault(ctx, "peer")
 peerconnect.NewPeerServiceClient(httpClient, baseURL)
}`)
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 1 {
		t.Fatalf("edges = %+v", graph.Edges)
	}
	edge := graph.Edges[0]
	if edge.Contract != "proto" || edge.Transport != "connect" || !strings.Contains(edge.Schema, "peer_connect#NewPeerServiceClient") {
		t.Fatalf("generated client linkage = %+v", edge)
	}
}

func TestBoundaryGraphMapsResolverThroughTypedStructFieldHelper(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/code-facts/.vrooli/service.json", `{"dependencies":{"scenarios":{"ai-gateway":{"required":true}}}}`)
	writeScanFixture(t, root, "scenarios/code-facts/api/internal/retrieval/gateway_embeddings.go", `package retrieval
import (
 "context"
 "connectrpc.com/connect"
 "github.com/vrooli/api-core/discovery"
 inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
)
type Embedder struct { ResolveURL func(context.Context) (string, error); Client connect.HTTPClient }
func NewEmbedder() *Embedder { return &Embedder{ResolveURL: func(ctx context.Context) (string, error) { return discovery.ResolveScenarioURLDefault(ctx, "ai-gateway") }} }
func (e *Embedder) client(ctx context.Context) { baseURL, _ := e.ResolveURL(ctx); inferenceconnect.NewInferenceServiceClient(e.Client, baseURL) }
func unrelated() { inferenceconnect.NewInferenceServiceClient(http.DefaultClient, "https://third-party.example") }
`)
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 1 {
		t.Fatalf("edges = %+v", graph.Edges)
	}
	edge := graph.Edges[0]
	if edge.Contract != "proto" || edge.Transport != "connect" || !strings.Contains(edge.Schema, "inference_v1connect#NewInferenceServiceClient") {
		t.Fatalf("typed field-helper flow = %+v", edge)
	}
}

func TestBoundaryGraphMapsResolverThroughCrossFileTypedStructField(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/code-facts/.vrooli/service.json", `{"dependencies":{"scenarios":{"ai-gateway":{"required":true}}}}`)
	writeScanFixture(t, root, "scenarios/code-facts/api/internal/gateway/constructor.go", `package gateway
import ("context"; "github.com/vrooli/api-core/discovery")
type Embedder struct { ResolveURL func(context.Context) (string, error) }
func NewEmbedder() *Embedder { return &Embedder{ResolveURL: func(ctx context.Context) (string, error) { return discovery.ResolveScenarioURLDefault(ctx, "ai-gateway") }} }
`)
	writeScanFixture(t, root, "scenarios/code-facts/api/internal/gateway/client.go", `package gateway
import (
 "context"
 "net/http"
 inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
)
func (e *Embedder) client(ctx context.Context) { baseURL, _ := e.ResolveURL(ctx); inferenceconnect.NewInferenceServiceClient(http.DefaultClient, baseURL) }
type Unrelated struct { ResolveURL func(context.Context) (string, error) }
func (e *Unrelated) client(ctx context.Context) { baseURL, _ := e.ResolveURL(ctx); inferenceconnect.NewInferenceServiceClient(http.DefaultClient, baseURL) }
`)
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 1 {
		t.Fatalf("edges = %+v", graph.Edges)
	}
	edge := graph.Edges[0]
	if edge.Contract != "proto" || edge.Transport != "connect" || !strings.Contains(edge.Schema, "inference_v1connect#NewInferenceServiceClient") {
		t.Fatalf("cross-file typed field flow = %+v", edge)
	}
}

func TestBoundaryGraphDoesNotLinkCrossFileClientOnUnrelatedReceiver(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/code-facts/api/gateway/constructor.go", `package gateway
import ("context"; "github.com/vrooli/api-core/discovery")
type Embedder struct { ResolveURL func(context.Context) (string, error) }
func NewEmbedder() *Embedder { return &Embedder{ResolveURL: func(ctx context.Context) (string, error) { return discovery.ResolveScenarioURLDefault(ctx, "ai-gateway") }} }
`)
	writeScanFixture(t, root, "scenarios/code-facts/api/gateway/client.go", `package gateway
import ("context"; "net/http"; inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect")
type Other struct { ResolveURL func(context.Context) (string, error) }
func (e *Other) client(ctx context.Context) { baseURL, _ := e.ResolveURL(ctx); inferenceconnect.NewInferenceServiceClient(http.DefaultClient, baseURL) }
`)
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 1 || graph.Edges[0].Contract != "unknown" || graph.Edges[0].Transport != "unknown" {
		t.Fatalf("unrelated receiver was linked: %+v", graph.Edges)
	}
}

func TestHardcodedScenarioAddressFindingExcludesOwnPortAndTests(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"ports":{"api":{"port":18123}}}`)
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{"ports":{"api":{"port":18234}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.ts", `const own = "http://localhost:18123";
const peer = "http://127.0.0.1:18234/api"; // http://localhost:18234 is only an example`)
	writeScanFixture(t, root, "scenarios/caller/api/client_test.go", `const peer = "http://localhost:18234"`)
	writeScanFixture(t, root, "scenarios/caller/ui/src/__tests__/client.test.ts", `fetch("http://127.0.0.1:18234/api")`)
	writeScanFixture(t, root, "scenarios/caller/tmp/baseline.json", `{"url":"http://127.0.0.1:18234/api"}`)
	writeScanFixture(t, root, "scenarios/caller/ui/src/snapshots/client.snapshot.ts", `fetch("http://127.0.0.1:18234/api")`)
	findings, err := hardcodedScenarioAddressFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Code != "INTEROP_HARDCODED_SCENARIO_ADDRESS" {
		t.Fatalf("findings = %+v", findings)
	}
	if findings[0].Location != "scenarios/caller/api/client.ts:2" {
		t.Fatalf("location = %q", findings[0].Location)
	}
}

func TestBoundaryReadinessGateIncludesHardcodedAddressDrift(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/peer/.vrooli/service.json", `{"ports":{"api":{"port":23456}}}`)
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{"required":true}}}}`)
	writeScanFixture(t, root, "scenarios/caller/ui/client.ts", `fetch("http://127.0.0.1:23456/api")`)
	findings, err := BoundaryReadinessFindings(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(findings, "INTEROP_HARDCODED_SCENARIO_ADDRESS") {
		t.Fatalf("readiness findings omit hard-coded peer address: %+v", findings)
	}
}

func TestBoundaryPolicyDetectsUntypedProtoAndMissingRecoveryButAllowsJustifiedREST(t *testing.T) {
	bad := Edge{ID: "scenarios/caller/api/client.go:9", Caller: "caller", Target: "peer", TargetKind: "scenario", Contract: "proto", Transport: "rest", Authentication: "unknown", Dependency: "declared", RecoveryPolicy: "unknown", Disposition: "unreviewed"}
	findings := BoundaryFindings([]Edge{bad})
	for _, code := range []string{"INTEROP_PROTO_TRANSPORT_UNTYPED", "INTEROP_CONTRACT_SCHEMA_MISSING", "INTEROP_RECOVERY_POLICY_MISSING", "INTEROP_AUTH_POLICY_MISSING", "INTEROP_BOUNDARY_UNREVIEWED"} {
		if !hasCode(findings, code) {
			t.Fatalf("expected %s, got %+v", code, findings)
		}
	}
	allowed := bad
	allowed.Contract = "rest_exception"
	allowed.Transport = "rest"
	allowed.RESTReason = "ops_probe"
	allowed.RecoveryPolicy = "degrade"
	allowed.Authentication = "public"
	allowed.DependencyMode = "required"
	allowed.ManifestDependencyMode = "required"
	allowed.Disposition = "reviewed_exception"
	allowed.Owner = "quality-health"
	allowed.Rationale = "Standard lifecycle probe must remain reachable without generated clients."
	allowed.Evidence = "docs/internal/platform/interoperability/FLEET-GRAPH.md"
	findings = BoundaryFindings([]Edge{allowed})
	if hasCode(findings, "INTEROP_PROTO_TRANSPORT_UNTYPED") || hasCode(findings, "INTEROP_RECOVERY_POLICY_MISSING") || hasCode(findings, "INTEROP_AUTH_POLICY_MISSING") || hasCode(findings, "INTEROP_DEPENDENCY_SEMANTICS_UNKNOWN") || hasCode(findings, "INTEROP_BOUNDARY_UNREVIEWED") || hasCode(findings, "INTEROP_EXCEPTION_EVIDENCE_MISSING") {
		t.Fatalf("justified REST exception should be accepted: %+v", findings)
	}
	allowed.RESTReason = "unrecognized"
	if !hasCode(BoundaryFindings([]Edge{allowed}), "INTEROP_REST_REASON_INVALID") {
		t.Fatal("unknown REST reason must remain blocked")
	}
	untyped := allowed
	untyped.Contract = "unknown"
	untyped.RESTReason = "ops_probe"
	if !hasCode(BoundaryFindings([]Edge{untyped}), "INTEROP_CONTRACT_UNKNOWN") {
		t.Fatal("unknown contract must remain blocked")
	}
	untyped.Contract = "something-typed"
	if !hasCode(BoundaryFindings([]Edge{untyped}), "INTEROP_CONTRACT_UNKNOWN") {
		t.Fatal("arbitrary contract label must remain blocked")
	}
}

func TestBuildCohortsGroupsExactOpenEdgesByCallerAndPattern(t *testing.T) {
	edges := []Edge{
		{ID: "a.go:1", Caller: "caller", Target: "peer", TargetKind: "scenario", Dependency: "missing", Contract: "unknown", Authentication: "unknown", RecoveryPolicy: "unknown", Disposition: "unreviewed"},
		{ID: "a.go:2", Caller: "caller", Target: "peer", TargetKind: "scenario", Dependency: "missing", Contract: "unknown", Authentication: "unknown", RecoveryPolicy: "unknown", Disposition: "unreviewed"},
	}
	cohorts := buildCohorts(edges)
	var dependency *Cohort
	for i := range cohorts {
		if cohorts[i].Kind == "dependency_parity" {
			dependency = &cohorts[i]
		}
	}
	if dependency == nil || dependency.Owner != "caller" || dependency.WorkstreamOwner != "E05/lifecycle-recovery-owner" || dependency.Target != "peer" || dependency.Status != "open" || len(dependency.Edges) != 2 || len(dependency.Acceptance) == 0 {
		t.Fatalf("dependency cohort = %+v", dependency)
	}
	if got := workstreamOwner("contract_transport"); got != "E04/connect-migration-owner" {
		t.Fatalf("contract transport workstream owner = %q", got)
	}
	if got := workstreamOwner("target_resolution"); got != "E02/discovery-owner" {
		t.Fatalf("target resolution workstream owner = %q", got)
	}
	if got := workstreamOwner("recovery_policy"); got != "E05/lifecycle-recovery-owner" {
		t.Fatalf("recovery policy workstream owner = %q", got)
	}
}

func TestNotificationParityFindingsRouteToE03(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/demo/.vrooli/notifications.json", `{"appDelivery":false,"categories":[]}`)
	findings, err := BoundaryReadinessFindings(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings {
		if finding.Code == "INTEROP_NOTIFICATION_EMITTER_MISSING" {
			if owner := FindingWorkstreamOwner(finding.Code); owner != "E03/notification-owner" {
				t.Fatalf("notification finding workstream = %q", owner)
			}
			return
		}
	}
	t.Fatalf("notification drift finding not produced: %+v", findings)
}

func TestBoundaryPolicyOverlayPreservesDispositionAndRejectsOrphans(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{"peer":{}}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import "context"
func call(ctx context.Context) { resolver.ResolveScenarioURLDefault(ctx, "peer") }`)
	base, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(base.Edges) != 1 {
		t.Fatalf("base edges = %+v", base.Edges)
	}
	policy := boundaryPolicyDocument{Version: 2, Policies: []BoundaryPolicy{{ID: base.Edges[0].ID, Contract: "proto", Schema: "peer.v1.PeerService/Call", Transport: "connect", Authentication: "service_token", DependencyMode: "required", RecoveryPolicy: "bounded_retry_reresolve", Disposition: "migrated", Owner: "caller", Evidence: "scenarios/caller/api/client_test.go"}}}
	data, _ := json.Marshal(policy)
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-boundary-policy.json", string(data))
	merged, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if merged.Edges[0].Disposition != "migrated" || merged.Edges[0].Transport != "connect" {
		t.Fatalf("policy lost during refresh: %+v", merged.Edges[0])
	}
	policy.Policies[0].Authentication = "trusted-by-owner"
	data, _ = json.Marshal(policy)
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-boundary-policy.json", string(data))
	if _, err := BuildBoundaryGraph(root); err == nil || !strings.Contains(err.Error(), "authentication must use a recognized taxonomy") {
		t.Fatalf("arbitrary auth overlay error = %v", err)
	}
	policy.Policies[0].Authentication = "service_token"
	policy.Policies[0].ID = "scenarios/caller/api/removed.go:1:1"
	data, _ = json.Marshal(policy)
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-boundary-policy.json", string(data))
	if _, err := BuildBoundaryGraph(root); err == nil || !strings.Contains(err.Error(), "no current source edge") {
		t.Fatalf("orphan overlay error = %v", err)
	}
}

func TestExternalTargetDispositionExemptsOnlyLocalDependencyAndKeepsRESTExceptionReviewed(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{}}}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"

type scenarioURLResolver interface {
	ResolveScenarioURLDefault(context.Context, string) (string, error)
}

const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"

func call(ctx context.Context) { resolveRemoteSearch(ctx, configuredRemoteSearchResolver()) }
func configuredRemoteSearchResolver() scenarioURLResolver {
	return discovery.NewResolverWithOptionalStaticOverride(os.Getenv(remoteSearchBaseURLEnv))
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	resolver.ResolveScenarioURLDefault(ctx, "remote-search")
}`)
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 1 || graph.Edges[0].Dependency != "missing" {
		t.Fatalf("source edge = %+v", graph.Edges)
	}
	id := graph.Edges[0].ID
	policy := boundaryPolicyDocument{
		Version:         2,
		Policies:        []BoundaryPolicy{{ID: id, Contract: "rest_exception", Transport: "rest", RESTReason: "externally_owned_contract", Authentication: "external_requirement_unknown", CallerAuthentication: "no_credentials_sent", DependencyMode: "optional", RecoveryPolicy: "fail_fast", Disposition: "reviewed_exception", Owner: "caller", Rationale: "A separately deployed Vrooli capability owns this legacy JSON shape; it has no local generated contract to consume.", Evidence: "scenarios/caller/api/client_test.go"}},
		ExternalTargets: []ExternalTargetDisposition{{ID: id, ConfigEnv: "REMOTE_SEARCH_API_BASE_URL", DependencyMode: "optional", Owner: "caller", Rationale: "The deployment config provides this external target.", Evidence: "scenarios/caller/api/client_test.go"}},
	}
	data, _ := json.Marshal(policy)
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-boundary-policy.json", string(data))
	graph, err = BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if edge := graph.Edges[0]; edge.TargetKind != "external" || edge.Dependency != "external" || edge.AddressingMode != "configurable-static" || edge.ManifestDependencyMode != "not_applicable" || edge.ExternalAddressing == nil {
		t.Fatalf("external target classification = %+v", edge)
	}
	if findings := BoundaryFindings(graph.Edges); len(findings) != 0 {
		if !hasCode(findings, "INTEROP_AUTH_POLICY_MISSING") || len(findings) != 1 {
			t.Fatalf("external auth uncertainty must remain an explicit readiness finding: %+v", findings)
		}
	}
	local := graph.Edges[0]
	local.TargetKind = "scenario"
	if !hasCode(BoundaryFindings([]Edge{local}), "INTEROP_EXTERNAL_CONTRACT_TARGET_INVALID") {
		t.Fatal("externally_owned_contract must not authorize a local scenario boundary")
	}
}

func TestExternalTargetDispositionRequiresConfigToReachBoundaryResolver(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		extra  map[string]string
	}{
		{
			name: "unrelated environment read",
			source: `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"
type scenarioURLResolver interface { ResolveScenarioURLDefault(context.Context, string) (string, error) }
const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"
func call(ctx context.Context) { resolveRemoteSearch(ctx, configuredRemoteSearchResolver()) }
func configuredRemoteSearchResolver() scenarioURLResolver {
	_ = os.Getenv("OTHER_SERVICE_BASE_URL")
	return discovery.DefaultResolver()
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	resolver.ResolveScenarioURLDefault(ctx, "remote-search")
}`,
		},
		{
			name: "environment value does not reach static resolver",
			source: `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"
type scenarioURLResolver interface { ResolveScenarioURLDefault(context.Context, string) (string, error) }
const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"
func call(ctx context.Context) { resolveRemoteSearch(ctx, configuredRemoteSearchResolver()) }
func configuredRemoteSearchResolver() scenarioURLResolver {
	staticURL := os.Getenv(remoteSearchBaseURLEnv)
	if staticURL != "" { return discovery.NewStaticResolver("https://wrong.example") }
	return discovery.DefaultResolver()
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	resolver.ResolveScenarioURLDefault(ctx, "remote-search")
}`,
		},
		{
			name: "static resolver factory does not feed the boundary",
			source: `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"
type scenarioURLResolver interface { ResolveScenarioURLDefault(context.Context, string) (string, error) }
const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"
func call(ctx context.Context) { resolveRemoteSearch(ctx, discovery.DefaultResolver()) }
func configuredRemoteSearchResolver() scenarioURLResolver {
	staticURL := os.Getenv(remoteSearchBaseURLEnv)
	return discovery.NewStaticResolver(staticURL)
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	resolver.ResolveScenarioURLDefault(ctx, "remote-search")
}`,
		},
		{
			name: "configured value is overwritten before construction",
			source: `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"
type scenarioURLResolver interface { ResolveScenarioURLDefault(context.Context, string) (string, error) }
const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"
func call(ctx context.Context) { resolveRemoteSearch(ctx, configuredRemoteSearchResolver()) }
func configuredRemoteSearchResolver() scenarioURLResolver {
	if staticURL := os.Getenv(remoteSearchBaseURLEnv); staticURL != "" {
		staticURL = "http://localhost:1234"
		return discovery.NewStaticResolver(staticURL)
	}
	return discovery.DefaultResolver()
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	resolver.ResolveScenarioURLDefault(ctx, "remote-search")
}`,
		},
		{
			name: "environment read inside discarded closure",
			source: `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"
type scenarioURLResolver interface { ResolveScenarioURLDefault(context.Context, string) (string, error) }
const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"
func call(ctx context.Context) { resolveRemoteSearch(ctx, configuredRemoteSearchResolver()) }
func configuredRemoteSearchResolver() scenarioURLResolver {
	if staticURL := func() string { _ = os.Getenv(remoteSearchBaseURLEnv); return "https://wrong.example" }(); staticURL != "" {
		return discovery.NewStaticResolver(staticURL)
	}
	return discovery.DefaultResolver()
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	resolver.ResolveScenarioURLDefault(ctx, "remote-search")
}`,
		},
		{
			name: "factory name is shadowed by local closure",
			source: `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"
type scenarioURLResolver interface { ResolveScenarioURLDefault(context.Context, string) (string, error) }
const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"
func call(ctx context.Context) {
	configuredRemoteSearchResolver := func() scenarioURLResolver { return discovery.DefaultResolver() }
	resolveRemoteSearch(ctx, configuredRemoteSearchResolver())
}
func configuredRemoteSearchResolver() scenarioURLResolver {
	if staticURL := os.Getenv(remoteSearchBaseURLEnv); staticURL != "" {
		return discovery.NewStaticResolver(staticURL)
	}
	return discovery.DefaultResolver()
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	resolver.ResolveScenarioURLDefault(ctx, "remote-search")
}`,
		},
		{
			name: "resolver parameter is shadowed at the boundary",
			source: `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"
type scenarioURLResolver interface { ResolveScenarioURLDefault(context.Context, string) (string, error) }
const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"
func call(ctx context.Context) { resolveRemoteSearch(ctx, configuredRemoteSearchResolver()) }
func configuredRemoteSearchResolver() scenarioURLResolver {
	if staticURL := os.Getenv(remoteSearchBaseURLEnv); staticURL != "" {
		return discovery.NewStaticResolver(staticURL)
	}
	return discovery.DefaultResolver()
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	{ resolver := discovery.DefaultResolver(); resolver.ResolveScenarioURLDefault(ctx, "remote-search") }
}`,
		},
		{
			name: "platform-specific resolver implementation",
			source: `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"
type scenarioURLResolver interface { ResolveScenarioURLDefault(context.Context, string) (string, error) }
const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"
func call(ctx context.Context) { resolveRemoteSearch(ctx, configuredRemoteSearchResolver()) }
func configuredRemoteSearchResolver() scenarioURLResolver {
	if staticURL := os.Getenv(remoteSearchBaseURLEnv); staticURL != "" {
		return discovery.NewStaticResolver(staticURL)
	}
	return discovery.DefaultResolver()
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	resolver.ResolveScenarioURLDefault(ctx, "remote-search")
}`,
			extra: map[string]string{"client_windows.go": `package api
import "github.com/vrooli/vrooli/packages/api-core/discovery"
func configuredRemoteSearchResolver() scenarioURLResolver { return discovery.DefaultResolver() }
`},
		},
		{
			name: "custom build-tag resolver implementation",
			source: `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"
type scenarioURLResolver interface { ResolveScenarioURLDefault(context.Context, string) (string, error) }
const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"
func call(ctx context.Context) { resolveRemoteSearch(ctx, configuredRemoteSearchResolver()) }
func configuredRemoteSearchResolver() scenarioURLResolver {
	if staticURL := os.Getenv(remoteSearchBaseURLEnv); staticURL != "" {
		return discovery.NewStaticResolver(staticURL)
	}
	return discovery.DefaultResolver()
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	resolver.ResolveScenarioURLDefault(ctx, "remote-search")
}`,
			extra: map[string]string{"client_custom.go": `//go:build deployment

package api
import "github.com/vrooli/vrooli/packages/api-core/discovery"
func configuredRemoteSearchResolver() scenarioURLResolver { return discovery.DefaultResolver() }
`},
		},
		{
			name: "unrelated callsite supplies local discovery",
			source: `package api
import "context"
import "github.com/vrooli/vrooli/packages/api-core/discovery"
import "os"
type scenarioURLResolver interface { ResolveScenarioURLDefault(context.Context, string) (string, error) }
const remoteSearchBaseURLEnv = "REMOTE_SEARCH_API_BASE_URL"
func call(ctx context.Context) { resolveRemoteSearch(ctx, discovery.DefaultResolver()) }
func decoy(ctx context.Context) { resolveRemoteSearch(ctx, configuredRemoteSearchResolver()) }
func configuredRemoteSearchResolver() scenarioURLResolver {
	if staticURL := os.Getenv(remoteSearchBaseURLEnv); staticURL != "" {
		return discovery.NewStaticResolver(staticURL)
	}
	return discovery.DefaultResolver()
}
func resolveRemoteSearch(ctx context.Context, resolver scenarioURLResolver) {
	resolver.ResolveScenarioURLDefault(ctx, "remote-search")
}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeScanFixture(t, root, "scenarios/caller/.vrooli/service.json", `{"dependencies":{"scenarios":{}}}`)
			writeScanFixture(t, root, "scenarios/caller/api/client.go", tc.source)
			for path, source := range tc.extra {
				writeScanFixture(t, root, "scenarios/caller/api/"+path, source)
			}
			graph, err := BuildBoundaryGraph(root)
			if err != nil {
				t.Fatal(err)
			}
			policy := boundaryPolicyDocument{Version: 2, ExternalTargets: []ExternalTargetDisposition{{ID: graph.Edges[0].ID, ConfigEnv: "REMOTE_SEARCH_API_BASE_URL", DependencyMode: "optional", Owner: "caller", Rationale: "The deployment config provides this external target.", Evidence: "scenarios/caller/api/client_test.go"}}}
			data, _ := json.Marshal(policy)
			writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-boundary-policy.json", string(data))
			if _, err := BuildBoundaryGraph(root); err == nil || !strings.Contains(err.Error(), "lacks source proof") {
				t.Fatalf("unproven external target accepted, err = %v", err)
			}
		})
	}
}

func TestBoundaryPolicyRejectsUnknownAndArbitraryTaxonomyOrUnprovenMigration(t *testing.T) {
	valid := BoundaryPolicy{ID: "edge", Contract: "proto", Schema: "peer.v1.PeerService/Call", Transport: "connect", Authentication: "service_token", DependencyMode: "required", RecoveryPolicy: "bounded_retry_reresolve", Disposition: "migrated", Owner: "caller", Evidence: "scenarios/caller/api/client_test.go"}
	if err := validateBoundaryPolicy(valid); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*BoundaryPolicy)
	}{
		{"unknown contract", func(p *BoundaryPolicy) { p.Contract = "unknown" }},
		{"unreviewed contract", func(p *BoundaryPolicy) { p.Contract = "unreviewed" }},
		{"arbitrary contract", func(p *BoundaryPolicy) { p.Contract = "something-typed" }},
		{"unknown transport", func(p *BoundaryPolicy) { p.Transport = "unknown" }},
		{"arbitrary transport", func(p *BoundaryPolicy) { p.Transport = "raw-http" }},
		{"unknown auth", func(p *BoundaryPolicy) { p.Authentication = "unknown" }},
		{"unreviewed auth", func(p *BoundaryPolicy) { p.Authentication = "unreviewed" }},
		{"arbitrary auth", func(p *BoundaryPolicy) { p.Authentication = "trusted" }},
		{"unknown dependency semantics", func(p *BoundaryPolicy) { p.DependencyMode = "unreviewed" }},
		{"unknown recovery", func(p *BoundaryPolicy) { p.RecoveryPolicy = "unknown" }},
		{"unreviewed recovery", func(p *BoundaryPolicy) { p.RecoveryPolicy = "unreviewed" }},
		{"arbitrary recovery", func(p *BoundaryPolicy) { p.RecoveryPolicy = "retry forever" }},
		{"unreviewed disposition", func(p *BoundaryPolicy) { p.Disposition = "unreviewed" }},
		{"migrated without owner", func(p *BoundaryPolicy) { p.Owner = "" }},
		{"migrated without evidence", func(p *BoundaryPolicy) { p.Evidence = "" }},
		{"exception without rationale", func(p *BoundaryPolicy) { p.Disposition = "reviewed_exception"; p.Rationale = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := valid
			tc.mutate(&p)
			if err := validateBoundaryPolicy(p); err == nil {
				t.Fatalf("invalid policy passed: %+v", p)
			}
		})
	}
}

func TestBoundaryFindingsRequiresDependencySemanticsAndValidReviewedValues(t *testing.T) {
	base := Edge{ID: "edge", Caller: "caller", Target: "peer", TargetKind: "scenario", Contract: "proto", Schema: "peer.v1.PeerService/Call", Transport: "connect", Authentication: "service_token", Dependency: "declared", DependencyMode: "required", ManifestDependencyMode: "required", RecoveryPolicy: "bounded_retry_reresolve", Disposition: "migrated", Owner: "caller", Evidence: "scenarios/caller/api/client_test.go"}
	if findings := BoundaryFindings([]Edge{base}); len(findings) != 0 {
		t.Fatalf("complete migrated policy findings = %+v", findings)
	}
	base.DependencyMode = "unknown"
	base.RecoveryPolicy = "optimistic"
	base.Authentication = "trusted"
	findings := BoundaryFindings([]Edge{base})
	for _, code := range []string{"INTEROP_DEPENDENCY_SEMANTICS_UNKNOWN", "INTEROP_RECOVERY_POLICY_MISSING", "INTEROP_AUTH_POLICY_MISSING"} {
		if !hasCode(findings, code) {
			t.Fatalf("missing %s finding: %+v", code, findings)
		}
	}
	base.DependencyMode = "required"
	base.RecoveryPolicy = "bounded_retry_reresolve"
	base.Authentication = "service_token"
	base.Evidence = ""
	if !hasCode(BoundaryFindings([]Edge{base}), "INTEROP_MIGRATION_EVIDENCE_MISSING") {
		t.Fatal("migrated disposition without evidence passed")
	}
	base.Evidence = "scenarios/caller/api/client_test.go"
	base.ManifestDependencyMode = "optional"
	if !hasCode(BoundaryFindings([]Edge{base}), "INTEROP_DEPENDENCY_SEMANTICS_MISMATCH") {
		t.Fatal("reviewed dependency semantics that differ from the manifest passed")
	}
}

func TestRepositoryCoverageLedgerIsRequiredAndOpenClassesBlockReadiness(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interop.go", "package contractscan\n")
	if _, err := loadCoverageGaps(root); err == nil || !strings.Contains(err.Error(), "coverage policy") {
		t.Fatalf("repository with no coverage policy should fail closed: %v", err)
	}
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-boundary-policy.json", `{"version":2}`)
	if _, err := loadCoverageGaps(root); err == nil || !strings.Contains(err.Error(), "omits required gap IDs") {
		t.Fatalf("repository with no coverage ledger should fail closed: %v", err)
	}
	var gaps []CoverageGap
	for _, id := range requiredCoverageGapIDs {
		owner := "fleet-graph/E01"
		if id == "notification-publisher-language-alias" {
			owner = "E03/notification-owner"
		}
		gaps = append(gaps, CoverageGap{ID: id, Class: id, Owner: owner, Status: "open", Evidence: "docs/internal/platform/interoperability/FLEET-GRAPH.md", Acceptance: []string{"Add extractor and positive/negative fixtures"}})
	}
	doc := boundaryPolicyDocument{Version: 2, CoverageGaps: gaps}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-boundary-policy.json", string(data))
	findings, err := BoundaryReadinessFindings(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	notificationCoverage := 0
	for _, finding := range findings {
		if finding.Code == "INTEROP_EDGE_CLASS_COVERAGE_OPEN" {
			count++
		}
		if finding.Code == "INTEROP_NOTIFICATION_PUBLISHER_COVERAGE_OPEN" && FindingWorkstreamOwner(finding.Code) == "E03/notification-owner" {
			notificationCoverage++
		}
	}
	if count != len(requiredCoverageGapIDs)-1 || notificationCoverage != 1 {
		t.Fatalf("open coverage findings = %d E01 + %d E03, want %d E01 + 1 E03: %+v", count, notificationCoverage, len(requiredCoverageGapIDs)-1, findings)
	}
}

func TestRepositoryValidatedCoverageProofResolves(t *testing.T) {
	root, err := findRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	gaps, err := loadCoverageGaps(root)
	if err != nil {
		t.Fatalf("repository validated coverage proof: %v", err)
	}
	for _, gap := range gaps {
		if gap.ID == "python-client-and-wrapper" {
			if gap.Status != "validated" || gap.PositiveTest == "" || gap.NegativeTest == "" || gap.PositiveEdgeCount < 1 || gap.NegativeEdgeCount == nil || *gap.NegativeEdgeCount != 0 {
				t.Fatalf("validated Python proof lacks explicit positive/negative evidence: %+v", gap)
			}
			serialized, err := json.Marshal(gap)
			if err != nil {
				t.Fatal(err)
			}
			var projected map[string]any
			if err := json.Unmarshal(serialized, &projected); err != nil {
				t.Fatal(err)
			}
			if value, ok := projected["negative_edge_count"].(float64); !ok || value != 0 {
				t.Fatalf("validated graph proof lost explicit zero edge count: %s", serialized)
			}
			return
		}
	}
	t.Fatal("repository coverage ledger omitted validated Python coverage proof")
}

func TestValidatedPythonCoverageClassStopsBlockingReadiness(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interop.go", "package contractscan\n")
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/python_configured_edges.go", `package contractscan
func ExtractPythonConfiguredBoundaryEdges(root string) ([]Edge, error) { if root == "peer" { return []Edge{{}}, nil }; return nil, nil }
`)
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/python_configured_edges_test.go", `package contractscan
func TestPythonConfiguredWrapperTracesScenarioPortToHTTPRequest(t *testing.T) { edges, _ := ExtractPythonConfiguredBoundaryEdges("peer"); if len(edges) != 1 { t.Fatal("expected one peer") }; helper := func(ExtractPythonConfiguredBoundaryEdges func(string) ([]Edge, error)) { _, _ = ExtractPythonConfiguredBoundaryEdges("other") }; _ = helper }
func TestPythonConfiguredWrapperDoesNotInferPeersFromSameScenarioOrExternalEnv(t *testing.T) { edges, _ := ExtractPythonConfiguredBoundaryEdges("self"); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	var gaps []CoverageGap
	for _, id := range requiredCoverageGapIDs {
		owner := "fleet-graph/E01"
		status := "open"
		if id == "notification-publisher-language-alias" {
			owner = "E03/notification-owner"
		}
		if id == "python-client-and-wrapper" {
			status = "validated"
		}
		evidence := "scenarios/quality-health/api/internal/contractscan/python_configured_edges.go"
		if id == "python-client-and-wrapper" {
			evidence += ":ExtractPythonConfiguredBoundaryEdges; TestPythonConfiguredWrapperTracesScenarioPortToHTTPRequest; TestPythonConfiguredWrapperDoesNotInferPeersFromSameScenarioOrExternalEnv"
		}
		gap := CoverageGap{ID: id, Class: id, Owner: owner, Status: status, Evidence: evidence, Acceptance: []string{"Retain exact-source regression evidence"}}
		if id == "python-client-and-wrapper" {
			zero := 0
			gap.PositiveTest = "TestPythonConfiguredWrapperTracesScenarioPortToHTTPRequest"
			gap.NegativeTest = "TestPythonConfiguredWrapperDoesNotInferPeersFromSameScenarioOrExternalEnv"
			gap.PositiveEdgeCount = 1
			gap.NegativeEdgeCount = &zero
			gap.ProductionEdges = []CoverageEdgeExpectation{{ID: "fixture.py:1:1", Caller: "caller", Target: "peer", TargetKind: "scenario", Transport: "http", AddressingMode: "configured-wrapper"}}
		}
		gaps = append(gaps, gap)
	}
	data, err := json.Marshal(boundaryPolicyDocument{Version: 2, CoverageGaps: gaps})
	if err != nil {
		t.Fatal(err)
	}
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-boundary-policy.json", string(data))
	findings, err := BoundaryCoverageFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	open := 0
	for _, finding := range findings {
		if finding.Location == "python-client-and-wrapper" {
			t.Fatal("validated Python Request/urlopen extraction still blocks readiness")
		}
		if finding.Code == "INTEROP_EDGE_CLASS_COVERAGE_OPEN" {
			open++
		}
	}
	if open != len(requiredCoverageGapIDs)-2 {
		t.Fatalf("remaining E01 coverage blockers = %d, want %d", open, len(requiredCoverageGapIDs)-2)
	}
}

func TestValidatedCoverageClassRejectsUnverifiableExtractorOrTests(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp.go", "package contractscan\nfunc Extract(t string) []int { if t == \"peer\" { return []int{1} }; return nil }\n")
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan
func TestPositiveFixture(t *testing.T) { edges := Extract("peer"); if len(edges) != 1 { t.Fatal("expected one peer") } }
func TestNegativeFixture(t *testing.T) { edges := Extract("self"); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	zero := 0
	gap := CoverageGap{ID: "example", Evidence: "scenarios/quality-health/api/internal/contractscan/interp.go:Extract; TestMissingPositive; TestNegativeFixture", PositiveTest: "TestMissingPositive", NegativeTest: "TestNegativeFixture", PositiveEdgeCount: 1, NegativeEdgeCount: &zero, ProductionEdges: []CoverageEdgeExpectation{{ID: "fixture.go:1:1", Caller: "caller", Target: "peer", TargetKind: "scenario", Transport: "http", AddressingMode: "resolver-default"}}}
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("nonexistent evidence test should fail closure: %v", err)
	}
	gap.Evidence = "scenarios/quality-health/api/internal/contractscan/interp.go:Extract; TestPositiveFixture; TestNegativeFixture"
	gap.PositiveTest = "TestPositiveFixture"
	gap.NegativeTest = "TestNegativeFixture"
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan
func TestPositiveFixture(t *testing.T) { Extract(""); t.Fatal("always") }
func TestNegativeFixture(t *testing.T) { Extract("") }
`)
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan
func TestPositiveFixture(t *testing.T) { edges := Extract("peer"); if len(edges) == len(edges) { t.Fatal("unrelated condition") } }
func TestNegativeFixture(t *testing.T) { edges := Extract("self"); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "expected positive edge count") {
		t.Fatalf("unrelated result assertion should fail closure: %v", err)
	}
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan
func TestPositiveFixture(t *testing.T) { edges := Extract("peer"); edges = nil; if len(edges) != 1 { t.Fatal("stale result") } }
func TestNegativeFixture(t *testing.T) { edges := Extract("self"); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "expected positive edge count") {
		t.Fatalf("reassigned extractor result should fail closure: %v", err)
	}
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan
func TestPositiveFixture(t *testing.T) { edges := Extract("peer"); if len(edges) != 1 { if false { t.Fatal("unreachable") } } }
func TestNegativeFixture(t *testing.T) { edges := Extract("self"); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "expected positive edge count") {
		t.Fatalf("unreachable nested assertion should fail closure: %v", err)
	}
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan
func TestPositiveFixture(t *testing.T) { Extract := func(string) []int { return []int{1} }; edges := Extract("peer"); if len(edges) != 1 { t.Fatal("expected one") } }
func TestNegativeFixture(t *testing.T) { Extract := func(string) []int { return nil }; edges := Extract("self"); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "shadows extractor") {
		t.Fatalf("local fake extractor should fail closure: %v", err)
	}
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan
func TestPositiveFixture(t *testing.T) { type Extract func(string) []int; edges := []int(Extract(nil)); if len(edges) != 1 { t.Fatal("type conversion") } }
func TestNegativeFixture(t *testing.T) { edges := Extract("self"); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "shadows extractor") {
		t.Fatalf("local type should fail closure: %v", err)
	}
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan_test
var Extract = func(string) []int { return []int{1} }
func TestPositiveFixture(t *testing.T) { edges := Extract("peer"); if len(edges) != 1 { t.Fatal("fake package extractor") } }
func TestNegativeFixture(t *testing.T) { edges := []int(nil); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "shadows extractor") {
		t.Fatalf("file-level fake extractor should fail closure: %v", err)
	}
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan_test
import "example/Extract"
func TestPositiveFixture(t *testing.T) { edges := Extract("peer"); if len(edges) != 1 { t.Fatal("import alias") } }
func TestNegativeFixture(t *testing.T) { edges := []int(nil); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "shadows extractor") {
		t.Fatalf("unaliased import should fail closure: %v", err)
	}
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan_test
import Extract "example/extract"
func TestPositiveFixture(t *testing.T) { edges := Extract("peer"); if len(edges) != 1 { t.Fatal("explicit import alias") } }
func TestNegativeFixture(t *testing.T) { edges := []int(nil); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "shadows extractor") {
		t.Fatalf("explicit import alias should fail closure: %v", err)
	}
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan_test
import . "example/extractor"
func TestPositiveFixture(t *testing.T) { edges := Extract("peer"); if len(edges) != 1 { t.Fatal("dot import") } }
func TestNegativeFixture(t *testing.T) { edges := []int(nil); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "shadows extractor") {
		t.Fatalf("dot import should fail closure: %v", err)
	}
	writeScanFixture(t, root, "scenarios/quality-health/api/internal/contractscan/interp_test.go", `package contractscan
func Other() []int { return []int{1} }
func TestPositiveFixture(t *testing.T) { edges, ignored := Other(), Extract("peer"); _ = ignored; if len(edges) != 1 { t.Fatal("unrelated lhs") } }
func TestNegativeFixture(t *testing.T) { edges := Extract("self"); if len(edges) != 0 { t.Fatal("unexpected peer") } }
`)
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "expected positive edge count") {
		t.Fatalf("extractor call assigned to a different lhs should fail closure: %v", err)
	}
	gap.Evidence = "docs/internal/platform/interoperability/FLEET-GRAPH.md; TestPositiveFixture; TestNegativeFixture"
	if err := validateCoverageGapEvidence(root, gap); err == nil || !strings.Contains(err.Error(), "owning contractscan extractor") {
		t.Fatalf("docs-only evidence should fail closure: %v", err)
	}
}

func TestValidatedCoverageProductionEdgesMustMatchExtractedRoutes(t *testing.T) {
	expected := CoverageEdgeExpectation{ID: "caller.go:8:4", Caller: "caller", Target: "peer", TargetKind: "scenario", Transport: "connect", AddressingMode: "resolver-default"}
	gap := CoverageGap{ID: "example", Status: "validated", ProductionEdges: []CoverageEdgeExpectation{expected}}
	actual := Edge{ID: expected.ID, Caller: expected.Caller, Target: expected.Target, TargetKind: expected.TargetKind, Transport: expected.Transport, AddressingMode: expected.AddressingMode}
	if err := validateCoverageProductionEdges([]Edge{actual}, []CoverageGap{gap}); err != nil {
		t.Fatalf("matching production route rejected: %v", err)
	}
	actual.Target = "other-peer"
	if err := validateCoverageProductionEdges([]Edge{actual}, []CoverageGap{gap}); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("changed production target should invalidate coverage: %v", err)
	}
	if err := validateCoverageProductionEdges(nil, []CoverageGap{gap}); err == nil || !strings.Contains(err.Error(), "did not produce it") {
		t.Fatalf("missing production route should invalidate coverage: %v", err)
	}
}

func TestBoundaryGraphFreshnessChangesWhenCallerIsAdded(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, ".vrooli/repo-contract.json", `{}`)
	writeScanFixture(t, root, "scenarios/caller/api/client.go", "package api\n")
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.MarshalIndent(graph, "", "  ")
	data = append(data, '\n')
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-graph.json", string(data))
	if _, found, err := BoundaryGraphFreshness(root, graph); err != nil || found {
		t.Fatalf("fresh graph found=%v err=%v", found, err)
	}
	writeScanFixture(t, root, "scenarios/caller/api/client.go", `package api
import "context"
func call(ctx context.Context) { resolver.ResolveScenarioURLDefault(ctx, "peer") }`)
	graph, err = BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	finding, found, err := BoundaryGraphFreshness(root, graph)
	if err != nil || !found || finding.Code != "INTEROP_FLEET_GRAPH_STALE" {
		t.Fatalf("finding=%+v found=%v err=%v", finding, found, err)
	}
	data, _ = json.MarshalIndent(graph, "", "  ")
	data = append(data, '\n')
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-graph.json", string(data))
	writeScanFixture(t, root, "scenarios/caller/api/client.go", "package api\n")
	graph, err = BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	finding, found, err = BoundaryGraphFreshness(root, graph)
	if err != nil || !found || finding.Code != "INTEROP_FLEET_GRAPH_STALE" {
		t.Fatalf("deleted caller finding=%+v found=%v err=%v", finding, found, err)
	}
}

func TestBoundaryGraphProvenanceIncludesUnparsedProductionLanguages(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/PortalClient.java", "class PortalClient { String origin = loadOrigin(); }\n")
	writeScanFixture(t, root, "scenarios/caller/scripts/run.sh", "#!/bin/sh\necho local\n")
	writeScanFixture(t, root, "platforms/desktop/src/client.ts", `fetch("http://peer/api")`)
	writeScanFixture(t, root, "packages/api-core/discovery/resolver.go", "package discovery\nfunc Resolve() {}\n")
	before, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	writeScanFixture(t, root, "scenarios/portal/android-tv/app/src/main/java/PortalClient.java", "class PortalClient { String origin = loadOrigin(); fetchPeer(); }\n")
	writeScanFixture(t, root, "platforms/desktop/src/client.ts", `fetch("http://peer-v2/api")`)
	after, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("editing unparsed Java production source left the graph provenance unchanged")
	}
}

func TestBoundaryGraphIncludesPrincipalDerivedAuthenticatorPeersAndProvenance(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "scenarios/vrooli-autoheal/.vrooli/service-principals.json", `{
  "principals": [
    {"name": "vrooli-autoheal-ask-reader", "resource": "notification-hub-ask-reader", "audience": "scenario-authenticator:notification-hub-ask-reader", "scopes": ["notification-hub:ask-read"]},
    {"name": "vrooli-autoheal-event-publisher", "resource": "vrooli-events", "audience": "scenario-authenticator:vrooli-events", "scopes": ["vrooli-events:publish"]}
  ]
}`)
	writeScanFixture(t, root, "scenarios/vrooli-autoheal/.vrooli/service.json", `{"dependencies":{"scenarios":{"scenario-authenticator":{"enabled":true,"required":false,"type":"scenario"}}}}`)
	writeScanFixture(t, root, "scenarios/unrelated/.vrooli/service-principals.json", `{"principals":[]}`)
	writeScanFixture(t, root, "packages/api-core/servicetoken/servicetoken.go", `package servicetoken
func exchange() { ResolveScenarioURLDefault(ctx, "scenario-authenticator") }
`)
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	var matching []Edge
	for _, edge := range graph.Edges {
		if edge.Caller == "vrooli-autoheal" && edge.Target == "scenario-authenticator" {
			matching = append(matching, edge)
		}
	}
	if len(matching) != 2 {
		t.Fatalf("principal-derived authenticator edges = %d, want one for each declared identity: %+v", len(matching), matching)
	}
	for _, edge := range graph.Edges {
		if edge.Caller == "unrelated" && edge.Target == "scenario-authenticator" {
			t.Fatalf("empty principal configuration created a runtime peer edge: %+v", edge)
		}
	}
	for _, edge := range matching {
		if !strings.HasPrefix(edge.ID, "scenarios/vrooli-autoheal/.vrooli/service-principals.json:") || edge.Contract != "proto" || edge.Schema != "scenario-authenticator.accounts.v1.ExchangeServiceCredential" || edge.Transport != "connect" || edge.Dependency != "declared" || edge.DependencyMode != "optional" || edge.Authentication != "service_token" {
			t.Fatalf("principal-derived edge lacks config/source contract facts: %+v", edge)
		}
	}
	before, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	writeScanFixture(t, root, "scenarios/vrooli-autoheal/.vrooli/service-principals.json", `{"principals":[{"name":"vrooli-autoheal-extra","resource":"peer","audience":"scenario-authenticator:peer","scopes":["peer:use"]}]}`)
	after, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("service principal config edit did not alter graph provenance")
	}
	before = after
	writeScanFixture(t, root, "packages/api-core/servicetoken/servicetoken.go", `package servicetoken
func exchange() { ResolveScenarioURLDefault(ctx, "scenario-authenticator-v2") }
`)
	after, err = graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("shared service-token exchange source edit did not alter graph provenance")
	}
}

func TestControlPlaneResolverEdgesIncludeProductionInternalCallers(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/plans/plan_manager_client.go", `package plans
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
func NewDefault(ctx context.Context) { newDiscoveredPlanManagerClient(ctx, discovery.ResolveScenarioURLDefault) }
func newDiscoveredPlanManagerClient(ctx context.Context, resolveURL func(context.Context, string) (string, error)) {
	url, _ := resolveURL(ctx, "plan-manager")
	_ = plansconnect.NewPlansServiceClient(client, url)
}
func unrelatedLookup(ctx context.Context, resolveURL func(context.Context, string) (string, error)) { resolveURL(ctx, "not-a-resolver") }
func wireUnrelated(ctx context.Context) { unrelatedLookup(ctx, customResolver) }
`)
	writeScanFixture(t, root, "internal/app/hygiene/planmanager_reconciler.go", `package hygiene
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
func target(ctx context.Context, peer string) { discovery.ResolveScenarioURLDefault(ctx, peer) }
`)
	writeScanFixture(t, root, "cmd/vrooli-watchdog/main.go", `package main
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
func requestStorageRecovery(ctx context.Context) { discovery.ResolveScenarioURLDefault(ctx, "storage-manager") }
`)
	writeScanFixture(t, root, "packages/api-core/eventbus/discovered_client.go", `package eventbus
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
func discover(ctx context.Context) { discovery.ResolveScenarioURLDefault(ctx, "vrooli-events") }
`)
	writeScanFixture(t, root, "internal/app/plans/plan_manager_client_test.go", `package plans
func testOnly(ctx context.Context) { discovery.ResolveScenarioURLDefault(ctx, "test-peer") }
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 4 {
		t.Fatalf("repository-owned resolver edges = %d, want internal, cmd, and shared eventbus production calls only: %+v", len(edges), edges)
	}
	byTarget := map[string]Edge{}
	for _, edge := range edges {
		if edge.Dependency != "unknown" || edge.DependencyMode != "unknown" {
			t.Fatalf("control-plane edge lost explicit owner or unresolved dependency: %+v", edge)
		}
		byTarget[edge.Target] = edge
	}
	if edge, ok := byTarget["plan-manager"]; !ok || !strings.HasPrefix(edge.ID, "internal/app/plans/plan_manager_client.go:") {
		t.Fatalf("plan-manager literal edge missing: %+v", byTarget)
	}
	if edge, ok := byTarget["unknown"]; !ok || edge.TargetKind != "dynamic" {
		t.Fatalf("dynamic control-plane peer did not remain unknown: %+v", byTarget)
	}
	if edge, ok := byTarget["storage-manager"]; !ok || !strings.HasPrefix(edge.ID, "cmd/vrooli-watchdog/main.go:") {
		t.Fatalf("command-owned storage-manager boundary missing: %+v", byTarget)
	}
	if edge, ok := byTarget["vrooli-events"]; !ok || edge.Caller != "api-core/eventbus" || !strings.HasPrefix(edge.ID, "packages/api-core/eventbus/discovered_client.go:") {
		t.Fatalf("shared eventbus scenario boundary missing: %+v", byTarget)
	}
}

func TestControlPlaneResolverCallbackFindsGroupedParameterSlot(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
func configure(ctx context.Context) {
	newClient(ctx, customLookup, discovery.ResolveScenarioURLDefault)
}
func newClient(ctx context.Context, ignored, resolveURL func(context.Context, string) (string, error)) {
	_, _ = resolveURL(ctx, "peer")
}
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" || !strings.HasPrefix(edges[0].ID, "internal/app/client/client.go:") {
		t.Fatalf("grouped callback resolver edges = %+v, want the second callback slot resolved to peer", edges)
	}
}

func TestControlPlaneResolverCallbackIgnoresGroupedNonResolver(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import "context"
func configure(ctx context.Context) {
	newClient(ctx, customLookup, anotherLookup)
}
func newClient(ctx context.Context, ignored, lookup func(context.Context, string) (string, error)) {
	_, _ = lookup(ctx, "peer")
}
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("unrelated grouped callback was classified as resolver: %+v", edges)
	}
}

func TestControlPlaneResolverCallbackRespectsLexicalShadowing(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
func configure(ctx context.Context) {
 newClient(ctx, discovery.ResolveScenarioURLDefault)
}
func newClient(ctx context.Context, resolveURL func(context.Context, string) (string, error)) {
 {
  resolveURL := func(context.Context, string) (string, error) { return "", nil }
  _, _ = resolveURL(ctx, "shadowed")
 }
 _, _ = resolveURL(ctx, "peer")
}
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" {
		t.Fatalf("shadowed callback edges = %+v, want only the package callback's peer", edges)
	}
}

func TestControlPlaneResolverCallbackRejectsShadowedHelper(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
func configure(ctx context.Context) {
 newClient := func(ctx context.Context, resolveURL func(context.Context, string) (string, error)) {
  _, _ = resolveURL(ctx, "shadowed-helper")
 }
 newClient(ctx, discovery.ResolveScenarioURLDefault)
}
func newClient(ctx context.Context, resolveURL func(context.Context, string) (string, error)) {
 _, _ = resolveURL(ctx, "package-helper")
}
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("shadowed helper edges = %+v, want none", edges)
	}
}

func TestControlPlaneResolverCallbackRejectsResolverLookalike(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import "context"
var fake struct {
 ResolveScenarioURLDefault func(context.Context, string) (string, error)
}
func configure(ctx context.Context) {
 newClient(ctx, fake.ResolveScenarioURLDefault)
}
func newClient(ctx context.Context, resolveURL func(context.Context, string) (string, error)) {
 _, _ = resolveURL(ctx, "peer")
}
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("resolver lookalike edges = %+v, want none", edges)
	}
}

func TestControlPlaneResolverRejectsLookalikeDirectMethod(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import "context"
type fakeResolver struct{}
func (fakeResolver) ResolveScenarioURLDefault(context.Context, string) (string, error) { return "", nil }
func configure(ctx context.Context) { fakeResolver{}.ResolveScenarioURLDefault(ctx, "not-a-scenario") }
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("lookalike direct resolver edges = %+v, want none", edges)
	}
}

func TestControlPlaneResolverRecognizesDiscoveryResolverInstance(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
func configure(ctx context.Context) {
 resolver := discovery.NewResolver(discovery.ResolverConfig{})
 resolver.ResolveScenarioURLDefault(ctx, "peer")
}
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" {
		t.Fatalf("shared resolver instance edges = %+v, want peer", edges)
	}
}

func TestControlPlaneResolverRejectsShadowedDiscoveryConstructor(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import (
 "context"
 discovery "github.com/vrooli/api-core/discovery"
)
type fakePackage struct{}
type fakeResolver struct{}
func (fakePackage) NewResolver(discovery.ResolverConfig) fakeResolver { return fakeResolver{} }
func (fakeResolver) ResolveScenarioURLDefault(context.Context, string) (string, error) { return "", nil }
func configure(ctx context.Context) {
 cfg := discovery.ResolverConfig{}
 discovery := fakePackage{}
 resolver := discovery.NewResolver(cfg)
 resolver.ResolveScenarioURLDefault(ctx, "not-a-scenario")
}
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("shadowed discovery constructor edges = %+v, want none", edges)
	}
}

func TestControlPlaneResolverUsesGoBindingForStringConstants(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
const target = "peer"
func configure(ctx context.Context) {
 target := runtimeTarget()
 discovery.ResolveScenarioURLDefault(ctx, target)
}
func runtimeTarget() string { return "dynamic" }
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].TargetKind != "dynamic" || edges[0].Target != "unknown" {
		t.Fatalf("shadowed constant target edges = %+v, want unknown dynamic target", edges)
	}
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
const target = "peer"
func configure(ctx context.Context) { discovery.ResolveScenarioURLDefault(ctx, target) }
`)
	edges, err = ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" || edges[0].TargetKind != "scenario" {
		t.Fatalf("resolved constant target edges = %+v, want literal peer target", edges)
	}
}

func TestControlPlaneResolverCallbackSupportsContextImportAlias(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import (
 ctx "context"
 resolver "github.com/vrooli/api-core/discovery"
)
func configure(c ctx.Context) { newClient(c, resolver.ResolveScenarioURLDefault) }
func newClient(c ctx.Context, resolveURL func(ctx.Context, string) (string, error)) {
 _, _ = resolveURL(c, "peer")
}
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" {
		t.Fatalf("aliased context callback edges = %+v, want peer", edges)
	}
}

func TestControlPlaneResolverCallbackSupportsNamedResolverType(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
type URLResolver func(context.Context, string) (string, error)
func configure(ctx context.Context) { newClient(ctx, discovery.ResolveScenarioURLDefault) }
func newClient(ctx context.Context, resolveURL URLResolver) { _, _ = resolveURL(ctx, "peer") }
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" {
		t.Fatalf("named resolver callback edges = %+v, want peer", edges)
	}
}

func TestControlPlaneResolverCallbackConnectsCrossFileMethod(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "internal/app/client/client.go", `package client
import (
 "context"
 "github.com/vrooli/api-core/discovery"
)
type Client struct{}
func configure(ctx context.Context) { (&Client{}).newClient(ctx, discovery.ResolveScenarioURLDefault) }
`)
	writeScanFixture(t, root, "internal/app/client/resolver.go", `package client
import "context"
func (c *Client) newClient(ctx context.Context, resolveURL func(context.Context, string) (string, error)) {
 _, _ = resolveURL(ctx, "peer")
}
`)
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" {
		t.Fatalf("cross-file method callback edges = %+v, want peer", edges)
	}
}

func TestRepositoryControlPlaneGraphIncludesPlanManagerClients(t *testing.T) {
	root, err := findRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractControlPlaneResolverEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	wantPaths := map[string]bool{
		"internal/app/plans/plan_manager_client.go":       false,
		"internal/app/hygiene/planmanager_reconciler.go":  false,
		"cmd/vrooli-watchdog/main.go":                     false,
		"packages/api-core/eventbus/discovered_client.go": false,
	}
	for _, edge := range edges {
		path := strings.SplitN(edge.ID, ":", 2)[0]
		if _, ok := wantPaths[path]; ok {
			wantPaths[path] = true
		}
	}
	for path, found := range wantPaths {
		if !found {
			t.Errorf("control-plane graph omitted Plan Manager callsite file %s", path)
		}
	}
}

func TestRepositoryPrincipalGraphIncludesAutohealAuthenticatorPeer(t *testing.T) {
	root, err := findRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractServicePrincipalBoundaryEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, edge := range edges {
		if edge.Caller == "vrooli-autoheal" && edge.Target == "scenario-authenticator" && strings.HasPrefix(edge.ID, "scenarios/vrooli-autoheal/.vrooli/service-principals.json:") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("principal-derived source graph omitted Autoheal's scenario-authenticator peer")
	}
}

func TestBoundaryGraphInputDigestTracksProtoAndDeploymentConfig(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, ".vrooli/repo-contract.json", `{}`)
	writeScanFixture(t, root, "packages/proto/schemas/peer/v1/peer.proto", "syntax = \"proto3\"; message Peer {}")
	writeScanFixture(t, root, "scenarios/caller/config/deployment.yaml", "peer: http://peer.example.test")
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if graph.InputDigest == "" {
		t.Fatal("graph lacks source/config provenance digest")
	}
	data, _ := json.MarshalIndent(graph, "", "  ")
	data = append(data, '\n')
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-graph.json", string(data))
	writeScanFixture(t, root, "packages/proto/schemas/peer/v1/peer.proto", "syntax = \"proto3\"; message Peer { string id = 1; }")
	changed, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if changed.InputDigest == graph.InputDigest {
		t.Fatal("proto change did not alter graph provenance")
	}
	if _, found, err := BoundaryGraphFreshness(root, changed); err != nil || !found {
		t.Fatalf("proto change freshness found=%v err=%v", found, err)
	}
	writeScanFixture(t, root, "docs/internal/platform/interoperability/fleet-graph.json", string(data))
	writeScanFixture(t, root, "scenarios/caller/config/deployment.yaml", "peer: https://peer.example.test")
	changed, err = BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := BoundaryGraphFreshness(root, changed); err != nil || !found {
		t.Fatalf("deployment config change freshness found=%v err=%v", found, err)
	}
}

func TestBoundaryGraphInputDigestTracksControlPlaneAndSharedPackageSources(t *testing.T) {
	root := t.TempDir()
	writeScanFixture(t, root, "cmd/vrooli-watchdog/main.go", "package main\nfunc call() {}\n")
	writeScanFixture(t, root, "packages/api-core/eventbus/discovered_client.go", "package eventbus\nfunc client() {}\n")
	before, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	writeScanFixture(t, root, "cmd/vrooli-watchdog/main.go", "package main\nfunc call() { changed() }\n")
	commandChanged, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if before == commandChanged {
		t.Fatal("control-plane command source edit did not alter graph provenance")
	}
	writeScanFixture(t, root, "packages/api-core/eventbus/discovered_client.go", "package eventbus\nfunc client() { changed() }\n")
	sharedPackageChanged, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if commandChanged == sharedPackageChanged {
		t.Fatal("shared eventbus package source edit did not alter graph provenance")
	}
}

func TestBoundaryGraphInputDigestTracksCoverageEvidenceTests(t *testing.T) {
	root := t.TempDir()
	testPath := "scenarios/quality-health/api/internal/contractscan/evidence_test.go"
	writeScanFixture(t, root, testPath, "package contractscan\nfunc TestEvidence() {}\n")
	before, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	writeScanFixture(t, root, testPath, "package contractscan\nfunc TestEvidence() { changed() }\n")
	after, err := graphInputDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("coverage evidence test edit did not alter graph provenance")
	}
}

func TestChangedGraphInputPathsReportsChangedAddedAndRemovedInputs(t *testing.T) {
	before := map[string][32]byte{
		"a.go":       {1},
		"b.py":       {2},
		"removed.ts": {3},
	}
	after := map[string][32]byte{
		"a.go":   {9},
		"b.py":   {2},
		"new.rs": {4},
	}
	want := []string{"a.go", "new.rs", "removed.ts"}
	got := changedGraphInputPaths(before, after)
	if len(got) != len(want) {
		t.Fatalf("changed paths = %v, want %v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("changed paths = %v, want %v", got, want)
		}
	}
}

func TestRepositoryFleetGraphCurrent(t *testing.T) {
	root, err := findRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	graph, err := BuildBoundaryGraph(root)
	if err != nil {
		t.Fatal(err)
	}
	if finding, found, err := BoundaryGraphFreshness(root, graph); err != nil || found {
		if err != nil {
			t.Fatal(err)
		}
		t.Fatalf("%s: %s", finding.Code, finding.Remediation)
	}
	for _, want := range []struct {
		source     string
		line       int
		column     int
		caller     string
		target     string
		targetKind string
		addressing string
	}{
		{source: "scenarios/deployment-manager/ui/src/features/dependencies/Analyze.tsx", line: 47, column: 5, caller: "deployment-manager", target: "scenario-dependency-analyzer", targetKind: "scenario", addressing: "embedded-path"},
		{source: "scenarios/prompt-manager/ui/src/components/editor/teamTabs/TeamDashboardTab.tsx", line: 186, column: 32, caller: "prompt-manager", target: "swarm-manager", targetKind: "scenario", addressing: "embedded-path"},
	} {
		matches := 0
		wantID := want.source + ":" + strconv.Itoa(want.line) + ":" + strconv.Itoa(want.column)
		for _, edge := range graph.Edges {
			if edge.ID == wantID && edge.Caller == want.caller && edge.Target == want.target && edge.TargetKind == want.targetKind && edge.AddressingMode == want.addressing && edge.Transport == "rest" {
				matches++
			}
		}
		if matches != 1 {
			t.Fatalf("parser-backed TypeScript fact %s: got %d exact edges, want 1 (%s -> %s/%s, %s)", want.source, matches, want.caller, want.target, want.targetKind, want.addressing)
		}
	}
}

func findRepositoryRoot() (string, error) {
	path, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(path, ".vrooli", "repo-contract.json")); err == nil {
			return path, nil
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", errors.New("repository root not found")
		}
		path = parent
	}
}
