package provider

import (
	"context"
	"encoding/json"
	"fmt"
)

// Paging describes how one provider pages a list. At names the path of one
// page; Next reads the answer's own paging and returns the page after the one
// just read, or 0 when the list ends. Bound is the most pages read before
// giving up, so a provider that never says it is done cannot loop forever.
type Paging struct {
	At   func(page int) string
	Next func(raw map[string]json.RawMessage, page, rows, total int) (int, error)
	// Bound defaults to 1000.
	Bound int
}

// ReadPages reads every page or fails. A partial list must never pass for the
// whole, because a resource can be on any page after a lost create reply. An
// id that is empty or repeats means the list moved while it was read.
func ReadPages[T any](ctx context.Context, api API, pages Paging, field string, id func(T) string) ([]T, error) {
	if pages.At == nil {
		return nil, fmt.Errorf("%s list has no page path", api.Name)
	}
	bound := pages.Bound
	if bound <= 0 {
		bound = 1000
	}
	items := []T{}
	seen := map[string]bool{}
	for page := 1; page <= bound; page++ {
		var raw map[string]json.RawMessage
		if err := api.Get(ctx, pages.At(page), &raw); err != nil {
			return nil, err
		}
		var rows []T
		if err := json.Unmarshal(raw[field], &rows); err != nil || rows == nil {
			return nil, fmt.Errorf("%s list is missing %s on page %d", api.Name, field, page)
		}
		for _, row := range rows {
			if id != nil {
				key := id(row)
				if key == "" || key == "0" || seen[key] {
					return nil, fmt.Errorf("%s %s has a missing or repeated identity on page %d", api.Name, field, page)
				}
				seen[key] = true
			}
			items = append(items, row)
		}
		if pages.Next == nil {
			return items, nil
		}
		next, err := pages.Next(raw, page, len(rows), len(items))
		if err != nil {
			return nil, err
		}
		if next == 0 {
			return items, nil
		}
		if next != page+1 {
			return nil, fmt.Errorf("incomplete %s list", api.Name)
		}
	}
	return nil, fmt.Errorf("%s %s exceeded the page bound", api.Name, field)
}

// Meta is the paging block some providers put beside their rows. A field that
// is absent reads as zero, so a provider that omits it ends the list.
type Meta struct {
	Total  int `json:"total"`
	Page   int `json:"page"`
	Paging int `json:"pages"`
	Next   int `json:"next_page"`
	Last   int `json:"last_page"`
}

// MetaOf reads the meta block, tolerating a provider that omits it.
func MetaOf(raw map[string]json.RawMessage) (Meta, bool, error) {
	block, ok := raw["meta"]
	if !ok || len(block) == 0 {
		return Meta{}, false, nil
	}
	var m Meta
	if err := json.Unmarshal(block, &m); err != nil {
		return Meta{}, false, fmt.Errorf("decode paging block: %w", err)
	}
	return m, true, nil
}
