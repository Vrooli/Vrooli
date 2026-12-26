package inventory

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"ai-gateway/internal/providers"
	"ai-gateway/internal/rolecatalog"
)

type inventoryFixtureAdapter struct {
	inventory providers.Inventory
	err       error
}

func (a inventoryFixtureAdapter) ListRoles(context.Context) (providers.Inventory, error) {
	return a.inventory, a.err
}

func (inventoryFixtureAdapter) Smoke(context.Context) providers.SmokeResult {
	return providers.SmokeResult{Status: "available"}
}

func TestListProviderRolesReportsMissingGatewayReferences(t *testing.T) {
	service := &Service{
		adapters: map[string]ProviderAdapter{
			"ollama": inventoryFixtureAdapter{inventory: providers.Inventory{Roles: []providers.Role{{Provider: "ollama", Role: "chat.default"}}}},
		},
		order: []string{"ollama"},
	}
	service.SetProviderRoleReferences([]rolecatalog.ProviderRoleReference{
		{GatewayRole: "extract.structured", Provider: "ollama", ResourceRole: "chat.default"},
		{GatewayRole: "chat.small", Provider: "ollama", ResourceRole: "chat.small"},
		{GatewayRole: "write.default", Provider: "openrouter", ResourceRole: "write.default"},
	})

	roles, warnings := service.ListProviderRoles(context.Background(), "ollama")
	if len(roles) != 1 || roles[0].Role != "chat.default" {
		t.Fatalf("roles = %#v, want only chat.default", roles)
	}
	want := []string{`gateway role "chat.small" references missing ollama role "chat.small"`}
	if !reflect.DeepEqual(warnings, want) {
		t.Fatalf("warnings = %#v, want %#v", warnings, want)
	}
}

func TestListProviderRolesDoesNotReportMissingRolesWhenOwnerReadFails(t *testing.T) {
	service := &Service{
		adapters: map[string]ProviderAdapter{
			"ollama": inventoryFixtureAdapter{err: errors.New("owner unavailable")},
		},
		order: []string{"ollama"},
	}
	service.SetProviderRoleReferences([]rolecatalog.ProviderRoleReference{
		{GatewayRole: "chat.default", Provider: "ollama", ResourceRole: "chat.default"},
	})

	_, warnings := service.ListProviderRoles(context.Background(), "ollama")
	if len(warnings) != 1 || warnings[0] != "ollama: owner unavailable" {
		t.Fatalf("warnings = %#v, want only owner read failure", warnings)
	}
}
