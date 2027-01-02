package models

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/catalog"
	"github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/catalog/catalog_v1connect"
	inventory "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inventory"
	"github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inventory/inventory_v1connect"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

type writingRole struct {
	ID          string       `json:"id"`
	Label       string       `json:"label"`
	Description string       `json:"description"`
	Local       []localModel `json:"local,omitempty"`
}

type localModel struct {
	Provider     string `json:"provider"`
	ResourceRole string `json:"resourceRole"`
	Model        string `json:"model"`
	Status       string `json:"status"`
}

// Prose Studio owns its supported operations. The gateway owns the bindings.
// Look up current models only for display, never to select or dispatch inference.
var modelRoles = []writingRole{
	{ID: "write.default", Label: "Default writing", Description: "General drafting, revision and long-form scripts."},
	{ID: "write.human", Label: "Human voice", Description: "Natural phrasing and tone. On a local-first host, prefers the measured stronger installed local writer when capacity fits, then Prose or hosted prose. A personal voice is selected separately."},
	{ID: "write.diverse", Label: "Style exploration", Description: "Explore different approaches to the same brief."},
	{ID: "write.cadence", Label: "Cadence-9B · noncommercial only", Description: "Local personal experiments only. Cadence-9B by abhisheke203 (CC BY-NC 4.0). Exclude client work, marketing and monetized projects."},
}

func SupportsRole(id string) bool {
	for _, role := range modelRoles {
		if role.ID == id {
			return true
		}
	}
	return false
}

func roles(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	list := append([]writingRole(nil), modelRoles...)
	complete := describeLocalModels(ctx, strings.TrimSpace(os.Getenv("AI_GATEWAY_URL")), list)
	response := map[string]any{"roles": list, "inventoryComplete": complete}
	if r.URL.Query().Get("view") != "writing" {
		response["datasets"] = datasets()
		response["bases"] = writingBases()
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, response)
}

func describeLocalModels(ctx context.Context, base string, list []writingRole) bool {
	if base == "" {
		return false
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ref, err := catalog_v1connect.NewCatalogServiceClient(client, base).GetCapabilityCatalog(ctx, connect.NewRequest(&catalog.GetCapabilityCatalogRequest{}))
	if err != nil {
		return false
	}
	local := localProviders(ref.Msg)
	// Each provider is queried once, even when several writing roles share it.
	known := map[string]map[string]*inventory.ProviderRole{}
	lookup := inventory_v1connect.NewInventoryServiceClient(client, base)
	complete := true
	pending := map[string]*writingRole{}
	for i := range list {
		pending[list[i].ID] = &list[i]
	}
	for _, role := range ref.Msg.GetRoles() {
		target := pending[role.GetId()]
		if target == nil {
			continue
		}
		delete(pending, role.GetId())
		if strings.HasPrefix(target.ID, "prose.private.") && len(role.GetCandidates()) != 1 {
			// Private roles must never have a second route, even a hosted fallback.
			return false
		}
		if !resolveCandidates(ctx, lookup, local, known, target, role.GetCandidates()) {
			complete = false
		}
	}
	return complete && len(pending) == 0
}

func localBindings(ctx context.Context, lookup inventory_v1connect.InventoryServiceClient, provider string) map[string]*inventory.ProviderRole {
	reply, err := lookup.ListProviderRoles(ctx, connect.NewRequest(&inventory.ListProviderRolesRequest{Provider: provider}))
	if err != nil {
		return nil
	}
	bindings := map[string]*inventory.ProviderRole{}
	for _, entry := range reply.Msg.GetRoles() {
		if entry.GetProvider() == provider && entry.GetLocality() == "local" {
			bindings[entry.GetRole()] = entry
		}
	}
	return bindings
}

func resolveCandidates(ctx context.Context, lookup inventory_v1connect.InventoryServiceClient, local map[string]bool, known map[string]map[string]*inventory.ProviderRole, target *writingRole, candidates []*common.AIGatewayRoleCandidate) bool {
	complete := true
	for _, candidate := range candidates {
		provider := candidate.GetProvider()
		if !local[provider] {
			continue
		}
		if _, queried := known[provider]; !queried {
			known[provider] = localBindings(ctx, lookup, provider)
		}
		binding := known[provider][candidate.GetResourceRole()]
		if binding.GetModel() == "" {
			complete = false
			continue
		}
		target.Local = append(target.Local, localModel{
			Provider: provider, ResourceRole: binding.GetRole(),
			Model: binding.GetModel(), Status: binding.GetStatus(),
		})
	}
	return complete
}

func localProviders(c *common.AIGatewayCapabilityCatalog) map[string]bool {
	local := map[string]bool{}
	for _, p := range c.GetProviders() {
		if p.GetLocality() == "local" {
			local[p.GetId()] = true
		}
	}
	return local
}
