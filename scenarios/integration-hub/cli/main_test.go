package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/cli/internal/testutil"
)

// Local HTTP fixtures must never receive a live session identity or wait on
// the host broker. Tests of agent behavior can set their own fixture identity.
func TestMain(m *testing.M) {
	os.Unsetenv("VROOLI_AGENT_SESSION")
	os.Unsetenv("VROOLI_AGENT_IDENTITY_TOKEN")
	os.Exit(m.Run())
}

func TestCommandsSendOnlySelectedInputs(t *testing.T) {
	for _, op := range []string{"create", "rotate", "revoke", "delete", "probe", "refresh", "bind", "unbind", "verify", "list", "get"} {
		t.Run(op, func(t *testing.T) {
			calls := make(chan struct{}, 2)
			server := testutil.Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls <- struct{}{}
				if r.Header.Get("Cf-Access-Jwt-Assertion") != "fixture-owner" {
					t.Error("missing assertion")
				}
				if op == "verify" {
					if r.URL.Path != "/api/v1/integrations/provider-checks" {
						t.Error(r.URL.Path)
					}
					w.Header().Set("Content-Type", "application/json")
					io.WriteString(w, `{"state":"accepted"}`)
					return
				}
				want := strings.ToUpper(op[:1]) + op[1:] + "Connection"
				if op == "list" {
					want += "s"
				}
				if !strings.HasSuffix(r.URL.Path, "/"+want) {
					t.Error(r.URL.Path)
				}
				if op != "get" && op != "list" {
					handler := connect.NewUnaryHandler(r.URL.Path, func(_ context.Context, req *connect.Request[commonv1.ConnectionMutationRequest]) (*connect.Response[commonv1.ConnectionMutationResponse], error) {
						msg := req.Msg
						if msg.ConnectionId != "research" || msg.ConnectorId != "firecrawl" {
							t.Error("wrong provider or connection")
						}
						wantKey := ""
						if op == "create" || op == "rotate" {
							wantKey = "fixture-key"
						}
						if msg.CredentialValue != wantKey {
							t.Error("wrong key routing")
						}
						if (op == "bind" || op == "unbind") && (msg.BindingScenarioSlug != "web-search" || msg.BindingContext != "live-search" || strings.Join(msg.RequiredScopes, ",") != "search") {
							t.Error("wrong binding")
						}
						return connect.NewResponse(&commonv1.ConnectionMutationResponse{}), nil
					})
					handler.ServeHTTP(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/proto")
				w.WriteHeader(http.StatusOK)
			}))
			t.Setenv("INTEGRATION_HUB_API_BASE", server.URL)
			args := []string{op}
			if op != "list" {
				args = append(args, "--id", "research")
			}
			if op != "get" {
				args = append(args, "--connector", "firecrawl")
			}
			switch op {
			case "create", "rotate":
				args = append(args, "--credential-stdin")
			case "bind", "unbind":
				args = append(args, "--scenario", "web-search", "--context", "live-search", "--required-scope", "search")
			}
			var buf bytes.Buffer
			if err := run(t.Context(), args, "fixture-owner", strings.NewReader("fixture-key\n"), &buf); err != nil || len(calls) != 1 || strings.Contains(buf.String(), "fixture-") {
				t.Fatalf("dispatch %v, calls %d", err, len(calls))
			}
		})
	}
}

func TestRejectMalformedBeforeSending(t *testing.T) {
	server := testutil.Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected call") }))
	t.Setenv("INTEGRATION_HUB_API_BASE", server.URL)
	for _, args := range []string{"delete --id research more", "delete --credential-stdin --id research", "probe --id research --credential-stdin", "create --id research", "rotate --id research", "rotate --credential-stdin", "create --connector unknown --id research --credential-stdin", "list extra", "verify --id research"} {
		input := strings.NewReader("fixture-key")
		if err := run(t.Context(), strings.Fields(args), "", input, io.Discard); err == nil || input.Len() != len("fixture-key") {
			t.Errorf("unexpected read or success: %s", args)
		}
	}
	for _, input := range []string{"", "\n", "fixture-key\nsecond", "fixture-key\x00", strings.Repeat("a", 65537)} {
		if err := run(t.Context(), strings.Fields("rotate --id research --credential-stdin"), "", strings.NewReader(input), io.Discard); err == nil || strings.Contains(err.Error(), "fixture-key") {
			t.Error("invalid key accepted or logged")
		}
	}
}
