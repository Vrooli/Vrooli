package results

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const base = "https://example.org/"

var now = time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)

// [REQ:SEO-MEASUREMENT]
func TestCSV(t *testing.T) {
	r, err := CSV(base, "\ufeffDate,Page,Query,Clicks,Impressions,Visits,Goals,CTR\r\n2026-12-10,/p?private=yes,\"a,b\",1,5,0,,20%\r\n2026-12-09,/p,b,2,7,1,1,28%", now)
	if err != nil {
		t.Fatal(err)
	}
	d := r.Days[1]
	row := d.Rows[0]
	if d.Source != "CSV" || d.Date != "2026-12-10" || len(d.Digest) != 64 || row.Page != "/p" || row.Query != "a,b" || row.Visits == nil || *row.Visits != 0 || row.Goals != nil {
		t.Fatalf("wrong reading %+v %+v", d, row)
	}
	replacement, err := CSV(base, "Date,Clicks,Impressions\n2026-12-10,2,23", now)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := r.Merge(replacement)
	if err != nil || len(merged.Days) != 2 || merged.Days[1].Rows[0].Clicks != 2 || len(merged.Days[1].Rows) != 1 {
		t.Fatalf("replacement failed %+v %v", merged, err)
	}
	replacement.URL = "https://elsewhere.example/"
	if _, err = merged.Merge(replacement); err == nil {
		t.Fatal("merged across projects")
	}
}

func TestRejectInvalidImports(t *testing.T) {
	for _, data := range []string{"2026-12-09,https://elsewhere.example/,1,2", "2026-12-09,//elsewhere.example/x,1,2", "2026-12-09,/p,1,0", "2026-12-10,/p,-1,1", "2026-12-09,/p,1,", "2026-11-31,/p,1,1", "2026-12-13,/p,1,2", "2026-12-09,/p,1,2\n2026-12-09,/p?q=1,1,1", "2026-12-09,/p,1,2\n2026-12-09,,1,2"} {
		if _, err := CSV(base, "Date,Page,Clicks,Impressions\n"+data, now); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProjectBoundSearch(t *testing.T) {
	grant := Grant{"local", "sc-domain:example.org", "test-only"}
	calls := 0
	client := &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		var query map[string]any
		if err := json.NewDecoder(req.Body).Decode(&query); err != nil {
			t.Fatal(err)
		}
		if req.URL.Host != "www.googleapis.com" || !strings.Contains(req.URL.Path, grant.Property) || req.Header.Get("Authorization") != "Bearer test-only" || query["endDate"] != "2026-12-09" || query["dataState"] != "final" || query["dimensionFilterGroups"] == nil {
			t.Errorf("unexpected request %+v", query)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"rows":[{"keys":["2026-12-08","https://example.org/a"],"clicks":2.0,"impressions":4.0}]}`))}, nil
	})}
	for _, pair := range [][2]string{{"local", "https://sub.example.org/"}, {"other", base}} {
		if _, err := grant.Collect(context.Background(), client, pair[0], pair[1], now); err == nil || calls != 0 {
			t.Fatal("dispatch outside grant")
		}
	}
	report, err := grant.Collect(context.Background(), client, "local", base, now)
	if err != nil || calls != 1 || report.Days[0].Rows[0].Page != "/a" {
		t.Fatalf("wrong provider report %v %v", report, err)
	}
}
