package inventory

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"ai-gateway/internal/providers"
	"ai-gateway/internal/rolecatalog"
)

type ProviderAdapter interface {
	ListRoles(ctx context.Context) (providers.Inventory, error)
	Smoke(ctx context.Context) providers.SmokeResult
}

type Service struct {
	adapters       map[string]ProviderAdapter
	order          []string
	logicalRoles   []providers.Role
	roleReferences []rolecatalog.ProviderRoleReference
}

func (s *Service) SetLogicalRoles(roles []string) {
	if s == nil {
		return
	}
	s.logicalRoles = make([]providers.Role, 0, len(roles))
	for _, role := range roles {
		role = strings.TrimSpace(role)
		if role == "" {
			continue
		}
		s.logicalRoles = append(s.logicalRoles, providers.Role{Provider: "ai-gateway", Role: role, Capabilities: []string{"typed-inference"}, Locality: "gateway", Status: "declared", PolicySchemaVersion: "catalog-v1"})
	}
	sort.Slice(s.logicalRoles, func(i, j int) bool { return s.logicalRoles[i].Role < s.logicalRoles[j].Role })
}

func (s *Service) SetProviderRoleReferences(references []rolecatalog.ProviderRoleReference) {
	if s == nil {
		return
	}
	s.roleReferences = append([]rolecatalog.ProviderRoleReference(nil), references...)
	sort.Slice(s.roleReferences, func(i, j int) bool {
		if s.roleReferences[i].Provider != s.roleReferences[j].Provider {
			return s.roleReferences[i].Provider < s.roleReferences[j].Provider
		}
		if s.roleReferences[i].ResourceRole != s.roleReferences[j].ResourceRole {
			return s.roleReferences[i].ResourceRole < s.roleReferences[j].ResourceRole
		}
		return s.roleReferences[i].GatewayRole < s.roleReferences[j].GatewayRole
	})
}

func NewService(adapters []providers.Adapter) *Service {
	wrapped := make([]ProviderAdapter, 0, len(adapters))
	for _, adapter := range adapters {
		wrapped = append(wrapped, adapter)
	}
	return NewServiceWithAdapters(wrapped)
}

func NewServiceWithAdapters(adapters []ProviderAdapter) *Service {
	svc := &Service{adapters: map[string]ProviderAdapter{}}
	for _, adapter := range adapters {
		name := providerName(adapter)
		if name == "" {
			continue
		}
		svc.adapters[name] = adapter
		svc.order = append(svc.order, name)
	}
	sort.Strings(svc.order)
	return svc
}

func (s *Service) ListProviderRoles(ctx context.Context, provider string) ([]providers.Role, []string) {
	var roles []providers.Role
	var warnings []string
	normalizedProvider := strings.ToLower(strings.TrimSpace(provider))
	if normalizedProvider == "ai-gateway" {
		roles = append([]providers.Role(nil), s.logicalRoles...)
		availableRoles := map[string]map[string]struct{}{"ai-gateway": inventoryRoleSet(roles)}
		return roles, s.missingRoleReferenceWarnings(map[string]bool{"ai-gateway": true}, availableRoles)
	}
	loadedProviders := map[string]bool{}
	availableRoles := map[string]map[string]struct{}{}
	if normalizedProvider == "" || normalizedProvider == "all" {
		roles = append(roles, s.logicalRoles...)
		loadedProviders["ai-gateway"] = true
		availableRoles["ai-gateway"] = inventoryRoleSet(s.logicalRoles)
	}
	selected := s.selectedProviders(provider)
	if len(selected) == 0 && strings.TrimSpace(provider) != "" {
		return nil, []string{fmt.Sprintf("%s: provider is not configured", strings.TrimSpace(provider))}
	}
	for _, name := range selected {
		inventory, err := s.adapters[name].ListRoles(ctx)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		loadedProviders[name] = true
		availableRoles[name] = inventoryRoleSet(inventory.Roles)
		roles = append(roles, inventory.Roles...)
		warnings = append(warnings, inventory.Warnings...)
	}
	warnings = append(warnings, s.missingRoleReferenceWarnings(loadedProviders, availableRoles)...)
	sort.Slice(roles, func(i, j int) bool {
		if roles[i].Provider == roles[j].Provider {
			return roles[i].Role < roles[j].Role
		}
		return roles[i].Provider < roles[j].Provider
	})
	return roles, warnings
}

func (s *Service) missingRoleReferenceWarnings(loadedProviders map[string]bool, availableRoles map[string]map[string]struct{}) []string {
	var warnings []string
	for _, reference := range s.roleReferences {
		provider := strings.ToLower(strings.TrimSpace(reference.Provider))
		resourceRole := strings.TrimSpace(reference.ResourceRole)
		if !loadedProviders[provider] {
			continue
		}
		if _, ok := availableRoles[provider][resourceRole]; ok {
			continue
		}
		warnings = append(warnings, fmt.Sprintf("gateway role %q references missing %s role %q", reference.GatewayRole, provider, resourceRole))
	}
	return warnings
}

func inventoryRoleSet(roles []providers.Role) map[string]struct{} {
	available := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		name := strings.TrimSpace(role.Role)
		if name != "" {
			available[name] = struct{}{}
		}
	}
	return available
}

func (s *Service) SmokeProvider(ctx context.Context, provider string) providers.SmokeResult {
	selected := s.selectedProviders(provider)
	if len(selected) == 0 {
		return providers.SmokeResult{Provider: strings.TrimSpace(provider), Status: "unavailable", Code: "unknown_provider", Message: "provider is not configured", ExitCode: -1}
	}
	if len(selected) > 1 {
		return providers.SmokeResult{Provider: "all", Status: "available", Code: "ok", Message: "use a specific provider for detailed smoke status"}
	}
	return s.adapters[selected[0]].Smoke(ctx)
}

func (s *Service) selectedProviders(provider string) []string {
	provider = strings.TrimSpace(strings.ToLower(provider))
	if provider == "" || provider == "all" {
		return append([]string{}, s.order...)
	}
	if _, ok := s.adapters[provider]; !ok {
		return nil
	}
	return []string{provider}
}

func providerName(adapter ProviderAdapter) string {
	if concrete, ok := adapter.(providers.Adapter); ok {
		return strings.TrimSpace(strings.ToLower(concrete.Provider))
	}
	if concrete, ok := adapter.(*providers.Adapter); ok {
		return strings.TrimSpace(strings.ToLower(concrete.Provider))
	}
	return ""
}
