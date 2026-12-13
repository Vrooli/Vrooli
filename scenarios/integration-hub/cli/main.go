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

var errUsage = errors.New("integration-hub find|connectors|google|mcp|status|list|get|verify|create|probe|refresh|rotate|bind|unbind|revoke|delete")

func run(ctx context.Context, args []string, assertion string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	op := args[0]
	switch op {
	case "--help", "-h", "help":
		_, err := fmt.Fprintln(out, errUsage.Error()+"\n"+findHelp)
		return err
	case "find":
		return findCommand(args[1:], out, time.Now)
	case "connectors":
		if len(args) != 1 {
			return errUsage
		}
		return json.NewEncoder(out).Encode(keycatalog.All())
	case "mcp":
		return publicCommand(ctx, args[1:], in, out, time.Now)
	case "status":
		return statusCommand(ctx, args[1:], out, assertion, time.Now)
	case "google", "list", "get", "verify", "create", "probe", "refresh", "rotate", "bind", "unbind", "revoke", "delete":
	default:
		return errUsage
	}
	base, client, err := hubTransport(ctx)
	if err != nil {
		return err
	}
	var result any
	if op == "google" {
		result, err = googleCommand(ctx, client, base, assertion, args[1:])
	} else {
		result, err = connectionCommand(ctx, client, base, assertion, args, in)
	}
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(result); err != nil {
		return err
	}
	if op == "verify" {
		check, ok := result.(map[string]any)
		if !ok || check["state"] != "accepted" {
			return errors.New("provider acceptance was not confirmed")
		}
	}
	return nil
}

func connectionCommand(ctx context.Context, transport *http.Client, base, assertion string, args []string, in io.Reader) (any, error) {
	op := args[0]
	fs := flag.NewFlagSet(op, flag.ContinueOnError)
	var msg commonv1.ConnectionMutationRequest

	var stdin bool
	var scopes stringList
	if op != "list" {
		fs.StringVar(&msg.ConnectionId, "id", "", "connection id")
	}
	if op != "get" {
		defaultConnector := ""
		if op == "create" {
			defaultConnector = "openrouter"
		}
		fs.StringVar(&msg.ConnectorId, "connector", defaultConnector, "provider id")
	}
	if op != "get" && op != "list" && op != "verify" {
		fs.StringVar(&msg.RequestId, "request-id", "", "stable request ID for retry-safe operations")
	}
	if op == "create" || op == "rotate" {
		fs.BoolVar(&stdin, "credential-stdin", false, "read a write-only key from stdin")
	}
	switch op {
	case "create":
		fs.StringVar(&msg.DisplayName, "display-name", "", "display name")
	case "bind", "unbind":
		fs.StringVar(&msg.BindingScenarioSlug, "scenario", "", "scenario slug")
		fs.StringVar(&msg.BindingContext, "context", "", "binding context")
		fs.Var(&scopes, "required-scope", "scope required by the target scenario (repeatable)")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 {
		return nil, errors.New("unexpected positional argument")
	}
	if op != "list" && strings.TrimSpace(msg.ConnectionId) == "" {
		return nil, errors.New("--id is required")
	}
	if op == "create" || op == "rotate" {
		if op == "create" || msg.ConnectorId != "" {
			if _, ok := keycatalog.Lookup(msg.ConnectorId); !ok {
				return nil, errors.New("unsupported API key connector")
			}
		}
		if !stdin {
			return nil, errors.New("--credential-stdin is required")
		}
		key, err := credentialValue(in)
		if err != nil {
			return nil, err
		}
		msg.CredentialValue = key
	}
	client := commonv1connect.NewConnectionServiceClient(transport, base)
	switch op {
	case "verify":
		if _, ok := keycatalog.CheckFor(msg.ConnectorId); !ok {
			return nil, errors.New("verify requires a supported --connector")
		}
		return hubJSON(ctx, transport, http.MethodPost, strings.TrimRight(base, "/")+"/provider-checks", assertion, map[string]string{"id": msg.ConnectionId, "connector": msg.ConnectorId})
	case "list":
		req := connect.NewRequest(&commonv1.ListConnectionsRequest{ConnectorId: msg.ConnectorId})
		withAccessAssertion(req, assertion)
		resp, err := client.ListConnections(ctx, req)
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	case "create":
		req := connect.NewRequest(&msg)
		withAccessAssertion(req, assertion)
		resp, err := client.CreateConnection(ctx, req)
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}
	msg.RequiredScopes = scopes
	req := connect.NewRequest(&msg)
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
		response, err := client.ProbeConnection(ctx, request)
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	case "refresh":
		response, err := client.RefreshConnection(ctx, request)
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	case "rotate":
		response, err := client.RotateConnection(ctx, request)
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	case "bind":
		response, err := client.BindConnection(ctx, request)
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	case "unbind":
		response, err := client.UnbindConnection(ctx, request)
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	case "revoke":
		response, err := client.RevokeConnection(ctx, request)
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	case "delete":
		response, err := client.DeleteConnection(ctx, request)
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	case "get":
		getRequest := connect.NewRequest(&commonv1.GetConnectionRequest{ConnectionId: request.Msg.GetConnectionId()})
		withAccessAssertion(getRequest, request.Header().Get("Cf-Access-Jwt-Assertion"))
		response, err := client.GetConnection(ctx, getRequest)
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	default:
		return nil, fmt.Errorf("unknown operation %s", operation)
	}
}
