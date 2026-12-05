package accounts

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts/accounts_v1connect"
)

type fixture struct {
	accountsconnect.UnimplementedAccountsServiceHandler
}

func (fixture) ListAccounts(context.Context, *connect.Request[accountsv1.ListAccountsRequest]) (*connect.Response[accountsv1.ListAccountsResponse], error) {
	return connect.NewResponse(&accountsv1.ListAccountsResponse{Accounts: []*accountsv1.Account{{Id: "a", DisplayName: "Work", Address: "work@example.test", Provider: "gmail"}}}), nil
}
func (fixture) GetAccount(_ context.Context, req *connect.Request[accountsv1.GetAccountRequest]) (*connect.Response[accountsv1.GetAccountResponse], error) {
	return connect.NewResponse(&accountsv1.GetAccountResponse{Account: &accountsv1.Account{Id: req.Msg.AccountId}}), nil
}

func TestListCallsAccountServiceAndRendersResults(t *testing.T) {
	path, handler := accountsconnect.NewAccountsServiceHandler(fixture{})
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	core := cliapptest.NewTestApp(t, mux)
	httpClient, base := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: accountsconnect.NewAccountsServiceClient(httpClient, base)}
	ctx, out := cliapptest.NewCapturedRunContext(core, cliapp.ArgSchema{}, cliapptest.TestRunContextOptions{})
	if err := cliapp.ProtoList(h.list, h.listReport).Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "work@example.test") || !strings.Contains(out.String(), "Found 1 permitted") {
		t.Fatalf("unexpected output: %s", out.String())
	}
}

type grantFixture struct {
	accountsconnect.UnimplementedAccountsServiceHandler
	draft        *accountsv1.GrantDraftRequest
	send         *accountsv1.GrantSendRequest
	revoke       *accountsv1.RevokeDraftRequest
	registration *accountsv1.RegisterAccountRequest
	rebinding    *accountsv1.RebindAccountRequest
}

func (f *grantFixture) RegisterAccount(_ context.Context, r *connect.Request[accountsv1.RegisterAccountRequest]) (*connect.Response[accountsv1.RegisterAccountResponse], error) {
	f.registration = r.Msg
	return connect.NewResponse(&accountsv1.RegisterAccountResponse{Account: &accountsv1.Account{Id: "account", BindingId: "binding"}}), nil
}
func (f *grantFixture) RebindAccount(_ context.Context, r *connect.Request[accountsv1.RebindAccountRequest]) (*connect.Response[accountsv1.RebindAccountResponse], error) {
	f.rebinding = r.Msg
	return connect.NewResponse(&accountsv1.RebindAccountResponse{Account: &accountsv1.Account{Id: "account", BindingId: "new-binding"}}), nil
}

func (f *grantFixture) GrantDraft(_ context.Context, r *connect.Request[accountsv1.GrantDraftRequest]) (*connect.Response[accountsv1.GrantDraftResponse], error) {
	f.draft = r.Msg
	return connect.NewResponse(&accountsv1.GrantDraftResponse{}), nil
}
func (f *grantFixture) GrantSend(_ context.Context, r *connect.Request[accountsv1.GrantSendRequest]) (*connect.Response[accountsv1.GrantSendResponse], error) {
	f.send = r.Msg
	return connect.NewResponse(&accountsv1.GrantSendResponse{}), nil
}
func (f *grantFixture) RevokeDraft(_ context.Context, r *connect.Request[accountsv1.RevokeDraftRequest]) (*connect.Response[accountsv1.RevokeDraftResponse], error) {
	f.revoke = r.Msg
	return connect.NewResponse(&accountsv1.RevokeDraftResponse{}), nil
}
func TestGrantCommandsCarryActorExpiryAndConfirmedAddress(t *testing.T) {
	fixture := &grantFixture{}
	path, handler := accountsconnect.NewAccountsServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	core := cliapptest.NewTestApp(t, mux)
	manifest, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	group, err := Register(core, manifest)
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) error {
		for _, cmd := range group.Subcommands {
			if cmd.Name == name {
				var output strings.Builder
				ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, args, core, &output, nil)
				if err != nil {
					return err
				}
				return cmd.RunCtx(ctx)
			}
		}
		t.Fatalf("missing %s", name)
		return nil
	}
	expiry := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	expected, _ := time.Parse(time.RFC3339, expiry)
	if err = run("register", "--connection", "connection", "--expires-at", expiry); err != nil || fixture.registration == nil || fixture.registration.ConnectionId != "connection" || fixture.registration.ReadGrantExpiresAtUnix != expected.Unix() {
		t.Fatalf("registration %+v %v", fixture.registration, err)
	}
	if err = run("rebind", "--account", "account", "--connection", "connection", "--expected-binding", "old-binding", "--expires-at", expiry); err != nil || fixture.rebinding == nil || fixture.rebinding.AccountId != "account" || fixture.rebinding.ConnectionId != "connection" || fixture.rebinding.ExpectedBindingId != "old-binding" || fixture.rebinding.ReadGrantExpiresAtUnix != expected.Unix() {
		t.Fatalf("rebinding %+v %v", fixture.rebinding, err)
	}
	fixture.registration = nil
	if err = run("register", "--connection", "connection", "--expires-at", "yesterday"); err == nil || fixture.registration != nil {
		t.Fatal("invalid registration expiry reached server")
	}
	if err = run("grant-draft", "--account", "a", "--run", "run-1", "--expires-at", expiry); err != nil || fixture.draft == nil || fixture.draft.AccountId != "a" || fixture.draft.AgentRunId != "run-1" {
		t.Fatalf("draft %+v %v", fixture.draft, err)
	}
	if err = run("grant-send", "--account", "a", "--address", "sender@example.test", "--expires-at", expiry); err != nil || fixture.send == nil || fixture.send.ConfirmedAddress != "sender@example.test" || fixture.send.AgentRunId != "" {
		t.Fatalf("send %+v %v", fixture.send, err)
	}
	if err = run("revoke-draft", "--account", "a", "--run", "run-1"); err != nil || fixture.revoke == nil || fixture.revoke.AgentRunId != "run-1" {
		t.Fatalf("revoke %+v %v", fixture.revoke, err)
	}
	fixture.draft = nil
	if err = run("grant-draft", "--account", "a", "--expires-at", "yesterday"); err == nil || fixture.draft != nil {
		t.Fatal("invalid expiry reached server")
	}
}

func TestAccountListReportsIncompleteResults(t *testing.T) {
	report := (&handlers{}).listReport(nil, &accountsv1.ListAccountsResponse{Incomplete: true})
	if !strings.Contains(strings.Join(report.Summary, " "), "incomplete") {
		t.Fatalf("summary %v", report.Summary)
	}
}
