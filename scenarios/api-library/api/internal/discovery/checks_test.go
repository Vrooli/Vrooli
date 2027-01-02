package discovery

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/scenarios/api-library/api/internal/feeds"
)

func TestCommunityContentTypeCorrectionAdvancesFeedConfigRevision(t *testing.T) {
	var community *feeds.Service
	for _, job := range (Checks{}).Jobs() {
		if job.URL == communityURL {
			community = &job
			break
		}
	}
	if community == nil || community.ContentType != "text/plain" || community.ConfigRevision != 2 {
		t.Fatalf("community feed config = %#v; want text/plain at revision 2 to invalidate its prior failure lease", community)
	}
}

func TestDirectoryRejectsInvalidObservations(t *testing.T) {
	for _, raw := range []string{"[]", "null", "<html>", `[{"id":"a","website":"https://a"},{"id":"a","website":"https://b"}]`, `[{"id":"a","website":"http://a"}]`} {
		if _, err := communityDigest([]byte(raw)); err == nil {
			t.Error("accepted invalid provider file", raw)
		}
	}
	for _, raw := range []string{"{}", "null", "<html>", `{"api":{"preferred":"missing","versions":{}}}`, `{"api":{"preferred":"v1","versions":{"v1":{"swaggerUrl":"https://other.example"}}}}`} {
		if _, err := openAPIDigest([]byte(raw)); err == nil {
			t.Error("accepted invalid spec index", raw)
		}
	}
}

func TestPublicAPISnapshotIntegrityAndSearchFields(t *testing.T) {
	var snapshot struct {
		SHA256    string                             `json:"sha256"`
		Entries   int                                `json:"entries"`
		Providers []struct{ ID, URL, Record string } `json:"providers"`
	}
	raw, err := os.ReadFile(filepath.Join("public_apis.json"))
	if err != nil || json.Unmarshal(raw, &snapshot) != nil {
		t.Fatal("cannot read Public APIs snapshot", err)
	}
	var full struct {
		SHA256    string `json:"sha256"`
		Entries   int    `json:"entries"`
		Providers []any  `json:"providers"`
	}
	if json.Unmarshal(raw, &full) != nil || snapshot.Entries != len(snapshot.Providers) || len(snapshot.Providers) != len(full.Providers) || len(snapshot.SHA256) != 64 {
		t.Fatal("snapshot count/hash mismatch")
	}
	for _, row := range snapshot.Providers {
		if row.ID == "" || row.Record == "" || row.URL != "" && !strings.HasPrefix(row.URL, "https://") {
			t.Fatalf("invalid projected listing %#v", row)
		}
	}
	for _, tc := range []struct {
		query string
		count int
	}{{"source:public-apis auth:no", 1}, {"source:public-apis https:yes", 1}} {
		out, err := Search(tc.query)
		if err != nil || out.Total == 0 {
			t.Fatalf("structured catalog filter failed: %q %v", tc.query, err)
		}
	}
	if _, err := publicAPIsDigest([]byte("<html>")); err == nil {
		t.Fatal("accepted invalid directory page")
	}
}

func TestAwesomeMCPFeedDigestCountsOnlyServerListings(t *testing.T) {
	raw := []byte("# List\n## Server Implementations\n### Databases\n- [owner/server](https://github.com/owner/server) - A server\n* [ignored/server](https://github.com/ignored/server)\n## Frameworks\n- [ignored/after](https://github.com/ignored/after)\n")
	got, err := awesomeMCPDigest(raw)
	if err != nil || got.(fingerprint).Entries != 1 || got.(fingerprint).SHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) {
		t.Fatalf("unexpected feed projection %#v, %v", got, err)
	}
	if _, err := awesomeMCPDigest([]byte("## Server Implementations\nNo entries\n")); err == nil {
		t.Fatal("empty Awesome MCP source was accepted")
	}
}

func TestSummarizeFeedStatusUsesOldestSuccessfulSource(t *testing.T) {
	first := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	second := first.Add(time.Minute)
	reports := []sourceReport{
		{Status: feeds.Status{Status: "current", FetchedAt: &first}, Comparison: "matches", LastIndexedAt: &first},
		{Status: feeds.Status{Status: "current", FetchedAt: &second}, Comparison: "matches", LastIndexedAt: &second},
	}
	state, lastIndexedAt := summarizeFeedStatus(reports)
	if state != "ready" || lastIndexedAt == nil || !lastIndexedAt.Equal(first) {
		t.Fatalf("unexpected ready status: %q %v", state, lastIndexedAt)
	}

	reports[1].Comparison = "changed"
	reports[1].LastIndexedAt = &first
	state, lastIndexedAt = summarizeFeedStatus(reports)
	if state != "degraded" || lastIndexedAt == nil || !lastIndexedAt.Equal(first) {
		t.Fatalf("changed source was not degraded: %q %v", state, lastIndexedAt)
	}

	reports[1].LastIndexedAt = nil
	state, lastIndexedAt = summarizeFeedStatus(reports)
	if state != "unavailable" || lastIndexedAt != nil {
		t.Fatalf("missing matching snapshot was reported available: %q %v", state, lastIndexedAt)
	}
}

func TestSummarizeFeedStatusWithoutSuccessfulSourcesIsUnavailable(t *testing.T) {
	state, lastIndexedAt := summarizeFeedStatus([]sourceReport{{Status: feeds.Status{Status: "pending"}}})
	if state != "unavailable" || lastIndexedAt != nil {
		t.Fatalf("unexpected unavailable status: %q %v", state, lastIndexedAt)
	}
}

func TestSourceFingerprintComparisonUsesContentHash(t *testing.T) {
	bundled := fingerprint{SHA256: strings.Repeat("a", 64), Entries: 2565}
	observed := &fingerprint{SHA256: bundled.SHA256, Entries: 2566}
	if compareFingerprint(observed, bundled) != "matches" {
		t.Fatal("a parser count difference masked identical upstream bytes")
	}
}

func TestPublicAPIRowKeyMatchesSnapshotNormalization(t *testing.T) {
	first, ok := publicAPIRowKey(`| [ipstack](https://ipstack.com) | Geo lookup | Key | Yes | Yes |`, "  Geocoding  ")
	if !ok {
		t.Fatal("valid Public APIs row was rejected")
	}
	second, ok := publicAPIRowKey(`| [ipstack](https://ipstack.com/) | Geo lookup | Key | Yes | Yes |`, "Geocoding")
	if !ok || first != second {
		t.Fatalf("normalized duplicate rows produced different keys: %q != %q", first, second)
	}
	httpURL, ok := publicAPIRowKey(`| [Local API](http://example.test/api) | Local | None | Yes | Yes |`, "Geocoding")
	otherHTTPURL, ok2 := publicAPIRowKey(`| [Local API](http://other.test/api) | Local | None | Yes | Yes |`, "Geocoding")
	if !ok || !ok2 || httpURL != otherHTTPURL {
		t.Fatalf("unsafe URLs were not projected without executable destinations: %q %q %v %v", httpURL, otherHTTPURL, ok, ok2)
	}
}

func TestPublicAPICheckCountsProjectedRows(t *testing.T) {
	readme := []byte("### Geocoding\n| API | Description | Auth | HTTPS | CORS |\n| --- | --- | --- | --- | --- |\n| [ipstack](https://ipstack.com) | Geo lookup | Key | Yes | Yes |\n| [ipstack](https://ipstack.com/) | Geo lookup | Key | Yes | Yes |\n")
	count, err := countPublicAPIRows(readme)
	if err != nil || count != 1 {
		t.Fatalf("source check count = %d, %v; want one normalized listing", count, err)
	}
}

func TestMatchingPublicAPISourceUsesPinnedProjectionCount(t *testing.T) {
	hash := strings.Repeat("a", 64)
	item := sourceReport{URL: publicAPIsURL, Bundled: fingerprint{SHA256: hash, Entries: 2565}, Observed: &fingerprint{SHA256: hash, Entries: 2566}}
	normalizeObservedProjection(&item)
	if item.Observed.Entries != item.Bundled.Entries {
		t.Fatalf("matching snapshot kept the legacy raw row count: observed=%d bundled=%d", item.Observed.Entries, item.Bundled.Entries)
	}
}

func TestCommunityCheckKeepsRepositoryAndLicenseScoped(t *testing.T) {
	catalog := response{
		CommunitySource:  "https://github.com/RitOnchain/awesome-free-ai-apis/blob/revision/data/providers.json",
		CommunityLicense: "https://creativecommons.org/licenses/by/4.0/",
		CommunityHash:    strings.Repeat("a", 64),
	}
	item := sourceReport{}
	setReportSource(&item, communityURL, catalog, map[string]int{"community": 10})
	if item.Source != catalog.CommunitySource || item.Terms != catalog.CommunityLicense || item.Bundled.Entries != 10 {
		t.Fatalf("community source check lost scoped provenance: %+v", item)
	}
}
