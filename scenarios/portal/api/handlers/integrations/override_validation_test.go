package integrations

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	integrationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/integrations"
	"portal/internal/integrations/registry"
)

func TestUpdateOverrideRejectsUnknownValueWithoutReplacingSavedOverride(t *testing.T) {
	ctx := context.Background()
	dbHandle := db.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, dbHandle, apidb.SchemaProviderFunc(registry.Schema)); err != nil {
		t.Fatal(err)
	}
	service := registry.NewService(registry.Config{
		Store: registry.NewStore(dbHandle),
		Probes: map[registry.IntegrationID]registry.Probe{
			registry.IntegrationSearchHub: registry.ProbeFunc(func(context.Context) registry.ProbeResult {
				return registry.ProbeResult{OK: true}
			}),
		},
	})
	handler := NewHandler(service)
	valid, err := handler.UpdateOverride(ctx, connect.NewRequest(&integrationsv1.UpdateOverrideRequest{
		Override: integrationsv1.BehaviorOverride_BEHAVIOR_OVERRIDE_FORCE_PASSIVE,
	}))
	if err != nil {
		t.Fatalf("save supported override: %v", err)
	}
	if valid.Msg.GetStatus().GetOverride() != integrationsv1.BehaviorOverride_BEHAVIOR_OVERRIDE_FORCE_PASSIVE {
		t.Fatalf("saved override = %v", valid.Msg.GetStatus().GetOverride())
	}

	for _, unknown := range []integrationsv1.BehaviorOverride{integrationsv1.BehaviorOverride_BEHAVIOR_OVERRIDE_UNSPECIFIED, 99} {
		_, err = handler.UpdateOverride(ctx, connect.NewRequest(&integrationsv1.UpdateOverrideRequest{Override: unknown}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("override %v error = %v, want InvalidArgument", unknown, err)
		}
	}
	var saved string
	if err := dbHandle.QueryRowContext(ctx, "SELECT value FROM integration_settings WHERE key='behavior_override'").Scan(&saved); err != nil {
		t.Fatal(err)
	}
	if saved != string(registry.OverrideForcePassive) {
		t.Fatalf("unknown override replaced saved configuration: %q", saved)
	}

}
