package mcpcatalog

import "time"

// PublicHealth is the browser-safe view of a Hub protocol check. Only the
// embedded catalog supplies server IDs, endpoints and expected tool names.
type PublicHealth struct {
	ID        string   `json:"id"`
	Endpoint  string   `json:"endpoint"`
	Tools     []string `json:"tools"`
	State     string   `json:"state"`
	CheckedAt string   `json:"checked_at,omitempty"`
}

// PublicHealthSnapshot declares completeness so consumers can reject a
// truncated response instead of presenting an incomplete set as the catalog.
type PublicHealthSnapshot struct {
	SchemaVersion int            `json:"schema_version"`
	Total         int            `json:"total"`
	Rows          []PublicHealth `json:"rows"`
}

// PublicHealthRows excludes local overrides, private servers and raw observations.
func (c Catalog) PublicHealthRows(path string, now time.Time) []PublicHealth {
	rows := []PublicHealth{}
	for _, server := range c.Servers {
		s, ok := c.PublicToolServer(server.ID)
		if !ok {
			continue
		}
		p, err := LoadProbeStatus(path, s, now)
		row := PublicHealth{ID: s.ID, Endpoint: s.URL, Tools: s.ExpectedTools, State: p.State}
		if !p.ObservedAt.IsZero() {
			row.CheckedAt = p.ObservedAt.UTC().Format(time.RFC3339)
		}
		switch {
		case err != nil:
			row.State = p.State
		case p.State == "protocol_ok" && p.ToolSurface != "matches_expected":
			row.State = "changed"
		}
		rows = append(rows, row)
	}
	return rows
}

func (c Catalog) PublicHealthSnapshot(path string, now time.Time) PublicHealthSnapshot {
	rows := c.PublicHealthRows(path, now)
	return PublicHealthSnapshot{SchemaVersion: 1, Total: len(rows), Rows: rows}
}
