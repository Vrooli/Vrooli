package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	"github.com/vrooli/vrooli/scenarios/integration-hub/cli/internal/testutil"
)

type connectFixture struct {
	rpc.UnimplementedConnectionServiceHandler
	row *pb.Connection
}

func (f *connectFixture) ListConnections(_ context.Context, req *connect.Request[pb.ListConnectionsRequest]) (*connect.Response[pb.ListConnectionsResponse], error) {
	if req.Msg.ConnectorId != "firecrawl" || req.Header().Get("Cf-Access-Jwt-Assertion") != "owner" {
		return nil, connect.NewError(connect.CodeUnauthenticated, fmt.Errorf("invalid"))
	}
	res := &pb.ListConnectionsResponse{}
	if f.row != nil {
		res.Connections = []*pb.Connection{f.row}
	}
	return connect.NewResponse(res), nil
}
func (f *connectFixture) CreateConnection(_ context.Context, req *connect.Request[pb.ConnectionMutationRequest]) (*connect.Response[pb.ConnectionMutationResponse], error) {
	if f.row != nil || req.Msg.CredentialValue != "synthetic-key" || req.Msg.ConnectionId != "firecrawl-default" || req.Header().Get("Cf-Access-Jwt-Assertion") != "owner" {
		return nil, fmt.Errorf("bad create")
	}
	f.row = &pb.Connection{Id: req.Msg.ConnectionId, ConnectorId: req.Msg.ConnectorId}
	return connect.NewResponse(&pb.ConnectionMutationResponse{Connection: f.row}), nil
}
func (f *connectFixture) ProbeConnection(_ context.Context, req *connect.Request[pb.ConnectionMutationRequest]) (*connect.Response[pb.ConnectionMutationResponse], error) {
	if f.row == nil || req.Msg.CredentialValue != "" || req.Msg.ConnectionId != f.row.Id || req.Header().Get("Cf-Access-Jwt-Assertion") != "owner" {
		return nil, fmt.Errorf("bad probe")
	}
	f.row.Status = pb.ConnectionStatus_CONNECTION_STATUS_CONNECTED
	f.row.Freshness = "fresh"
	return connect.NewResponse(&pb.ConnectionMutationResponse{Connection: f.row}), nil
}
func TestConnectFirecrawl(t *testing.T) {
	old := agentConnect
	t.Cleanup(func() { agentConnect = old })
	agentConnect = func() bool { return false }
	mux := http.NewServeMux()
	mux.Handle(rpc.NewConnectionServiceHandler(&connectFixture{}))
	checks := 0
	mux.HandleFunc("/api/v1/integrations/provider-checks", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cf-Access-Jwt-Assertion") != "owner" {
			t.Error("missing assertion")
		}
		checks++
		if checks == 2 {
			fmt.Fprint(w, `{"state":"rejected"}`)
			return
		}
		fmt.Fprint(w, `{"state":"accepted"}`)
	})
	t.Setenv("INTEGRATION_HUB_API_BASE", testutil.Server(t, mux).URL)
	t.Setenv("CF_ACCESS_JWT_ASSERTION", "owner")
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for name, body := range map[string]string{"zenity": "echo synthetic-key", "systemd-run": "exit 0", "notification-hub": "exit 1"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n[ -z \"$CF_ACCESS_JWT_ASSERTION\" ] || exit 2\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"connect", "firecrawl"}
	if host, _ := os.Hostname(); host != "swarminator" {
		args = append(args, "--credential-stdin")
	}
	var out bytes.Buffer
	if err := run(t.Context(), args, "owner", strings.NewReader("synthetic-key"), &out); err != nil || !strings.Contains(out.String(), "accepted the key") || strings.Contains(out.String(), "synthetic-key") {
		t.Fatal(err, out.String())
	}
	if err := run(t.Context(), args[:2], "owner", nil, &out); err == nil || checks != 2 {
		t.Fatal("provider rejection missed", err)
	}
	for _, a := range [][]string{{"connect", "firecrawl", "--credential-stdin"}, {"connect", "firecrawl", "synthetic-key"}, {"connect", "unknown"}} {
		if err := run(t.Context(), a, "owner", nil, &out); err == nil || strings.Contains(err.Error(), "synthetic-key") {
			t.Fatal(err)
		}
	}
}

func TestConnectHandoff(t *testing.T) {
	oldRead := readSetupConnections
	t.Cleanup(func() { readSetupConnections = oldRead })
	readSetupConnections = func(context.Context, string, string) ([]*pb.Connection, error) {
		return nil, connect.NewError(connect.CodeUnauthenticated, fmt.Errorf("denied"))
	}
	old := agentConnect
	t.Cleanup(func() { agentConnect = old })
	agentConnect = func() bool { return true }
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("MARKER", filepath.Join(dir, "called"))
	if err := os.WriteFile(filepath.Join(dir, "notification-hub"), []byte("#!/bin/sh\necho \"$@\" > \"$MARKER\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	args := []string{"connect", "firecrawl"}
	if err := run(t.Context(), append(args, "--credential-stdin"), "", nil, &out); err == nil {
		t.Fatal("missing assertion accepted")
	}
	if _, err := os.Stat(os.Getenv("MARKER")); !os.IsNotExist(err) {
		t.Fatal("unexpected notification")
	}
	if err := run(t.Context(), args, "", nil, &out); err == nil || !strings.Contains(err.Error(), "integration-hub connect firecrawl") {
		t.Fatal(err)
	}
	if host, _ := os.Hostname(); host == "swarminator" {
		body, err := os.ReadFile(os.Getenv("MARKER"))
		if err != nil || !bytes.Contains(body, []byte("--sensitivity-label private --idempotency-key hub-login-firecrawl-")) {
			t.Fatal(err, string(body))
		}
	}
}

func TestConsoleDiscovery(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	script := `#!/bin/sh
[ "$*" = "routes list --json" ] || exit 1
echo "$ROUTES"
`
	if err := os.WriteFile(filepath.Join(dir, "tunnel-manager"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	const route = `{"scenario":"web-console","subdomain":"web-console","domain":"example.org","enabled":true,"public_url":"https://web-console.example.org"}`
	for rows, want := range map[string]string{route: "https://web-console.example.org", route + "," + route: "", strings.Replace(route, "true", "false", 1): "", strings.Replace(route, "https://", "https://evil.", 1): ""} {
		t.Setenv("ROUTES", `{"routes":[`+rows+`]}`)
		if got := discoverConsole(t.Context()); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestConnectRoutesOffline(t *testing.T) {
	var out bytes.Buffer
	if err := connectProvider(context.Background(), []string{"firecrawl", "--routes"}, "", nil, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "integration-hub connect firecrawl --mcp firecrawl-oauth") || !strings.Contains(out.String(), "api-keys") {
		t.Fatal(out.String())
	}
	for _, args := range [][]string{{"firecrawl", "--mcp"}, {"firecrawl", "--mcp", "github"}, {"firecrawl", "--mcp", "firecrawl-oauth", "--credential-stdin"}, {"github", "--mcp"}, {"other", "--routes"}} {
		if err := connectProvider(context.Background(), args, "", nil, &out); err == nil {
			t.Fatal(args)
		}
	}
	route, err := routesFor("huggingface").selectMCP(nil)
	if err != nil || route.Mode != "public" || route.Server != "huggingface-hub" {
		t.Fatal(route, err)
	}
}

func TestConnectServerAliases(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for provider, servers := range providerServers {
		for _, id := range servers {
			r := connectionRoutes(id)
			if r == nil {
				t.Errorf("unresolved %s", id)
				continue
			}
			route, err := r.selectMCP([]string{id})
			if err != nil || route.Server != id {
				t.Errorf("missing %s", id)
			}
			if id != provider && (len(r.MCP) != 1 || r.Connect != "" || r.KeyPage != "") {
				t.Errorf("cross-transport alias %s", id)
			}
		}
	}
	if r := connectionRoutes("firecrawl"); r.Connect != "integration-hub connect firecrawl" || len(r.MCP) != 3 {
		t.Fatal("lost API key route")
	}
	if r := connectionRoutes("firecrawl-oauth"); r.MCP[0].Mode != "oauth" {
		t.Fatal("OAuth redirected")
	}
	if connectionRoutes("firecrawl-unknown") != nil {
		t.Fatal("unreviewed alias")
	}
	var out bytes.Buffer
	err := connectProvider(context.Background(), []string{"stripe-payments"}, "", nil, &out)
	if err == nil || !strings.Contains(err.Error(), "manual setup") {
		t.Fatal(err)
	}
}
