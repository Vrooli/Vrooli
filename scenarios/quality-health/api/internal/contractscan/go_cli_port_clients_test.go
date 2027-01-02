package contractscan

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestExtractCLIPortResolvedClientEdgesMissingScenariosRoot(t *testing.T) {
	root := t.TempDir()
	edges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("edges=%+v, want none for fixture without scenarios directory", edges)
	}
}

func TestExtractCLIPortResolvedClientEdges(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("scenarios/scenario-to-desktop/cli/client.go", `package client
import (
  "context"
  "github.com/vrooli/cli-core/cliutil"
  offersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/offer-desk/v1/offers/offers_v1connect"
)
func client() {
 baseURL, _ := cliutil.ResolveScenarioAPIBaseURL(context.Background(), cliutil.ScenarioAPIBaseOptions{Target: "offer-desk", EnvVars: []string{"OFFER_DESK_API_BASE_URL"}})
 _ = offersconnect.NewGatesServiceClient(nil, baseURL)
}
`)
	write("scenarios/scenario-to-desktop/cli/self.go", `package client
import ("context"; "github.com/vrooli/cli-core/cliutil"; c "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain/domain_v1connect")
func self() { base, _ := cliutil.ResolveScenarioAPIBaseURL(context.Background(), cliutil.ScenarioAPIBaseOptions{Target: "scenario-to-desktop"}); _ = c.NewClient(nil, base) }`)
	edges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 {
		t.Fatalf("edges = %+v, want one offer-desk Connect edge", edges)
	}
	if edges[0].Caller != "scenario-to-desktop" || edges[0].Target != "offer-desk" || edges[0].Transport != "connect" || edges[0].Schema != "offer-desk/v1/offers" || edges[0].StaticOverrideEnv != "OFFER_DESK_API_BASE_URL" {
		t.Fatalf("edge = %+v", edges[0])
	}
}

func TestExtractCLIPortResolvedClientEdgesRequiresURLClientFlow(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "scenarios/a/cli/client.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`package cli
import ("context"; "github.com/vrooli/cli-core/cliutil"; c "github.com/vrooli/vrooli/packages/proto/gen/go/peer/v1/api/api_v1connect")
func f() { base, _ := cliutil.ResolveScenarioAPIBaseURL(context.Background(), cliutil.ScenarioAPIBaseOptions{Target: "peer"}); base = "http://other"; _ = c.NewClient(nil, base) }
func g() { base, _ := cliutil.ResolveScenarioAPIBaseURL(context.Background(), cliutil.ScenarioAPIBaseOptions{Target: "peer"}); _ = c.NewClient(nil, "localhost"); _ = base }
func h() { base, _ := cliutil.ResolveScenarioAPIBaseURL(context.Background(), cliutil.ScenarioAPIBaseOptions{Target: "peer"}); _ = c.NewClient(mutate(&base), base) }
func mutate(*string) interface{} { return nil }`), 0o644); err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("unrelated lookup/client emitted edges: %+v", edges)
	}
}

func TestExtractCLIPortResolvedClientEdgesKeepsDistinctTargets(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "scenarios/caller/cli/clients.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `package cli
import (
  "context"
  "github.com/vrooli/cli-core/cliutil"
  a "github.com/vrooli/vrooli/packages/proto/gen/go/alpha/v1/api/api_v1connect"
  b "github.com/vrooli/vrooli/packages/proto/gen/go/beta/v1/api/api_v1connect"
  c "github.com/vrooli/vrooli/packages/proto/gen/go/gamma/v1/api/api_v1connect"
)
func f() {
  dynamicEnv := "DYNAMIC_API_BASE"
  alpha, _ := cliutil.ResolveScenarioAPIBaseURL(context.Background(), cliutil.ScenarioAPIBaseOptions{Target: "alpha", EnvVars: []string{"ALPHA_API_BASE"}})
  beta, _ := cliutil.ResolveScenarioAPIBaseURL(context.Background(), cliutil.ScenarioAPIBaseOptions{Target: "beta", Override: "https://fixed.example", EnvVars: []string{"BETA_API_BASE"}})
  gamma, _ := cliutil.ResolveScenarioAPIBaseURL(context.Background(), cliutil.ScenarioAPIBaseOptions{Target: "gamma", EnvVars: []string{dynamicEnv, "GAMMA_API_BASE"}})
  _ = a.NewClient(nil, alpha)
  _ = b.NewClient(nil, beta)
  _ = c.NewClient(nil, gamma)
}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 3 || edges[0].ID == edges[1].ID || edges[1].ID == edges[2].ID || edges[0].ID == edges[2].ID {
		t.Fatalf("distinct resolver/client pairs = %+v, want three unique edges", edges)
	}
	if edges[0].Schema == edges[1].Schema {
		t.Fatalf("schemas = %q and %q, want deterministic per-client attribution", edges[0].Schema, edges[1].Schema)
	}
	for _, edge := range edges {
		if edge.Target == "alpha" && edge.StaticOverrideEnv != "ALPHA_API_BASE" {
			t.Fatalf("alpha override env=%q", edge.StaticOverrideEnv)
		}
		if edge.Target == "beta" && edge.StaticOverrideEnv != "" {
			t.Fatalf("beta reported shadowed env %q despite literal Override", edge.StaticOverrideEnv)
		}
		if edge.Target == "gamma" && edge.StaticOverrideEnv != "" {
			t.Fatalf("gamma reported dynamic EnvVars as static override %q", edge.StaticOverrideEnv)
		}
	}
}

func TestExtractCLIPortResolvedClientEdgesRejectsTargetPackageMismatch(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "scenarios/caller/cli/client.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `package cli
import (
  "context"
  "github.com/vrooli/cli-core/cliutil"
  beta "github.com/vrooli/vrooli/packages/proto/gen/go/beta/v1/api/api_v1connect"
)
func f() {
  base, _ := cliutil.ResolveScenarioAPIBaseURL(context.Background(), cliutil.ScenarioAPIBaseOptions{Target: "alpha"})
  _ = beta.NewClient(nil, base)
}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("target/package mismatch emitted edges: %+v", edges)
	}
}

func TestRepositoryCLIPortResolvedClientEdge(t *testing.T) {
	root, err := findRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, edge := range edges {
		if edge.Caller == "scenario-to-desktop" && edge.Target == "offer-desk" && edge.Transport == "connect" && edge.StaticOverrideEnv == "OFFER_DESK_API_BASE_URL" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("scenario-to-desktop -> offer-desk extracted edges = %d, want 1: %+v", count, edges)
	}
}

func TestExtractCLIPortResolvedRESTRequestFlow(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "scenarios/scenario-to-cloud/cli/scenario/client.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `package scenario
import ("context"; "net/http"; "net/url"; "github.com/vrooli/cli-core/cliutil")
func f(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "scenario-dependency-analyzer"})
 endpoint, _ := url.JoinPath(base, "api/v1/scenarios")
 parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{}
 _, _ = client.Do(req)
}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 {
		t.Fatalf("edges=%+v, want one REST request edge", edges)
	}
	e := edges[0]
	if e.Caller != "scenario-to-cloud" || e.Target != "scenario-dependency-analyzer" || e.Transport != "rest" || e.Provenance != "go-cli-resolved-net-http" || e.Contract != "unknown" || e.RESTReason != "" {
		t.Fatalf("edge=%+v", e)
	}
}

func TestExtractCLIPortResolvedRESTRequestFlowRejectsDisconnectedOrExternalRequests(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "scenarios/caller/cli/client.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `package cli
import ("context"; "net/http"; "net/url"; "github.com/vrooli/cli-core/cliutil")
type otherClient struct{}
func (*otherClient) Do(*http.Request) (*http.Response, error) { return nil, nil }
type customTransport struct{}
func f(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api")
 _, _ = url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://external.example", nil)
 client := &http.Client{}; _, _ = client.Do(req)
}
func reassigned(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 base = "https://external.example"
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{}; _, _ = client.Do(req)
}
func nested(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api")
 { parsed, _ := url.Parse(endpoint); req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil); client := &http.Client{}; _, _ = client.Do(req) }
}
func unrelatedDo(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &otherClient{}; _, _ = client.Do(req)
}
func customTransportDo(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{Transport: customTransport{}}; _, _ = client.Do(req)
}
func localTransportMutation(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{}; client.Transport = customTransport{}; _, _ = client.Do(req)
}
func assignmentAlias(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{}; alias := client; alias.Transport = customTransport{}; _, _ = client.Do(req)
}
func declarationAlias(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{}; var alias = client; alias.Transport = customTransport{}; _, _ = client.Do(req)
}
func defaultClientRoute(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 _, _ = http.DefaultClient.Do(req)
}
func parsedHostWrite(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 parsed.Host = "external.example"
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{}; _, _ = client.Do(req)
}
func parsedHelperCall(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 retarget(parsed)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{}; _, _ = client.Do(req)
}
func endpointWriteAfterString(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 endpoint = parsed.String()
 endpoint = "https://external.example"
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
 client := &http.Client{}; _, _ = client.Do(req)
}
func requestHostWrite(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 req.URL.Host = "external.example"
 client := &http.Client{}; _, _ = client.Do(req)
}
func requestHelperCall(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 retargetRequest(req)
 client := &http.Client{}; _, _ = client.Do(req)
}
func multiLHSHostWrite(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api")
 parsed, parsed.Host = url.Parse(endpoint), "external.example"
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{}; _, _ = client.Do(req)
}
func nestedHostWrite(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 if true { parsed.Host = "external.example" }
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{}; _, _ = client.Do(req)
}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 0 {
		t.Fatalf("disconnected URL flow emitted edges: %+v", edges)
	}
}

func TestRepositoryScenarioToCloudRESTResolverEdge(t *testing.T) {
	root, err := findRepositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	matches := 0
	for i := range edges {
		edge := &edges[i]
		if edge.Caller == "scenario-to-cloud" && edge.Target == "scenario-dependency-analyzer" && edge.Transport == "rest" && edge.Provenance == "go-cli-resolved-net-http" {
			if edge.StaticOverrideEnv != "SCENARIO_DEPENDENCY_ANALYZER_API_BASE_URL" {
				t.Fatalf("scenario-to-cloud static env = %q, want SCENARIO_DEPENDENCY_ANALYZER_API_BASE_URL: %+v", edge.StaticOverrideEnv, edge)
			}
			sourcePath := filepath.Join(root, "scenarios/scenario-to-cloud/cli/scenario/client.go")
			source, err := os.ReadFile(sourcePath)
			if err != nil {
				t.Fatal(err)
			}
			sinkLine := 0
			for i, line := range strings.Split(string(source), "\n") {
				if strings.Contains(line, "client.Do(req)") {
					sinkLine = i + 1
					break
				}
			}
			if sinkLine == 0 || !strings.HasPrefix(edge.ID, "scenarios/scenario-to-cloud/cli/scenario/client.go:"+strconv.Itoa(sinkLine)+":") {
				t.Fatalf("edge ID=%q does not identify http.Client.Do sink line %d", edge.ID, sinkLine)
			}
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("scenario-to-cloud REST edges = %d, want exactly one: %+v", matches, edges)
	}
}

func TestRESTOnlyCLIModuleProducesPeerEdgeWithoutConnectImports(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "scenarios/rest-only/cli/client.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `package cli
import ("context"; "net/http"; "net/url"; "github.com/vrooli/cli-core/cliutil")
func fetch(ctx context.Context) {
 base, _ := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "peer"})
 endpoint, _ := url.JoinPath(base, "api"); parsed, _ := url.Parse(endpoint)
 req, _ := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
 client := &http.Client{}; _, _ = client.Do(req)
}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	edges, err := ExtractCLIPortResolvedClientEdges(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].Target != "peer" {
		t.Fatalf("REST-only edges=%+v, want one peer edge", edges)
	}
}
