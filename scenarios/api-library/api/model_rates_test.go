package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/scenarios/api-library/api/internal/feeds"
	"github.com/vrooli/scenarios/api-library/api/internal/modelrates"
)

type rateTransport func(*http.Request) (*http.Response, error)

func (f rateTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestModelRateRefresh(t *testing.T) {
	t.Setenv("API_LIBRARY_MODEL_RATES", "on")
	env := setupTestEnvironment(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc := modelrates.New(feeds.Service{DB: env.DB, Now: func() time.Time { return now }})
	calls := 0
	svc.Transport = rateTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.String() != modelrates.Source || len(r.Header) != 1 || r.Header.Get("Accept") != "application/json" {
			t.Fatal("unexpected request")
		}
		if _, ok := r.Context().Deadline(); !ok {
			t.Fatal("missing timeout")
		}
		if calls == 1 {
			if err := svc.RefreshIfDue(t.Context()); err != nil || calls != 1 {
				t.Fatal("overlapping request", err)
			}
		}
		if calls == 2 {
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://invalid.example"}}, Body: http.NoBody}, nil
		}
		price := "0.0000005"
		if calls > 2 {
			price = "0.000001"
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"org/model","pricing":{"prompt":"` + price + `","completion":"0"}}]}`))}, nil
	})
	read := func(status string, stale bool) string {
		t.Helper()
		w := httptest.NewRecorder()
		svc.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/model-rates", nil))
		var result struct {
			Status string
			Stale  bool
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Status != status || result.Stale != stale {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	read("pending", true)
	ticks := make(chan time.Time, 1)
	ticks <- now
	close(ticks)
	svc.Run(t.Context(), ticks, func(msg string) { t.Fatal(msg) })
	if calls != 1 {
		t.Fatal("startup and early tick must perform one fetch", calls)
	}
	if !strings.Contains(read("current", false), `"input":"0.5"`) {
		t.Fatal("missing precise rate")
	}
	now = now.Add(24*time.Hour - time.Second)
	if err := svc.RefreshIfDue(t.Context()); err != nil || calls != 1 {
		t.Fatal("early refresh", err)
	}
	now = now.Add(time.Second)
	read("stale", true)
	if err := svc.RefreshIfDue(t.Context()); err == nil || calls != 2 {
		t.Fatal("redirect or no due refresh")
	}
	if !strings.Contains(read("failed", true), `"input":"0.5"`) {
		t.Fatal("lost last good rates")
	}
	now = now.Add(time.Hour)
	if err := svc.RefreshIfDue(t.Context()); err != nil || calls != 3 {
		t.Fatal("retry failed", err)
	}
	read("current", false)
	w := httptest.NewRecorder()
	env.Router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/model-rates?q=ORG&changes=true", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"change":"changed"`) || !strings.Contains(w.Body.String(), `"previous":{"input":"0.5"`) {
		t.Fatal(w.Body.String())
	}
	svc.Disabled = true
	now = now.Add(48 * time.Hour)
	if err := svc.RefreshIfDue(t.Context()); err != nil || calls != 3 {
		t.Fatal("disabled refresh")
	}
	read("disabled", true)
}
