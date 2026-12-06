package accounts

import (
	"context"
	"database/sql"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/settings"
)

func TestAccessSettingsHandlerEnforcesAuthorityAndRevision(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(settings.Schema()); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(nil, nil).WithSettings(settings.Service{Repository: settings.Store{DB: db}})
	get := connect.NewRequest(&pb.GetAccessSettingsRequest{})
	if _, err = h.GetAccessSettings(context.Background(), get); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous: %v", err)
	}
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read", "vrooli-mail:destructive"}}
	ctx := identity.WithPrincipal(context.Background(), p)
	initial, err := h.GetAccessSettings(ctx, get)
	if err != nil {
		t.Fatal(err)
	}
	update := connect.NewRequest(&pb.UpdateAccessSettingsRequest{ExpectedRevision: initial.Msg.Revision, AllowOwnerAgentsRead: true})
	result, err := h.UpdateAccessSettings(ctx, update)
	if err != nil || !result.Msg.AllowOwnerAgentsRead {
		t.Fatalf("update %+v %v", result, err)
	}
	if _, err = h.UpdateAccessSettings(ctx, update); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("stale: %v", err)
	}
}
