package demand

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const githubIssueSearchURL = "https://api.github.com/search/issues"

// GitHubIssues reads public n8n repository issue metadata without credentials.
// It stores issue links/titles and discussion counts, never author identities or
// body text. Result count is not interpreted as market volume.
type GitHubIssues struct {
	client      *http.Client
	mu          sync.Mutex
	lastRequest time.Time
}

func NewGitHubIssues(client *http.Client) *GitHubIssues {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &GitHubIssues{client: client}
}

func (g *GitHubIssues) Search(ctx context.Context, in Request, limit int) (SearchSnapshot, error) {
	if g == nil || g.client == nil {
		return SearchSnapshot{}, fmt.Errorf("GitHub issues client is not configured")
	}
	if strings.ToUpper(strings.TrimSpace(in.Line)) != "O14" || !strings.Contains(strings.ToLower(in.Target), "n8n") {
		return SearchSnapshot{}, nil
	}
	if limit < 1 || limit > 10 {
		limit = 10
	}
	g.mu.Lock()
	if !g.lastRequest.IsZero() && time.Since(g.lastRequest) < 6*time.Second {
		g.mu.Unlock()
		return SearchSnapshot{}, fmt.Errorf("local GitHub search pacing is six seconds per request; no request sent")
	}
	g.lastRequest = time.Now()
	g.mu.Unlock()
	values := url.Values{}
	values.Set("q", "repo:n8n-io/n8n is:issue "+strings.TrimSpace(in.Query))
	values.Set("per_page", strconv.Itoa(limit))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, githubIssueSearchURL+"?"+values.Encode(), nil)
	if err != nil {
		return SearchSnapshot{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "Vrooli-SEO-Optimizer-public-community-evidence")
	response, err := g.client.Do(request)
	if err != nil {
		return SearchSnapshot{}, fmt.Errorf("query public GitHub issues: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return SearchSnapshot{}, fmt.Errorf("GitHub issue search returned HTTP %d; no retry attempted", response.StatusCode)
	}
	var decoded struct {
		Items []struct {
			HTMLURL     string    `json:"html_url"`
			Title       string    `json:"title"`
			Comments    int       `json:"comments"`
			CreatedAt   time.Time `json:"created_at"`
			UpdatedAt   time.Time `json:"updated_at"`
			PullRequest *struct{} `json:"pull_request"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&decoded); err != nil {
		return SearchSnapshot{}, fmt.Errorf("decode public GitHub issue response: %w", err)
	}
	snapshot := SearchSnapshot{}
	for _, issue := range decoded.Items {
		if issue.PullRequest != nil || issue.Comments < 0 || strings.TrimSpace(issue.Title) == "" {
			continue
		}
		parsed, err := url.Parse(strings.TrimSpace(issue.HTMLURL))
		if err != nil || parsed.Scheme != "https" || parsed.Host != "github.com" || !strings.HasPrefix(parsed.Path, "/n8n-io/n8n/issues/") {
			continue
		}
		var createdAt, updatedAt *time.Time
		if !issue.CreatedAt.IsZero() {
			created := issue.CreatedAt
			createdAt = &created
		}
		if !issue.UpdatedAt.IsZero() {
			updated := issue.UpdatedAt
			updatedAt = &updated
		}
		snapshot.Results = append(snapshot.Results, Evidence{
			URL:             parsed.String(),
			Title:           issue.Title,
			Engine:          "github-issues",
			Category:        "community",
			Position:        len(snapshot.Results) + 1,
			DiscussionCount: issue.Comments,
			SourceCreatedAt: createdAt,
			SourceUpdatedAt: updatedAt,
		})
	}
	return snapshot, nil
}
