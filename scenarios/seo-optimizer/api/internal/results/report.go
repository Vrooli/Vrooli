// Package results normalizes daily measurements. A file replaces whole dates,
// never individual rows of an earlier breakdown or a different property's totals.
package results

import (
	"crypto/sha256"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Row struct {
	Page        string `json:"page,omitempty"`
	Query       string `json:"query,omitempty"`
	Clicks      int    `json:"clicks"`
	Impressions int    `json:"impressions"`
	Visits      *int   `json:"visits,omitempty"`
	Goals       *int   `json:"goals,omitempty"`
}

type Day struct {
	Date      string    `json:"date"`
	Source    string    `json:"source"`
	Collected time.Time `json:"collectedAt"`
	Digest    string    `json:"sha256"`
	Rows      []Row     `json:"rows"`
}

type Report struct {
	URL  string `json:"url"`
	Days []Day  `json:"days"`
}

func (report Report) Merge(in Report) (Report, error) {
	if report.URL != "" && report.URL != in.URL {
		return Report{}, errors.New("project address changed, archive the previous report first")
	}
	days := map[string]Day{}
	for _, batch := range [][]Day{report.Days, in.Days} {
		for _, d := range batch {
			days[d.Date] = d
		}
	}
	out := Report{URL: in.URL}
	for _, d := range days {
		out.Days = append(out.Days, d)
	}
	sort.Slice(out.Days, func(i, j int) bool { return out.Days[i].Date < out.Days[j].Date })
	return out, nil
}

func CSV(base, raw string, now time.Time) (Report, error) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return Report{}, errors.New("choose a UTF-8 CSV file")
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(raw, "\ufeff")))
	header, err := reader.Read()
	if err != nil || len(header) > 64 {
		return Report{}, errors.New("include a header and daily rows with matching column counts")
	}
	headers := map[string]int{}
	for i, h := range header {
		k := strings.ToLower(strings.TrimSpace(h))
		if _, ok := headers[k]; ok {
			return Report{}, errors.New("duplicate CSV column")
		}
		headers[k] = i
	}
	for _, k := range []string{"date", "clicks", "impressions"} {
		if _, ok := headers[k]; !ok {
			return Report{}, fmt.Errorf("missing %s column", k)
		}
	}
	var items []datedRow
	for i := 0; ; i++ {
		r, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Report{}, fmt.Errorf("row %d must match the CSV header", i+2)
		}
		if i >= 10000 {
			return Report{}, errors.New("limit the report to 10,000 rows")
		}
		get := func(k string) string {
			if n, ok := headers[k]; ok {
				return strings.TrimSpace(r[n])
			}
			return ""
		}
		row := datedRow{Date: get("date"), Row: Row{Page: get("page"), Query: get("query")}}
		for _, k := range []string{"clicks", "impressions", "visits", "goals"} {
			value := get(k)
			if value == "" && (k == "visits" || k == "goals") {
				continue
			}
			n, err := strconv.ParseUint(value, 10, 32)
			if err != nil {
				return Report{}, fmt.Errorf("row %d needs a whole number for %s", i+2, k)
			}
			v := int(n)
			switch k {
			case "clicks":
				row.Clicks = v
			case "impressions":
				row.Impressions = v
			case "visits":
				row.Visits = &v
			case "goals":
				row.Goals = &v
			}
		}
		items = append(items, row)
	}
	if len(items) == 0 {
		return Report{}, errors.New("add at least one daily reading below the CSV header")
	}
	return normalize(base, "CSV", []byte(raw), items, now)
}

type datedRow struct {
	Date string
	Row
}

func normalize(base, source string, raw []byte, items []datedRow, now time.Time) (Report, error) {
	if len(items) == 0 {
		return Report{}, errors.New("no final readings were returned for this site")
	}
	if len(items) > 10000 {
		return Report{}, errors.New("limit the report to 10,000 rows")
	}
	site, err := url.Parse(base)
	if err != nil || site.Host == "" {
		return Report{}, errors.New("choose a project with a website first")
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	seen := map[[3]string]int{}
	days := map[string]*Day{}
	for i, item := range items {
		d, err := time.Parse(time.DateOnly, item.Date)
		if err != nil || d.After(now) {
			return Report{}, fmt.Errorf("row %d needs a date like 2026-01-21, today or earlier", i+2)
		}
		if item.Clicks < 0 || item.Impressions < item.Clicks || item.Impressions > 4294967295 {
			return Report{}, fmt.Errorf("row %d has inconsistent click and impression counts", i+2)
		}
		if item.Page != "" {
			page, err := url.Parse(item.Page)
			if err != nil || (!page.IsAbs() && !strings.HasPrefix(item.Page, "/")) {
				return Report{}, fmt.Errorf("row %d needs an absolute page URL or path starting with /", i+2)
			}
			target := site.ResolveReference(page)
			if !strings.EqualFold(target.Host, site.Host) || target.Scheme != site.Scheme || target.User != nil {
				return Report{}, fmt.Errorf("row %d is outside this website", i+2)
			}
			prefix := strings.TrimSuffix(site.EscapedPath(), "/")
			if source != "CSV" && target.EscapedPath() != prefix && !strings.HasPrefix(target.EscapedPath(), prefix+"/") {
				return Report{}, errors.New("Search Console returned a page outside this project")
			}
			target.RawQuery = ""
			target.ForceQuery = false
			target.Fragment = ""
			item.Page = target.EscapedPath()
			if item.Page == "" {
				item.Page = "/"
			}
		}
		if (items[0].Page == "") != (item.Page == "") || (items[0].Query == "") != (item.Query == "") {
			return Report{}, errors.New("keep daily totals separate from page or query breakdowns")
		}
		key := [3]string{item.Date, item.Page, item.Query}
		if index, exists := seen[key]; exists {
			if source != "CSV" {
				// Google may return separate page rows for URL parameter variants.
				// Collapse them after removing parameters, retaining the response digest.
				row := &days[item.Date].Rows[index]
				row.Clicks += item.Clicks
				row.Impressions += item.Impressions
				continue
			}
			return Report{}, fmt.Errorf("duplicate date, page and query on row %d. Combine URL parameters before importing", i+2)
		}

		if days[item.Date] == nil {
			days[item.Date] = &Day{Date: item.Date, Source: source, Collected: now.UTC(), Digest: digest}
		}
		seen[key] = len(days[item.Date].Rows)
		days[item.Date].Rows = append(days[item.Date].Rows, item.Row)
	}
	report := Report{URL: base}
	for _, d := range days {
		report.Days = append(report.Days, *d)
	}
	return Report{}.Merge(report)
}
