// Package discovery projects public metadata only. Never load an operator's
// MCP overlay or credential status into this unauthenticated catalog.
package discovery

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	"github.com/vrooli/api-core/hostedsearch"
	"github.com/vrooli/cli-core/keycatalog"
	"github.com/vrooli/cli-core/mcpcatalog"
)

//go:embed community.json
var snapshot []byte

//go:embed openapi.json
var specs []byte

type entry struct {
	keywords      string
	guides        []mcpcatalog.ToolGuide
	ToolMatches   []mcpcatalog.ToolGuide `json:"tool_matches,omitempty"`
	Scholarly     string                 `json:"scholarly,omitempty"`
	PublicMCP     string                 `json:"public_mcp,omitempty"`
	BoundSearch   bool                   `json:"bound_search,omitempty"`
	ProviderCheck string                 `json:"provider_check,omitempty"`
	Trust         string                 `json:"trust"`
	Tools         []string               `json:"tools,omitempty"`
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	Kind          string                 `json:"kind"`
	Description   string                 `json:"description"`
	URL           string                 `json:"url,omitempty"`
	Scope         string                 `json:"scope,omitempty"`
	Offer         string                 `json:"offer,omitempty"`
	Warnings      []string               `json:"warnings,omitempty"`
	Compatible    bool                   `json:"compatible,omitempty"`
	Card          *bool                  `json:"card_required,omitempty"`
	Phone         *bool                  `json:"phone_required,omitempty"`
	SourceChecked string                 `json:"source_checked,omitempty"`
	CatalogID     string                 `json:"catalog_id"`
	Score         float64                `json:"score"`
}

type response struct {
	Total         int     `json:"total"`
	CommunityHash string  `json:"community_sha256"`
	OpenAPISource string  `json:"openapi_source"`
	OpenAPIHash   string  `json:"openapi_sha256"`
	Results       []entry `json:"results"`
	Attribution   string  `json:"attribution"`
	Source        string  `json:"source"`
	License       string  `json:"license"`
}

var directory = sync.OnceValues(load)

// Snapshot files can carry display metadata only. Decoding into entry
// directly would let a future import supply setup fields or expected tools.
type listing struct {
	ID, Name, Description, URL, Offer string
	Compatible, Card, Phone           *bool
	Verified                          string
	Warnings                          []string
}

func load() (response, error) {
	var community struct {
		Revision  string
		SHA256    string
		Providers []listing
	}
	if err := json.Unmarshal(snapshot, &community); err != nil {
		return response{}, err
	}
	builtin, err := mcpcatalog.Load("")
	if err != nil {
		return response{}, err
	}
	out := response{
		CommunityHash: community.SHA256,
		Attribution:   "Awesome Free AI APIs by @RitOnchain - https://github.com/RitOnchain/awesome-free-ai-apis (selected fields, URLs reduced to origins)",
		Source:        "https://github.com/RitOnchain/awesome-free-ai-apis/blob/" + community.Revision + "/data/providers.json",
		License:       "https://creativecommons.org/licenses/by/4.0/",
	}
	for _, c := range keycatalog.All() {
		_, boundSearch := hostedsearch.KeyEnv(c.ID)
		out.Results = append(out.Results, entry{ID: c.ID, Name: c.Name, Description: c.Purpose, URL: c.URL, Scope: c.Scope, Kind: "hub", BoundSearch: boundSearch, ProviderCheck: c.ProviderCheck})
	}
	out.Results = append(out.Results, entry{ID: "gmail", Name: "Gmail", Kind: "oauth", Description: "Google OAuth account selection and mailbox binding for Vrooli Mail"})
	out.Results = append(out.Results, scholarlyIndexes()...)
	guides, err := builtin.ToolGuides()
	if err != nil {
		return response{}, err
	}
	for _, server := range builtin.Servers {
		public, _ := builtin.PublicToolServer(server.ID)
		out.Results = append(out.Results, entry{ID: server.ID, Name: server.ID, Description: server.Description, Kind: "mcp", PublicMCP: public.URL, Tools: server.ExpectedTools, guides: guides[server.ID]})
	}
	for _, c := range community.Providers {
		if _, err := time.Parse("2006-01-02", c.Verified); err != nil || c.Card == nil || c.Phone == nil || c.Compatible == nil {
			return response{}, fmt.Errorf("missing community signup facts for %s", c.ID)
		}
		description := "AI API listing"
		if *c.Compatible {
			description += " · OpenAI-compatible"
		}
		description += fmt.Sprintf(" · Source reports %s and %s (checked by publisher %s)", requirement("card", *c.Card), requirement("phone", *c.Phone), c.Verified)
		out.Results = append(out.Results, entry{
			ID: c.ID, Name: c.Name, Kind: "community", URL: c.URL, Offer: c.Offer, Description: description,
			Warnings: c.Warnings, Compatible: *c.Compatible, Card: c.Card, Phone: c.Phone, SourceChecked: c.Verified,
		})
	}
	var external struct {
		SHA256    string
		Providers []listing
	}
	if err := json.Unmarshal(specs, &external); err != nil {
		return response{}, err
	}
	out.OpenAPISource = openAPIURL
	out.OpenAPIHash = external.SHA256
	for _, item := range external.Providers {
		out.Results = append(out.Results, entry{ID: item.ID, Name: item.Name, Kind: "openapi", URL: item.URL, Description: strings.TrimSuffix(item.ID+" · "+item.Description, " · ")})
	}
	for i, e := range out.Results {
		out.Results[i].CatalogID = e.Kind + "." + e.ID
		switch e.Kind {
		case "hub", "mcp", "oauth", "scholarly":
			out.Results[i].Trust = "built_in"
		default:
			out.Results[i].Trust = "unreviewed"
		}
		out.Results[i].keywords = strings.ToLower(strings.Join([]string{e.Name, e.ID, e.Kind, e.Scope, e.Description, e.Offer, strings.Join(e.Warnings, " ")}, " "))
		if e.PublicMCP != "" {
			out.Results[i].keywords += " public keyless mcp call"
		}
		if e.Kind == "hub" && e.ID == "openrouter" {
			out.Results[i].keywords += " token prices pricing model rates"
		}
		if e.BoundSearch {
			out.Results[i].keywords += " web-search search connected"
		}
		if e.Scholarly != "" {
			out.Results[i].keywords += " public keyless web-search academic research " + e.Scholarly
		}
	}
	return out, nil
}

func requirement(name string, required bool) string {
	if required {
		return name + " required"
	}
	return "no " + name
}

// Unknown signup requirements must never satisfy a negative filter.
func matchesRequirement(value string, required *bool) bool {
	return required != nil && (value == "yes" && *required || value == "no" && !*required)
}

// Only structured fields can satisfy these filters. For example, a
// provider whose title mentions OpenAI cannot claim compatibility that way.
var facets = map[string]func(entry, string) bool{
	"trust":      func(e entry, v string) bool { return e.Trust == v },
	"source":     func(e entry, v string) bool { return e.Kind == v },
	"offer":      func(e entry, v string) bool { return e.Offer == v },
	"card":       func(e entry, v string) bool { return matchesRequirement(v, e.Card) },
	"phone":      func(e entry, v string) bool { return matchesRequirement(v, e.Phone) },
	"compatible": func(e entry, v string) bool { return v == "openai" && e.Compatible },
	"warning": func(e entry, v string) bool {
		return v == "any" && len(e.Warnings) > 0 || slices.Contains(e.Warnings, v)
	},
}

// Search matches all terms. Trust and source filters only consult local
// classifications, never publisher-supplied names or descriptions.
func Search(query string) (response, error) {
	return Preview(query, 0)
}

// Preview counts every match but only allocates space for the requested
// rows. A non-positive limit selects the complete directory.
func Preview(query string, limit int) (response, error) {
	out, err := directory()
	if err != nil {
		return response{}, err
	}
	all := out.Results
	out.Results = []entry{}
	terms := strings.Fields(strings.ToLower(query))
	filters := map[string]string{}
	keywords := terms[:0]
	toolsOnly := false
	for _, term := range terms {
		key, value, found := strings.Cut(term, ":")
		if found && key == "tool" {
			if value == "" {
				return out, nil
			}
			toolsOnly = true
			if value != "*" {
				keywords = append(keywords, value)
			}
			continue
		}
		if !found || facets[key] == nil {
			keywords = append(keywords, term)
			continue
		}
		if key == "trust" {
			value = strings.ReplaceAll(value, "-", "_")
		}
		if existing, ok := filters[key]; value == "" || ok && existing != value {
			return out, nil
		}
		filters[key] = value
	}

entries:
	for _, e := range all {
		for key, value := range filters {
			if !facets[key](e, value) {
				continue entries
			}
		}
		if e.Kind == "mcp" && (toolsOnly || len(keywords) > 0) {
			e.ToolMatches = mcpcatalog.MatchTools(e.ID, e.guides, keywords)
		}
		if toolsOnly && len(e.ToolMatches) == 0 {
			continue
		}
		if len(e.ToolMatches) == 0 {
			for _, term := range keywords {
				if !strings.Contains(e.keywords, term) {
					continue entries
				}
			}
		}
		// Directory search is an exact conjunction over normalized terms. Its
		// relevance is binary and lexical, not a semantic similarity estimate.
		if len(keywords) > 0 || toolsOnly {
			e.Score = 1
		}
		out.Total++
		if limit <= 0 || len(out.Results) < limit {
			out.Results = append(out.Results, e)
		}
	}
	return out, nil
}

func Handler(w http.ResponseWriter, r *http.Request) {
	out, err := Search(r.URL.Query().Get("q"))
	if err != nil {
		http.Error(w, "Integration catalog unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, out)
}
