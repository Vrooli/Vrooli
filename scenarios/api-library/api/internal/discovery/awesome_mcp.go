package discovery

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

type awesomeMCPSnapshot struct {
	Revision  string              `json:"revision"`
	SHA256    string              `json:"sha256"`
	Entries   int                 `json:"entries"`
	Providers []awesomeMCPListing `json:"providers"`
}

type awesomeMCPListing struct {
	ID, Name, Description, URL, Category, Record string
}

func loadAwesomeMCPSnapshot(raw []byte) (awesomeMCPSnapshot, error) {
	var snapshot awesomeMCPSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return awesomeMCPSnapshot{}, fmt.Errorf("invalid Awesome MCP snapshot")
	}
	if !validAwesomeMCPSnapshotMetadata(snapshot) {
		return awesomeMCPSnapshot{}, fmt.Errorf("invalid Awesome MCP snapshot metadata")
	}
	if err := validateAwesomeMCPListings(snapshot.Providers); err != nil {
		return awesomeMCPSnapshot{}, err
	}
	return snapshot, nil
}

func validAwesomeMCPSnapshotMetadata(snapshot awesomeMCPSnapshot) bool {
	return validRevision(snapshot.Revision) && validDigest(snapshot.SHA256) && len(snapshot.Providers) > 0 && snapshot.Entries == len(snapshot.Providers)
}

func validateAwesomeMCPListings(providers []awesomeMCPListing) error {
	seen := make(map[string]struct{}, len(providers))
	for _, provider := range providers {
		if !validAwesomeMCPListing(provider) {
			return fmt.Errorf("invalid Awesome MCP listing")
		}
		if _, exists := seen[provider.ID]; exists {
			return fmt.Errorf("duplicate Awesome MCP listing")
		}
		seen[provider.ID] = struct{}{}
	}
	return nil
}

func validAwesomeMCPListing(provider awesomeMCPListing) bool {
	return strings.TrimSpace(provider.ID) != "" && strings.TrimSpace(provider.Name) != "" && strings.TrimSpace(provider.Category) != "" &&
		validGitHubRepoURL(provider.URL) && validAwesomeMCPRecord(provider.Record)
}

func validGitHubRepoURL(value string) bool {
	if !validHTTPSURL(value) {
		return false
	}
	u, _ := url.ParseRequestURI(value)
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	return strings.EqualFold(u.Hostname(), "github.com") && len(parts) == 2 && u.RawQuery == "" && u.Fragment == ""
}

func validAwesomeMCPRecord(value string) bool {
	line := strings.TrimPrefix(value, "README.md#L")
	if line == value || line == "" {
		return false
	}
	for _, digit := range line {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func appendAwesomeMCPEntries(out *response, snapshot awesomeMCPSnapshot) {
	for _, item := range snapshot.Providers {
		out.Results = append(out.Results, entry{
			ID: item.ID, Name: item.Name, Kind: "awesome-mcp", URL: item.URL,
			Description: item.Description, Category: item.Category, Record: item.Record,
			SourceName: "Awesome MCP Servers by punkpeye",
			SourceURL:  "https://github.com/punkpeye/awesome-mcp-servers/blob/" + snapshot.Revision + "/" + item.Record,
			LicenseURL: "https://github.com/punkpeye/awesome-mcp-servers/blob/" + snapshot.Revision + "/LICENSE",
			RightsNote: "The directory repository is MIT-licensed; each linked project has its own license and terms. Discovery metadata only: review the project before installation.",
		})
	}
}
