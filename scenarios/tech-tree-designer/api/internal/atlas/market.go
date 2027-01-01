package atlas

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
)

func validateMarket(kind string, m map[string]any) (*string, error) {
	integer := func(key string, min, max float64) bool {
		v, ok := m[key].(float64)
		return ok && v >= min && v <= max && math.Trunc(v) == v
	}
	switch kind {
	case "market":
		name, _ := m["name"].(string)
		if strings.TrimSpace(name) == "" || !integer("tam", 0, 1e12) {
			return nil, invalid("supply a market name and whole budget from 0 to 10¹²")
		}
		if paid, present := m["paid"]; !present || (paid != nil && !integer("paid", 0, m["tam"].(float64))) {
			return nil, invalid("paid must be null or a whole amount within the budget")
		}
		for _, key := range []string{"period", "note"} {
			if v, exists := m[key]; exists {
				if _, ok := v.(string); !ok {
					return nil, invalid("%s must be text", key)
				}
			}
		}
		return nil, nil
	case "release":
		_, hasNote := m["note"].(string)
		if !validStrings(m["deps"]) || !validStrings(m["providers"]) || !integer("weeks", 1, 52) || !integer("cost", 0, 1e8) || !hasNote {
			return nil, invalid("release requires deps, providers, 1–52 weeks, whole cost up to 100 million and note")
		}
		if v, exists := m["costUnknown"]; exists {
			unknown, ok := v.(bool)
			if !ok || (unknown && m["cost"].(float64) != 0) {
				return nil, invalid("costUnknown must be a boolean and a pending estimate must carry zero cost")
			}
		}
		for _, key := range []string{"reach", "win", "margin", "pressure"} {
			if !integer(key, 0, 100) {
				return nil, invalid("%s must be a whole percentage from 0 to 100", key)
			}
		}
	}
	pool, ok := m["pool"].(string)
	if !ok {
		return nil, invalid("pool must be a market ID or empty for unpriced")
	}
	if pool == "" {
		return nil, nil
	}
	return &pool, nil
}

// The bounded shortlist is a graph distinct from the full map. A release
// selection must contain its entire prerequisite closure before planning.
func validatePrerequisites(ctx context.Context, tx *sql.Tx, world string) error {
	rows, err := tx.QueryContext(ctx, `SELECT d.id,b.json FROM atlas_document d JOIN atlas_body b ON d.digest=b.digest
      WHERE d.world_id=? AND d.kind='release' AND d.until_revision IS NULL LIMIT 13`, world)
	if err != nil {
		return err
	}
	defer rows.Close()
	graph := map[string][]string{}
	for rows.Next() {
		var id string
		var data []byte
		if err = rows.Scan(&id, &data); err != nil {
			return err
		}
		var release struct {
			Deps []string `json:"deps"`
		}
		if err = json.Unmarshal(data, &release); err != nil {
			return invalid("invalid release dependencies")
		}
		graph[id] = release.Deps
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(graph) > 12 {
		return invalid("a release shortlist has a maximum of 12 entries")
	}
	seen := map[string]bool{}
	var check func(string) error
	check = func(id string) error {
		if done, ok := seen[id]; ok {
			if !done {
				return invalid("cyclic release prerequisite at %q", id)
			}
			return nil
		}
		deps, ok := graph[id]
		if !ok {
			return invalid("missing release prerequisite %q", id)
		}
		seen[id] = false
		for _, dep := range deps {
			if err := check(dep); err != nil {
				return err
			}
		}
		seen[id] = true
		return nil
	}
	for id := range graph {
		if err := check(id); err != nil {
			return err
		}
	}
	return nil
}
