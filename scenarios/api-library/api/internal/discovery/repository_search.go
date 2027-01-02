package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
)

const (
	githubRepositorySearchURL = "https://api.github.com/search/repositories"
	githubRepositoryDocsURL   = "https://docs.github.com/en/rest/search/search#search-repositories"
	githubRepositoryTermsURL  = "https://docs.github.com/en/site-policy/github-terms/github-terms-of-service"
	repositorySearchLimit     = 20
	repositorySearchMaxBytes  = 2 << 20
	repositorySearchMaxPage   = 10
)

type repositorySearchResponse struct {
	Results     []repositorySearchResult `json:"results"`
	TotalCount  int                      `json:"total_count"`
	NextPage    int                      `json:"next_page,omitempty"`
	Incomplete  bool                     `json:"incomplete_results"`
	SearchedFor string                   `json:"searched_for"`
	Source      string                   `json:"source"`
	SourceURL   string                   `json:"source_url"`
	TermsURL    string                   `json:"terms_url"`
	Trust       string                   `json:"trust"`
	RightsNote  string                   `json:"rights_note"`
}

type repositorySearchResult struct {
	FullName    string   `json:"full_name"`
	Description string   `json:"description,omitempty"`
	URL         string   `json:"url"`
	License     string   `json:"license,omitempty"`
	SPDXID      string   `json:"spdx_id,omitempty"`
	Topics      []string `json:"topics,omitempty"`
	Stars       int      `json:"stars"`
	Forks       int      `json:"forks"`
	Archived    bool     `json:"archived"`
	Fork        bool     `json:"fork"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
}

type githubRepository struct {
	FullName    string   `json:"full_name"`
	HTMLURL     string   `json:"html_url"`
	Description string   `json:"description"`
	Topics      []string `json:"topics"`
	Stars       int      `json:"stargazers_count"`
	Forks       int      `json:"forks_count"`
	Archived    bool     `json:"archived"`
	Fork        bool     `json:"fork"`
	UpdatedAt   string   `json:"updated_at"`
	License     *struct {
		Name   string `json:"name"`
		SPDXID string `json:"spdx_id"`
	} `json:"license"`
}

type githubSearchPage struct {
	TotalCount        int                `json:"total_count"`
	IncompleteResults bool               `json:"incomplete_results"`
	Items             []githubRepository `json:"items"`
}

type repositorySearchWindow struct {
	mu       sync.Mutex
	requests []time.Time
	now      func() time.Time
}

func (w *repositorySearchWindow) allow() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	if w.now != nil {
		now = w.now()
	}
	cutoff := now.Add(-time.Minute)
	kept := w.requests[:0]
	for _, at := range w.requests {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	w.requests = kept
	if len(w.requests) >= 5 {
		return false
	}
	w.requests = append(w.requests, now)
	return true
}

var githubRepositorySearchWindow = &repositorySearchWindow{}

// RepositorySearchHandler searches GitHub only when the operator explicitly
// submits a query. Results stay unreviewed and never create executable sources.
func RepositorySearchHandler(w http.ResponseWriter, r *http.Request) {
	serveRepositorySearch(w, r, &http.Client{Timeout: 10 * time.Second}, githubRepositorySearchWindow)
}

// RepositorySearchHandlerWithClient is the deterministic test seam for GitHub
// response handling and rate-limit behavior.
func RepositorySearchHandlerWithClient(client *http.Client, window *repositorySearchWindow) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		serveRepositorySearch(w, r, client, window)
	}
}

func serveRepositorySearch(w http.ResponseWriter, r *http.Request, client *http.Client, window *repositorySearchWindow) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		httpjson.Error(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	query, page, err := repositorySearchInput(r.URL.Query())
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	if window == nil || !window.allow() {
		w.Header().Set("Retry-After", "60")
		httpjson.Error(w, http.StatusTooManyRequests, "GitHub repository search is rate-limited; retry in one minute")
		return
	}
	if client == nil {
		httpjson.Error(w, http.StatusBadGateway, "GitHub repository search unavailable")
		return
	}
	data, retryAfter, err := fetchGitHubRepositories(r.Context(), client, query, page)
	if err != nil {
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
			httpjson.Error(w, http.StatusTooManyRequests, "GitHub repository search is rate-limited; retry later")
			return
		}
		httpjson.Error(w, http.StatusBadGateway, "GitHub repository search unavailable")
		return
	}
	out := repositorySearchResponse{
		Results: data.Results, TotalCount: data.TotalCount, NextPage: data.NextPage,
		Incomplete: data.Incomplete, SearchedFor: query,
		Source: "GitHub repository search", SourceURL: githubRepositoryDocsURL,
		TermsURL: githubRepositoryTermsURL, Trust: "unreviewed",
		RightsNote: "GitHub-reported repository metadata is unreviewed. A repository license does not establish rights to use an API, its data, or its hosted service; check project and provider terms.",
	}
	if err := json.NewEncoder(w).Encode(out); err != nil {
		return
	}
}

func repositorySearchInput(values url.Values) (string, int, error) {
	query, err := repositorySearchQuery(values["search"])
	if err != nil {
		return "", 0, err
	}
	page, err := repositorySearchPage(values["page"])
	return query, page, err
}

func repositorySearchQuery(values []string) (string, error) {
	if len(values) != 1 {
		return "", errors.New("provide one search query")
	}
	query := strings.TrimSpace(values[0])
	if len(query) < 2 || len(query) > 256 || containsControl(query) {
		return "", errors.New("search query must be 2 to 256 UTF-8 bytes and contain no control characters")
	}
	return query, nil
}

func repositorySearchPage(values []string) (int, error) {
	if len(values) > 1 {
		return 0, errors.New("provide one page number")
	}
	if len(values) == 0 || values[0] == "" {
		return 1, nil
	}
	page, err := strconv.Atoi(values[0])
	if err != nil || page < 1 || page > repositorySearchMaxPage {
		return 0, errors.New("page must be between 1 and 10")
	}
	return page, nil
}

func fetchGitHubRepositories(ctx context.Context, client *http.Client, query string, page int) (repositorySearchResponse, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := newGitHubSearchRequest(ctx, query, page)
	if err != nil {
		return repositorySearchResponse{}, "", err
	}
	response, err := doGitHubSearch(client, request)
	if err != nil {
		return repositorySearchResponse{}, "", err
	}
	defer response.Body.Close()
	if retryAfter, limited := githubRateLimit(response); limited {
		return repositorySearchResponse{}, retryAfter, errors.New("GitHub rate limit reached")
	}
	if !validGitHubSearchResponse(response) {
		return repositorySearchResponse{}, "", errors.New("unexpected GitHub response")
	}
	pageData, err := decodeGitHubSearchPage(response.Body)
	if err != nil {
		return repositorySearchResponse{}, "", err
	}
	return projectGitHubRepositories(pageData, query, page), "", nil
}

func newGitHubSearchRequest(ctx context.Context, query string, page int) (*http.Request, error) {
	params := url.Values{"q": {query}, "per_page": {strconv.Itoa(repositorySearchLimit)}, "page": {strconv.Itoa(page)}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, githubRepositorySearchURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "Vrooli-API-Library")
	return request, nil
}

func doGitHubSearch(client *http.Client, request *http.Request) (*http.Response, error) {
	safeClient := *client
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return safeClient.Do(request)
}

func githubRateLimit(response *http.Response) (string, bool) {
	if response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusForbidden && response.Header.Get("X-RateLimit-Remaining") == "0" {
		retry := strings.TrimSpace(response.Header.Get("Retry-After"))
		if retry == "" {
			retry = "60"
		}
		return retry, true
	}
	return "", false
}

func validGitHubSearchResponse(response *http.Response) bool {
	if response.StatusCode != http.StatusOK || response.Request == nil || !strings.EqualFold(response.Request.URL.Hostname(), "api.github.com") {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	return err == nil && strings.EqualFold(mediaType, "application/json")
}

func decodeGitHubSearchPage(reader io.Reader) (githubSearchPage, error) {
	body, err := io.ReadAll(io.LimitReader(reader, repositorySearchMaxBytes+1))
	if err != nil || len(body) > repositorySearchMaxBytes {
		return githubSearchPage{}, errors.New("invalid GitHub response size")
	}
	page, err := parseGitHubSearchPage(body)
	if err != nil {
		return githubSearchPage{}, errors.New("invalid GitHub search response")
	}
	return page, nil
}

func parseGitHubSearchPage(body []byte) (githubSearchPage, error) {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err != nil {
		return githubSearchPage{}, errors.New("invalid GitHub search response")
	}
	for _, field := range []string{"total_count", "incomplete_results", "items"} {
		value, exists := envelope[field]
		if !exists || len(value) == 0 || field == "items" && !strings.HasPrefix(strings.TrimSpace(string(value)), "[") {
			return githubSearchPage{}, errors.New("invalid GitHub search response")
		}
	}
	var pageData githubSearchPage
	if err := json.Unmarshal(body, &pageData); err != nil || pageData.TotalCount < 0 || len(pageData.Items) > repositorySearchLimit {
		return githubSearchPage{}, errors.New("invalid GitHub search response")
	}
	return pageData, nil
}

func projectGitHubRepositories(page githubSearchPage, query string, pageNumber int) repositorySearchResponse {
	out := repositorySearchResponse{
		Results:    make([]repositorySearchResult, 0, len(page.Items)),
		TotalCount: page.TotalCount, Incomplete: page.IncompleteResults, SearchedFor: query,
	}
	for _, item := range page.Items {
		name, ok := validGitHubRepository(item.FullName, item.HTMLURL)
		if !ok {
			continue
		}
		result := repositorySearchResult{
			FullName: name, Description: cleanRepositoryText(item.Description, 512), URL: item.HTMLURL,
			Topics: cleanRepositoryTopics(item.Topics), Stars: nonnegative(item.Stars), Forks: nonnegative(item.Forks),
			Archived: item.Archived, Fork: item.Fork, UpdatedAt: validRepositoryTimestamp(item.UpdatedAt),
		}
		if item.License != nil {
			result.License = cleanRepositoryText(item.License.Name, 80)
			result.SPDXID = cleanRepositorySPDX(item.License.SPDXID)
		}
		out.Results = append(out.Results, result)
	}
	if pageNumber < repositorySearchMaxPage && pageNumber*repositorySearchLimit < page.TotalCount && len(page.Items) == repositorySearchLimit {
		out.NextPage = pageNumber + 1
	}
	return out
}

func validGitHubRepository(fullName, rawURL string) (string, bool) {
	if !validRepositoryName(fullName) {
		return "", false
	}
	u, err := url.ParseRequestURI(rawURL)
	if !validRepositoryURL(u, err, fullName) {
		return "", false
	}
	return fullName, true
}

func validRepositoryName(fullName string) bool {
	if len(fullName) > 256 || strings.Count(fullName, "/") != 1 || containsControl(fullName) {
		return false
	}
	for _, part := range strings.Split(fullName, "/") {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "?#") {
			return false
		}
	}
	return true
}

func validRepositoryURL(value *url.URL, err error, fullName string) bool {
	return err == nil && strings.EqualFold(value.Scheme, "https") && strings.EqualFold(value.Hostname(), "github.com") && value.User == nil && value.RawQuery == "" && value.Fragment == "" && strings.TrimSuffix(value.Path, "/") == "/"+fullName
}

func cleanRepositoryText(value string, limit int) string {
	var clean strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Cs) {
			continue
		}
		clean.WriteRune(r)
	}
	value = strings.Join(strings.Fields(clean.String()), " ")
	runes := []rune(value)
	if len(runes) > limit {
		value = string(runes[:limit])
	}
	return value
}

func cleanRepositoryTopics(topics []string) []string {
	out := make([]string, 0, min(len(topics), 10))
	for _, topic := range topics {
		if len(out) == 10 {
			break
		}
		topic = strings.ToLower(strings.TrimSpace(topic))
		if topic == "" || len(topic) > 50 || strings.ContainsAny(topic, " /\\?#") || containsControl(topic) {
			continue
		}
		out = append(out, topic)
	}
	return out
}

func cleanRepositorySPDX(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "NOASSERTION") || len(value) > 64 || containsControl(value) {
		return ""
	}
	for _, r := range value {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(".-+", r)) {
			return ""
		}
	}
	return value
}

func validRepositoryTimestamp(value string) string {
	if value == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return ""
	}
	return parsed.UTC().Format(time.RFC3339)
}

func containsControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Cs) {
			return true
		}
	}
	return false
}

func nonnegative(value int) int {
	if value < 0 {
		return 0
	}
	return value
}
