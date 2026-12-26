package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"api-library/cli/internal/testutil"
)

func TestRegistryBoundary(t *testing.T) {
	const fixture = `{"metadata":{"nextCursor":"opaque&cursor/'世界"},"servers":[
 {"server":{"name":"org.example/server","title":"Firecrawl Connector","description":"Scrape public documentation.","websiteUrl":"https://firecrawl.dev/docs","version":"2","packages":[{"name":"private-package"}],"remotes":[{"url":"https://private.invalid"}]},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","isLatest":true,"publishedAt":"2026-11-01T12:00:00Z","updatedAt":"2026-11-02T12:00:00Z"}}},
 {"server":{"name":"org.example/server","version":"1"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active"}}},
 {"server":{"name":"org.example/old","version":"1"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","isLatest":false}}},
 {"server":{"name":"org.example/archived","version":"1"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"deleted"}}},
 {"server":{"name":"org.example/bad","version":".."},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active"}}},
 {"server":{"name":"org.example/evil\u001b","version":"1"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active"}}}
 ]}`
	calls := 0
	transport := testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		q := req.URL.Query()
		if req.Method != "GET" || req.URL.Scheme+"://"+req.URL.Host+req.URL.Path != registryURL || q.Get("search") != "fire & water" || q.Get("limit") != "6" || q.Get("cursor") != "a+b&opaque" || q.Get("version") != "latest" || len(req.Header) > 0 {
			t.Fatal("unexpected registry request")
		}
		return testutil.JSON(200, fixture), nil
	})
	args := []string{"fire & water", "--limit", "6", "--cursor", "a+b&opaque"}
	var out bytes.Buffer
	if err := runRegistry(append(args, "--json"), &out, transport); err != nil {
		t.Fatal(err)
	}
	var page registryPage
	if strings.Contains(out.String(), "private-package") || strings.Contains(out.String(), "private.invalid") || json.Unmarshal(out.Bytes(), &page) != nil || len(page.Results) != 1 || page.Trust != "unreviewed" || page.Next != "opaque&cursor/'世界" {
		t.Fatal(out.String())
	}
	row := page.Results[0]
	if row.Record != registryURL+"/org.example%2Fserver/versions/2" || !row.Hosted || !row.Packaged || row.Title != "Firecrawl Connector" || row.Description != "Scrape public documentation." || row.Website != "https://firecrawl.dev/docs" || row.Status != "active" || !row.Latest || row.PublishedAt != "2026-11-01T12:00:00Z" || row.UpdatedAt != "2026-11-02T12:00:00Z" {
		t.Fatal(row)
	}
	out.Reset()
	if err := runRegistry(args, &out, transport); err != nil || !strings.Contains(out.String(), `--cursor 'opaque&cursor/'\''世界'`) || !strings.Contains(out.String(), "creativecommons.org/publicdomain/zero/1.0") || !strings.Contains(out.String(), "docs/terms.md") {
		t.Fatal(err, out.String())
	}
	for _, bad := range [][]string{nil, {"AI"}, {"語"}, {"test", "--limit", "0"}, {"test", "--cursor", "bad\nvalue"}, {strings.Repeat("q", 257)}} {
		if runRegistry(bad, &out, transport) == nil {
			t.Fatal("bad arguments accepted")
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestRegistryPublisherMetadataIsBoundedAndSafe(t *testing.T) {
	meta := map[string]any{"status": "active", "isLatest": true}
	row := map[string]any{"server": map[string]any{
		"name": "org.example/server", "version": "1", "title": strings.Repeat("x", 140),
		"description": "trusted\x1b[31m\u202e spoof", "websiteUrl": "https://user:secret@example.test/docs",
	}, "_meta": map[string]any{"io.modelcontextprotocol.registry/official": meta}}
	raw, err := json.Marshal(map[string]any{"servers": []any{row}})
	if err != nil {
		t.Fatal(err)
	}
	page, err := decodeRegistry(raw, "", 1)
	if err != nil || len(page.Results) != 1 {
		t.Fatal(err, page)
	}
	item := page.Results[0]
	if len([]rune(item.Title)) > 120 || strings.ContainsRune(item.Description, '\x1b') || strings.ContainsRune(item.Description, '\u202e') || item.Website != "" {
		t.Fatalf("unsafe publisher metadata: %+v", item)
	}
	delete(meta, "isLatest")
	raw, _ = json.Marshal(map[string]any{"servers": []any{row}})
	page, err = decodeRegistry(raw, "", 1)
	if err != nil || len(page.Results) != 0 {
		t.Fatal("listing without explicit latest marker was accepted", err, page)
	}
}

func TestRegistryFailsClosed(t *testing.T) {
	for _, body := range []string{"redirect", "error", "rate", `{"servers":null}`, `{"servers":[{},{}]}`, strings.Repeat("x", maxPageBytes+1)} {
		calls := 0
		err := runRegistry([]string{"query", "--limit", "1"}, io.Discard, testutil.RoundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			status := 200
			switch body {
			case "redirect":
				status = 307
			case "rate":
				status = 429
			case "error":
				return nil, errors.New("private")
			}
			resp := testutil.JSON(status, body)
			resp.Header.Set("Location", "https://private.invalid")
			return resp, nil
		}))
		if err == nil || strings.Contains(err.Error(), "private") || calls != 1 {
			t.Fatal(err, calls)
		}
	}
}
