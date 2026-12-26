package modelrates

import (
	"net/http"
	"sort"
	"strings"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	"github.com/vrooli/scenarios/api-library/api/internal/feeds"
)

type Service struct{ feeds.Service }

func New(base feeds.Service) Service {
	base.URL = Source
	base.MaxBytes = maxBytes
	base.Project = func(raw []byte) (any, error) { return decode(raw) }
	return Service{base}
}

type row struct {
	ID       string `json:"id"`
	Current  *Rate  `json:"current"`
	Previous *Rate  `json:"previous,omitempty"`
	Change   string `json:"change,omitempty"`
}
type report struct {
	Source string `json:"source"`
	feeds.Status
	Models []row `json:"models"`
}

func compare(current, previous Rates, query string, changesOnly bool) []row {
	query = strings.ToLower(strings.TrimSpace(query))
	rows := []row{}
	for id, rate := range current {
		item, keep := currentRateRow(id, rate, previous, query, changesOnly)
		if keep {
			rows = append(rows, item)
		}
	}
	rows = append(rows, removedRateRows(current, previous, query)...)
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return rows
}

func currentRateRow(id string, rate Rate, previous Rates, query string, changesOnly bool) (row, bool) {
	if !strings.Contains(strings.ToLower(id), query) {
		return row{}, false
	}
	item := row{ID: id, Current: &rate}
	if old, ok := previous[id]; ok && old != rate {
		item.Change = "changed"
		item.Previous = &old
	} else if !ok && previous != nil {
		item.Change = "added"
	}
	return item, !changesOnly || item.Change != ""
}

func removedRateRows(current, previous Rates, query string) []row {
	var rows []row
	for id, old := range previous {
		if _, ok := current[id]; !ok && strings.Contains(strings.ToLower(id), query) {
			rows = append(rows, row{ID: id, Previous: &old, Change: "removed"})
		}
	}
	return rows
}

func (s Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if len(q["q"]) > 1 || len(q["changes"]) > 1 || (q.Has("changes") && q.Get("changes") != "true" && q.Get("changes") != "false") {
		http.Error(w, "Invalid model rate filters", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var current, previous Rates
	status, err := s.Read(r.Context(), &current, &previous)
	if err != nil {
		http.Error(w, "Saved model rates unavailable", http.StatusServiceUnavailable)
		return
	}
	out := report{Source: Source, Status: status}
	out.Models = compare(current, previous, q.Get("q"), q.Get("changes") == "true")
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, out)
}
