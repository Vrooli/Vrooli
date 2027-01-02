package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"sort"

	"github.com/vrooli/api-core/devrouting"
)

//go:embed testdata/signal-corpus/groups.json
var signalSamples []byte

type signalCorpus struct {
	Groups []signalCorpusGroup `json:"groups"`
}

type signalCorpusGroup struct {
	ID        string   `json:"id"`
	Scenario  string   `json:"scenario"`
	Label     string   `json:"label"`
	Rationale string   `json:"rationale"`
	Excerpt   string   `json:"excerpt"`
	Lines     int      `json:"lines"`
	Role      string   `json:"role"`
	Locations []string `json:"locations"`
}

// signalInventory exposes only the public, immutable detector corpus through
// the same read projections as scanned projects. The excerpt locations and
// line counts are measurements. Classifier labels are not issue verdicts.
// No repository lookups, scan commands, campaign jobs or live database calls.
func signalInventory(devrouting.Workspace) http.Handler {
	var corpus signalCorpus
	if err := json.Unmarshal(signalSamples, &corpus); err != nil {
		return nil
	}
	files := make(map[string][]inventoryFile)
	for _, g := range corpus.Groups {
		for _, path := range g.Locations {
			files[g.Scenario] = append(files[g.Scenario], inventoryFile{Path: path, Lines: g.Lines})
		}
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/agent/scenarios", func(w http.ResponseWriter, r *http.Request) {
		writeScenarioList(w, names, nil)
	})
	mux.HandleFunc("GET /api/v1/agent/scenarios/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		items, ok := files[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeScenarioDetail(w, name, 0, 0, 0, items)
	})
	return mux
}
