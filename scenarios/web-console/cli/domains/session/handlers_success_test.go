package session

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/vrooli/cli-core/cliapp"
	sessionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions"
	sessionsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions/sessions_v1connect"
)

type sessionWaitClient struct {
	sessionsconnect.SessionsServiceClient
	calls int
}

func (c *sessionWaitClient) List(context.Context, *connect.Request[sessionsv1.ListRequest]) (*connect.Response[sessionsv1.ListResponse], error) {
	c.calls++
	if c.calls < 2 {
		return connect.NewResponse(&sessionsv1.ListResponse{}), nil
	}
	return connect.NewResponse(&sessionsv1.ListResponse{Sessions: []*sessionsv1.Session{{Id: "created-id", DisplayLabel: "launch-42"}}}), nil
}

func TestSessionWaitBlocksUntilLabelAppears(t *testing.T) {
	client := &sessionWaitClient{}
	var out bytes.Buffer
	h := &handlers{client: client}
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Stdout:      &out,
		Schema:      cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "label"}}, Flags: []cliapp.Flag{{Name: "timeout"}, {Name: "interval"}}},
		Positionals: map[string]string{"label": "launch-42"},
		Flags:       map[string]string{"timeout": "1s", "interval": "1ms"},
	})
	if err := h.waitForLabel(ctx); err != nil {
		t.Fatal(err)
	}
	if client.calls != 2 {
		t.Fatalf("List calls = %d, want 2", client.calls)
	}
	if !strings.Contains(out.String(), "created-id") {
		t.Fatalf("wait output %q does not identify session", out.String())
	}
}

type sessionTestClient struct {
	sessionsconnect.SessionsServiceClient
}

func (sessionTestClient) List(context.Context, *connect.Request[sessionsv1.ListRequest]) (*connect.Response[sessionsv1.ListResponse], error) {
	return connect.NewResponse(&sessionsv1.ListResponse{}), nil
}
func (sessionTestClient) Get(context.Context, *connect.Request[sessionsv1.GetRequest]) (*connect.Response[sessionsv1.GetResponse], error) {
	return connect.NewResponse(&sessionsv1.GetResponse{}), nil
}
func (sessionTestClient) Delete(context.Context, *connect.Request[sessionsv1.DeleteRequest]) (*connect.Response[sessionsv1.DeleteResponse], error) {
	return connect.NewResponse(&sessionsv1.DeleteResponse{}), nil
}
func (sessionTestClient) GetArchiveRetention(context.Context, *connect.Request[sessionsv1.GetArchiveRetentionRequest]) (*connect.Response[sessionsv1.GetArchiveRetentionResponse], error) {
	return connect.NewResponse(&sessionsv1.GetArchiveRetentionResponse{}), nil
}
func (sessionTestClient) PruneArchive(context.Context, *connect.Request[sessionsv1.PruneArchiveRequest]) (*connect.Response[sessionsv1.PruneArchiveResponse], error) {
	return connect.NewResponse(&sessionsv1.PruneArchiveResponse{}), nil
}
func (sessionTestClient) GetPolicy(context.Context, *connect.Request[sessionsv1.GetPolicyRequest]) (*connect.Response[sessionsv1.GetPolicyResponse], error) {
	return connect.NewResponse(&sessionsv1.GetPolicyResponse{}), nil
}
func (sessionTestClient) UpdatePolicy(context.Context, *connect.Request[sessionsv1.UpdatePolicyRequest]) (*connect.Response[sessionsv1.UpdatePolicyResponse], error) {
	return connect.NewResponse(&sessionsv1.UpdatePolicyResponse{}), nil
}
func (sessionTestClient) ListRecoverable(context.Context, *connect.Request[sessionsv1.ListRecoverableRequest]) (*connect.Response[sessionsv1.ListRecoverableResponse], error) {
	return connect.NewResponse(&sessionsv1.ListRecoverableResponse{}), nil
}
func (sessionTestClient) Recover(context.Context, *connect.Request[sessionsv1.RecoverRequest]) (*connect.Response[sessionsv1.RecoverResponse], error) {
	return connect.NewResponse(&sessionsv1.RecoverResponse{}), nil
}
func (sessionTestClient) DismissRecoverable(context.Context, *connect.Request[sessionsv1.DismissRecoverableRequest]) (*connect.Response[sessionsv1.DismissRecoverableResponse], error) {
	return connect.NewResponse(&sessionsv1.DismissRecoverableResponse{}), nil
}

func TestHandlersRenderSuccessfulResponses(t *testing.T) {
	body := t.TempDir() + "/policy.json"
	if err := os.WriteFile(body, []byte(`{"mode":"days","duration":"7d"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &handlers{client: sessionTestClient{}}
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "apply"}, {Name: "body-file"}, {Name: "operation-id"}, {Name: "confirm"}}, Positionals: []cliapp.Positional{{Name: "session-id"}}}
	ctx := func() cliapp.RunContext {
		return cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Schema: schema, Flags: map[string]string{"apply": "false", "body-file": body, "confirm": "DELETE:s1"}, Positionals: map[string]string{"session-id": "s1"}, JSON: true})
	}
	for _, call := range []func(cliapp.RunContext) error{h.list, h.archiveRetention, h.archivePrune, h.get, h.delete, h.policyGet, h.policySet, h.listRecoverable, h.recover, h.dismiss} {
		if err := call(ctx()); err != nil {
			t.Fatal(err)
		}
	}
}
