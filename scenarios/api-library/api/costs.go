package main

import (
	"encoding/json"
	"io"
	"math"
	"net/http"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	"github.com/google/uuid"
)

// Evaluate the target and alternatives against the same monthly workload
// and database snapshot. Keep the target even when it lacks a usable rate.
const costQuery = `
WITH target AS (SELECT id, category FROM apis WHERE id=$1),
priced AS (
 SELECT a.id, a.name, a.provider, c.*, a.id=t.id AS selected
 FROM target t JOIN apis a ON a.id=t.id OR (a.category=t.category AND a.category<>'' AND a.status='active')
 LEFT JOIN LATERAL calculate_api_cost(a.id,$2,$3) c ON true
)
SELECT id,name,provider,tier_name,estimated_cost,base_cost,request_cost,data_cost,selected,
 round(100 * (1 - estimated_cost / NULLIF((SELECT estimated_cost FROM priced WHERE selected),0)),2)
FROM priced
WHERE selected OR estimated_cost < (SELECT estimated_cost FROM priced WHERE selected)
ORDER BY selected DESC, estimated_cost, id LIMIT 4`

func calculateCostHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		APIID    string  `json:"api_id"`
		Requests int     `json:"requests_per_month"`
		MB       float64 `json:"data_per_request_mb"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || uuid.Validate(req.APIID) != nil || req.Requests < 0 || req.Requests > math.MaxInt32 || req.MB < 0 || req.MB > math.MaxFloat64/math.MaxInt32/10000 {
		catalogError(w, 400, "invalid API id or monthly workload")
		return
	}
	rows, err := db.QueryContext(r.Context(), costQuery, req.APIID, req.Requests, req.MB)
	if err != nil {
		catalogError(w, 500, "failed to calculate cost")
		return
	}
	defer rows.Close()
	var tier map[string]any
	alternatives := []map[string]any{}
	for rows.Next() {
		var id, name, provider string
		var plan *string
		var total, base, requests, data *float64
		var selected bool
		var savings *string
		if err := rows.Scan(&id, &name, &provider, &plan, &total, &base, &requests, &data, &selected, &savings); err != nil {
			catalogError(w, 500, "failed to read cost")
			return
		}
		if selected {
			if total == nil {
				catalogError(w, 422, "no comparable tier for this workload")
				return
			}
			tier = map[string]any{"name": plan, "estimated_cost": total, "cost_breakdown": map[string]any{"monthly_base": base, "request_cost": requests, "data_cost": data}}
		} else {
			if savings == nil {
				catalogError(w, 500, "missing cost comparison")
				return
			}
			alternatives = append(alternatives, map[string]any{"id": id, "name": name, "provider": provider, "tier": plan, "estimated_cost": total, "estimated_savings": *savings + "%"})
		}
	}
	if rows.Err() != nil {
		catalogError(w, 500, "incomplete cost estimates")
		return
	}
	if tier == nil {
		catalogError(w, 404, "API not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]any{"recommended_tier": tier, "alternatives": alternatives, "savings_tip": generateSavingsTip(req.Requests)})
}
