package registry

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParsePageProjectsOnlyLatestActiveSafeRecords(t *testing.T) {
	latest := true
	old := false
	page, err := ParsePage(registryJSON(t,
		testRecord{"owner/active", "1.0", "active", &latest, "  useful\u202E title  ", "description\nwith controls", "https://example.com", true, true},
		testRecord{"owner/_prefixed", "1.0", "active", &latest, "", "", "", false, false},
		testRecord{"owner/old", "1.0", "active", &old, "", "", "", false, false},
		testRecord{"owner/disabled", "1.0", "disabled", &latest, "", "", "", false, false},
		testRecord{"owner/active", "2.0", "active", &latest, "duplicate", "", "", false, false},
	), "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Results) != 2 {
		t.Fatalf("results=%+v", page.Results)
	}
	got := page.Results[0]
	if got.Name != "owner/active" || got.Trust != "unreviewed" || !got.Latest || got.Status != "active" || !got.Hosted || !got.Packaged {
		t.Fatalf("listing=%+v", got)
	}
	if strings.ContainsRune(got.Title, '\u202e') || strings.Contains(got.Description, "\n") || got.Website != "https://example.com" {
		t.Fatalf("unsafe display projection: %+v", got)
	}
	if page.Results[1].Name != "owner/_prefixed" {
		t.Fatalf("valid leading underscore was rejected: %+v", page.Results[1])
	}
}

func TestParsePageBoundsAndSanitizesCursor(t *testing.T) {
	latest := true
	input := registryResponse{Servers: []serverEnvelope{{Server: server{Name: "owner/server", Version: "1.0"}, Meta: registryMeta{Official: officialMeta{Status: "active", Latest: &latest}}}}}
	input.Metadata.Cursor = "abc+/%"
	raw, _ := json.Marshal(input)
	page, err := ParsePage(raw, "first", 1)
	if err != nil || page.NextCursor != "abc+/%" {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	if _, err := ParsePage(raw, "abc+/%", 1); err != nil {
		t.Fatal(err)
	} else if page, _ := ParsePage(raw, "abc+/%", 1); page.NextCursor != "" {
		t.Fatalf("repeated cursor accepted: %+v", page)
	}
	input.Metadata.Cursor = strings.Repeat("x", 513)
	raw, _ = json.Marshal(input)
	page, err = ParsePage(raw, "", 1)
	if err != nil || page.NextCursor != "" {
		t.Fatalf("oversized cursor page=%+v err=%v", page, err)
	}
	if _, err := ParsePage([]byte(`{"servers":[]}`), "", 0); err == nil {
		t.Fatal("zero limit accepted")
	}
	if _, err := ParsePage([]byte(`{}`), "", 1); err == nil {
		t.Fatal("nil Registry server array accepted")
	}
}

func TestSearchAndCursorValidationContract(t *testing.T) {
	for _, query := range []string{"", "AI", "x\ny", strings.Repeat("x", 257)} {
		if err := ValidateSearchQuery(query); err == nil {
			t.Fatalf("invalid search query accepted: %q", query)
		}
	}
	for _, query := range []string{"firecrawl", "研究 API"} {
		if err := ValidateSearchQuery(query); err != nil {
			t.Fatalf("valid search query rejected: %q: %v", query, err)
		}
	}
	if err := ValidateCursor(""); err != nil {
		t.Fatalf("first-page cursor rejected: %v", err)
	}
	for _, cursor := range []string{"bad\nvalue", strings.Repeat("x", 513)} {
		if err := ValidateCursor(cursor); err == nil {
			t.Fatalf("invalid cursor accepted: %q", cursor)
		}
	}
}

type testRecord struct {
	name, version, status       string
	latest                      *bool
	title, description, website string
	hosted, packaged            bool
}

type registryResponse struct {
	Servers  []serverEnvelope `json:"servers"`
	Metadata struct {
		Cursor string `json:"nextCursor"`
	} `json:"metadata"`
}

type serverEnvelope struct {
	Server server       `json:"server"`
	Meta   registryMeta `json:"_meta"`
}

type server struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Website     string `json:"websiteUrl"`
	Remotes     []any  `json:"remotes"`
	Packages    []any  `json:"packages"`
}

type registryMeta struct {
	Official officialMeta `json:"io.modelcontextprotocol.registry/official"`
}

type officialMeta struct {
	Status string `json:"status"`
	Latest *bool  `json:"isLatest"`
}

func registryJSON(t *testing.T, records ...testRecord) []byte {
	t.Helper()
	input := registryResponse{}
	for _, row := range records {
		entry := serverEnvelope{}
		entry.Server.Name, entry.Server.Version = row.name, row.version
		entry.Server.Title, entry.Server.Description, entry.Server.Website = row.title, row.description, row.website
		if row.hosted {
			entry.Server.Remotes = []any{map[string]string{"type": "streamable-http"}}
		}
		if row.packaged {
			entry.Server.Packages = []any{map[string]string{"registryType": "npm"}}
		}
		entry.Meta.Official.Status, entry.Meta.Official.Latest = row.status, row.latest
		input.Servers = append(input.Servers, entry)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
