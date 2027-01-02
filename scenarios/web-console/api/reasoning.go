package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
)

// The role's preferred effort isn't a capability list. Only expose levels
// reported by the local Codex installation for this exact subscription model.
func codexEfforts() map[string][]string {
	dir := os.Getenv("CODEX_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		dir = filepath.Join(home, ".codex")
	}
	f, err := os.Open(filepath.Join(dir, "models_cache.json"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var data struct {
		Models []struct {
			Slug   string
			Levels []struct{ Effort string } `json:"supported_reasoning_levels"`
		}
	}
	if json.NewDecoder(io.LimitReader(f, 16<<20)).Decode(&data) != nil {
		return nil
	}
	result := map[string][]string{}
	for _, model := range data.Models {
		for _, level := range model.Levels {
			switch level.Effort {
			case "minimal", "low", "medium", "high", "xhigh", "max", "ultra", "persistent":
				if !slices.Contains(result[model.Slug], level.Effort) {
					result[model.Slug] = append(result[model.Slug], level.Effort)
				}
			}
		}
	}
	return result
}
