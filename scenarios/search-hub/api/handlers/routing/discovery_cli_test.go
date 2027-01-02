//go:build e2e

package routing_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing/routing_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	handler "search-hub/handlers/routing"
	"search-hub/internal/routing"
)

type discoveryOwners struct {
	apiTestDoer
	stateVersion atomic.Int32
}

func (d *discoveryOwners) Do(req *http.Request) (*http.Response, error) {
	resp, err := d.apiTestDoer.Do(req)
	if err != nil {
		return nil, err
	}
	var name string
	switch req.URL.Host {
	case "design.test":
		name = "Fitness tracker layout"
	case "prototype.test":
		name = "Clickable prototyping workflow"
	case "runtime.test":
		name = "1 blocked agent"
		if d.stateVersion.Load() > 0 {
			name = "0 blocked agents"
		}
	default:
		return resp, nil
	}
	resp.Body.Close()
	resp.Body = io.NopCloser(strings.NewReader(`{"results":[{"name":"` + name + `","score":0.9}]}`))
	return resp, nil
}

// Use the CLI built from this checkout and a loopback Connect handler. The
// provider transport is synthetic so no evaluation or live owners are touched.
func TestDiscoveryCLIThroughConnect(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "search-hub")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".")
	build.Dir = "../../../cli"
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))
	doer := &discoveryOwners{}
	p := apiTestProvider("example.commands", "example", "Run scenario tests", "command-catalog")
	design := apiTestProvider("design.layouts", "design", "Design a fitness tracker interface", "design")
	prototype := apiTestProvider("prototype.workflows", "prototype", "Find a clickable prototyping workflow", "prototype")
	state := apiTestProvider("runtime.agents", "runtime", "Which agents are blocked now", "runtime")
	state.Bucket = registryv1.Bucket_BUCKET_STATE
	state.Type = "status"
	state.RoutingProfile = &registryv1.RoutingProfile{Intents: []string{"live_state"}}
	router := routing.NewRouter(routing.Deps{Lister: apiTestLister{providers: []*registryv1.ProviderDescriptor{p, design, prototype, state}}, Resolver: apiTestResolver{}, Doer: doer})
	_, h := routingconnect.NewRoutingServiceHandler(handler.NewConnectHandler(handler.Deps{Router: router}))
	server := httptest.NewServer(h)
	defer server.Close()
	query := func(text string, flags ...string) []byte {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		args := append([]string{"--api-base", server.URL, "query", text}, flags...)
		cmd := exec.CommandContext(ctx, binary, args...)
		result, err := cmd.Output()
		require.NoError(t, err)
		return result
	}
	calls := func() []string { doer.mu.Lock(); defer doer.mu.Unlock(); return append([]string(nil), doer.urls...) }
	const question = "Who owns example.commands?"
	human := string(query(question))
	require.Contains(t, human, "Registered owner of example.commands: example")
	for _, flags := range [][]string{{"--json"}, {"--json", "--json-connect"}} {
		var response routingv1.QueryResponse
		require.NoError(t, protojson.Unmarshal(query(question, flags...), &response))
		require.Equal(t, []string{"search-hub.registry"}, response.CorporaSearched)
		require.Len(t, response.Groups, 1)
		require.EqualValues(t, 1, response.Groups[0].Count)
		require.Len(t, response.QueryParts, 1)
		require.Len(t, response.QueryParts[0].Evidence, 1)
		require.Equal(t, "example.commands", response.QueryParts[0].Evidence[0].HitId)
	}
	require.Empty(t, calls())
	var content routingv1.QueryResponse
	require.NoError(t, protojson.Unmarshal(query("How do I run tests with example.commands?", "--json"), &content))
	require.Equal(t, []string{"http://command-catalog.test/search"}, calls())
	require.Equal(t, []string{"example.commands"}, content.CorporaSearched)
	require.Contains(t, string(query(question, "--all")), "run tests")
	require.Len(t, calls(), 5)

	var compound routingv1.QueryResponse
	require.NoError(t, protojson.Unmarshal(query("Design a fitness tracker and find a clickable prototyping workflow", "--json"), &compound))
	require.Len(t, compound.QueryParts, 2)
	for i, id := range []string{"design.layouts", "prototype.workflows"} {
		part := compound.QueryParts[i]
		require.NotEmpty(t, part.Evidence)
		require.Equal(t, id, part.Evidence[0].ProviderId)
	}
	before := len(calls())
	for i, expected := range []string{"1 blocked agent", "0 blocked agents"} {
		doer.stateVersion.Store(int32(i))
		var live routingv1.QueryResponse
		require.NoError(t, protojson.Unmarshal(query("Which agents are blocked now?", "--json"), &live))
		require.Equal(t, []string{"runtime.agents"}, live.CorporaSearched)
		require.Len(t, live.Groups, 1)
		require.Len(t, live.Groups[0].Hits, 1)
		require.Equal(t, expected, live.Groups[0].Hits[0].Title)
	}
	require.Equal(t, []string{"http://runtime.test/search", "http://runtime.test/search"}, calls()[before:])
}

// Exercise the production measurement reader and Connect transport together.
// The CLI and service control plane are never started by this test.
func TestDiscoveryMeasurementThroughConnect(t *testing.T) {
	p := apiTestProvider("example.commands", "example", "Run tests", "example")
	router := routing.NewRouter(routing.Deps{
		Lister:   delayedLister{apiTestLister{providers: []*registryv1.ProviderDescriptor{p}}, time.Sleep},
		Resolver: apiTestResolver{}, Doer: delayedProvider{&apiTestDoer{}, time.Sleep}, Recorder: delayedRecorder{advance: time.Sleep},
	})
	_, h := routingconnect.NewRoutingServiceHandler(handler.NewConnectHandler(handler.Deps{Router: router}))
	server := httptest.NewServer(h)
	defer server.Close()
	dir := t.TempDir()
	workload, output := filepath.Join(dir, "input"), filepath.Join(dir, "report")
	require.NoError(t, os.WriteFile(workload, []byte(`{"query":"Who owns example.commands?"}
{"query":"private-term","group":"example"}
`), 0600))
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	args := []string{"-I", "../../../scripts/performance/measure.py", "--phase", "warm", "--workload", workload,
		"--output", output, "--transport", "connect", "--api-base", server.URL, "--gateway-cli", filepath.Join(dir, "disabled")}
	for _, flag := range []string{"run-id", "arm", "build-id", "corpus-snapshot-id", "fault-schedule-id", "state-receipt-id", "admission-receipt-id"} {
		args = append(args, "--"+flag, "synthetic-loopback")
	}
	cmd := exec.CommandContext(ctx, "python3", args...)
	cmd.Env = append(os.Environ(), "no_proxy=127.0.0.1")
	log, err := cmd.CombinedOutput()
	require.NoError(t, err, string(log))
	raw, err := os.ReadFile(output)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "private-term")
	var report struct {
		Cases []struct {
			Status  string           `json:"timing_status"`
			Stages  map[string]int64 `json:"router_stages_us"`
			Outside int64            `json:"outside_stages_us"`
		} `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(raw, &report))
	require.Len(t, report.Cases, 2)
	for _, row := range report.Cases {
		require.Equal(t, "paired", row.Status)
		require.GreaterOrEqual(t, row.Stages["setup"], int64(7000))
		require.GreaterOrEqual(t, row.Stages["record"], int64(19125))
		require.Positive(t, row.Outside)
		t.Logf("stages_us=%v outside_us=%d", row.Stages, row.Outside)
	}
	require.Zero(t, report.Cases[0].Stages["retrieve"])
	require.GreaterOrEqual(t, report.Cases[1].Stages["retrieve"], int64(11000))
}
