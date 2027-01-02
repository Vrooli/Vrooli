package main

import (
	"encoding/json"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/metrics"
	"net/http"
	"time"
)

func (s *Server) shopSales(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	month, err := time.Parse("2006-01", r.URL.Query().Get("month"))
	if err != nil {
		http.Error(w, "Choose a calendar month.", 400)
		return
	}
	result, err := metrics.ShopSales(r.Context(), s.routedDB, s.planService.BundleKey(), month)
	if err != nil {
		http.Error(w, "Sales records are unavailable.", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	var offers []commerce.ShopOffer
	if pricing, err := s.planService.GetPricingOverviewForBundle(r.Context(), s.planService.BundleKey()); err == nil {
		offers, _ = commerce.ShopOffers(pricing)
	}
	json.NewEncoder(w).Encode(struct {
		metrics.Sales
		Offers []commerce.ShopOffer `json:"offers"`
	}{result, offers})
}
