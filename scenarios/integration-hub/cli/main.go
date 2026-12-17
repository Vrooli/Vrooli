package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/cli-core/keycatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
)

func main() {
	err := run(context.Background(), os.Args[1:], os.Getenv("CF_ACCESS_JWT_ASSERTION"), os.Stdin, os.Stdout)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	fmt.Fprintln(os.Stderr, err)
	if errors.Is(err, errUsage) {
		os.Exit(2)
	}
	os.Exit(1)
}

var errUsage = errors.New("integration-hub find|setup|connect|connectors|google|mcp|scrape|status|list|get|verify|create|probe|refresh|rotate|bind|unbind|revoke|delete")

var hubOperations = map[string]struct{}{
	"google": {}, "list": {}, "get": {}, "verify": {}, "create": {}, "probe": {},
	"refresh": {}, "rotate": {}, "bind": {}, "unbind": {}, "revoke": {}, "delete": {},
}

func run(ctx context.Context, args []string, assertion string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	op := args[0]
	if handled, err := runLocalCommand(ctx, op, args[1:], assertion, in, out); handled {
		return err
	}
	if _, ok := hubOperations[op]; !ok {
		return errUsage
	}
	return runHubOperation(ctx, op, args, assertion, in, out)
}

func runLocalCommand(ctx context.Context, op string, args []string, assertion string, in io.Reader, out io.Writer) (bool, error) {
	switch op {
	case "--help", "-h", "help":
		return true, printHelp(out)
	case "connect":
		return true, connectProvider(ctx, args, assertion, in, out)
	case "setup":
		return true, setupProvider(ctx, args, out)
	case "find":
		return true, findCommand(args, out, time.Now)
	case "connectors":
		return true, runConnectorsCommand(args, out)
	case "mcp":
		return true, publicCommand(ctx, args, in, out, time.Now)
	case "scrape":
		return true, runScrapeCommand(ctx, args, assertion, in, out)
	case "status":
		return true, statusCommand(ctx, args, out, assertion, time.Now)
	}
	return false, nil
}

func runConnectorsCommand(args []string, out io.Writer) error {
	if len(args) != 0 {
		return errUsage
	}
	return json.NewEncoder(out).Encode(keycatalog.All())
}

func runScrapeCommand(ctx context.Context, args []string, assertion string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h" || args[0] == "help") {
		return printScrapeHelp(out)
	}
	return runHubOperation(ctx, "scrape", append([]string{"scrape"}, args...), assertion, in, out)
}

func printHelp(out io.Writer) error {
	_, err := fmt.Fprintln(out, errUsage.Error()+"\n"+findHelp+"\n"+connectHelp)
	return err
}

func runHubOperation(ctx context.Context, op string, args []string, assertion string, in io.Reader, out io.Writer) error {
	base, client, err := hubTransport(ctx)
	if err != nil {
		return err
	}
	var result any
	if op == "google" {
		result, err = googleCommand(ctx, client, base, assertion, args[1:])
	} else if op == "scrape" {
		result, err = scrapeCommand(ctx, client, base, assertion, args[1:])
	} else {
		result, err = connectionCommand(ctx, client, base, assertion, args, in)
	}
	if err != nil {
		return err
	}
	return encodeOperationResult(out, op, result)
}

func encodeOperationResult(out io.Writer, op string, result any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(result); err != nil {
		return err
	}
	if op == "verify" && !providerAccepted(result) {
		return errors.New("provider acceptance was not confirmed")
	}
	return nil
}

func providerAccepted(result any) bool {
	check, ok := result.(map[string]any)
	return ok && check["state"] == "accepted"
}

func connectionCommand(ctx context.Context, transport *http.Client, base, assertion string, args []string, in io.Reader) (any, error) {
	op := args[0]
	msg, scopes, err := parseConnectionArgs(op, args[1:])
	if err != nil {
		return nil, err
	}
	if err := validateConnectionArgs(op, msg, in); err != nil {
		return nil, err
	}
	return executeConnection(ctx, transport, base, assertion, op, msg, scopes)
}

func parseConnectionArgs(op string, args []string) (*commonv1.ConnectionMutationRequest, stringList, error) {
	fs := flag.NewFlagSet(op, flag.ContinueOnError)
	msg := &commonv1.ConnectionMutationRequest{}
	var stdin bool
	var scopes stringList
	bindConnectionFlags(fs, op, msg, &scopes, &stdin)
	if err := fs.Parse(args); err != nil {
		return msg, nil, err
	}
	if fs.NArg() != 0 {
		return msg, nil, errors.New("unexpected positional argument")
	}
	if err := connectionInputFlag(op, stdin); err != nil {
		return msg, nil, err
	}
	return msg, scopes, nil
}

func bindConnectionFlags(fs *flag.FlagSet, op string, msg *commonv1.ConnectionMutationRequest, scopes *stringList, stdin *bool) {
	bindConnectionIdentityFlags(fs, op, msg)
	if op == "create" || op == "rotate" {
		fs.BoolVar(stdin, "credential-stdin", false, "read a write-only key from stdin")
	}
	bindConnectionDetailsFlags(fs, op, msg, scopes)
}

func bindConnectionIdentityFlags(fs *flag.FlagSet, op string, msg *commonv1.ConnectionMutationRequest) {
	if op != "list" {
		fs.StringVar(&msg.ConnectionId, "id", "", "connection id")
	}
	if op != "get" {
		fs.StringVar(&msg.ConnectorId, "connector", defaultConnectionConnector(op), "provider id")
	}
	if op != "get" && op != "list" && op != "verify" {
		fs.StringVar(&msg.RequestId, "request-id", "", "stable request ID for retry-safe operations")
	}
}

func defaultConnectionConnector(op string) string {
	if op == "create" {
		return "openrouter"
	}
	return ""
}

func bindConnectionDetailsFlags(fs *flag.FlagSet, op string, msg *commonv1.ConnectionMutationRequest, scopes *stringList) {
	switch op {
	case "create":
		fs.StringVar(&msg.DisplayName, "display-name", "", "display name")
	case "bind", "unbind":
		fs.StringVar(&msg.BindingScenarioSlug, "scenario", "", "scenario slug")
		fs.StringVar(&msg.BindingContext, "context", "", "binding context")
		fs.Var(scopes, "required-scope", "scope required by the target scenario (repeatable)")
	}
}

func connectionInputFlag(op string, stdin bool) error {
	if (op == "create" || op == "rotate") && !stdin {
		return errors.New("--credential-stdin is required")
	}
	return nil
}

func validateConnectionArgs(op string, msg *commonv1.ConnectionMutationRequest, in io.Reader) error {
	if op != "list" && strings.TrimSpace(msg.ConnectionId) == "" {
		return errors.New("--id is required")
	}
	if op == "create" || op == "rotate" {
		if op == "create" || msg.ConnectorId != "" {
			if _, ok := keycatalog.Lookup(msg.ConnectorId); !ok {
				return errors.New("unsupported API key connector")
			}
		}
		key, err := credentialValue(in)
		if err != nil {
			return err
		}
		msg.CredentialValue = key
	}
	return nil
}

func executeConnection(ctx context.Context, transport *http.Client, base, assertion, op string, msg *commonv1.ConnectionMutationRequest, scopes stringList) (any, error) {
	client := commonv1connect.NewConnectionServiceClient(transport, base)
	switch op {
	case "verify":
		if _, ok := keycatalog.CheckFor(msg.ConnectorId); !ok {
			return nil, errors.New("verify requires a supported --connector")
		}
		return hubJSON(ctx, transport, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/integrations/provider-checks", assertion, map[string]string{"id": msg.ConnectionId, "connector": msg.ConnectorId})
	case "list":
		req := connect.NewRequest(&commonv1.ListConnectionsRequest{ConnectorId: msg.ConnectorId})
		withAccessAssertion(req, assertion)
		resp, err := client.ListConnections(ctx, req)
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	case "create":
		req := connect.NewRequest(msg)
		withAccessAssertion(req, assertion)
		resp, err := client.CreateConnection(ctx, req)
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}
	msg.RequiredScopes = scopes
	req := connect.NewRequest(msg)
	withAccessAssertion(req, assertion)
	return mutation(ctx, client, op, req)
}

func hubTransport(ctx context.Context) (string, *http.Client, error) {
	base, err := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "integration-hub", EnvVars: []string{"INTEGRATION_HUB_API_BASE"}})
	if err != nil {
		return "", nil, errors.New("cannot resolve Integration Hub API base")
	}
	if !keycatalog.SecureBase(base) {
		return "", nil, errors.New("Integration Hub requires HTTPS or loopback HTTP without URL credentials, query or fragment")
	}
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	cliutil.NewHTTPClient(cliutil.HTTPClientOptions{Client: client})
	return base, client, nil
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return fmt.Errorf("scope cannot be empty")
	}
	*s = append(*s, value)
	return nil
}

func credentialValue(in io.Reader) (string, error) {
	const limit = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || len(raw) > limit {
		return "", errors.New("cannot read key or input exceeds 64 KiB")
	}
	key := strings.TrimSpace(string(raw))
	if key == "" || strings.ContainsAny(key, "\r\n\x00") {
		return "", errors.New("expected one nonempty API key on stdin")
	}
	return key, nil
}

func withAccessAssertion[T any](request *connect.Request[T], assertion string) {
	if assertion != "" {
		request.Header().Set("Cf-Access-Jwt-Assertion", assertion)
	}
}

func mutation(ctx context.Context, client commonv1connect.ConnectionServiceClient, operation string, request *connect.Request[commonv1.ConnectionMutationRequest]) (any, error) {
	switch operation {
	case "probe":
		return mutationResult(client.ProbeConnection(ctx, request))
	case "refresh":
		return mutationResult(client.RefreshConnection(ctx, request))
	case "rotate":
		return mutationResult(client.RotateConnection(ctx, request))
	case "bind":
		return mutationResult(client.BindConnection(ctx, request))
	case "unbind":
		return mutationResult(client.UnbindConnection(ctx, request))
	case "revoke":
		return mutationResult(client.RevokeConnection(ctx, request))
	case "delete":
		return mutationResult(client.DeleteConnection(ctx, request))
	case "get":
		return getConnection(ctx, client, request)
	default:
		return nil, fmt.Errorf("unknown operation %s", operation)
	}
}

func mutationResult[T any](response *connect.Response[T], err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func getConnection(ctx context.Context, client commonv1connect.ConnectionServiceClient, request *connect.Request[commonv1.ConnectionMutationRequest]) (any, error) {
	getRequest := connect.NewRequest(&commonv1.GetConnectionRequest{ConnectionId: request.Msg.GetConnectionId()})
	withAccessAssertion(getRequest, request.Header().Get("Cf-Access-Jwt-Assertion"))
	return mutationResult(client.GetConnection(ctx, getRequest))
}
