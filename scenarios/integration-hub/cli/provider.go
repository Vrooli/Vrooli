package main

import (
	"fmt"
	"io"

	"github.com/vrooli/cli-core/keycatalog"
	"github.com/vrooli/cli-core/mcpcatalog"
)

var providerServers = mcpcatalog.ProviderServers()

type providerRoutes struct {
	MCP          []mcpRoute `json:"mcp,omitempty"`
	ID           string     `json:"id"`
	KeyPage      string     `json:"key_page,omitempty"`
	Connect      string     `json:"connect,omitempty"`
	Quote        string     `json:"quote,omitempty"`
	Reconcile    string     `json:"reconcile,omitempty"`
	WalletStatus string     `json:"wallet_status,omitempty"`
}

func routesFor(id string) *providerRoutes {
	c, ok := keycatalog.Lookup(id)
	if !ok && id != "gmail" && len(providerServers[id]) == 0 {
		return nil
	}
	r := &providerRoutes{ID: id, KeyPage: c.KeyPage}
	if len(providerServers[id]) > 0 {
		catalog, err := mcpcatalog.Load("")
		if err == nil {
			for _, name := range providerServers[id] {
				server, found := catalog.Lookup(name)
				if !found {
					continue
				}
				_, mode := server.ProviderRoute()
				route := mcpRoute{Server: name, Mode: mode, Action: server.Auth.NextStep}
				if name == "gsc" {
					route.ClientSetup = "https://console.cloud.google.com/auth/clients"
				}
				if mode == "public" || mode == "oauth" || route.ClientSetup != "" {
					route.Action = "integration-hub connect " + id + " --mcp " + name
				}
				r.MCP = append(r.MCP, route)
			}
		}
	}
	if c.KeyPage != "" {
		r.Connect = "integration-hub connect " + c.ID
	}
	switch id {
	case "openrouter", "firecrawl":
		r.Quote = "treasury rail tempo-setup " + id + " --preview"
		r.WalletStatus = "treasury rail tempo-status"
		r.Reconcile = "treasury rail tempo-reconcile"
	}
	return r
}
func (r providerRoutes) render(w io.Writer) {
	for _, route := range r.MCP {
		fmt.Fprintln(w, "MCP ·", route.Server, "·", route.Mode, "·", route.Action)
	}
	if r.KeyPage != "" {
		fmt.Fprintln(w, "API key ·", r.KeyPage, "·", r.Connect)
	}
	if r.Quote != "" {
		fmt.Fprintln(w, "Pay per request ·", r.Quote, "·", r.WalletStatus, "·", r.Reconcile)
	}
}

type mcpRoute struct {
	ClientSetup string `json:"client_setup,omitempty"`
	Server      string `json:"server"`
	Mode        string `json:"mode"`
	Action      string `json:"action"`
}

// Preserve a provider's API-key workflow when its name also identifies an
// MCP server. Server aliases only select their own explicitly mapped route.
func connectionRoutes(id string) *providerRoutes {
	if routes := routesFor(id); routes != nil {
		return routes
	}
	for provider, servers := range providerServers {
		for _, server := range servers {
			if server != id {
				continue
			}
			routes := routesFor(provider)
			route, err := routes.selectMCP([]string{id})
			if err != nil {
				return nil
			}
			return &providerRoutes{ID: id, MCP: []mcpRoute{route}}
		}
	}
	return nil
}
