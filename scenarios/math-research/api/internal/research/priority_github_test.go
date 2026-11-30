package research

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

const githubEmptyResults = `{"total_count":0,"incomplete_results":false,"items":[]}`

func TestGitHubPriorityFindsMissedWOWIIResults(t *testing.T) {
	// The fixtures are projections of public results which exact catalog title
	// searches missed. Keep the matching title/message or text placement intact.
	for _, test := range []struct {
		id              string
		scope           string
		alias           string
		searchResponse  string
		recordURL       string
		kind            string
		wantSearchIssue string
	}{
		{
			id: "361", scope: "issues", alias: `"361" "Written on the Wall" in:title,body,comments`,
			searchResponse: `{"total_count":33,"incomplete_results":false,"items":[
				{"html_url":"https://github.com/google-deepmind/formal-conjectures/pull/7377","title":"feat(WOWII/361): certify the support-center tree bounds"},
				{"html_url":"https://github.com/example/other/issues/361","title":"Unrelated entry","body":"Wall graffiti colors."}
			]}`,
			recordURL: "https://github.com/google-deepmind/formal-conjectures/pull/7377", kind: "pull_request",
			wantSearchIssue: "GitHub returned more pages",
		},
		{
			id: "356", scope: "commits", alias: `"Graffiti.pc 356"`,
			searchResponse: `{"total_count":1,"incomplete_results":true,"items":[
				{"html_url":"https://github.com/vjdad4m/maths/commit/6eb1fef0731a58163c0f2e6b41942ecdd89c09a5",
				 "commit":{"message":"Prove Graffiti.pc 356 on total domination and distances to leaves in Lean\n\nProof details.","committer":{"date":"2026-11-28T02:00:00Z"}}}
			]}`,
			recordURL: "https://github.com/vjdad4m/maths/commit/6eb1fef0731a58163c0f2e6b41942ecdd89c09a5", kind: "commit",
			wantSearchIssue: "GitHub reported incomplete",
		},
		{
			id: "392c", scope: "issues", alias: `"392c" "Graffiti" in:title,body,comments`,
			searchResponse: `{"total_count":1,"incomplete_results":false,"items":[
				{"html_url":"https://github.com/derekblair/math-proofs/pull/58",
				 "title":"Add Lean-checked results for 20 graph conjectures (incl. Boriboon–Kittipassorn Conj. 4)",
				 "body":"WOWII (Graffiti.pc) 382c, 392c, 393d, 394, 395a: refuted"}
			]}`,
			recordURL: "https://github.com/derekblair/math-proofs/pull/58", kind: "pull_request",
		},
	} {
		t.Run(test.id, func(t *testing.T) {
			reader := newCatalogReader()
			var requests []githubSearchQuery
			reader.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
				params := req.URL.Query()
				if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "api.github.com" ||
					len(params) != 2 || params.Get("per_page") != "10" || req.Header.Get("Authorization") != "" ||
					req.Header.Get("X-GitHub-Api-Version") == "" || req.Header.Get("Accept") != "application/vnd.github.text-match+json" {
					t.Fatalf("unexpected GitHub request %s %s", req.Method, req.URL)
				}
				query := githubSearchQuery{scope: strings.TrimPrefix(req.URL.Path, "/search/"), text: params.Get("q")}
				requests = append(requests, query)
				if (query == githubSearchQuery{scope: test.scope, text: test.alias}) {
					return priorityTestResponse(http.StatusOK, test.searchResponse), nil
				}
				return priorityTestResponse(http.StatusOK, githubEmptyResults), nil
			})
			check := reader.checkGitHubPriority(t.Context(), CatalogSource{Catalog: catalogWOWII, ExternalID: test.id})
			wantRequests := []githubSearchQuery{
				{scope: "issues", text: `"` + test.id + `" "Written on the Wall" in:title,body,comments`},
				{scope: "issues", text: `"` + test.id + `" "Graffiti" in:title,body,comments`},
				{scope: "commits", text: `"Graffiti.pc ` + test.id + `"`},
				{scope: "commits", text: `"WOWII ` + test.id + `"`},
				{scope: "commits", text: `"Written on the Wall II" "` + test.id + `"`},
			}
			if !reflect.DeepEqual(requests, wantRequests) {
				t.Fatalf("queries = %#v, want %#v", requests, wantRequests)
			}
			if check.Status != "candidate_matches" || check.Complete != (test.wantSearchIssue == "") || len(check.Candidates) != 1 {
				t.Fatalf("unexpected advisory: %#v", check)
			}
			hit := check.Candidates[0]
			if hit.RecordURL != test.recordURL || hit.Kind != test.kind || !reflect.DeepEqual(hit.MatchedQueries, []string{test.alias}) ||
				strings.Contains(hit.Title, "\n") {
				t.Fatalf("candidate = %#v", hit)
			}
			for _, query := range check.Queries {
				if query.Text == test.alias && (query.Kind != test.scope || !strings.HasPrefix(query.Issue, test.wantSearchIssue)) {
					t.Fatalf("search evidence = %#v", query)
				}
			}
		})
	}
}

func TestGitHubPriorityReportsRateLimit(t *testing.T) {
	reader := newCatalogReader()
	calls := 0
	reader.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
		calls++
		return priorityTestResponse(http.StatusTooManyRequests, `{}`), nil
	})
	source := CatalogSource{Catalog: catalogWOWII, ExternalID: "270"}
	for range 2 {
		check := reader.checkGitHubPriority(t.Context(), source)
		if check.Status != "unavailable" || check.Complete || len(check.Queries) != 5 || check.Queries[4].Issue == "" || calls != 1 {
			t.Fatalf("rate limit advisory after %d calls = %#v", calls, check)
		}
	}
}

func TestGitHubPriorityReportsPinnedRepositoryFiles(t *testing.T) {
	for _, fixture := range []struct {
		id, repository, commit, path, blob string
	}{
		{"269", "derekblair/math-proofs", "e49cbaf4d0033c7354193b3d1a923b040220d365",
			"research/lean-verified-2026-11-25/graffiti-269/Answer269.lean", "4dc57e9560a47ea331e46a1a1a3e94f18afb29b2"},
		{"434a", "kiankyars/math", "ec03fc8984b3d19dd6f969d73792877a53f3d504",
			"OpenProblem/WOWII434.lean", "1c9470cda53f7aaea0b0e8a2017a8f02295afdd3"},
		{"434b", "kiankyars/math", "29b94dd75b06bb7099ecf9ec49645ff63214b65c",
			"OpenProblem/WOWII434.lean", "8f10f2f777880c5ac74e51d493394a26c16c6c9a"},
	} {
		t.Run(fixture.id, func(t *testing.T) {
			reader := newCatalogReader()
			apiURL := "https://api.github.com/repos/" + fixture.repository + "/contents/" + fixture.path + "?ref=" + fixture.commit
			reader.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
				if strings.HasPrefix(req.URL.Path, "/search/") {
					return priorityTestResponse(http.StatusOK, githubEmptyResults), nil
				}
				if req.URL.String() != apiURL || req.Method != http.MethodGet || req.Header.Get("Authorization") != "" {
					t.Fatalf("unexpected repository file request %s %s", req.Method, req.URL)
				}
				return priorityTestResponse(http.StatusOK, `{"type":"file","path":"`+fixture.path+`","sha":"`+fixture.blob+`"}`), nil
			})
			check := reader.checkGitHubPriority(t.Context(), CatalogSource{Catalog: catalogWOWII, ExternalID: fixture.id})
			if len(check.Queries) != 6 || check.Queries[0] != (CatalogPriorityQuery{Kind: "repository_file", Text: apiURL, Complete: true}) {
				t.Fatalf("missing replayable file check: %#v", check.Queries)
			}
			if check.Status != "candidate_matches" || !check.Complete || len(check.Candidates) != 1 {
				t.Fatalf("unexpected advisory: %#v", check)
			}
			candidate := check.Candidates[0]
			wantURL := "https://github.com/" + fixture.repository + "/blob/" + fixture.commit + "/" + fixture.path
			if candidate.RecordURL != wantURL || candidate.ID != fixture.blob || candidate.Kind != "repository_file" ||
				!reflect.DeepEqual(candidate.MatchedQueries, []string{apiURL}) || candidate.RegistryStatus != "" {
				t.Fatalf("unexpected repository candidate: %#v", candidate)
			}
		})
	}
}

func TestGitHubPriorityFileMismatchedBlobIsIncomplete(t *testing.T) {
	reader := newCatalogReader()
	reader.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
		if strings.HasPrefix(req.URL.Path, "/search/") {
			return priorityTestResponse(http.StatusOK, githubEmptyResults), nil
		}
		return priorityTestResponse(http.StatusOK, `{"type":"file","path":"OpenProblem/WOWII434.lean","sha":"wrong"}`), nil
	})
	check := reader.checkGitHubPriority(t.Context(), CatalogSource{Catalog: catalogWOWII, ExternalID: "434b"})
	if check.Status != "incomplete" || check.Complete || len(check.Candidates) != 0 || check.Queries[0].Issue == "" {
		t.Fatalf("mismatched source produced a conclusive result: %#v", check)
	}
}

func TestGitHubPrioritySearchQuotaUsesRollingWindow(t *testing.T) {
	var quota githubSearchQuota
	first := time.Now()
	for i := range 10 {
		if !quota.reserve(first.Add(time.Duration(i) * time.Second)) {
			t.Fatalf("request %d was blocked inside the quota", i)
		}
	}
	if quota.reserve(first.Add(59*time.Second)) || !quota.reserve(first.Add(time.Minute)) ||
		quota.reserve(first.Add(time.Minute)) {
		t.Fatal("expected exactly one request slot to reopen as the oldest request ages out")
	}
}
