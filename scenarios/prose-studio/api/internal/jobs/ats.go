package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"prose-studio/internal/httpc"
)

var employerBoard = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_ .-]{0,79}$`)

type atsBoard struct {
	Provider string `json:"provider"`
	Board    string `json:"board"`
	Company  string `json:"company"`
}

type atsProvider struct {
	board    atsBoard
	endpoint string
	doer     httpc.Doer
}

func ATSProviders(raw string, doer httpc.Doer) ([]DiscoveryProvider, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var boards []atsBoard
	if err := json.Unmarshal([]byte(raw), &boards); err != nil {
		return nil, fmt.Errorf("PROSE_STUDIO_ATS_BOARDS must be a JSON array of employer boards")
	}
	if len(boards) > 12 {
		return nil, fmt.Errorf("PROSE_STUDIO_ATS_BOARDS accepts up to 12 employer boards")
	}
	var providers []DiscoveryProvider
	seen := map[[2]string]bool{}
	for _, board := range boards {
		board.Company = strings.TrimSpace(board.Company)
		key := [2]string{board.Provider, strings.ToLower(board.Board)}
		if !employerBoard.MatchString(board.Board) || board.Company == "" || seen[key] {
			return nil, fmt.Errorf("each configured ATS board needs a unique, valid token and company name")
		}
		seen[key] = true
		endpoint, err := board.endpoint()
		if err != nil {
			return nil, err
		}
		providers = append(providers, &atsProvider{board: board, endpoint: endpoint, doer: doer})
	}
	return providers, nil
}

func (p *atsProvider) Name() string { return p.board.Company + " (" + p.board.Provider + ")" }

func (p *atsProvider) Search(ctx context.Context, query string) ([]Opening, error) {
	var items []Opening
	var err error
	switch p.board.Provider {
	case "ashby":
		items, err = p.ashby(ctx)
	case "greenhouse":
		items, err = p.greenhouse(ctx)
	case "lever":
		items, err = p.lever(ctx)
	}
	if err != nil {
		return nil, err
	}
	terms := strings.Fields(strings.ToLower(query))
	matches := make([]Opening, 0)
	for _, item := range items {
		if item.Title != "" && item.SourceID != "" && publicHTTPS(item.URL) && matchesTerms(item, terms) {
			matches = append(matches, item)
		}
	}
	return matches, nil
}

func (p *atsProvider) opening(id, title, location, href, description string) Opening {
	return Opening{ID: p.board.Provider + ":" + p.board.Board + ":" + id, SourceID: id, Source: p.Name(),
		Company: p.board.Company, Title: strings.TrimSpace(title), Location: strings.TrimSpace(location),
		URL: href, Description: strings.TrimSpace(description), Status: "found"}
}

func publicHTTPS(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func matchesTerms(item Opening, terms []string) bool {
	searchable := strings.ToLower(strings.Join([]string{item.Title, item.Company, item.Location, item.Description}, " "))
	for _, term := range terms {
		if !strings.Contains(searchable, term) {
			return false
		}
	}
	return true
}

func (board atsBoard) endpoint() (string, error) {
	token := url.PathEscape(board.Board)
	var endpoint string
	switch board.Provider {
	case "ashby":
		endpoint = "https://api.ashbyhq.com/posting-api/job-board/" + token
	case "greenhouse":
		endpoint = "https://boards-api.greenhouse.io/v1/boards/" + token + "/jobs"
	case "lever":
		endpoint = "https://api.lever.co/v0/postings/" + token + "?mode=json"
	default:
		return "", fmt.Errorf("unsupported ATS provider %q", board.Provider)
	}
	return endpoint, nil
}

func (p *atsProvider) ashby(ctx context.Context) ([]Opening, error) {
	var items []Opening

	var feed struct {
		Jobs []struct {
			Title            string `json:"title"`
			Location         string `json:"location"`
			JobURL           string `json:"jobUrl"`
			ApplyURL         string `json:"applyUrl"`
			DescriptionPlain string `json:"descriptionPlain"`
			IsListed         bool   `json:"isListed"`
		} `json:"jobs"`
	}
	if err := readJobFeed(ctx, p.doer, p.Name(), p.endpoint, &feed); err != nil {
		return nil, err
	}
	for _, job := range feed.Jobs {
		if job.IsListed && publicHTTPS(job.ApplyURL) {
			items = append(items, p.opening(path.Base(job.JobURL), job.Title, job.Location, job.JobURL, job.DescriptionPlain))
		}
	}
	return items, nil
}

func (p *atsProvider) greenhouse(ctx context.Context) ([]Opening, error) {
	var items []Opening

	var feed struct {
		Jobs []struct {
			ID       int64  `json:"id"`
			Title    string `json:"title"`
			Location struct {
				Name string `json:"name"`
			} `json:"location"`
			URL string `json:"absolute_url"`
		} `json:"jobs"`
	}
	if err := readJobFeed(ctx, p.doer, p.Name(), p.endpoint, &feed); err != nil {
		return nil, err
	}
	for _, job := range feed.Jobs {
		items = append(items, p.opening(strconv.FormatInt(job.ID, 10), job.Title, job.Location.Name, job.URL, ""))
	}
	return items, nil
}

func (p *atsProvider) lever(ctx context.Context) ([]Opening, error) {
	var items []Opening

	var feed []struct {
		ID         string `json:"id"`
		Title      string `json:"text"`
		Categories struct {
			Location string `json:"location"`
		} `json:"categories"`
		JobURL   string `json:"hostedUrl"`
		ApplyURL string `json:"applyUrl"`
		Details  string `json:"descriptionPlain"`
	}
	if err := readJobFeed(ctx, p.doer, p.Name(), p.endpoint, &feed); err != nil {
		return nil, err
	}
	for _, job := range feed {
		if publicHTTPS(job.ApplyURL) {
			items = append(items, p.opening(job.ID, job.Title, job.Categories.Location, job.JobURL, job.Details))
		}
	}
	return items, nil
}
