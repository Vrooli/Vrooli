package research

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	githubAPIHost         = "api.github.com"
	githubSearch          = "https://" + githubAPIHost + "/search"
	githubAPIRev          = "2022-11-28"
	githubPullQueryPrefix = "github-pr:"
)

type githubSearchQuota struct {
	mu           sync.Mutex
	requests     []time.Time
	blockedUntil time.Time
}

func (q *githubSearchQuota) reserve(now time.Time) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if now.Before(q.blockedUntil) {
		return false
	}
	for len(q.requests) > 0 && now.Sub(q.requests[0]) >= time.Minute {
		q.requests = q.requests[1:]
	}
	if len(q.requests) >= 10 {
		return false
	}
	q.requests = append(q.requests, now)
	return true
}

func (q *githubSearchQuota) coolDown(now time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.blockedUntil = now.Add(time.Minute)
}

type githubSearchQuery struct {
	scope string
	text  string
}

type githubPriorityPull struct {
	owner, repository, number string
}

func parseGitHubPriorityPull(location string) (githubPriorityPull, bool) {
	parsed, err := url.Parse(location)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "github.com" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.EscapedPath() != parsed.Path {
		return githubPriorityPull{}, false
	}
	parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	if len(parts) != 4 || parts[2] != "pull" || !recordID.MatchString(parts[0]) ||
		!recordID.MatchString(parts[1]) || parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
		return githubPriorityPull{}, false
	}
	number, err := strconv.ParseUint(parts[3], 10, 32)
	if err != nil || number < 1 || parts[3] != strconv.FormatUint(number, 10) {
		return githubPriorityPull{}, false
	}
	return githubPriorityPull{parts[0], parts[1], parts[3]}, true
}

func githubPriorityQueries(source CatalogSource) []githubSearchQuery {
	// Without an explicit text-field qualifier, GitHub interprets a bare
	// numeric term as an issue number and returns unrelated issue #N results.
	const issueFields = " in:title,body,comments"
	if source.Catalog == catalogWOWII {
		id := source.ExternalID
		return []githubSearchQuery{
			{scope: "issues", text: fmt.Sprintf(`"%s" "Written on the Wall"%s`, id, issueFields)},
			{scope: "issues", text: fmt.Sprintf(`"%s" "Graffiti"%s`, id, issueFields)},
			{scope: "commits", text: fmt.Sprintf(`"Graffiti.pc %s"`, id)},
			{scope: "commits", text: fmt.Sprintf(`"WOWII %s"`, id)},
			{scope: "commits", text: fmt.Sprintf(`"Written on the Wall II" "%s"`, id)},
		}
	}
	theorem := source.ExternalID
	if dot := strings.LastIndexByte(theorem, '.'); dot >= 0 && dot+1 < len(theorem) {
		theorem = theorem[dot+1:]
	}
	queries := []githubSearchQuery{{scope: "commits", text: fmt.Sprintf("%q", theorem)}}
	if validPriorityQuery(source.Title) {
		queries = append(queries, githubSearchQuery{scope: "issues", text: fmt.Sprintf("%q", source.Title) + issueFields})
	}
	return queries
}

func githubVenueQueries(source CatalogSource, publicPhrases []string) []githubSearchQuery {
	if source.Catalog != catalogUnsolvedScience {
		return nil
	}
	const pullRequests = " repo:Okidoki9903/unsolved-science is:pr in:title,body,comments"
	base := fmt.Sprintf("%q", source.ExternalID) + pullRequests
	queries := []githubSearchQuery{{scope: "issues", text: base}}
	for _, phrase := range publicPhrases {
		queries = append(queries, githubSearchQuery{scope: "issues", text: fmt.Sprintf("%q", phrase) + pullRequests})
	}
	return queries
}

type githubSearchPage struct {
	TotalCount        *int               `json:"total_count"`
	IncompleteResults *bool              `json:"incomplete_results"`
	Items             []githubSearchItem `json:"items"`
}

type githubSearchItem struct {
	URL       string `json:"html_url"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
	State     string `json:"state"`
	Commit    struct {
		Message   string `json:"message"`
		Committer struct {
			Date string `json:"date"`
		} `json:"committer"`
	} `json:"commit"`
	TextMatches []struct {
		Fragment string `json:"fragment"`
	} `json:"text_matches"`
}

func (r catalogReader) checkGitHubPriority(ctx context.Context, source CatalogSource, additionalFiles ...githubPriorityFile) CatalogPriorityCheck {
	return r.collectGitHubPriority(ctx, source, nil, additionalFiles, nil)
}

func (r catalogReader) collectGitHubPriority(ctx context.Context, source CatalogSource, venueQueries []githubSearchQuery, additionalFiles []githubPriorityFile, additionalPulls []githubPriorityPull) CatalogPriorityCheck {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	queries := append(venueQueries, githubPriorityQueries(source)...)
	check := CatalogPriorityCheck{SearchURL: githubSearch, Complete: true}
	var wowiiID *regexp.Regexp
	if source.Catalog == catalogWOWII {
		wowiiID = regexp.MustCompile(`(?i)(^|[^0-9])` + regexp.QuoteMeta(source.ExternalID) + `([^[:alnum:]]|$)`)
	}
	seen := make(map[string]int)
	usableQueries := 0
	checkedPulls := make(map[githubPriorityPull]bool)
	for _, pull := range additionalPulls {
		if checkedPulls[pull] {
			continue
		}
		checkedPulls[pull] = true
		result, candidate := r.checkGitHubPriorityPull(ctx, pull)
		if result.Complete {
			usableQueries++
			check.addCandidate(seen, result.Text, candidate)
		}
		check.Complete = check.Complete && result.Complete
		check.Queries = append(check.Queries, result)
	}
	checkedFiles := make(map[githubPriorityFile]bool)
	for _, file := range append(githubPriorityFiles(source), additionalFiles...) {
		if checkedFiles[file] {
			continue
		}
		checkedFiles[file] = true
		result, candidate := r.checkGitHubPriorityFile(ctx, file)
		if result.Complete {
			usableQueries++
			check.addCandidate(seen, result.Text, candidate)
		}
		check.Complete = check.Complete && result.Complete
		check.Queries = append(check.Queries, result)
	}
	for _, query := range queries {
		result, page := r.searchGitHub(ctx, query)
		if page != nil {
			usableQueries++
			for _, item := range page.Items {
				candidate, valid := item.candidate(query.scope)
				if !valid {
					result.Complete = false
					result.Issue = "GitHub returned a malformed result"
					continue
				}
				if wowiiID != nil && !item.matchesWOWII(wowiiID) {
					continue
				}
				check.addCandidate(seen, query.text, candidate)
			}
		}
		check.Complete = check.Complete && result.Complete
		check.Queries = append(check.Queries, result)
	}
	check.setStatus(usableQueries)
	return check
}

func (r catalogReader) checkGitHubPriorityPull(ctx context.Context, pull githubPriorityPull) (CatalogPriorityQuery, CatalogPriorityCandidate) {
	identity := pull.owner + "/" + pull.repository
	endpoint := "https://" + githubAPIHost + "/repos/" + identity + "/pulls/" + pull.number
	query := CatalogPriorityQuery{Text: endpoint, Kind: "pull_request"}
	var row struct {
		githubSearchItem
		Number uint32 `json:"number"`
		Merged bool   `json:"merged"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if _, err := r.getPublicJSON(ctx, endpoint, &row, map[string]string{"X-GitHub-Api-Version": githubAPIRev}); err != nil {
		query.Issue = err.Error()
		return query, CatalogPriorityCandidate{}
	}
	candidate, valid := row.candidate("issues")
	expected := "https://github.com/" + identity + "/pull/" + pull.number
	if !valid || !strings.EqualFold(candidate.RecordURL, expected) || strconv.FormatUint(uint64(row.Number), 10) != pull.number {
		query.Issue = "GitHub returned a different pull request"
		return query, CatalogPriorityCandidate{}
	}
	if row.Merged {
		candidate.PublicationStatus = "merged"
	}
	candidate.Version = row.Head.SHA
	query.Complete = true
	return query, candidate
}

func (r catalogReader) searchGitHub(ctx context.Context, query githubSearchQuery) (CatalogPriorityQuery, *githubSearchPage) {
	result := CatalogPriorityQuery{Text: query.text, Kind: query.scope}
	if ctx.Err() != nil {
		result.Issue = ctx.Err().Error()
		return result, nil
	}
	if !r.githubQuota.reserve(time.Now()) {
		result.Issue = "GitHub public search rate limit or cooldown"
		return result, nil
	}
	params := url.Values{"q": {query.text}, "per_page": {"10"}}
	endpoint := githubSearch + "/" + query.scope + "?" + params.Encode()
	var page githubSearchPage
	status, err := r.getPublicJSON(ctx, endpoint, &page, map[string]string{
		"Accept":               "application/vnd.github.text-match+json",
		"X-GitHub-Api-Version": githubAPIRev,
	})
	if status == http.StatusTooManyRequests || status == http.StatusForbidden {
		r.githubQuota.coolDown(time.Now())
	}
	if err != nil {
		result.Issue = err.Error()
		return result, nil
	}
	if page.TotalCount == nil || page.IncompleteResults == nil || page.Items == nil || *page.TotalCount < len(page.Items) {
		result.Issue = "Unexpected GitHub search response"
		return result, nil
	}
	if *page.IncompleteResults {
		result.Issue = "GitHub reported incomplete search results"
	} else if *page.TotalCount > len(page.Items) {
		result.Issue = "GitHub returned more pages for this query"
	}
	result.Complete = result.Issue == ""
	return result, &page
}

func (item githubSearchItem) candidate(scope string) (CatalogPriorityCandidate, bool) {
	parsed, err := url.Parse(item.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "github.com" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return CatalogPriorityCandidate{}, false
	}
	parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	if len(parts) != 4 || parts[0] == "" || parts[1] == "" || !recordID.MatchString(parts[3]) {
		return CatalogPriorityCandidate{}, false
	}
	candidate := CatalogPriorityCandidate{ID: parts[3], RecordURL: item.URL}
	switch {
	case scope == "commits" && parts[2] == "commit":
		candidate.Kind = "commit"
		candidate.Title, _, _ = strings.Cut(item.Commit.Message, "\n")
		candidate.PublishedAt = item.Commit.Committer.Date
	case scope == "issues" && parts[2] == "pull":
		candidate.Kind = "pull_request"
		candidate.Title, candidate.PublishedAt = item.Title, item.CreatedAt
		candidate.PublicationStatus = item.State
	case scope == "issues" && parts[2] == "issues":
		candidate.Kind = "issue"
		candidate.Title, candidate.PublishedAt = item.Title, item.CreatedAt
		candidate.PublicationStatus = item.State
	default:
		return CatalogPriorityCandidate{}, false
	}
	return candidate, strings.TrimSpace(candidate.Title) != ""
}

func (item githubSearchItem) matchesWOWII(id *regexp.Regexp) bool {
	// Include matching comment fragments. A provider or conjecture ID can be
	// present in discussion even when the issue title describes a larger batch.
	text := strings.Builder{}
	text.WriteString(item.Title)
	text.WriteByte(' ')
	text.WriteString(item.Body)
	text.WriteByte(' ')
	text.WriteString(item.Commit.Message)
	for _, match := range item.TextMatches {
		text.WriteByte(' ')
		text.WriteString(match.Fragment)
	}
	body := strings.ToLower(text.String())
	return id.MatchString(body) && (strings.Contains(body, "wowii") ||
		strings.Contains(body, "written on the wall") || strings.Contains(body, "graffiti.pc") ||
		(strings.Contains(body, "graffiti") && strings.Contains(body, "conjectur")))
}
