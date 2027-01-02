package results

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A grant names one local project and one verified URL prefix or domain.
// User input cannot supply credentials or select a Google property.
type Grant struct{ ProjectID, Property, Token string }

func (g Grant) Allows(id, base string) bool {
	return id != "" && id == g.ProjectID && g.Token != "" && slices.Contains(Properties(base), g.Property)
}

type searchQuery struct {
	start, end string
	filter     map[string]string
}

func newQuery(base string, now time.Time) (searchQuery, error) {
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return searchQuery{}, errors.New("Pacific time data unavailable")
	}
	end := now.In(zone).AddDate(0, 0, -3)
	site, _ := url.Parse(base)
	prefix := strings.TrimSuffix(site.EscapedPath(), "/")
	filter := map[string]string{"dimension": "page", "operator": "includingRegex", "expression": "^" + regexp.QuoteMeta(site.Scheme+"://"+site.Host+prefix) + "(/|[?]|$)"}
	return searchQuery{end.AddDate(0, 0, -55).Format(time.DateOnly), end.Format(time.DateOnly), filter}, nil
}

func (g Grant) Collect(ctx context.Context, client *http.Client, id, base string, now time.Time) (Report, error) {
	if !g.Allows(id, base) {
		return Report{}, errors.New("Search Console needs a read-only grant for this project and exact property. You can still import a CSV")
	}
	query, err := newQuery(base, now)
	if err != nil {
		return Report{}, err
	}
	body, _ := json.Marshal(map[string]any{
		"startDate": query.start, "endDate": query.end,
		"dimensions": []string{"date", "page"}, "type": "web", "dataState": "final", "rowLimit": 10001,
		"dimensionFilterGroups": []any{map[string]any{"filters": []any{query.filter}}},
	})
	endpoint := "https://www.googleapis.com/webmasters/v3/sites/" + url.PathEscape(g.Property) + "/searchAnalytics/query"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Report{}, errors.New("invalid Search Console property")
	}
	req.Header.Set("Authorization", "Bearer "+g.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return Report{}, errors.New("Search Console could not be reached. Try again")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Report{}, errors.New("Search Console refused this request. Check the property, grant, token expiry and quota")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var response struct {
		Rows []struct {
			Keys                []string
			Clicks, Impressions *float64
		}
	}
	invalid := errors.New("incomplete Search Console response, previous measurements kept")
	if err != nil || json.Unmarshal(raw, &response) != nil {
		return Report{}, invalid
	}
	var rows []datedRow
	for _, r := range response.Rows {
		if len(r.Keys) != 2 || r.Keys[0] < query.start || r.Keys[0] > query.end || strings.TrimSpace(r.Keys[1]) == "" || r.Clicks == nil || r.Impressions == nil || math.Trunc(*r.Clicks) != *r.Clicks || math.Trunc(*r.Impressions) != *r.Impressions {
			return Report{}, invalid
		}
		rows = append(rows, datedRow{Date: r.Keys[0], Row: Row{Page: r.Keys[1], Clicks: int(*r.Clicks), Impressions: int(*r.Impressions)}})
	}
	return normalize(base, "Search Console · "+g.Property, raw, rows, now)
}
