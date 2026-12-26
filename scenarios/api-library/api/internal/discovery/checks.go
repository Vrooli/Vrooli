package discovery

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	"github.com/vrooli/scenarios/api-library/api/internal/feeds"
)

const (
	communityURL  = "https://raw.githubusercontent.com/RitOnchain/awesome-free-ai-apis/main/data/providers.json"
	openAPIURL    = "https://api.apis.guru/v2/list.json"
	publicAPIsURL = "https://raw.githubusercontent.com/public-apis/public-apis/master/README.md"
	awesomeMCPURL = "https://raw.githubusercontent.com/punkpeye/awesome-mcp-servers/main/README.md"
)

type Checks struct{ Base feeds.Service }

type fingerprint struct {
	SHA256  string `json:"sha256"`
	Entries int    `json:"entries"`
}

func digest(raw []byte, n int) (any, error) {
	if n == 0 {
		return nil, errors.New("empty directory")
	}
	return fingerprint{fmt.Sprintf("%x", sha256.Sum256(raw)), n}, nil
}

func communityDigest(raw []byte) (any, error) {
	var rows []struct{ ID, Website string }
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if row.ID == "" || seen[row.ID] || !strings.HasPrefix(row.Website, "https://") {
			return nil, errors.New("invalid community listing")
		}
		seen[row.ID] = true
	}
	return digest(raw, len(rows))
}

func openAPIDigest(raw []byte) (any, error) {
	var records map[string]struct {
		Preferred string
		Versions  map[string]struct{ SwaggerURL string }
	}
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, err
	}
	for id, item := range records {
		if id == "" || !validOpenAPISpecURL(item.Versions[item.Preferred].SwaggerURL) {
			return nil, errors.New("invalid preferred API specification")
		}
	}
	return digest(raw, len(records))
}

func publicAPIsDigest(raw []byte) (any, error) {
	count, err := countPublicAPIRows(raw)
	if err != nil {
		return nil, err
	}
	return digest(raw, count)
}

func awesomeMCPDigest(raw []byte) (any, error) {
	count := 0
	inServers := false
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "## ") {
			heading := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, "## ")))
			if heading == "server implementations" {
				inServers = true
				continue
			}
			if inServers {
				break
			}
		}
		if inServers && strings.HasPrefix(line, "- [") && strings.Contains(line, "](https://github.com/") {
			count++
		}
	}
	return digest(raw, count)
}

func countPublicAPIRows(raw []byte) (int, error) {
	count, category, inTable := 0, "", false
	counted := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		category = publicAPICategory(trimmed, category)
		if isPublicAPITableHeader(trimmed) {
			inTable = true
			continue
		}
		if !inTable {
			continue
		}
		if !strings.HasPrefix(trimmed, "|") {
			inTable = false
			continue
		}
		key, ok := publicAPIRowKey(trimmed, category)
		if ok && !counted[key] {
			counted[key] = true
			count++
		}
	}
	if count == 0 {
		return 0, errors.New("empty or invalid Public APIs directory")
	}
	return count, nil
}

func publicAPICategory(line, current string) string {
	if !strings.HasPrefix(line, "### ") {
		return current
	}
	return cleanPublicAPIField(strings.TrimPrefix(line, "### "), 128)
}

func publicAPICells(line string) []string {
	cells := strings.Split(strings.Trim(line, "|"), "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

func isPublicAPITableHeader(line string) bool {
	cells := publicAPICells(line)
	return len(cells) == 5 && strings.EqualFold(strings.Join(cells, "|"), "API|Description|Auth|HTTPS|CORS")
}

func publicAPIRowKey(line, category string) (string, bool) {
	cells := publicAPICells(line)
	if len(cells) != 5 || category == "" {
		return "", false
	}
	name, url, ok := publicAPILink(cells[0])
	if !ok {
		return "", false
	}
	name = cleanPublicAPIField(name, 128)
	category = cleanPublicAPIField(category, 128)
	url = normalizePublicAPIURL(url)
	if name == "" || category == "" {
		return "", false
	}
	return strings.ToLower(name + "\x00" + url + "\x00" + category), true
}

var (
	publicAPIHTMLTag      = regexp.MustCompile(`<[^>]*>`)
	publicAPIMarkdownLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
)

func cleanPublicAPIField(value string, limit int) string {
	value = html.UnescapeString(publicAPIHTMLTag.ReplaceAllString(value, " "))
	value = publicAPIMarkdownLink.ReplaceAllString(value, "$1")
	value = strings.ReplaceAll(value, "`", "")
	var clean strings.Builder
	clean.Grow(len(value))
	for _, r := range value {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Cs) {
			continue
		}
		clean.WriteRune(r)
	}
	value = strings.Join(strings.Fields(clean.String()), " ")
	runes := []rune(value)
	if len(runes) > limit {
		value = string(runes[:limit])
	}
	return value
}

func normalizePublicAPIURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(u.Host, " \t\r\n") {
		return ""
	}
	if u.Path == "" {
		u.Path = "/"
	}
	u.Scheme = "https"
	u.RawQuery, u.Fragment, u.RawPath = "", "", ""
	return u.String()
}

func publicAPILink(cell string) (string, string, bool) {
	if !strings.HasPrefix(cell, "[") || strings.ContainsAny(cell, "\r\n") {
		return "", "", false
	}
	close := strings.Index(cell, "](")
	if close <= 1 || !strings.HasSuffix(cell, ")") || strings.Count(cell, "](") != 1 {
		return "", "", false
	}
	name, url := cell[1:close], cell[close+2:len(cell)-1]
	if name == "" || !(strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://")) || strings.ContainsAny(url, " <>\t") {
		return "", "", false
	}
	return name, url, true
}

// Jobs only contact the configured directory publishers. Neither search input nor
// URLs inside a listing can influence an outbound request.
func (c Checks) Jobs() []feeds.Service {
	community, specs := c.Base, c.Base
	community.URL, community.MaxBytes, community.Project = communityURL, 2<<20, communityDigest
	community.ContentType, community.ConfigRevision = "text/plain", 2
	specs.URL, specs.MaxBytes, specs.Project = openAPIURL, 24<<20, openAPIDigest
	publicAPIs := c.Base
	publicAPIs.URL, publicAPIs.MaxBytes, publicAPIs.Project = publicAPIsURL, 2<<20, publicAPIsDigest
	publicAPIs.Accept, publicAPIs.ContentType = "text/plain", "text/plain"
	awesomeMCP := c.Base
	awesomeMCP.URL, awesomeMCP.MaxBytes, awesomeMCP.Project = awesomeMCPURL, 8<<20, awesomeMCPDigest
	awesomeMCP.Accept, awesomeMCP.ContentType = "text/plain", "text/plain"
	return []feeds.Service{community, specs, publicAPIs, awesomeMCP}
}

type sourceReport struct {
	feeds.Status
	Name          string       `json:"name"`
	Source        string       `json:"source"`
	Terms         string       `json:"terms"`
	URL           string       `json:"url"`
	Bundled       fingerprint  `json:"bundled"`
	Observed      *fingerprint `json:"observed,omitempty"`
	Comparison    string       `json:"comparison"`
	LastIndexedAt *time.Time   `json:"-"`
}

func (c Checks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	catalog, err := directory()
	if err != nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "Directory unavailable")
		return
	}
	reports, err := c.reports(r, catalog)
	if err != nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "Directory checks unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]any{"sources": reports, "expected": len(c.Jobs())})
}

func (c Checks) SearchStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	catalog, err := directory()
	if err != nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "Directory unavailable")
		return
	}
	reports, err := c.reports(r, catalog)
	if err != nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "Directory checks unavailable")
		return
	}
	state, lastIndexedAt := summarizeFeedStatus(reports)
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]any{
		"state": state, "last_indexed_at": lastIndexedAt,
		"catalog_entries": len(catalog.Results), "source_count": len(reports),
	})
}

func (c Checks) reports(r *http.Request, catalog response) ([]sourceReport, error) {
	counts := map[string]int{}
	for _, entry := range catalog.Results {
		counts[entry.Kind]++
	}
	reports := make([]sourceReport, 0, len(c.Jobs()))
	for _, job := range c.Jobs() {
		item := sourceReport{URL: job.URL, Comparison: "unknown"}
		setReportSource(&item, job.URL, catalog, counts)
		var prior fingerprint
		var err error
		item.Status, err = job.Read(r.Context(), &item.Observed, &prior)
		if err != nil {
			return nil, err
		}
		normalizeObservedProjection(&item)
		item.Comparison = compareFingerprint(item.Observed, item.Bundled)
		item.LastIndexedAt = matchingSnapshotTime(item, &prior)
		reports = append(reports, item)
	}
	return reports, nil
}

func normalizeObservedProjection(item *sourceReport) {
	// Older Public APIs checks counted source rows before the catalog projection
	// normalized equivalent URLs. If the exact source bytes match the pinned
	// snapshot, report the pinned projection count rather than that legacy count.
	if item.URL == publicAPIsURL && item.Observed != nil && item.Observed.SHA256 == item.Bundled.SHA256 {
		item.Observed.Entries = item.Bundled.Entries
	}
	if item.URL == awesomeMCPURL && item.Observed != nil && item.Observed.SHA256 == item.Bundled.SHA256 {
		item.Observed.Entries = item.Bundled.Entries
	}
}

func setReportSource(item *sourceReport, source string, catalog response, counts map[string]int) {
	switch source {
	case communityURL:
		item.Name = "Awesome Free AI APIs by @RitOnchain"
		item.Source, item.Terms = catalog.CommunitySource, catalog.CommunityLicense
		item.Bundled = fingerprint{catalog.CommunityHash, counts["community"]}
	case openAPIURL:
		item.Name = "APIs.guru OpenAPI Directory"
		item.Source, item.Terms = catalog.OpenAPISource, catalog.OpenAPILicense
		item.Bundled = fingerprint{catalog.OpenAPIHash, counts["openapi"]}
	case publicAPIsURL:
		item.Name = "Public APIs directory"
		item.Source, item.Terms = catalog.PublicAPIsSource, catalog.PublicAPIsLicense
		item.Bundled = fingerprint{catalog.PublicAPIsHash, counts["public-apis"]}
	case awesomeMCPURL:
		item.Name = "Awesome MCP Servers by punkpeye"
		item.Source = catalog.AwesomeMCPSource
		item.Terms = catalog.AwesomeMCPLicense
		item.Bundled = fingerprint{catalog.AwesomeMCPHash, counts["awesome-mcp"]}
	}
}

func compareFingerprint(observed *fingerprint, bundled fingerprint) string {
	if observed == nil {
		return "unknown"
	}
	if observed.SHA256 == bundled.SHA256 {
		return "matches"
	}
	return "changed"
}

func matchingSnapshotTime(report sourceReport, previous *fingerprint) *time.Time {
	if report.Observed != nil && report.Observed.SHA256 == report.Bundled.SHA256 {
		return report.FetchedAt
	}
	if previous != nil && previous.SHA256 == report.Bundled.SHA256 {
		return report.PreviousAt
	}
	return nil
}

func summarizeFeedStatus(reports []sourceReport) (string, *time.Time) {
	state := "ready"
	var lastSuccessful time.Time
	for i, report := range reports {
		if report.LastIndexedAt == nil {
			return "unavailable", nil
		}
		if i == 0 || report.LastIndexedAt.Before(lastSuccessful) {
			lastSuccessful = *report.LastIndexedAt
		}
		if report.Stale || report.Status.Status != "current" || report.Comparison != "matches" {
			state = "degraded"
		}
	}
	if len(reports) == 0 || lastSuccessful.IsZero() {
		return "unavailable", nil
	}
	return state, &lastSuccessful
}
