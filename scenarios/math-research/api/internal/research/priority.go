package research

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	palomarData                  = "https://data.palomar-registry.org/"
	palomarSearch                = palomarData + "api/v1/results"
	maxAdditionalPriorityQueries = 4
	maxPriorityQueryBytes        = 256
	maxPriorityFileQueryBytes    = 1024
)

type CatalogPriorityCheck struct {
	Status     string
	Complete   bool
	CheckedAt  time.Time
	SearchURL  string
	Queries    []CatalogPriorityQuery
	Candidates []CatalogPriorityCandidate
}

type CatalogPriorityChecks struct {
	Palomar CatalogPriorityCheck
	GitHub  CatalogPriorityCheck
}

type CatalogPriorityQuery struct {
	Text     string
	Revision int64
	Complete bool
	Issue    string
	Kind     string
}

type CatalogPriorityCandidate struct {
	ID                string
	RecordURL         string
	Title             string
	Abstract          string
	RegistryStatus    string
	PublishedAt       string
	TheoremNames      []string
	MatchedQueries    []string
	Kind              string
	Version           string
	PublicationStatus string
}

type palomarSearchPage struct {
	SchemaVersion int                  `json:"schema_version"`
	Revision      int64                `json:"revision"`
	Next          string               `json:"next"`
	Message       string               `json:"message"`
	Entries       []palomarSearchEntry `json:"entries"`
}

type palomarSearchEntry struct {
	ID            string `json:"id"`
	Version       int    `json:"version"`
	Title         string `json:"title"`
	Abstract      string `json:"abstract"`
	Status        string `json:"status"`
	PublishedAt   string `json:"published_at"`
	Formalization struct {
		TheoremNames []string `json:"theorem_names"`
	} `json:"formalization"`
}

type additionalPriorityQueries struct {
	palomar     []string
	githubFiles []githubPriorityFile
	githubPulls []githubPriorityPull
}

func parsePriorityQueries(queries []string) (additionalPriorityQueries, error) {
	var additional additionalPriorityQueries
	if len(queries) > maxAdditionalPriorityQueries {
		return additional, fmt.Errorf("%w: provide at most %d additional priority queries", ErrInvalid, maxAdditionalPriorityQueries)
	}
	for _, query := range queries {
		if location, pullQuery := strings.CutPrefix(strings.TrimSpace(query), githubPullQueryPrefix); pullQuery {
			pull, ok := parseGitHubPriorityPull(location)
			if !ok || !validPriorityText(query, maxPriorityQueryBytes) {
				return additionalPriorityQueries{}, fmt.Errorf("%w: use %shttps://github.com/OWNER/REPO/pull/NUMBER", ErrInvalid, githubPullQueryPrefix)
			}
			additional.githubPulls = append(additional.githubPulls, pull)
			continue
		}
		if location, fileQuery := strings.CutPrefix(strings.TrimSpace(query), githubFileQueryPrefix); fileQuery {
			if !validPriorityText(query, maxPriorityFileQueryBytes) {
				return additionalPriorityQueries{}, fmt.Errorf("%w: GitHub file queries must be UTF-8 text of at most %d bytes without control characters", ErrInvalid, maxPriorityFileQueryBytes)
			}
			file, ok := parseGitHubPriorityFile(location)
			if !ok {
				return additionalPriorityQueries{}, fmt.Errorf("%w: use %shttps://github.com/OWNER/REPO/blob/COMMIT/PATH#BLOB_SHA with full 40-digit hexadecimal IDs", ErrInvalid, githubFileQueryPrefix)
			}
			additional.githubFiles = append(additional.githubFiles, file)
			continue
		}
		if !validPriorityQuery(query) {
			return additionalPriorityQueries{}, fmt.Errorf("%w: priority queries must be nonempty UTF-8 text of at most %d bytes without control characters", ErrInvalid, maxPriorityQueryBytes)
		}
		additional.palomar = append(additional.palomar, query)
	}
	return additional, nil
}

func validPriorityQuery(query string) bool {
	return validPriorityText(query, maxPriorityQueryBytes)
}

func validPriorityText(query string, maxBytes int) bool {
	return len(query) <= maxBytes && utf8.ValidString(query) &&
		strings.TrimSpace(query) != "" && strings.IndexFunc(query, unicode.IsControl) == -1
}

func priorityQueries(source CatalogSource, additional []string) []string {
	queries := []string{source.Title}
	if source.Catalog == catalogWOWII {
		queries = append(queries, source.ExternalID, "Graffiti.pc "+source.ExternalID,
			"Conjecture "+source.ExternalID, "conjecture"+source.ExternalID)
	} else {
		queries = append(queries, source.ExternalID)
		if dot := strings.LastIndexByte(source.ExternalID, '.'); dot >= 0 {
			queries = append(queries, source.ExternalID[dot+1:])
		}
	}
	queries = append(queries, additional...)
	seen := make(map[string]bool, len(queries))
	var unique []string
	for _, query := range queries {
		query = strings.TrimSpace(query)
		key := strings.ToLower(query)
		if validPriorityQuery(query) && !seen[key] {
			seen[key] = true
			unique = append(unique, query)
		}
	}
	return unique
}

func (r catalogReader) checkPriority(ctx context.Context, source CatalogSource, additional []string) CatalogPriorityCheck {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	queries := priorityQueries(source, additional)
	check := CatalogPriorityCheck{SearchURL: palomarSearch, Complete: len(queries) > 0}
	seen := make(map[string]int)
	usableQueries := 0
	for _, query := range queries {
		result, entries := r.searchPalomar(ctx, query)
		if result.Revision > 0 {
			usableQueries++
		}
		for _, entry := range entries {
			recordURL := fmt.Sprintf("%sentries/%s-v%d.json", palomarData, entry.ID, entry.Version)
			check.addCandidate(seen, query, CatalogPriorityCandidate{
				ID: entry.ID, RecordURL: recordURL, Title: entry.Title, Abstract: entry.Abstract,
				RegistryStatus: entry.Status, PublishedAt: entry.PublishedAt,
				TheoremNames: entry.Formalization.TheoremNames, Version: fmt.Sprintf("v%d", entry.Version),
			})
		}
		check.Complete = check.Complete && result.Complete
		check.Queries = append(check.Queries, result)
	}
	check.setStatus(usableQueries)
	return check
}

func (check *CatalogPriorityCheck) addCandidate(seen map[string]int, query string, candidate CatalogPriorityCandidate) {
	if index, ok := seen[candidate.RecordURL]; ok {
		matches := &check.Candidates[index].MatchedQueries
		if (*matches)[len(*matches)-1] != query {
			*matches = append(*matches, query)
		}
		return
	}
	seen[candidate.RecordURL] = len(check.Candidates)
	candidate.MatchedQueries = []string{query}
	check.Candidates = append(check.Candidates, candidate)
}

func (check *CatalogPriorityCheck) setStatus(usableQueries int) {
	switch {
	case len(check.Candidates) > 0:
		check.Status = "candidate_matches"
	case check.Complete:
		check.Status = "no_matches"
	case usableQueries > 0:
		check.Status = "incomplete"
	default:
		check.Status = "unavailable"
	}
}

func (r catalogReader) searchPalomar(ctx context.Context, query string) (CatalogPriorityQuery, []palomarSearchEntry) {
	result := CatalogPriorityQuery{Text: query}
	params := url.Values{"q": {query}, "trust": {"all"}}
	endpoint := palomarSearch + "?" + params.Encode()
	var page palomarSearchPage
	if err := r.getJSON(ctx, endpoint, &page); err != nil {
		result.Issue = err.Error()
		return result, nil
	}
	if page.SchemaVersion != 1 || page.Revision < 1 || page.Entries == nil {
		result.Issue = "Unexpected Palomar search response"
		return result, nil
	}
	result.Revision = page.Revision
	if page.Next != "" {
		result.Issue = "Palomar returned more pages for this query"
	}
	if page.Message != "" {
		result.Issue = "Palomar search message: " + page.Message
	}
	var entries []palomarSearchEntry
	for _, entry := range page.Entries {
		if !strings.HasPrefix(entry.ID, "PALOMAR-") || !recordID.MatchString(entry.ID) || entry.Version < 1 || strings.TrimSpace(entry.Title) == "" {
			result.Issue = "Palomar returned a malformed result"
			continue
		}
		entries = append(entries, entry)
	}
	result.Complete = result.Issue == ""
	return result, entries
}
