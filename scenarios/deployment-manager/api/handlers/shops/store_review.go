package shops

import (
	"context"

	"deployment-manager/internal/shopper"
	"deployment-manager/internal/storepackage"
)

// StoreReview is independent of the shop ledger. Recording a dashboard
// milestone cannot produce a decision, an observed release or a shopper pass.
type StoreReview struct {
	storepackage.Dashboard
	Unavailable bool                 `json:"unavailable,omitempty"`
	Latest      *storepackage.Record `json:"latest,omitempty"`
	Checks      *shopper.StoreChecks `json:"checks,omitempty"`
}

func (h *Handler) storeReviews(ctx context.Context, app, profile string) map[string]*StoreReview {
	current, err := (storepackage.Store{DB: h.Ledger.DB}).CurrentSubmissions(ctx, app, profile)
	reviews := map[string]*StoreReview{}
	for shop, dashboard := range storepackage.Dashboards() {
		latest := current[shop]
		review := &StoreReview{Dashboard: dashboard, Latest: latest, Unavailable: err != nil}
		if latest != nil && latest.Stage == "released" {
			scope := shopper.DeviceScope{App: app, Profile: profile, Shop: shop}
			// An unavailable report stays distinct from zero reports.
			checks, checkErr := shopper.New(h.Ledger.DB, nil).StoreChecks(ctx, scope, latest.Version, latest.Digest)
			if checkErr == nil {
				review.Checks = checks
			}
		}
		reviews[shop] = review
	}
	return reviews
}
