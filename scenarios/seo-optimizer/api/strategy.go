package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"seo-optimizer-api/internal/strategy"
	"seo-optimizer-api/internal/workspace"
	"time"
)

func registerStrategyRoutes(db *sql.DB) {
	http.HandleFunc("POST /api/v1/projects/{id}/strategy/publisher", publisherReview(db))
	handler := func(w http.ResponseWriter, r *http.Request) {
		actor, ok := workspaceActor(w, r)
		if !ok {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		fail := func(code int, message string) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
		}
		var preview strategy.Preview
		if r.Method == "POST" {
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
			d.DisallowUnknownFields()
			if d.Decode(&preview) != nil || d.Decode(new(any)) != io.EOF {
				fail(400, "Expected one strategy preview with supported fields")
				return
			}
		}
		tx, p, err := workspace.Begin(r.Context(), db, actor, r.PathValue("id"))
		if err != nil {
			fail(404, "Project unavailable")
			return
		}
		defer tx.Rollback()
		records, err := workspace.ListRecords(r.Context(), tx, p)
		if err != nil {
			fail(500, "Unable to load project observations")
			return
		}
		decision, err := strategy.Evaluate(p, records, time.Now(), preview)
		if err != nil {
			fail(422, err.Error())
			return
		}
		_ = json.NewEncoder(w).Encode(decision)
	}
	for _, m := range []string{"GET", "POST"} {
		http.HandleFunc(m+" /api/v1/projects/{id}/strategy", handler)
	}
}
