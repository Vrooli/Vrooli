package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"api-library/cli/internal/support"
	"github.com/vrooli/cli-core/cliutil"
	mcpregistry "github.com/vrooli/mcp-registry"
)

const (
	registryURL  = mcpregistry.Endpoint
	maxPageBytes = 2 << 20
)

type registryListing struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Website     string `json:"website,omitempty"`
	Version     string `json:"version"`
	PublishedAt string `json:"published_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
	Status      string `json:"registry_status"`
	Latest      bool   `json:"latest"`
	Hosted      bool   `json:"hosted"`
	Packaged    bool   `json:"packaged"`
	Record      string `json:"record"`
}
type registryPage struct {
	Source  string            `json:"source"`
	Trust   string            `json:"trust"`
	Results []registryListing `json:"results"`
	Next    string            `json:"next_cursor,omitempty"`
}

// Do not forward the local scenario's headers or present publisher-supplied
// commands, URLs, prompts or installation instructions as trusted actions.
func runRegistry(args []string, out io.Writer, transport http.RoundTripper) error {
	term, limit, cursor, asJSON, err := parseRegistryArgs(args)
	if err != nil {
		return err
	}
	params := url.Values{"search": {term}, "limit": {fmt.Sprint(limit)}, "version": {"latest"}}
	if cursor != "" {
		params.Set("cursor", cursor)
	}
	raw, err := fetchRegistryPage(params, transport)
	if err != nil {
		return err
	}
	page, err := decodeRegistry(raw, cursor, limit)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(out).Encode(page)
	}
	return printRegistryPage(out, page)
}

func parseRegistryArgs(args []string) (term string, limit int, cursor string, asJSON bool, err error) {
	fs := support.NewFlagSet("catalog registry")
	limitFlag := fs.Int("limit", 20, "Maximum listings per page")
	cursorFlag := fs.String("cursor", "", "Registry page cursor")
	jsonFlag := cliutil.JSONFlag(fs)
	if err = support.ParseFlags(fs, args); err != nil {
		return "", 0, "", false, err
	}
	term = strings.TrimSpace(strings.Join(fs.Args(), " "))
	if err = mcpregistry.ValidateSearchQuery(term); err != nil {
		return "", 0, "", false, fmt.Errorf("provide a public search term: %w", err)
	}
	if *limitFlag < 1 || *limitFlag > 20 {
		return "", 0, "", false, errors.New("provide a page limit from 1 to 20")
	}
	if err = mcpregistry.ValidateCursor(*cursorFlag); err != nil {
		return "", 0, "", false, err
	}
	return term, *limitFlag, *cursorFlag, *jsonFlag, nil
}

func fetchRegistryPage(params url.Values, transport http.RoundTripper) ([]byte, error) {
	client := &http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(registryURL + "?" + params.Encode())
	if err != nil {
		return nil, errors.New("public MCP Registry unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("public MCP Registry returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil || len(raw) > maxPageBytes {
		return nil, errors.New("public MCP Registry page unreadable or over 2 MiB")
	}
	return raw, nil
}

func printRegistryPage(out io.Writer, page registryPage) error {
	fmt.Fprintf(out, "Public MCP Registry · unreviewed · %s\nSource: https://github.com/modelcontextprotocol/registry · metadata CC0 1.0: https://creativecommons.org/publicdomain/zero/1.0/ · terms: https://github.com/modelcontextprotocol/registry/blob/main/docs/terms.md\nVerify publishers and permissions before use; Registry status does not imply endorsement or safety.\n", page.Source)
	if len(page.Results) == 0 {
		fmt.Fprintln(out, "No active listings on this page.")
	}
	for _, r := range page.Results {
		fmt.Fprintf(out, "%s @ %s · registry=%s/latest=%t · hosted=%t · package=%t\n", r.Name, r.Version, r.Status, r.Latest, r.Hosted, r.Packaged)
		if r.Title != "" {
			fmt.Fprintf(out, "  %s\n", r.Title)
		}
		if r.Description != "" {
			fmt.Fprintf(out, "  %s\n", r.Description)
		}
		if r.Website != "" {
			fmt.Fprintf(out, "  Project: %s\n", r.Website)
		}
		if r.PublishedAt != "" || r.UpdatedAt != "" {
			fmt.Fprintf(out, "  Published: %s · Updated: %s\n", r.PublishedAt, r.UpdatedAt)
		}
		fmt.Fprintf(out, "  Registry record: %s\n", r.Record)
	}
	if page.Next != "" {
		fmt.Fprintf(out, "Next page · repeat with --cursor %s\n", shellQuote(page.Next))
	}
	return nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func decodeRegistry(raw []byte, cursor string, limit int) (registryPage, error) {
	page := registryPage{Source: registryURL, Trust: "unreviewed", Results: []registryListing{}}
	data, err := mcpregistry.ParsePage(raw, cursor, limit)
	if err != nil {
		return page, err
	}
	for _, listing := range data.Results {
		page.Results = append(page.Results, registryListing{
			Name: listing.Name, Title: listing.Title, Description: listing.Description, Website: listing.Website,
			Version: listing.Version, PublishedAt: listing.PublishedAt, UpdatedAt: listing.UpdatedAt,
			Status: listing.Status, Latest: listing.Latest, Hosted: listing.Hosted, Packaged: listing.Packaged,
			Record: listing.RecordURL,
		})
	}
	page.Next = data.NextCursor
	return page, nil
}
