package research

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
)

const palomarEmptyResults = `{"schema_version":1,"revision":1527,"entries":[],"previous":null,"next":null,"message":null}`

func TestCatalogPreviewReportsWOWII268PriorityDisagreement(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
	service := newTestResearchService(t, fixtureProofChecker(), clock)
	const catalog = `{"conjecture":[{"id":268,"status":"open","statement":"<p>Connected graph total domination lower bound</p>"}]}`
	const palomar = `{
		"schema_version": 1,
		"revision": 1527,
		"entries": [{
			"id": "PALOMAR-2026-11-28-000041",
			"version": 1,
			"title": "Written on the Wall II, Conjecture 268: total domination and the average distance between centres",
			"abstract": "A Lean proof of the total domination bound for connected graphs with at least two vertices.",
			"status": "registered",
			"published_at": "2026-11-28T11:18:16Z",
			"formalization": {"theorem_names":["WrittenOnTheWallII.GraphConjecture268.conjecture268"]}
		}],
		"previous": null,
		"next": null,
		"message": null
	}`
	const theorem = "WrittenOnTheWallII.GraphConjecture268.conjecture268"
	const statementPhrase = "total domination & average centre distance"
	var registryQueries []string
	var githubRequests int
	service.catalog.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "api.github.com" {
			githubRequests++
			if strings.Contains(req.URL.Path, "/contents/") {
				return priorityTestResponse(http.StatusOK, `{"type":"file","path":"research/lean-verified-2026-11-25/graffiti-268/Result.lean","sha":"08fc603ba6cf82a5d9ee3188ab70f38abfbdf556"}`), nil
			}
			return priorityTestResponse(http.StatusOK, githubEmptyResults), nil
		}
		if req.Method != http.MethodGet || req.Header.Get("Accept") != "application/json" {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		if req.URL.String() == wowiiConjectures {
			return priorityTestResponse(http.StatusOK, catalog), nil
		}
		if req.URL.Scheme != "https" || req.URL.Host != "data.palomar-registry.org" || req.URL.Path != "/api/v1/results" {
			t.Fatalf("unexpected registry endpoint %s", req.URL)
		}
		params := req.URL.Query()
		if len(params) != 2 || len(params["q"]) != 1 || !reflect.DeepEqual(params["trust"], []string{"all"}) {
			t.Fatalf("unexpected search parameters %v", params)
		}
		query := params.Get("q")
		registryQueries = append(registryQueries, query)
		switch query {
		case "Written on the Wall II Conjecture 268", "conjecture268", theorem:
			return priorityTestResponse(http.StatusOK, palomar), nil
		case "Conjecture 268", "268", "Graffiti.pc 268", statementPhrase:
			return priorityTestResponse(http.StatusOK, palomarEmptyResults), nil
		default:
			t.Fatalf("unexpected registry query %q", query)
			return nil, nil
		}
	})

	snapshot, checks, err := service.PreviewCatalogEntryWithPriority(ctx, "wowii", "268", nil, []string{theorem, statementPhrase, " CONJECTURE268 "})
	if err != nil {
		t.Fatal(err)
	}
	check := checks.Palomar
	if snapshot.Source.Status != "open" || check.Status != "candidate_matches" || !check.Complete || !check.CheckedAt.Equal(clock.Now()) {
		t.Fatalf("preview lost the publisher and registry observations: %#v, %#v", snapshot, check)
	}
	if checks.GitHub.Status != "candidate_matches" || !checks.GitHub.CheckedAt.Equal(clock.Now()) || githubRequests != 6 {
		t.Fatalf("missing GitHub observation: %#v after %d requests", checks.GitHub, githubRequests)
	}
	wantQueries := []string{"Written on the Wall II Conjecture 268", "268", "Graffiti.pc 268", "Conjecture 268", "conjecture268", theorem, statementPhrase}
	if !reflect.DeepEqual(registryQueries, wantQueries) {
		t.Fatalf("Palomar queries = %v, want %v", registryQueries, wantQueries)
	}
	for i, query := range check.Queries {
		if query.Text != wantQueries[i] || query.Revision != 1527 || !query.Complete || query.Issue != "" {
			t.Fatalf("bad query evidence: %#v", query)
		}
	}
	wantCandidates := []CatalogPriorityCandidate{{
		ID: "PALOMAR-2026-11-28-000041", RecordURL: palomarData + "entries/PALOMAR-2026-11-28-000041-v1.json",
		Title:          "Written on the Wall II, Conjecture 268: total domination and the average distance between centres",
		Abstract:       "A Lean proof of the total domination bound for connected graphs with at least two vertices.",
		RegistryStatus: "registered", PublishedAt: "2026-11-28T11:18:16Z", TheoremNames: []string{theorem},
		MatchedQueries: []string{wantQueries[0], "conjecture268", theorem}, Version: "v1",
	}}
	if !reflect.DeepEqual(check.Candidates, wantCandidates) {
		t.Fatalf("priority candidates = %#v, want %#v", check.Candidates, wantCandidates)
	}
	if _, err := service.GetCatalogSnapshot(ctx, snapshot.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("preview persisted a snapshot: %v", err)
	}
	imported, err := service.ImportCatalogEntry(ctx, "wowii", "268", nil, snapshot.SHA256)
	if err != nil || imported.ID != snapshot.ID || imported.Source.Status != "open" {
		t.Fatalf("import did not preserve source identity: %#v, %v", imported, err)
	}
	if !reflect.DeepEqual(registryQueries, wantQueries) {
		t.Fatalf("import contacted Palomar: %v", registryQueries)
	}
	if githubRequests != 6 {
		t.Fatalf("import contacted GitHub: %d requests", githubRequests)
	}
}

func TestSavedPrioritySearchChecksVenueAndPinnedPullRequestWithoutPublisher(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC))
	service := newTestResearchService(t, fixtureProofChecker(), clock)
	snapshot, err := newCatalogSnapshot(CatalogSource{
		Catalog: catalogUnsolvedScience, ExternalID: "ARXP-30076",
		PageURL: unsolvedScienceURL + "problems/#ARXP-30076", Title: "Uncertainty in classical mechanics",
		Statement: "Publisher's saved wording", Status: "open",
	}, clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.repo.InsertCatalogSnapshot(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	const pull = unsolvedScienceRepo + "/pull/1307"
	const revision = "3fd3c1d05e224158dc1d4b84fd38ff056593d7a2"
	var venueQuery bool
	service.catalog.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Host {
		case "data.palomar-registry.org":
			if strings.Contains(req.URL.Query().Get("q"), pull) {
				t.Error("GitHub pull request lead reached Palomar")
			}
			return priorityTestResponse(http.StatusOK, palomarEmptyResults), nil
		case "api.github.com":
			if req.URL.Path == "/repos/Okidoki9903/unsolved-science/pulls/1307" {
				return priorityTestResponse(http.StatusOK, `{"html_url":"`+pull+`","title":"Problem 3.17 spec audit","number":1307,"state":"closed","merged":false,"head":{"sha":"`+revision+`"}}`), nil
			}
			query := req.URL.Query().Get("q")
			if req.URL.Path == "/search/issues" && strings.Contains(query, "repo:Okidoki9903/unsolved-science is:pr") &&
				strings.Contains(query, "ARXP-30076") {
				venueQuery = true
			}
			return priorityTestResponse(http.StatusOK, githubEmptyResults), nil
		default:
			t.Errorf("saved priority search unexpectedly contacted %s", req.URL)
			return priorityTestResponse(http.StatusServiceUnavailable, `{}`), nil
		}
	})
	stored, checks, err := service.SearchCatalogPriority(ctx, snapshot.ID, []string{"github-pr:" + pull, "expected-bracket form"})
	if err != nil || stored.ID != snapshot.ID || stored.SHA256 != snapshot.SHA256 {
		t.Fatalf("saved priority search changed catalog pins: %#v, %v", stored, err)
	}
	if !venueQuery || !checks.GitHub.Complete || len(checks.GitHub.Candidates) != 1 {
		t.Fatalf("missing venue or pinned evidence: venue=%v %#v", venueQuery, checks.GitHub)
	}
	found := checks.GitHub.Candidates[0]
	if found.RecordURL != pull || found.Kind != "pull_request" || found.Version != revision || found.PublicationStatus != "closed" {
		t.Fatalf("bad pull request provenance: %#v", found)
	}
	for _, invalid := range []string{"https://github.com/../repo/pull/1", "https://example.com/org/repo/pull/1", pull + "?open=1"} {
		if _, _, err := service.SearchCatalogPriority(ctx, snapshot.ID, []string{"github-pr:" + invalid}); !errors.Is(err, ErrInvalid) {
			t.Errorf("invalid public PR lead %q returned %v", invalid, err)
		}
	}
}

func TestCatalogPriorityFindsBareWOWIISuffixID(t *testing.T) {
	reader := newCatalogReader()
	source := CatalogSource{Catalog: catalogWOWII, ExternalID: "392b", Title: "Written on the Wall II Conjecture 392b"}
	reader.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.URL.Query().Get("q") == "392b" {
			return priorityTestResponse(http.StatusOK, `{"schema_version":1,"revision":1527,"entries":[{"id":"PALOMAR-2026-11-28-000048","version":1,"title":"Graffiti.pc 392b"}]}`), nil
		}
		return priorityTestResponse(http.StatusOK, palomarEmptyResults), nil
	})
	check := reader.checkPriority(t.Context(), source, nil)
	if !check.Complete || check.Status != "candidate_matches" || len(check.Candidates) != 1 ||
		check.Candidates[0].ID != "PALOMAR-2026-11-28-000048" {
		t.Fatalf("missing result indexed by its bare catalog ID: %#v", check)
	}
}

func TestCatalogPrioritySearchCompletion(t *testing.T) {
	source := CatalogSource{Catalog: catalogLeftToSolve, ExternalID: "Erdos101.erdos_101", Title: "Erdős Problem 101"}
	for _, test := range []struct {
		name        string
		firstBody   string
		otherStatus int
		want        string
		complete    bool
		candidates  int
	}{
		{name: "empty", firstBody: palomarEmptyResults, otherStatus: http.StatusOK, want: "no_matches", complete: true},
		{name: "unavailable", otherStatus: http.StatusServiceUnavailable, want: "unavailable"},
		{name: "partial outage", firstBody: palomarEmptyResults, otherStatus: http.StatusServiceUnavailable, want: "incomplete"},
		{name: "missing entries", firstBody: `{"schema_version":1,"revision":1527}`, otherStatus: http.StatusOK, want: "incomplete"},
		{name: "truncated", firstBody: `{"schema_version":1,"revision":1527,"entries":[],"next":"opaque-cursor"}`, otherStatus: http.StatusOK, want: "incomplete"},
		{name: "malformed result", firstBody: `{"schema_version":1,"revision":1527,"entries":[{"id":"broken","version":1,"title":"Bad"}]}`, otherStatus: http.StatusOK, want: "incomplete"},
		{
			name:        "candidate during partial outage",
			firstBody:   `{"schema_version":1,"revision":1527,"entries":[{"id":"PALOMAR-example","version":1,"title":"Candidate"}]}`,
			otherStatus: http.StatusServiceUnavailable,
			want:        "candidate_matches",
			candidates:  1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := newCatalogReader()
			reader.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
				switch query := req.URL.Query().Get("q"); query {
				case source.Title:
					if test.firstBody != "" {
						return priorityTestResponse(http.StatusOK, test.firstBody), nil
					}
				case source.ExternalID, "erdos_101":
				default:
					t.Fatalf("unexpected registry query %q", query)
				}
				return priorityTestResponse(test.otherStatus, palomarEmptyResults), nil
			})
			check := reader.checkPriority(t.Context(), source, nil)
			if check.Status != test.want || check.Complete != test.complete || len(check.Queries) != 3 || len(check.Candidates) != test.candidates {
				t.Fatalf("priority check = %#v, want %q complete=%t candidates=%d", check, test.want, test.complete, test.candidates)
			}
		})
	}
}

func TestCatalogPriorityRejectsInvalidAdditionalQueries(t *testing.T) {
	service := newTestResearchService(t, fixtureProofChecker(), schedule.System())
	service.catalog.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("invalid priority query made an HTTP request to %s", req.URL)
		return nil, nil
	})
	for _, queries := range [][]string{
		{"a", "b", "c", "d", "e"},
		{" "},
		{"theorem\x1b"},
		{strings.Repeat("a", maxPriorityQueryBytes+1)},
		{"\xff"},
	} {
		if _, _, err := service.PreviewCatalogEntryWithPriority(t.Context(), "wowii", "268", nil, queries); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid queries %q returned %v", queries, err)
		}
	}
}

func TestCatalogPreviewChecksAdditionalGitHubFile(t *testing.T) {
	ctx := t.Context()
	service := newTestResearchService(t, fixtureProofChecker(), schedule.System())
	const catalog = `{"conjecture":[{"id":270,"status":"open","statement":"<p>Graph distance bound</p>"}]}`
	const commit = "123456789abcdef0123456789abcdef012345678"
	const blob = "abcdefabcdefabcdefabcdefabcdefabcdefabcd"
	const path = "Math/Finite Graphs.lean"
	const escapedPath = "Math/Finite%20Graphs.lean"
	const repo = "proofs/example"
	const recordURL = "https://github.com/" + repo + "/blob/" + commit + "/" + escapedPath
	const endpoint = "https://api.github.com/repos/" + repo + "/contents/" + escapedPath + "?ref=" + commit
	const customLead = githubFileQueryPrefix + recordURL + "#" + blob
	const phrase = "finite graph distance"
	var registryQueries []string
	var fileRequests int
	service.catalog.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.String() == wowiiConjectures:
			return priorityTestResponse(http.StatusOK, catalog), nil
		case req.URL.Host == "data.palomar-registry.org":
			registryQueries = append(registryQueries, req.URL.Query().Get("q"))
			return priorityTestResponse(http.StatusOK, palomarEmptyResults), nil
		case req.URL.Host == githubAPIHost && strings.HasPrefix(req.URL.Path, "/search/"):
			return priorityTestResponse(http.StatusOK, githubEmptyResults), nil
		case req.URL.String() == endpoint:
			fileRequests++
			if req.Method != http.MethodGet || req.Header.Get("Authorization") != "" {
				t.Errorf("unexpected GitHub file request %s %s", req.Method, req.URL)
			}
			return priorityTestResponse(http.StatusOK, `{"type":"file","path":"`+path+`","sha":"`+blob+`"}`), nil
		default:
			t.Errorf("unexpected priority request %s", req.URL)
			return priorityTestResponse(http.StatusBadRequest, `{}`), nil
		}
	})
	snapshot, checks, err := service.PreviewCatalogEntryWithPriority(ctx, catalogWOWII, "270", nil, []string{phrase, customLead, customLead})
	if err != nil {
		t.Fatal(err)
	}
	wantQueries := []string{"Written on the Wall II Conjecture 270", "270", "Graffiti.pc 270", "Conjecture 270", "conjecture270", phrase}
	if !reflect.DeepEqual(registryQueries, wantQueries) {
		t.Fatalf("Palomar queries = %v, want %v", registryQueries, wantQueries)
	}
	wantCandidate := CatalogPriorityCandidate{ID: blob, RecordURL: recordURL, Title: path, Kind: githubRepositoryFile, MatchedQueries: []string{endpoint}}
	check := checks.GitHub
	if fileRequests != 1 || !check.Complete || check.Status != "candidate_matches" || !reflect.DeepEqual(check.Candidates, []CatalogPriorityCandidate{wantCandidate}) {
		t.Fatalf("expected one verified custom file after %d requests, got %#v", fileRequests, check)
	}
	if len(check.Queries) != 6 || check.Queries[0] != (CatalogPriorityQuery{Text: endpoint, Kind: githubRepositoryFile, Complete: true}) {
		t.Fatalf("custom file check is missing from query evidence: %#v", check.Queries)
	}
	imported, err := service.ImportCatalogEntry(ctx, catalogWOWII, "270", nil, snapshot.SHA256)
	if err != nil || imported.ID != snapshot.ID || !reflect.DeepEqual(imported.Source, snapshot.Source) {
		t.Fatalf("catalog import changed with a priority lead: %#v, %v", imported, err)
	}
	if fileRequests != 1 || !reflect.DeepEqual(registryQueries, wantQueries) {
		t.Fatalf("catalog import repeated advisory requests or used the file lead as a query: %d, %v", fileRequests, registryQueries)
	}
}

func TestCatalogPriorityRejectsMalformedGitHubFilesBeforeLookup(t *testing.T) {
	service := newTestResearchService(t, fixtureProofChecker(), schedule.System())
	service.catalog.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("invalid GitHub file lead made an HTTP request to %s", req.URL)
		return nil, nil
	})
	const hash = "123456789abcdef0123456789abcdef012345678"
	const base = "https://github.com/proofs/example/blob/" + hash + "/"
	for _, test := range []struct{ name, location string }{
		{"foreign host", "https://github.com.example/proofs/example/blob/" + hash + "/Proof.lean#" + hash},
		{"credentials", "https://some-user@github.com/proofs/example/blob/" + hash + "/Proof.lean#" + hash},
		{"port", "https://github.com:443/proofs/example/blob/" + hash + "/Proof.lean#" + hash},
		{"plaintext", strings.Replace(base, "https:", "http:", 1) + "Proof.lean#" + hash},
		{"branch", strings.Replace(base, hash, "main", 1) + "Proof.lean#" + hash},
		{"short commit", strings.Replace(base, hash, hash[:12], 1) + "Proof.lean#" + hash},
		{"short blob", base + "Proof.lean#" + hash[:12]},
		{"missing blob", base + "Proof.lean"},
		{"mutable path", strings.Replace(base, "/blob/", "/tree/", 1) + "Proof.lean#" + hash},
		{"empty path", base + "#" + hash},
		{"traversal", base + "%2e%2e/Proof.lean#" + hash},
		{"encoded slash", base + "Math%2FProof.lean#" + hash},
		{"encoded backslash", base + "Math%5CProof.lean#" + hash},
		{"encoded control character", base + "Proof%0a.lean#" + hash},
		{"query parameters", base + "Proof.lean?ref=main#" + hash},
		{"oversized", base + strings.Repeat("a", maxPriorityFileQueryBytes) + "#" + hash},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := service.PreviewCatalogEntryWithPriority(t.Context(), catalogWOWII, "270", nil, []string{githubFileQueryPrefix + test.location})
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("invalid GitHub file lead returned %v", err)
			}
		})
	}
}

func priorityTestResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}
