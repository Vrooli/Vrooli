package results

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopMetadata(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GSC_TOKEN_FILE", "")
	t.Setenv("GSC_SERVICE_ACCOUNT_FILE", "")
	if err := os.WriteFile(filepath.Join(home, "uvx"), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home)
	if status := DesktopStatus(); status != "credential_missing" {
		t.Fatalf("missing credential marked %s", status)
	}
	token := filepath.Join(home, "placeholder")
	if err := os.WriteFile(token, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GSC_TOKEN_FILE", token)
	if status := DesktopStatus(); status != "credential_present_unverified" {
		t.Fatalf("metadata marked %s", status)
	}
}

func TestDesktopOnlyQueriesExactProperty(t *testing.T) {
	site := "https://example.org/offer"
	q, err := newQuery(site, now)
	if err != nil {
		t.Fatal(err)
	}
	const domain = "sc-domain:example.org"
	for _, tc := range []struct {
		name, requested, available, returned, page string
		query, ok                                  bool
	}{
		{"origin", base, base, base, site, true, true},
		{"domain", domain, domain, domain, site + "/plans", true, true},
		{"wrong project host", "https://other.test/", base, base, site, false, false},
		{"broader property available", base, domain, base, site, false, false},
		{"resolver widened scope", base, base, domain, site, true, false},
		{"path outside project", base, base, base, site + "-unrelated", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var input, output bytes.Buffer
			enc := json.NewEncoder(&output)
			enc.Encode(map[string]any{"id": 1, "result": map[string]any{"protocolVersion": "2025-06-18"}})
			rpc := func(id int, data any) {
				enc.Encode(map[string]any{"id": id, "result": map[string]any{"structuredContent": data}})
			}
			rpc(2, map[string]any{"sites": []any{map[string]any{"site_url": tc.available, "permission_level": "siteFullUser"}}})
			rpc(3, map[string]any{"site_url": tc.returned, "start_date": q.start, "end_date": q.end, "search_type": "web", "data_state": "final", "dimensions": []string{"date", "page"}, "row_count": 1, "rows": []any{map[string]any{"date": q.start, "page": tc.page, "clicks": 5, "impressions": 9}}})
			report, err := desktopRead(&input, &output, site, tc.requested, now)
			if (err == nil) != tc.ok || strings.Contains(input.String(), "\"query_search_analytics\"") != tc.query {
				t.Fatalf("unexpected result %v, dispatch %s", err, input.String())
			}
			if tc.ok && (len(report.Days) != 1 || report.Days[0].Rows[0].Clicks != 5 || !strings.Contains(input.String(), "\"data_state\":\"final\"")) {
				t.Fatal("missing scoped readings")
			}
		})
	}
}
