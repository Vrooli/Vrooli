package discovery

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/mcpcatalog"
	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
)

func Search(query string) (response, error) {
	return Preview(query, 0)
}

const (
	integrationPageDefault = 100
	integrationPageMax     = 200
	integrationOffsetMax   = 10000
)

// Page returns a stable relevance-ranked page while Total describes every
// matching result. The API handler uses this bounded transport view; Search
// remains available to trusted in-process callers that need the full catalog.
func Page(query string, offset, limit int) (response, error) {
	if offset < 0 || offset > integrationOffsetMax || limit < 1 || limit > integrationPageMax {
		return response{}, fmt.Errorf("invalid integration page")
	}
	out, err := Preview(query, offset+limit)
	if err != nil {
		return response{}, err
	}
	if offset >= len(out.Results) {
		out.Results = []entry{}
		return out, nil
	}
	out.Results = out.Results[offset:]
	if len(out.Results) > limit {
		out.Results = out.Results[:limit]
	}
	return out, nil
}

// Preview counts every match but only allocates space for the requested
// rows. A non-positive limit selects the complete directory.
func Preview(query string, limit int) (response, error) {
	out, err := directory()
	if err != nil {
		return response{}, err
	}
	all := out.Results
	out.Results = []entry{}
	out.KindTotals = map[string]int{}
	keywords, filters, toolsOnly, valid := parseQuery(query)
	if !valid {
		return out, nil
	}
	for _, e := range all {
		matched, item := matchesPreviewEntry(e, keywords, filters, toolsOnly)
		if !matched {
			continue
		}
		out.Total++
		out.KindTotals[item.Kind]++
		out.Results = append(out.Results, item)
	}
	sort.SliceStable(out.Results, func(i, j int) bool {
		return out.Results[i].Score > out.Results[j].Score
	})
	if limit > 0 && len(out.Results) > limit {
		out.Results = out.Results[:limit]
	}
	return out, nil
}

func parseQuery(query string) (keywords []string, filters map[string]string, toolsOnly, valid bool) {
	terms := strings.Fields(strings.ToLower(query))
	filters = map[string]string{}
	keywords = terms[:0]
	for _, term := range terms {
		if !addQueryTerm(term, filters, &keywords, &toolsOnly) {
			return nil, nil, false, false
		}
	}
	return keywords, filters, toolsOnly, true
}

func addQueryTerm(term string, filters map[string]string, keywords *[]string, toolsOnly *bool) bool {
	key, value, found := strings.Cut(term, ":")
	if found && key == "tool" {
		if value == "" {
			return false
		}
		*toolsOnly = true
		if value != "*" {
			*keywords = append(*keywords, value)
		}
		return true
	}
	if !found || facets[key] == nil {
		*keywords = append(*keywords, term)
		return true
	}
	return addFacetFilter(key, value, filters)
}

func addFacetFilter(key, value string, filters map[string]string) bool {
	if key == "trust" {
		value = strings.ReplaceAll(value, "-", "_")
	}
	if existing, ok := filters[key]; value == "" || ok && existing != value {
		return false
	}
	filters[key] = value
	return true
}

func matchesPreviewEntry(e entry, keywords []string, filters map[string]string, toolsOnly bool) (bool, entry) {
	if !matchesFilters(e, filters) {
		return false, e
	}
	if e.Kind == "mcp" && (toolsOnly || len(keywords) > 0) {
		e.ToolMatches = mcpcatalog.MatchTools(e.ID, e.guides, keywords)
	}
	if !matchesSearchTerms(e, keywords, toolsOnly) {
		return false, e
	}
	e.Score = previewScore(e, keywords, toolsOnly)
	return true, e
}

func matchesFilters(e entry, filters map[string]string) bool {
	for key, value := range filters {
		if !facets[key](e, value) {
			return false
		}
	}
	return true
}

func matchesSearchTerms(e entry, keywords []string, toolsOnly bool) bool {
	if toolsOnly && len(e.ToolMatches) == 0 {
		return false
	}
	if len(e.ToolMatches) > 0 {
		return true
	}
	for _, term := range keywords {
		if !strings.Contains(e.keywords, term) {
			return false
		}
	}
	return true
}

func Handler(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, err := pageParameter(query.Get("limit"), integrationPageDefault, 1, integrationPageMax)
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, "invalid integration page limit")
		return
	}
	offset, err := pageParameter(query.Get("offset"), 0, 0, integrationOffsetMax)
	if err != nil {
		httpjson.Error(w, http.StatusBadRequest, "invalid integration page offset")
		return
	}
	out, err := Page(query.Get("q"), offset, limit)
	if err != nil {
		httpjson.Error(w, http.StatusServiceUnavailable, "Integration catalog unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, out)
}

func pageParameter(raw string, fallback, minimum, maximum int) (int, error) {
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < minimum || value > maximum {
		return 0, fmt.Errorf("page parameter out of range")
	}
	return value, nil
}
