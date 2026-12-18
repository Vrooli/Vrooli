package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"api-library/cli/internal/support"
	"github.com/vrooli/cli-core/cliutil"
)

const registryURL = "https://registry.modelcontextprotocol.io/v0.1/servers"
const maxPageBytes = 2 << 20

var (
	registryName    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*/[a-zA-Z0-9_][a-zA-Z0-9._-]*$`)
	registryVersion = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.+_-]{0,127}$`)
	registryCursor  = regexp.MustCompile(`^[A-Za-z0-9_./:+%=-]{1,512}$`)
)

type registryListing struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Hosted   bool   `json:"hosted"`
	Packaged bool   `json:"packaged"`
	Record   string `json:"record"`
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
	fs := support.NewFlagSet("catalog registry")
	limit := fs.Int("limit", 20, "Maximum listings per page")
	cursor := fs.String("cursor", "", "Registry page cursor")
	asJSON := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	term := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if term == "" || len(term) > 256 || *limit < 1 || *limit > 20 || (*cursor != "" && !registryCursor.MatchString(*cursor)) {
		return errors.New("provide a public search term up to 256 bytes, a limit of 1–20 and an optional registry cursor")
	}
	params := url.Values{"search": {term}, "limit": {fmt.Sprint(*limit)}, "version": {"latest"}}
	if *cursor != "" {
		params.Set("cursor", *cursor)
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(registryURL + "?" + params.Encode())
	if err != nil {
		return errors.New("public MCP Registry unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("public MCP Registry returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil || len(raw) > maxPageBytes {
		return errors.New("public MCP Registry page unreadable or over 2 MiB")
	}
	page, err := decodeRegistry(raw, *cursor, *limit)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(out).Encode(page)
	}
	fmt.Fprintf(out, "Public MCP Registry · unreviewed · %s\nVerify publishers and permissions before use.\n", page.Source)
	if len(page.Results) == 0 {
		fmt.Fprintln(out, "No active listings on this page.")
	}
	for _, r := range page.Results {
		fmt.Fprintf(out, "%s @ %s · hosted=%t · package=%t\n  %s\n", r.Name, r.Version, r.Hosted, r.Packaged, r.Record)
	}
	if page.Next != "" {
		fmt.Fprintf(out, "Next page · repeat with --cursor %s\n", page.Next)
	}
	return nil
}

func decodeRegistry(raw []byte, cursor string, limit int) (registryPage, error) {
	var data struct {
		Metadata struct{ NextCursor string }
		Servers  []struct {
			Server struct {
				Name, Version     string
				Remotes, Packages []json.RawMessage
			}
			Meta struct {
				Official struct {
					Status   string
					IsLatest *bool
				} `json:"io.modelcontextprotocol.registry/official"`
			} `json:"_meta"`
		}
	}
	page := registryPage{Source: registryURL, Trust: "unreviewed", Results: []registryListing{}}
	if json.Unmarshal(raw, &data) != nil || data.Servers == nil || len(data.Servers) > limit {
		return page, errors.New("invalid public MCP Registry page")
	}
	seen := map[string]bool{}
	for _, row := range data.Servers {
		s, meta := row.Server, row.Meta.Official
		if meta.Status != "active" || meta.IsLatest != nil && !*meta.IsLatest || len(s.Name) > 255 || !registryName.MatchString(s.Name) || !registryVersion.MatchString(s.Version) || seen[s.Name] {
			continue
		}
		seen[s.Name] = true
		page.Results = append(page.Results, registryListing{Name: s.Name, Version: s.Version, Hosted: len(s.Remotes) > 0, Packaged: len(s.Packages) > 0, Record: registryURL + "/" + url.PathEscape(s.Name) + "/versions/" + url.PathEscape(s.Version)})
	}
	if next := data.Metadata.NextCursor; next != cursor && registryCursor.MatchString(next) {
		page.Next = next
	}
	return page, nil
}
