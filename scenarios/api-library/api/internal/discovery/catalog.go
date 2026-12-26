// Package discovery projects public metadata only. Never load an operator's
// MCP overlay or credential status into this unauthenticated catalog.
package discovery

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/hostedsearch"
	"github.com/vrooli/cli-core/keycatalog"
	"github.com/vrooli/cli-core/mcpcatalog"
)

//go:embed community.json
var snapshot []byte

//go:embed openapi.json
var specs []byte

//go:embed public_apis.json
var publicAPIs []byte

//go:embed awesome_mcp.json
var awesomeMCP []byte

//go:embed snapshot-manifest.json
var snapshotManifest []byte

type entry struct {
	keywords          string
	guides            []mcpcatalog.ToolGuide
	ToolMatches       []mcpcatalog.ToolGuide `json:"tool_matches,omitempty"`
	Scholarly         string                 `json:"scholarly,omitempty"`
	AgentTools        []string               `json:"agent_tools,omitempty"`
	ProviderID        string                 `json:"provider_id,omitempty"`
	AccessMode        string                 `json:"access_mode,omitempty"`
	PublicMCP         string                 `json:"public_mcp,omitempty"`
	BoundSearch       bool                   `json:"bound_search,omitempty"`
	KeyPage           string                 `json:"key_page,omitempty"`
	ProviderCheck     string                 `json:"provider_check,omitempty"`
	ProviderCheckDocs string                 `json:"provider_check_docs,omitempty"`
	ProviderCheckNote string                 `json:"provider_check_note,omitempty"`
	Trust             string                 `json:"trust"`
	Tools             []string               `json:"tools,omitempty"`
	ID                string                 `json:"id"`
	Name              string                 `json:"name"`
	Kind              string                 `json:"kind"`
	Description       string                 `json:"description"`
	URL               string                 `json:"url,omitempty"`
	Scope             string                 `json:"scope,omitempty"`
	Offer             string                 `json:"offer,omitempty"`
	Warnings          []string               `json:"warnings,omitempty"`
	Compatible        bool                   `json:"compatible,omitempty"`
	Card              *bool                  `json:"card_required,omitempty"`
	Phone             *bool                  `json:"phone_required,omitempty"`
	SourceChecked     string                 `json:"source_checked,omitempty"`
	Category          string                 `json:"category,omitempty"`
	Auth              string                 `json:"auth,omitempty"`
	HTTPS             string                 `json:"https,omitempty"`
	CORS              string                 `json:"cors,omitempty"`
	Record            string                 `json:"record,omitempty"`
	SourceName        string                 `json:"source_name"`
	SourceURL         string                 `json:"source_url"`
	LicenseURL        string                 `json:"license_url,omitempty"`
	RightsNote        string                 `json:"rights_note,omitempty"`
	CatalogID         string                 `json:"catalog_id"`
	Score             float64                `json:"score"`
}

type response struct {
	Total             int            `json:"total"`
	KindTotals        map[string]int `json:"kind_totals"`
	CommunityHash     string         `json:"community_sha256"`
	CommunitySource   string         `json:"community_source"`
	CommunityLicense  string         `json:"community_license"`
	OpenAPISource     string         `json:"openapi_source"`
	OpenAPILicense    string         `json:"openapi_license"`
	OpenAPIHash       string         `json:"openapi_sha256"`
	PublicAPIsSource  string         `json:"public_apis_source"`
	PublicAPIsLicense string         `json:"public_apis_license"`
	PublicAPIsHash    string         `json:"public_apis_sha256"`
	AwesomeMCPSource  string         `json:"awesome_mcp_source"`
	AwesomeMCPLicense string         `json:"awesome_mcp_license"`
	AwesomeMCPHash    string         `json:"awesome_mcp_sha256"`
	Results           []entry        `json:"results"`
	Attribution       string         `json:"attribution,omitempty"`
	Source            string         `json:"source,omitempty"`
	License           string         `json:"license,omitempty"`
}

const openAPILicenseURL = "https://github.com/APIs-guru/openapi-directory#licenses"

var directory = sync.OnceValues(load)

// Snapshot files can carry display metadata only. Decoding into entry
// directly would let a future import supply setup fields or expected tools.
type listing struct {
	ID, Name, Description, URL, Offer string
	Compatible, Card, Phone           *bool
	Verified                          string
	Warnings                          []string
}

type communitySnapshot struct {
	Revision  string
	SHA256    string
	Providers []listing
}

type openAPISnapshot struct {
	SHA256    string    `json:"sha256"`
	Providers []listing `json:"providers"`
}

type publicAPIListing struct {
	ID, Name, Description, URL, Category, Auth, HTTPS, CORS, Record string
}

type publicAPISnapshot struct {
	Revision  string             `json:"revision"`
	SHA256    string             `json:"sha256"`
	Entries   int                `json:"entries"`
	Providers []publicAPIListing `json:"providers"`
}

func verifySnapshotArtifacts(manifestRaw []byte, artifacts map[string][]byte) error {
	var manifest map[string]string
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		return fmt.Errorf("invalid discovery snapshot manifest")
	}
	if len(manifest) != len(artifacts) {
		return fmt.Errorf("discovery snapshot manifest does not match bundled sources")
	}
	for name, raw := range artifacts {
		digest := sha256.Sum256(raw)
		if manifest[name] != formatSnapshotDigest(hex.EncodeToString(digest[:])) {
			return fmt.Errorf("discovery snapshot integrity check failed")
		}
	}
	return nil
}

func formatSnapshotDigest(hexDigest string) string {
	if len(hexDigest) != 64 {
		return ""
	}
	var grouped strings.Builder
	grouped.WriteString("sha256:")
	for i := 0; i < len(hexDigest); i += 8 {
		if i > 0 {
			grouped.WriteByte('-')
		}
		grouped.WriteString(hexDigest[i : i+8])
	}
	return grouped.String()
}

func validDigest(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func validRevision(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 20
}

func validHTTPSURL(value string) bool {
	u, err := url.ParseRequestURI(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func validOpenAPISpecURL(value string) bool {
	if !validHTTPSURL(value) {
		return false
	}
	u, _ := url.ParseRequestURI(value)
	return strings.EqualFold(u.Hostname(), "api.apis.guru") && strings.HasPrefix(u.Path, "/v2/specs/")
}

func load() (response, error) {
	community, publicAPIDirectory, awesomeMCPDirectory, err := loadDirectorySnapshots()
	if err != nil {
		return response{}, err
	}
	builtin, err := mcpcatalog.Load("")
	if err != nil {
		return response{}, err
	}
	guides, err := builtin.ToolGuides()
	if err != nil {
		return response{}, err
	}
	out := directoryResponse(community, publicAPIDirectory, awesomeMCPDirectory)
	out.Results = builtInEntries(builtin, guides)
	if err := appendCommunityEntries(&out, community.Providers); err != nil {
		return response{}, err
	}
	if err := appendOpenAPIEntries(&out); err != nil {
		return response{}, err
	}
	for _, item := range publicAPIDirectory.Providers {
		out.Results = append(out.Results, entry{ID: item.ID, Name: item.Name, Kind: "public-apis", URL: item.URL, Description: item.Description, Category: item.Category, Auth: item.Auth, HTTPS: item.HTTPS, CORS: item.CORS, Record: item.Record})
	}
	appendAwesomeMCPEntries(&out, awesomeMCPDirectory)
	if err := prepareEntries(out.Results); err != nil {
		return response{}, err
	}
	return out, nil
}

func loadDirectorySnapshots() (communitySnapshot, publicAPISnapshot, awesomeMCPSnapshot, error) {
	if err := verifySnapshotArtifacts(snapshotManifest, map[string][]byte{
		"community.json":   snapshot,
		"openapi.json":     specs,
		"public_apis.json": publicAPIs,
		"awesome_mcp.json": awesomeMCP,
	}); err != nil {
		return communitySnapshot{}, publicAPISnapshot{}, awesomeMCPSnapshot{}, err
	}
	community, err := loadCommunitySnapshot(snapshot)
	if err != nil {
		return communitySnapshot{}, publicAPISnapshot{}, awesomeMCPSnapshot{}, err
	}
	publicAPIDirectory, err := loadPublicAPISnapshot(publicAPIs)
	if err != nil {
		return communitySnapshot{}, publicAPISnapshot{}, awesomeMCPSnapshot{}, err
	}
	awesomeMCPDirectory, err := loadAwesomeMCPSnapshot(awesomeMCP)
	if err != nil {
		return communitySnapshot{}, publicAPISnapshot{}, awesomeMCPSnapshot{}, err
	}
	return community, publicAPIDirectory, awesomeMCPDirectory, nil
}

func directoryResponse(community communitySnapshot, publicAPIDirectory publicAPISnapshot, awesomeMCPDirectory awesomeMCPSnapshot) response {
	return response{
		CommunityHash:     community.SHA256,
		CommunitySource:   "https://github.com/RitOnchain/awesome-free-ai-apis/blob/" + community.Revision + "/data/providers.json",
		CommunityLicense:  "https://creativecommons.org/licenses/by/4.0/",
		OpenAPILicense:    openAPILicenseURL,
		PublicAPIsSource:  "https://github.com/public-apis/public-apis/blob/" + publicAPIDirectory.Revision + "/README.md",
		PublicAPIsLicense: "https://github.com/public-apis/public-apis/blob/" + publicAPIDirectory.Revision + "/LICENSE",
		PublicAPIsHash:    publicAPIDirectory.SHA256,
		AwesomeMCPHash:    awesomeMCPDirectory.SHA256,
		AwesomeMCPSource:  "https://github.com/punkpeye/awesome-mcp-servers/blob/" + awesomeMCPDirectory.Revision + "/README.md",
		AwesomeMCPLicense: "https://github.com/punkpeye/awesome-mcp-servers/blob/" + awesomeMCPDirectory.Revision + "/LICENSE",
	}
}

func loadCommunitySnapshot(raw []byte) (communitySnapshot, error) {
	var snapshot communitySnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return communitySnapshot{}, err
	}
	if !validRevision(snapshot.Revision) || !validDigest(snapshot.SHA256) || len(snapshot.Providers) == 0 {
		return communitySnapshot{}, fmt.Errorf("invalid community snapshot metadata")
	}
	seen := make(map[string]struct{}, len(snapshot.Providers))
	for _, provider := range snapshot.Providers {
		if strings.TrimSpace(provider.ID) == "" || strings.TrimSpace(provider.Name) == "" || !validHTTPSURL(provider.URL) {
			return communitySnapshot{}, fmt.Errorf("invalid community listing")
		}
		if _, exists := seen[provider.ID]; exists {
			return communitySnapshot{}, fmt.Errorf("duplicate community listing")
		}
		seen[provider.ID] = struct{}{}
	}
	return snapshot, nil
}

func loadPublicAPISnapshot(raw []byte) (publicAPISnapshot, error) {
	var snapshot publicAPISnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return publicAPISnapshot{}, fmt.Errorf("invalid Public APIs snapshot")
	}
	if !validPublicAPISnapshotMetadata(snapshot) {
		return publicAPISnapshot{}, fmt.Errorf("invalid Public APIs snapshot metadata")
	}
	seen := make(map[string]struct{}, len(snapshot.Providers))
	for _, provider := range snapshot.Providers {
		if !validPublicAPIListing(provider) {
			return publicAPISnapshot{}, fmt.Errorf("invalid Public APIs listing")
		}
		if _, exists := seen[provider.ID]; exists {
			return publicAPISnapshot{}, fmt.Errorf("duplicate Public APIs listing")
		}
		seen[provider.ID] = struct{}{}
	}
	return snapshot, nil
}

func validPublicAPISnapshotMetadata(snapshot publicAPISnapshot) bool {
	return validRevision(snapshot.Revision) && validDigest(snapshot.SHA256) &&
		len(snapshot.Providers) > 0 && snapshot.Entries == len(snapshot.Providers)
}

func validPublicAPIListing(provider publicAPIListing) bool {
	if strings.TrimSpace(provider.ID) == "" || strings.TrimSpace(provider.Name) == "" ||
		strings.TrimSpace(provider.Category) == "" || strings.TrimSpace(provider.Record) == "" {
		return false
	}
	return provider.URL == "" || validHTTPSURL(provider.URL)
}

func loadOpenAPISnapshot(raw []byte) (openAPISnapshot, error) {
	var snapshot openAPISnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return openAPISnapshot{}, err
	}
	if !validDigest(snapshot.SHA256) || len(snapshot.Providers) == 0 {
		return openAPISnapshot{}, fmt.Errorf("invalid OpenAPI snapshot metadata")
	}
	seen := make(map[string]struct{}, len(snapshot.Providers))
	for _, item := range snapshot.Providers {
		if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.Name) == "" || !validOpenAPISpecURL(item.URL) {
			return openAPISnapshot{}, fmt.Errorf("invalid OpenAPI listing")
		}
		if _, exists := seen[item.ID]; exists {
			return openAPISnapshot{}, fmt.Errorf("duplicate OpenAPI listing")
		}
		seen[item.ID] = struct{}{}
	}
	return snapshot, nil
}

func builtInEntries(builtin mcpcatalog.Catalog, guides map[string][]mcpcatalog.ToolGuide) []entry {
	var entries []entry
	for _, c := range keycatalog.All() {
		_, boundSearch := hostedsearch.KeyEnv(c.ID)
		entries = append(entries, entry{ID: c.ID, ProviderID: c.ID, AccessMode: "key", Name: c.Name, Description: c.Purpose, URL: c.URL, Scope: c.Scope, Kind: "hub", KeyPage: c.KeyPage, BoundSearch: boundSearch, ProviderCheck: c.ProviderCheck, ProviderCheckDocs: c.ProviderCheckDocs, ProviderCheckNote: c.ProviderCheckNote})
	}
	entries = append(entries, entry{ID: "gmail", ProviderID: "gmail", AccessMode: "oauth", Name: "Gmail", Kind: "oauth", Description: "Google OAuth account selection and mailbox binding for Vrooli Mail", ProviderCheckNote: keycatalog.GmailHealthEvidenceNote})
	entries = append(entries, scholarlyIndexes()...)
	for _, server := range builtin.Servers {
		public, _ := builtin.PublicToolServer(server.ID)
		provider, mode := server.ProviderRoute()
		name := server.Name
		if name == "" {
			name = server.ID
		}
		entries = append(entries, entry{ID: server.ID, ProviderID: provider, AccessMode: mode, Name: name, Description: server.Description, Kind: "mcp", URL: server.URL, SourceName: server.SourceName, SourceURL: server.SourceURL, PublicMCP: public.URL, AgentTools: server.AgentTools, Tools: server.ExpectedTools, guides: guides[server.ID]})
	}
	return entries
}

func appendCommunityEntries(out *response, providers []listing) error {
	for _, c := range providers {
		if _, err := time.Parse("2006-01-02", c.Verified); err != nil || c.Card == nil || c.Phone == nil || c.Compatible == nil {
			return fmt.Errorf("missing community signup facts for %s", c.ID)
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
	return nil
}

func appendOpenAPIEntries(out *response) error {
	external, err := loadOpenAPISnapshot(specs)
	if err != nil {
		return err
	}
	out.OpenAPISource = openAPIURL
	out.OpenAPIHash = external.SHA256
	for _, item := range external.Providers {
		out.Results = append(out.Results, entry{ID: item.ID, Name: item.Name, Kind: "openapi", URL: item.URL, Description: strings.TrimSuffix(item.ID+" · "+item.Description, " · ")})
	}
	return nil
}

func prepareEntries(entries []entry) error {
	for i := range entries {
		if err := prepareEntry(&entries[i]); err != nil {
			return err
		}
	}
	return nil
}

func prepareEntry(e *entry) error {
	trust, ok := trustForKind(e.Kind)
	if !ok {
		return fmt.Errorf("unknown integration catalog source kind %q", e.Kind)
	}
	e.CatalogID = e.Kind + "." + e.ID
	e.Trust = trust
	if e.SourceName == "" {
		e.SourceName, e.SourceURL = provenance(*e)
	}
	if e.Kind == "scholarly" {
		e.RightsNote = "Provider metadata and abstracts may have item-specific terms; verify rights with the source and rightsholder."
	}
	if e.Kind == "community" {
		e.LicenseURL = "https://creativecommons.org/licenses/by/4.0/"
		e.RightsNote = "Selected metadata fields are adapted from the source; listing does not establish API access rights, terms, security, or availability."
	}
	e.keywords = entryKeywords(*e)
	return nil
}

func entryKeywords(e entry) string {
	keywords := strings.ToLower(strings.Join([]string{e.Name, e.ID, e.Kind, e.Scope, e.Description, e.Offer, e.Category, strings.Join(e.Warnings, " ")}, " "))
	if e.PublicMCP != "" {
		keywords += " public keyless mcp call"
	}
	if e.Kind == "hub" && e.ID == "openrouter" {
		keywords += " token prices pricing model rates"
	}
	if e.BoundSearch {
		keywords += " web-search search connected"
	}
	if e.Scholarly != "" {
		keywords += " public keyless web-search academic research " + e.Scholarly
	}
	return keywords
}

func trustForKind(kind string) (string, bool) {
	switch kind {
	case "hub", "mcp", "oauth", "scholarly":
		return "built_in", true
	case "community", "openapi", "public-apis", "awesome-mcp":
		return "unreviewed", true
	default:
		return "", false
	}
}

func provenance(e entry) (string, string) {
	switch e.Kind {
	case "hub", "oauth":
		return "Vrooli Integration Hub", "https://github.com/vrooli/vrooli/tree/main/scenarios/integration-hub"
	case "mcp":
		return "Vrooli MCP catalog", "https://github.com/vrooli/vrooli/tree/main/packages/cli-core/mcpcatalog"
	case "scholarly":
		return e.Name, e.URL
	case "community":
		return "Awesome Free AI APIs by @RitOnchain", "https://github.com/RitOnchain/awesome-free-ai-apis"
	case "openapi":
		return "APIs.guru OpenAPI Directory", openAPIURL
	case "public-apis":
		return "Public APIs repository", "https://github.com/public-apis/public-apis"
	case "awesome-mcp":
		return "Awesome MCP Servers by punkpeye", "https://github.com/punkpeye/awesome-mcp-servers"
	default:
		return "Unknown source", ""
	}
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
	"provider":   func(e entry, v string) bool { return e.Trust == "built_in" && e.ProviderID != "" && e.ProviderID == v },
	"access":     func(e entry, v string) bool { return e.Trust == "built_in" && e.AccessMode != "" && e.AccessMode == v },
	"trust":      func(e entry, v string) bool { return e.Trust == v },
	"source":     func(e entry, v string) bool { return e.Kind == v },
	"auth":       func(e entry, v string) bool { return e.Kind == "public-apis" && strings.EqualFold(e.Auth, v) },
	"https":      func(e entry, v string) bool { return e.Kind == "public-apis" && strings.EqualFold(e.HTTPS, v) },
	"cors":       func(e entry, v string) bool { return e.Kind == "public-apis" && strings.EqualFold(e.CORS, v) },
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
