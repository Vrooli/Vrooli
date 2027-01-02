package main

import (
	"net/http"
	"time"

	"github.com/vrooli/api-core/devrouting"
)

// boardPreviewRoutes captures the authored room and sample definitions before
// custom catalogs load. No settings, trend store or upstream clients are bound.
func boardPreviewRoutes(reg *Registry) func(devrouting.Workspace) http.Handler {
	rooms := append([]Room(nil), reg.Rooms...)
	version := first(reg.SchemaVersion, reg.Version)
	samples := make(map[string][]MetricEntry, len(rooms))
	for _, room := range rooms {
		for _, entry := range reg.Dashboard(room.ID) {
			samples[room.ID] = append(samples[room.ID], MetricEntry{
				ID: entry.ID, Label: entry.Label, Kind: entry.Kind, Shape: entry.Shape,
				Unit: entry.Unit, Format: entry.Format, Sample: entry.Sample,
				Coverage: entry.Coverage, Trust: TrustUnavailable, Empirical: EmpiricalNone,
				Origin: "sample", OriginDisplay: "Authored sample",
			})
		}
	}
	return func(_ devrouting.Workspace) http.Handler {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/board", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, BoardShape{
				SchemaVersion: version, GeneratedAt: time.Now().UTC(), Rooms: rooms,
				Denominator: map[string]any{"outcomeCategories": len(rooms), "confidence": "partial", "rationale": "Isolated board preview"},
				Sources:     []map[string]any{},
			})
		})
		mux.HandleFunc("GET /api/v1/board-settings", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, defaultBoardSettings())
		})
		mux.HandleFunc("GET /api/v1/catalogs", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"rooms": rooms})
		})
		mux.HandleFunc("GET /api/v1/rooms/{id}", func(w http.ResponseWriter, r *http.Request) {
			for _, room := range rooms {
				if room.ID != r.PathValue("id") {
					continue
				}
				out := roomReadings(room, rooms, r.URL.Query().Get("samples") == "hide", func(id string) ([]MetricEntry, map[string]sourceMetadata) {
					return append([]MetricEntry{}, samples[id]...), map[string]sourceMetadata{}
				})
				writeJSON(w, http.StatusOK, out)
				return
			}
			http.NotFound(w, r)
		})
		return mux
	}
}
