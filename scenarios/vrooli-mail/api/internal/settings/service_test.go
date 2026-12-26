package settings

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	_ "modernc.org/sqlite"
)

func TestSettingsServiceRequiresIndependentHumanAndRevision(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	service := Service{Repository: Store{DB: db}}
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read", "vrooli-mail:destructive"}}
	ctx := identity.WithPrincipal(context.Background(), human)
	if _, err = service.Get(context.Background()); !errors.Is(err, ErrDenied) {
		t.Fatalf("anonymous: %v", err)
	}
	agentCtx := provenance.NewContext(ctx, provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run", Subject: "owner"})
	if _, err = service.Update(agentCtx, Policy{AllowOwnerAgentsRead: true}, 1); !errors.Is(err, ErrDenied) {
		t.Fatalf("agent attribution: %v", err)
	}
	current, err := service.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	readOnly := human
	readOnly.Scopes = []string{"vrooli-mail:read", "vrooli-mail:write"}
	if _, err = service.Update(identity.WithPrincipal(context.Background(), readOnly), Policy{AllowOwnerAgentsRead: true}, current.Revision); !errors.Is(err, ErrDenied) {
		t.Fatalf("non-admin update: %v", err)
	}
	updated, err := service.Update(ctx, Policy{AllowOwnerAgentsRead: true}, current.Revision)
	if err != nil || !updated.AllowOwnerAgentsRead || updated.Revision != current.Revision+1 {
		t.Fatalf("update: %+v %v", updated, err)
	}
	if _, err = service.Update(ctx, Policy{}, current.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale update: %v", err)
	}
}
