package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	repo "github.com/vrooli/repo-contract-go"
)

type scenarioOption struct {
	Name    string `json:"name"`
	Display string `json:"displayName"`
}

// The manifest identifies the source scenario. Never infer a public customer
// destination from an internal UI port or the operator's tunnel.
func scenarioCatalog(w http.ResponseWriter, r *http.Request) {
	if _, ok := workspaceActor(w, r); !ok {
		return
	}
	root, err := repo.ResolveRepoRoot()
	if err != nil {
		http.Error(w, "Scenario catalog unavailable", 503)
		return
	}
	dir := filepath.Dir(repo.ScenarioRoot(root, "seo-optimizer"))
	entries, err := os.ReadDir(dir)
	if err != nil {
		http.Error(w, "Scenario catalog unavailable", 503)
		return
	}
	options := []scenarioOption{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path, err := repo.ScenarioServiceManifestPath(root, entry.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(path)
		var item struct {
			Service scenarioOption `json:"service"`
		}
		if err != nil || json.Unmarshal(raw, &item) != nil || item.Service.Name != entry.Name() {
			continue
		}
		if item.Service.Display == "" {
			item.Service.Display = entry.Name()
		}
		options = append(options, item.Service)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(options)
}
