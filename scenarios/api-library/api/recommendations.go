package main

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
)

// A monthly fee is not a per-request rate. Preserve NULL when no known
// marginal price exists, even if a tier has other pricing components.
const requestPrices = ` LEFT JOIN (
 SELECT api_id, MIN(price_per_request) AS min_price
 FROM pricing_tiers WHERE price_per_request >= 0 GROUP BY api_id
 ) p ON a.id = p.api_id `

const validUsage = "action='use' AND requests>0 AND errors BETWEEN 0 AND requests"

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
		// Aggregate before joining so multiple price tiers cannot duplicate usage.
		const query = `SELECT a.id,a.name,a.provider,COALESCE(a.description,''),COALESCE(a.category,''),
 COALESCE(u.requests,0),COALESCE(u.errors,0),p.min_price
 FROM apis a ` + requestPrices + `
 LEFT JOIN (
 SELECT api_id, SUM(requests) AS requests, SUM(errors) AS errors
 FROM api_usage_logs WHERE ` + validUsage + `
 GROUP BY api_id
 ) u ON a.id=u.api_id
 WHERE a.status='active'
 AND ($1='' OR a.name ILIKE '%'||$1||'%' OR a.description ILIKE '%'||$1||'%' OR a.category ILIKE '%'||$1||'%' OR EXISTS (SELECT FROM unnest(a.capabilities) cap WHERE cap ILIKE '%'||$1||'%'))
 AND ($2::numeric IS NULL OR p.min_price <= $2)
 ORDER BY u.requests DESC NULLS LAST, u.errors::numeric/NULLIF(u.requests,0) ASC NULLS LAST, a.name
 LIMIT 10`
		fail := func() { catalogError(w, 500, "Failed to generate recommendations") }
		rows, err := db.QueryContext(r.Context(), query, capability, maxPrice)
		if err != nil {
			fail()
			return
		}
		defer rows.Close()
		recommendations := []recommendation{}
		for rows.Next() {
			var rec recommendation
			if err := rows.Scan(&rec.ID, &rec.Name, &rec.Provider, &rec.Description, &rec.Category, &rec.Requests, &rec.Errors, &rec.Price); err != nil {
				fail()
				return
			}
			rec.summarize()
			recommendations = append(recommendations, rec)
		}
		if rows.Err() != nil {
			fail()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		httpjson.Encode(w, map[string]any{"recommendations": recommendations, "criteria": map[string]string{"capability": capability, "max_price": values.Get("max_price")}, "generated_at": now()})
	}
}
