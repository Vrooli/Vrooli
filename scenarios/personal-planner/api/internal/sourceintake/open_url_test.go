package sourceintake

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/machineactivity"
)

// fakeApps resolves each app to a fixed base and records every lookup.
type fakeApps struct {
	bases map[string]string
	calls []string
	hosts []string
}

func (f *fakeApps) resolve(_ context.Context, scenario, host string) (string, error) {
	f.calls = append(f.calls, scenario)
	f.hosts = append(f.hosts, host)
	base, ok := f.bases[scenario]
	if !ok {
		return "", errors.New("not installed")
	}
	return base, nil
}

func TestOwnerLinksResolveRoutesInTheOwningApp(t *testing.T) {
	apps := &fakeApps{bases: map[string]string{
		ImageToolsSource:       "https://image-tools.example.net/",
		AgentManagerSource:     "http://localhost:36110",
		StorageManagerSource:   "javascript:alert(1)",
		NutritionPlannerSource: "https://nooch.example.net/?next=x",
	}}
	links := NewOwnerLinks(discovery.ContextWithExternalHost(context.Background(), "planner.example.net"), apps.resolve)
	cases := []struct {
		name, source, route, want string
	}{
		{"app route", ImageToolsSource, "/jobs/job-7", "https://image-tools.example.net/jobs/job-7"},
		{"route with query", ImageToolsSource, "/activity?job=7", "https://image-tools.example.net/activity?job=7"},
		{"local app", AgentManagerSource, "/runs/r-1", "http://localhost:36110/runs/r-1"},
		{"no route", ImageToolsSource, "", ""},
		{"absolute route is not an app path", ImageToolsSource, "https://elsewhere.example/x", ""},
		{"protocol-relative route", ImageToolsSource, "//elsewhere.example/x", ""},
		{"unsafe base", StorageManagerSource, "/", ""},
		{"base with query", NutritionPlannerSource, "/plans", ""},
		{"app not resolvable", ContentDeskSource, "/content?workIntentId=w1", ""},
		{"fixture has no app", AgentWorkSource, "/runs/r-1", ""},
		{"unregistered source", "cadence", "/x", ""},
	}
	for _, tc := range cases {
		if got := links.OpenURL(tc.source, tc.route); got != tc.want {
			t.Errorf("%s: OpenURL(%q, %q) = %q, want %q", tc.name, tc.source, tc.route, got, tc.want)
		}
	}
	// Each app is looked up once per response, failures included, and always
	// for the browser's own host.
	links.OpenURL(ImageToolsSource, "/jobs/job-8")
	links.OpenURL(ContentDeskSource, "/content?workIntentId=w2")
	counts := map[string]int{}
	for _, scenario := range apps.calls {
		counts[scenario]++
	}
	for scenario, n := range counts {
		if n != 1 {
			t.Errorf("%s looked up %d times, want once", scenario, n)
		}
	}
	for _, host := range apps.hosts {
		if host != "planner.example.net" {
			t.Fatalf("resolved for host %q, want the browser's host", host)
		}
	}
	if NewOwnerLinks(context.Background(), nil).OpenURL(ImageToolsSource, "/jobs/job-7") != "" {
		t.Fatal("no resolver must resolve nothing")
	}
}

func TestOwnerLinksUseTheHostTheBrowserReachedPlannerAt(t *testing.T) {
	apps := &fakeApps{bases: map[string]string{ImageToolsSource: "https://image-tools.example.net"}}
	var got string
	handler := discovery.ExternalHostMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = NewOwnerLinks(r.Context(), apps.resolve).OpenURL(ImageToolsSource, "/jobs/1")
	}))
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9000/api/v1/source-intake/activity", nil)
	req.Header.Set("X-Forwarded-Host", "planner.example.net")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if got != "https://image-tools.example.net/jobs/1" || len(apps.hosts) != 1 || apps.hosts[0] != "planner.example.net" {
		t.Fatalf("open URL %q resolved for hosts %v", got, apps.hosts)
	}
}

func TestOwnerLinksFillActivityAndIntentResponses(t *testing.T) {
	s, _, _ := activityStore(t)
	if _, err := deliverObservation(t, s, observation(machineactivity.StateRunning, 1)); err != nil {
		t.Fatal(err)
	}
	items, err := s.ListActivities(context.Background(), activityNow, activityNow.Add(4*time.Hour))
	if err != nil || len(items) != 1 {
		t.Fatalf("activities %v, %v", items, err)
	}
	apps := &fakeApps{bases: map[string]string{ImageToolsSource: "http://localhost:3500"}}
	links := NewOwnerLinks(context.Background(), apps.resolve)
	if got := links.Activities(items)[0].OpenURL; got != "http://localhost:3500/jobs/job-7" {
		t.Fatalf("activity open URL %q", got)
	}
	entries := links.Entries(ContentDeskSource, []Entry{{Intent: Intent{OwnerRoute: "/content?workIntentId=w1"}}})
	if entries[0].OpenURL != "" {
		t.Fatalf("an unresolvable app must leave the address empty, got %q", entries[0].OpenURL)
	}
}
