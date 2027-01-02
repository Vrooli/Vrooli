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
	draft            *accountsv1.GrantDraftRequest
	send             *accountsv1.GrantSendRequest
	revoke           *accountsv1.RevokeDraftRequest
	registration     *accountsv1.RegisterAccountRequest
	rebinding        *accountsv1.RebindAccountRequest
	renewal          *accountsv1.RenewReadGrantRequest
	recovery         *accountsv1.ListRecoveryAccountsRequest
	syncStart        *accountsv1.StartSyncRequest
	syncAdvance      *accountsv1.AdvanceSyncRequest
	syncStatus       *accountsv1.GetSyncStatusRequest
	background       *accountsv1.GrantBackgroundRequest
	backgroundRevoke *accountsv1.RevokeBackgroundRequest
	accessUpdate     *accountsv1.UpdateAccessSettingsRequest
}

func (f *grantFixture) GetAccessSettings(context.Context, *connect.Request[accountsv1.GetAccessSettingsRequest]) (*connect.Response[accountsv1.AccessSettings], error) {
	return connect.NewResponse(&accountsv1.AccessSettings{Revision: 1}), nil
}
func (f *grantFixture) UpdateAccessSettings(_ context.Context, r *connect.Request[accountsv1.UpdateAccessSettingsRequest]) (*connect.Response[accountsv1.AccessSettings], error) {
	f.accessUpdate = r.Msg
	return connect.NewResponse(&accountsv1.AccessSettings{Revision: 2, AllowOwnerAgentsRead: r.Msg.AllowOwnerAgentsRead, AllowOwnerAgentsDraft: r.Msg.AllowOwnerAgentsDraft}), nil
}

func (f *grantFixture) GrantBackground(_ context.Context, r *connect.Request[accountsv1.GrantBackgroundRequest]) (*connect.Response[accountsv1.GrantBackgroundResponse], error) {
	f.background = r.Msg
	return connect.NewResponse(&accountsv1.GrantBackgroundResponse{GrantId: r.Msg.GrantId}), nil
}
func (f *grantFixture) RevokeBackground(_ context.Context, r *connect.Request[accountsv1.RevokeBackgroundRequest]) (*connect.Response[accountsv1.RevokeBackgroundResponse], error) {
	f.backgroundRevoke = r.Msg
	return connect.NewResponse(&accountsv1.RevokeBackgroundResponse{}), nil
}

func (f *grantFixture) StartSync(_ context.Context, r *connect.Request[accountsv1.StartSyncRequest]) (*connect.Response[accountsv1.SyncResponse], error) {
	f.syncStart = r.Msg
	return connect.NewResponse(&accountsv1.SyncResponse{Phase: "full"}), nil
}
func (f *grantFixture) AdvanceSync(_ context.Context, r *connect.Request[accountsv1.AdvanceSyncRequest]) (*connect.Response[accountsv1.SyncResponse], error) {
	f.syncAdvance = r.Msg
	return connect.NewResponse(&accountsv1.SyncResponse{Phase: "catchup", CapturedCount: 3}), nil
}
func (f *grantFixture) GetSyncStatus(_ context.Context, r *connect.Request[accountsv1.GetSyncStatusRequest]) (*connect.Response[accountsv1.SyncResponse], error) {
	f.syncStatus = r.Msg
	return connect.NewResponse(&accountsv1.SyncResponse{Phase: "idle", CapturedCount: 3}), nil
}

func (f *grantFixture) ListRecoveryAccounts(_ context.Context, r *connect.Request[accountsv1.ListRecoveryAccountsRequest]) (*connect.Response[accountsv1.ListRecoveryAccountsResponse], error) {
	f.recovery = r.Msg
	return connect.NewResponse(&accountsv1.ListRecoveryAccountsResponse{Accounts: []*accountsv1.RecoveryAccount{{AccountId: "account", BindingId: "old-binding"}}}), nil
}

func (f *grantFixture) RenewReadGrant(_ context.Context, r *connect.Request[accountsv1.RenewReadGrantRequest]) (*connect.Response[accountsv1.RenewReadGrantResponse], error) {
	f.renewal = r.Msg
	return connect.NewResponse(&accountsv1.RenewReadGrantResponse{ExpiresAtUnix: r.Msg.ExpiresAtUnix}), nil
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
	if err = run("access-settings"); err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if err = run("update-access-settings", "--revision", "1", "--read", "true", "--draft", "false", "--read-codes", "false"); err != nil || fixture.accessUpdate == nil || fixture.accessUpdate.ExpectedRevision != 1 || !fixture.accessUpdate.AllowOwnerAgentsRead || fixture.accessUpdate.AllowOwnerAgentsDraft || fixture.accessUpdate.AllowOwnerAgentsReadCodes {
		t.Fatalf("update settings %+v %v", fixture.accessUpdate, err)
	}
	fixture.accessUpdate = nil
	if err = run("update-access-settings", "--revision", "1", "--read", "maybe", "--draft", "false", "--read-codes", "false"); err == nil || fixture.accessUpdate != nil {
		t.Fatal("invalid setting reached server")
	}
	if err = run("grant-background", "--account", "account", "--grant", "grant", "--operations", "sync", "--expires-at", expiry); err != nil || fixture.background == nil || fixture.background.AccountId != "account" || fixture.background.GrantId != "grant" || !fixture.background.AllowSync || fixture.background.AllowNotice || fixture.background.ExpiresAtUnix != expected.Unix() {
		t.Fatalf("background grant %+v %v", fixture.background, err)
	}
	fixture.background = nil
	if err = run("grant-background", "--account", "account", "--grant", "grant", "--operations", "send", "--expires-at", expiry); err == nil || fixture.background != nil {
		t.Fatal("invalid background operation reached server")
	}
	if err = run("revoke-background", "--account", "account"); err != nil || fixture.backgroundRevoke == nil || fixture.backgroundRevoke.AccountId != "account" {
		t.Fatalf("background revoke %+v %v", fixture.backgroundRevoke, err)
	}
	if err = run("sync-start", "--account", "account", "--mode", "full"); err != nil || fixture.syncStart == nil || fixture.syncStart.AccountId != "account" || fixture.syncStart.Mode != "full" {
		t.Fatalf("sync start %+v %v", fixture.syncStart, err)
	}
	fixture.syncStart = nil
	if err = run("sync-start", "--account", "account", "--mode", "invalid"); err == nil || fixture.syncStart != nil {
		t.Fatal("invalid synchronization mode reached server")
	}
	if err = run("sync-advance", "--account", "account"); err != nil || fixture.syncAdvance == nil || fixture.syncAdvance.AccountId != "account" {
		t.Fatalf("sync advance %+v %v", fixture.syncAdvance, err)
	}
	if err = run("sync-status", "--account", "account"); err != nil || fixture.syncStatus == nil || fixture.syncStatus.AccountId != "account" {
		t.Fatalf("sync status %+v %v", fixture.syncStatus, err)
	}
	if err = run("recovery-list", "--after", "previous"); err != nil || fixture.recovery == nil || fixture.recovery.AfterAccountId != "previous" || fixture.recovery.Limit != 50 {
		t.Fatalf("recovery %+v %v", fixture.recovery, err)
	}
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "agent-fixture")
	if err = run("recovery-list", "--local-owner"); err == nil || !strings.Contains(err.Error(), "independent owner terminal") {
		t.Fatalf("agent owner exchange: %v", err)
	}
	if err = run("register", "--local-owner", "--connection", "connection", "--expires-at", expiry); err == nil || !strings.Contains(err.Error(), "independent owner terminal") {
		t.Fatalf("agent owner register exchange: %v", err)
	}
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "")
	if err = run("renew-read", "--account", "account", "--expires-at", expiry); err != nil || fixture.renewal == nil || fixture.renewal.AccountId != "account" || fixture.renewal.ExpiresAtUnix != expected.Unix() {
		t.Fatalf("renewal %+v %v", fixture.renewal, err)
	}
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
	if err = run("grant-draft", "--account", "a", "--expires-at", expiry); err != nil || fixture.draft == nil || fixture.draft.AccountId != "a" {
		t.Fatalf("draft %+v %v", fixture.draft, err)
	}
	if err = run("grant-send", "--account", "a", "--address", "sender@example.test", "--expires-at", expiry); err != nil || fixture.send == nil || fixture.send.ConfirmedAddress != "sender@example.test" {
		t.Fatalf("send %+v %v", fixture.send, err)
	}
	if err = run("revoke-draft", "--account", "a"); err != nil || fixture.revoke == nil || fixture.revoke.AccountId != "a" {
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

func TestAgentAccountReadRecovery(t *testing.T) {
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "private-token")
	for _, code := range []connect.Code{connect.CodeUnauthenticated, connect.CodePermissionDenied, connect.CodeUnavailable} {
		err := accountReadError("list accounts", connect.NewError(code, nil))
		if connect.CodeOf(err) != code || strings.Contains(err.Error(), "private-token") || strings.Contains(err.Error(), "--policy mail-reading --target vrooli-mail:account/ACCOUNT_ID") != (code != connect.CodeUnavailable) {
			t.Fatalf("unexpected refusal for %v: %v", code, err)
		}
	}
}
