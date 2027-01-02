// Package registry provides the shared, untrusted-data projection for the
// public Model Context Protocol Registry. Callers own network and install policy.
package registry

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const Endpoint = "https://registry.modelcontextprotocol.io/v0.1/servers"

type Page struct {
	Results    []Listing `json:"results"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

type Listing struct {
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version"`
	Website     string `json:"website,omitempty"`
	RecordURL   string `json:"record_url"`
	PublishedAt string `json:"published_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
	Hosted      bool   `json:"hosted"`
	Packaged    bool   `json:"packaged"`
	Trust       string `json:"trust"`
	Status      string `json:"registry_status"`
	Latest      bool   `json:"latest"`
}

type response struct {
	Metadata struct {
		NextCursor string `json:"nextCursor"`
	} `json:"metadata"`
	Servers []serverRecord `json:"servers"`
}

type serverRecord struct {
	Server struct {
		Name        string            `json:"name"`
		Title       string            `json:"title"`
		Description string            `json:"description"`
		WebsiteURL  string            `json:"websiteUrl"`
		Version     string            `json:"version"`
		Packages    []json.RawMessage `json:"packages"`
		Remotes     []json.RawMessage `json:"remotes"`
	} `json:"server"`
	Meta struct {
		Official struct {
			Status      string `json:"status"`
			IsLatest    *bool  `json:"isLatest"`
			PublishedAt string `json:"publishedAt"`
			UpdatedAt   string `json:"updatedAt"`
		} `json:"io.modelcontextprotocol.registry/official"`
	} `json:"_meta"`
}

// ParsePage validates and projects a bounded Registry response. Only active,
// latest official records are included; all publisher text remains untrusted.
func ParsePage(raw []byte, currentCursor string, limit int) (Page, error) {
	var data response
	if limit < 1 || limit > 100 || json.Unmarshal(raw, &data) != nil || data.Servers == nil || len(data.Servers) > limit {
		return Page{}, errors.New("invalid public MCP Registry page")
	}
	page := Page{Results: make([]Listing, 0, len(data.Servers))}
	seen := make(map[string]struct{}, len(data.Servers))
	for _, row := range data.Servers {
		s, meta := row.Server, row.Meta.Official
		if meta.Status != "active" || meta.IsLatest == nil || !*meta.IsLatest || !validName(s.Name) || !validVersion(s.Version) {
			continue
		}
		if _, ok := seen[s.Name]; ok {
			continue
		}
		seen[s.Name] = struct{}{}
		page.Results = append(page.Results, Listing{
			Name: s.Name, Title: safeText(s.Title, 120), Description: safeText(s.Description, 500),
			Version: s.Version, Website: safeWebsite(s.WebsiteURL),
			RecordURL:   Endpoint + "/" + url.PathEscape(s.Name) + "/versions/" + url.PathEscape(s.Version),
			PublishedAt: safeTimestamp(meta.PublishedAt), UpdatedAt: safeTimestamp(meta.UpdatedAt),
			Hosted: len(s.Remotes) > 0, Packaged: len(s.Packages) > 0,
			Trust: "unreviewed", Status: meta.Status, Latest: true,
		})
	}
	if validCursor(data.Metadata.NextCursor, currentCursor) {
		page.NextCursor = data.Metadata.NextCursor
	}
	return page, nil
}

// ValidateSearchQuery enforces the public search bound used by API and CLI
// callers before they make an outbound Registry request.
func ValidateSearchQuery(query string) error {
	if n := len([]rune(query)); n < 3 || n > 256 || len(query) > 256 || hasControl(query) {
		return errors.New("search must be 3 to 256 characters without control characters")
	}
	return nil
}

// ValidateCursor accepts an empty first-page cursor and otherwise preserves
// the opaque upstream value while rejecting controls and unbounded input.
func ValidateCursor(cursor string) error {
	if len(cursor) > 512 || hasControl(cursor) {
		return errors.New("invalid registry cursor")
	}
	return nil
}

func validName(value string) bool {
	if len(value) > 255 || strings.Count(value, "/") != 1 {
		return false
	}
	parts := strings.SplitN(value, "/", 2)
	return safeNamePart(parts[0], ".-", false) && safeNamePart(parts[1], "._-", true)
}

func safeNamePart(value, extra string, underscore bool) bool {
	if value == "" {
		return false
	}
	for i, r := range value {
		alphaNum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alphaNum && !(strings.ContainsRune(extra, r) || underscore && r == '_') || i == 0 && !alphaNum && !(underscore && r == '_') {
			return false
		}
	}
	return true
}

func validVersion(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for i, r := range value {
		alphaNum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alphaNum && !strings.ContainsRune(".+_-", r) || i == 0 && !alphaNum {
			return false
		}
	}
	return true
}

func validCursor(value, current string) bool {
	if ValidateCursor(value) != nil || value == "" || value == current {
		return false
	}
	return true
}

func hasControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func safeText(value string, maxRunes int) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return ' '
		}
		return r
	}, value)
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) > maxRunes {
		value = string(runes[:maxRunes])
	}
	return value
}

func safeWebsite(value string) string {
	u, err := url.ParseRequestURI(strings.TrimSpace(value))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return u.String()
}

func safeTimestamp(value string) string {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
