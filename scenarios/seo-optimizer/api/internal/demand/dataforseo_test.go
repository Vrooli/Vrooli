package demand

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDataForSEOStandardTaskCarriesComparableScopeAndProvenance(t *testing.T) {
	var postCount, getCount int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "test-login" || pass != "test-password" {
			t.Fatalf("unexpected auth: %q %q %v", user, pass, ok)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			postCount++
			if r.URL.Path != dataForSEOVolumeTaskPost {
				t.Fatalf("unexpected POST path: %s", r.URL.Path)
			}
			var body []map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body) != 1 || body[0]["location_name"] != "United States" || body[0]["language_name"] != "English" || body[0]["date_from"] != "2025-12-01" || body[0]["date_to"] != "2026-11-30" {
				t.Fatalf("task scope was not explicit and comparable: %#v", body)
			}
			if keywords, ok := body[0]["keywords"].([]any); !ok || len(keywords) != 1 || keywords[0] != "workflow automation" {
				t.Fatalf("expected one seed keyword, got %#v", body[0]["keywords"])
			}
			fmt.Fprint(w, `{"status_code":20000,"tasks":[{"id":"task-123","status_code":20100,"cost":0.06}]}`)
		case http.MethodGet:
			getCount++
			if r.URL.Path != "/v3/keywords_data/google_ads/search_volume/task_get/task-123" {
				t.Fatalf("unexpected GET path: %s", r.URL.Path)
			}
			fmt.Fprint(w, `{"status_code":20000,"tasks":[{"id":"task-123","status_code":20000,"cost":0.06,"result":[{"keyword":"workflow automation","search_volume":1200,"competition_index":67}]}]}`)
		default:
			t.Fatalf("unexpected method: %s", r.Method)
		}
	}))
	defer server.Close()
	provider, err := NewDataForSEO("test-login", "test-password", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	provider.baseURL = server.URL
	provider.now = func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC) }

	ref, err := provider.submitVolume(context.Background(), Request{Line: "O3", Target: "N06", Query: "workflow automation", Location: "United States", Language: "English"})
	if err != nil {
		t.Fatal(err)
	}
	if ref.ID != "task-123" || ref.TargetLine != "O3" || ref.PeriodStart.Format("2006-01-02") != "2025-12-01" || ref.PeriodEnd.Format("2006-01-02") != "2026-11-30" {
		t.Fatalf("unexpected persisted task reference: %+v", ref)
	}
	if postCount != 1 || getCount != 0 {
		t.Fatalf("submission must send exactly one POST and no result fetch: POST %d GET %d", postCount, getCount)
	}

	metrics, err := provider.fetch(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if getCount != 1 || len(metrics) != 2 {
		t.Fatalf("expected one result fetch and two provider metrics; GET %d metrics %d", getCount, len(metrics))
	}
	if metrics[0].Provider != dataForSEOProvider || metrics[0].ProviderTaskID != ref.ID || metrics[0].Location != "United States" || metrics[0].Language != "English" || metrics[0].PeriodStart == nil || metrics[0].PeriodEnd == nil {
		t.Fatalf("measurement provenance incomplete: %+v", metrics[0])
	}
	if metrics[0].Value == nil || *metrics[0].Value != 1200 || metrics[0].ProviderCostUSD == nil || *metrics[0].ProviderCostUSD != 0.06 {
		t.Fatalf("provider result/cost not preserved: %+v", metrics[0])
	}
}

func TestDataForSEORequiresLocationAndLanguageBeforeNetwork(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++ }))
	defer server.Close()
	provider, err := NewDataForSEO("test-login", "test-password", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	provider.baseURL = server.URL
	_, err = provider.submitVolume(context.Background(), Request{Line: "O3", Query: "a query"})
	if err == nil {
		t.Fatal("expected incomplete comparison scope to be rejected")
	}
	if requests != 0 {
		t.Fatalf("invalid scope sent a provider request: %d", requests)
	}
}

func TestDataForSEODoesNotTurnMissingVolumeIntoZero(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			fmt.Fprint(w, `{"status_code":20000,"tasks":[{"id":"task-empty","status_code":20100,"cost":0.06}]}`)
			return
		}
		fmt.Fprint(w, `{"status_code":20000,"tasks":[{"id":"task-empty","status_code":20000,"cost":0.06,"result":[{"keyword":"workflow automation","search_volume":null,"competition_index":null}]}]}`)
	}))
	defer server.Close()
	provider, err := NewDataForSEO("test-login", "test-password", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	provider.baseURL = server.URL
	ref := DataForSEOTaskRef{ID: "task-empty", Keyword: "workflow automation", Location: "United States", Language: "English", PeriodStart: time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC), PeriodEnd: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}
	ref.Kind = dataForSEOVolume
	metrics, err := provider.fetch(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics) != 0 {
		t.Fatalf("null provider values must remain missing, got %+v", metrics)
	}
}

func TestDataForSEOKeywordIdeasUsesItsStandardEndpoint(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			fmt.Fprint(w, `{"status_code":20000,"tasks":[{"id":"ideas-task","status_code":20100,"cost":0.06}]}`)
			return
		}
		fmt.Fprint(w, `{"status_code":20000,"tasks":[{"id":"ideas-task","status_code":20000,"cost":0.06,"result":[{"keyword":"workflow retry","search_volume":40,"competition_index":12}]}]}`)
	}))
	defer server.Close()
	provider, err := NewDataForSEO("test-login", "test-password", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	provider.baseURL = server.URL
	provider.now = func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC) }
	ref, err := provider.submitIdeas(context.Background(), Request{Line: "O14", Query: "workflow automation", Location: "United States", Language: "English"})
	if err != nil {
		t.Fatal(err)
	}
	if ref.Kind != dataForSEOIdeas {
		t.Fatalf("task kind was not retained: %+v", ref)
	}
	metrics, err := provider.fetch(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /v3/keywords_data/google_ads/keywords_for_keywords/task_post", "GET /v3/keywords_data/google_ads/keywords_for_keywords/task_get/ideas-task"}
	if len(paths) != len(want) || paths[0] != want[0] || paths[1] != want[1] || len(metrics) != 2 {
		t.Fatalf("keyword-ideas task did not complete its Standard path: paths=%v metrics=%+v", paths, metrics)
	}
}

func TestDataForSEODoesNotFollowRedirects(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Redirect(w, r, "/second", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	provider, err := NewDataForSEO("test-login", "test-password", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	provider.baseURL = server.URL
	_, err = provider.submitVolume(context.Background(), Request{Line: "O3", Query: "workflow retry", Location: "United States", Language: "English"})
	if err == nil || calls != 1 {
		t.Fatalf("redirect must not produce an implicit second request: err=%v calls=%d", err, calls)
	}
}
