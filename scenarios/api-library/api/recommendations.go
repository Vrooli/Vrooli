package main

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

func validPrice(v float64) bool { return v >= 0 && !math.IsInf(v, 0) }

func parsePrice(raw string) (float64, error) {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || !validPrice(value) {
		return 0, fmt.Errorf("expected a non-negative price per request")
	}
	return value, nil
}

func catalogError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	httpjson.Encode(w, map[string]string{"error": message})
}

type recommendation struct {
	ID          string   `json:"api_id"`
	Name        string   `json:"name"`
	Provider    string   `json:"provider"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Requests    int64    `json:"usage_count"`
	Errors      int64    `json:"error_count"`
	Reliability string   `json:"reliability"`
	Price       *float64 `json:"lowest_price"`
	Score       float64  `json:"recommendation_score"`
}

// Usage counts are reported observations. Unknown price and reliability
// contribute no points. Neither is evidence of provider availability.
func (r *recommendation) summarize() {
	r.Score = math.Min(float64(r.Requests)/100, 1) * 40
	r.Reliability = "No data"
	if r.Requests > 0 {
		success := 1 - float64(r.Errors)/float64(r.Requests)
		r.Reliability = fmt.Sprintf("%.1f%%", 100*success)
		r.Score += success * 40
	}
	if r.Price != nil {
		r.Score += math.Max(0, 20-*r.Price*100)
	}
}

func recommendationsHandler(now func() time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		capability := strings.TrimSpace(values.Get("capability"))
		var maxPrice *float64
		if values.Has("max_price") {
			v, err := parsePrice(values.Get("max_price"))
			if err != nil || len(values["max_price"]) != 1 {
				catalogError(w, 400, "invalid max_price")
				return
			}
			maxPrice = &v
		}
		fail := func() { catalogError(w, 500, "Failed to generate recommendations") }
		rows, err := repository.New(db).Recommendations(r.Context(), capability, maxPrice)
		if err != nil {
			fail()
			return
		}
		recommendations := []recommendation{}
		for _, row := range rows {
			rec := recommendation{ID: row.ID, Name: row.Name, Provider: row.Provider, Description: row.Description, Category: row.Category, Requests: row.Requests, Errors: row.Errors, Price: row.Price}
			rec.summarize()
			recommendations = append(recommendations, rec)
		}
		w.Header().Set("Content-Type", "application/json")
		httpjson.Encode(w, map[string]any{"recommendations": recommendations, "criteria": map[string]string{"capability": capability, "max_price": values.Get("max_price")}, "generated_at": now()})
	}
}
