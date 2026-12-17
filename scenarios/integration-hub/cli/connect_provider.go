package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/cli-core/keycatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

var agentConnect = func() bool { return cliutil.IsAgentControlledContext() || cliutil.IsLikelyAgentContext() }

const connectHelp = "integration-hub connect PROVIDER [--credential-stdin] [--access-app HTTPS_URL] checks an existing connection or requests a key privately on swarminator. Desktop setup discovers Web Console via tunnel-manager for Cloudflare sign-in and can send a private handoff notification.\nintegration-hub connect PROVIDER --mcp [SERVER] checks public discovery or starts shared OAuth. Use --routes to list setup options offline. For MCP-only entries, connect SERVER uses the exact catalog ID.\nintegration-hub connect PROVIDER --wait 10m observes authorized metadata only (maximum 30m). It never opens a browser or sends a notification."

func connectProvider(ctx context.Context, args []string, assertion string, in io.Reader, out io.Writer) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(out, connectHelp)
		return err
	}
	if len(args) < 1 {
		return errors.New(connectHelp)
	}
	if len(args) == 1 || (len(args) == 2 && args[1] == "--routes") {
		if routes := connectionRoutes(args[0]); routes != nil {
			if len(args) == 2 {
				return json.NewEncoder(out).Encode(routes)
			}
			if routes.Connect == "" && len(routes.MCP) > 0 {
				route, err := routes.selectMCP(nil)
				if err != nil {
					routes.render(out)
					return err
				}
				return connectMCP(ctx, route, in, out)
			}
		}
	}
	if len(args) > 1 && args[1] == "--mcp" {
		routes := routesFor(args[0])
		if routes == nil {
			return errors.New("unknown provider")
		}
		route, err := routes.selectMCP(args[2:])
		if err != nil {
			return err
		}
		return connectMCP(ctx, route, in, out)
	}
	c, ok := keycatalog.Lookup(args[0])
	if !ok || c.KeyPage == "" {
		return errors.New("no reviewed key page for this connector")
	}
	fs := flag.NewFlagSet("connect", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	wait := fs.Duration("wait", 0, "")
	stdin := fs.Bool("credential-stdin", false, "")
	app := fs.String("access-app", "", "")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 {
		return errors.New(connectHelp)
	}
	agent := agentConnect()
	waiting := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "wait" {
			waiting = true
		}
	})
	if waiting {
		if fs.NFlag() != 1 || *wait <= 0 || *wait > 30*time.Minute {
			return errors.New(connectHelp)
		}
		if agent {
			assertion = ""
		}
		bounded, cancel := context.WithTimeout(ctx, *wait)
		defer cancel()
		return waitForSetup(bounded, c, assertion, out, 10*time.Second, readSetupConnections)
	}
	desktop := !*stdin
	if agent && desktop {
		ready, err := inspectSetup(ctx, c, "", out, readSetupConnections)
		if ready {
			return nil
		}
		if err == nil {
			fmt.Fprintf(out, "After the owner completes setup, check with integration-hub connect %s --wait 10m\n", c.ID)
		} else if setupReadDenied(err) {
			fmt.Fprintln(out, "Saved connections unknown. Automatic confirmation requires integration-connections-reading for integration-hub:connections/self.")
		} else {
			return fmt.Errorf("cannot confirm connection state. Inspect integration-hub status --connections-only --connector %s", c.ID)
		}
	}
	handoff := func(reason string) error {
		fmt.Fprintln(out, c.KeyPage)
		if desktop && ctx.Err() == nil {
			host, _ := os.Hostname()
			if host == "swarminator" {
				if err := notifyProvider(ctx, c, reason+" "+c.KeyPage+" Never send a password, code or key in chat.", io.Discard); err != nil {
					return fmt.Errorf("%s (private notification failed)", reason)
				}
				fmt.Fprintln(out, "Private handoff notification requested.")
			}
		}
		return errors.New(reason)
	}
	const login = "Sign in as owner in Web Console → Integrations. Retry with --access-app followed by the Web Console HTTPS URL or a valid CF_ACCESS_JWT_ASSERTION in the environment."
	if strings.TrimSpace(assertion) == "" && *app == "" && desktop {
		if host, _ := os.Hostname(); host == "swarminator" {
			*app = discoverConsole(ctx)
		}
	}
	if agent {
		msg := "On swarminator, run integration-hub connect " + c.ID + " in your own terminal. It opens regular Chrome's Default profile. If your password manager icon is hidden, open the Extensions puzzle menu beside the address bar and pin it."
		if *app != "" && len(args) == 1 {
			msg += " Web Console " + *app + "."
		}
		return handoff(msg)
	}
	if strings.TrimSpace(assertion) == "" && *app != "" {
		var err error
		assertion, err = ownerLogin(ctx, *app)
		if err != nil {
			return handoff(login)
		}
	}
	if strings.TrimSpace(assertion) == "" {
		return handoff(login)
	}
	base, client, err := hubTransport(ctx)
	if err != nil {
		return err
	}
	call := func(op string, msg *commonv1.ConnectionMutationRequest) (any, error) {
		return executeConnection(ctx, client, base, assertion, op, msg, nil)
	}
	result, err := call("list", &commonv1.ConnectionMutationRequest{ConnectorId: c.ID})
	if connect.CodeOf(err) == connect.CodeUnauthenticated || connect.CodeOf(err) == connect.CodePermissionDenied {
		return handoff(login)
	}
	if err != nil {
		return errors.New("cannot check existing Hub connections")
	}
	rows := result.(*commonv1.ListConnectionsResponse).GetConnections()
	id := c.ID + "-default"
	switch len(rows) {
	case 0:
		if desktop {
			if err := setupProvider(ctx, []string{c.ID, "--open"}, out); err != nil {
				return handoff("Open the provider page and retry connect on swarminator or use --credential-stdin.")
			}
			fmt.Fprintln(out, "Create a key in Chrome and enter it only in the private Integration Hub dialog.")
			raw, err := desktopCommand(ctx, "zenity", "--password", "--title=Integration Hub — paste your "+c.Name+" API key").Output()
			if err != nil {
				return errors.New("private key entry cancelled or unavailable, retry with --credential-stdin")
			}
			defer clear(raw)
			in = bytes.NewReader(raw)
		}
		key, err := credentialValue(in)
		if err != nil {
			return err
		}
		if _, err = call("create", &commonv1.ConnectionMutationRequest{ConnectorId: c.ID, ConnectionId: id, DisplayName: c.Name, CredentialValue: key}); err != nil {
			return errors.New("creation unconfirmed, inspect Hub status before retrying")
		}
	case 1:
		if !desktop {
			return errors.New("connection already exists, use rotate for an explicit replacement")
		}
		id = rows[0].GetId()
		if id == "" || rows[0].GetConnectorId() != c.ID {
			return errors.New("unexpected connection in Hub response")
		}
	default:
		return errors.New("multiple connections, use integration-hub verify --connector PROVIDER --id ID")
	}
	msg := &commonv1.ConnectionMutationRequest{ConnectorId: c.ID, ConnectionId: id}
	probe, err := call("probe", msg)
	if err != nil {
		return errors.New("cannot probe stored key, inspect Hub status")
	}
	row := probe.(*commonv1.ConnectionMutationResponse).GetConnection()
	if row.GetId() != id || row.GetConnectorId() != c.ID || row.GetStatus() != commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED || row.GetFreshness() != "fresh" {
		return errors.New("stored key unavailable, inspect Hub status")
	}
	fmt.Fprintln(out, id, "stored key available")
	if _, ok := keycatalog.CheckFor(c.ID); !ok {
		fmt.Fprintln(out, "Provider acceptance unchecked.", c.ProviderCheckNote)
		return nil
	}
	check, err := call("verify", msg)
	if err != nil || !providerAccepted(check) {
		return errors.New("provider acceptance unconfirmed, inspect Hub status before rotating the stored key")
	}
	fmt.Fprintln(out, c.Name, "accepted the key.")
	return nil
}

// Accept only a unique enabled Web Console route matching its declared domain.
func discoverConsole(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	raw, err := desktopCommand(ctx, "tunnel-manager", "routes", "list", "--json").Output()
	if err != nil {
		return ""
	}
	var manifest struct {
		Routes []struct {
			Scenario, Subdomain, Domain string
			Enabled                     bool
			URL                         string `json:"public_url"`
		}
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return ""
	}
	app := ""
	for _, r := range manifest.Routes {
		if r.Scenario != "web-console" || !r.Enabled {
			continue
		}
		if app != "" || r.Subdomain != "web-console" || !regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`).MatchString(r.Domain) || r.URL != "https://"+r.Subdomain+"."+r.Domain {
			return ""
		}
		app = r.URL
	}
	return app
}

func (r providerRoutes) selectMCP(args []string) (mcpRoute, error) {
	for _, route := range r.MCP {
		if (len(args) == 0 && len(r.MCP) == 1) || (len(args) == 1 && args[0] == route.Server) {
			return route, nil
		}
	}
	return mcpRoute{}, fmt.Errorf("select a listed MCP server with integration-hub connect %s --routes", r.ID)
}

// Reuse the same local review gates and receipt writers as mcp tools/login.
// Never pass a REST credential or a browser assertion across transports.
func connectMCP(ctx context.Context, route mcpRoute, in io.Reader, out io.Writer) error {
	if route.Server == "vrooli-hub" {
		return connectSharedHub(ctx, out)
	}
	if route.Server == "gsc" {
		return connectSearchConsole(ctx, route, out)
	}
	switch route.Mode {
	case "oauth":
		return accountMCP(ctx, []string{"login", route.Server}, in, out)
	case "public":
		var buf bytes.Buffer
		if err := publicCommand(ctx, []string{"tools", route.Server}, nil, &buf, time.Now); err != nil {
			return err
		}
		var result struct {
			Matches bool              `json:"matches_expected"`
			Tools   []json.RawMessage `json:"tools"`
		}
		if json.Unmarshal(buf.Bytes(), &result) != nil || !result.Matches || len(result.Tools) == 0 {
			return errors.New("public discovery changed, review inventory before using tools")
		}
		_, err := fmt.Fprintf(out, "%s ready. %d reviewed tools. No tool invoked.\n", route.Server, len(result.Tools))
		return err
	default:
		return fmt.Errorf("%s requires manual setup. %s", route.Server, route.Action)
	}
}
