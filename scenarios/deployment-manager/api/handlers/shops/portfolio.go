package shops

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"deployment-manager/internal/office"
	"deployment-manager/shared"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// A Street tile needs the current outcome and tasks. Fetch the full listing,
// receipts, actions and artwork only when the operator opens a specific app.
type portfolioShop struct {
	ID           string                  `json:"id"`
	State        string                  `json:"state"`
	Version      string                  `json:"version,omitempty"`
	WalkHistory  string                  `json:"walk_history,omitempty"`
	TrialProfile string                  `json:"trial_profile,omitempty"`
	Parts        []ramp.Part             `json:"parts,omitempty"`
	StoreSetup   *office.StoreSetup      `json:"store_setup,omitempty"`
	MacAppStore  *StoreReview            `json:"mac_app_store,omitempty"`
	StoreReview  *StoreReview            `json:"store_review,omitempty"`
	Opening      *office.Opening         `json:"opening,omitempty"`
	Changes      []office.QuestionChange `json:"changes,omitempty"`
}

type portfolioRow struct {
	App   string          `json:"app"`
	Name  string          `json:"name"`
	Shops []portfolioShop `json:"shops"`
}

func (h *Handler) portfolio(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	ids := r.URL.Query()["profile"]
	if len(ids) == 0 || len(ids) > 50 {
		shared.JSONError(w, "Choose between one and fifty profiles.", http.StatusBadRequest)
		return
	}
	selected, err := h.portfolioProfiles(ctx, ids)
	if err != nil {
		shared.JSONError(w, "Cannot read deployment profiles.", http.StatusServiceUnavailable)
		return
	}
	if len(selected) != len(ids) {
		shared.JSONError(w, "The profile list changed. Refresh before continuing.", 409)
		return
	}
	var settings office.State
	var papers []office.Paper
	if h.Office != nil {
		settings, papers, err = h.Office.Requirements(ctx)
		if err != nil {
			shared.JSONError(w, "Cannot check seller papers.", 503)
			return
		}
	}
	result := make(map[string]portfolioRow, len(selected))
	for profile, app := range selected {
		draft, err := h.Listings.Get(ctx, app)
		if err != nil {
			shared.JSONError(w, "Cannot read the listing for "+app+".", 503)
			return
		}
		views, reason := h.shopViews(ctx, app, "", "stable", profile, draft, settings, papers)
		if reason != "" {
			shared.JSONError(w, reason, 503)
			return
		}
		result[profile] = summarizeShops(app, draft.Name, views)
	}
	shared.JSONOK(w, result)
}

func (h *Handler) portfolioProfiles(ctx context.Context, ids []string) (map[string]string, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := h.Ledger.DB.QueryContext(ctx, "SELECT id,scenario FROM profiles WHERE id IN (?"+strings.Repeat(",?", len(ids)-1)+")", args...)
	if err != nil {
		return nil, err
	}
	selected := make(map[string]string, len(ids))
	for rows.Next() {
		var profile, app string
		if err = rows.Scan(&profile, &app); err != nil {
			break
		}
		selected[profile] = app
	}
	closeErr := rows.Close()
	if err != nil || closeErr != nil || rows.Err() != nil {
		return nil, errors.Join(err, closeErr, rows.Err())
	}
	return selected, nil
}

func summarizeShops(app, name string, views []View) portfolioRow {
	row := portfolioRow{App: app, Name: name, Shops: make([]portfolioShop, 0, len(views))}
	for _, v := range views {
		item := portfolioShop{ID: v.ID, State: v.State, Version: v.Version, WalkHistory: v.WalkHistory, TrialProfile: v.TrialProfile, StoreReview: v.StoreReview, MacAppStore: v.MacAppStore, StoreSetup: v.StoreSetup, Opening: v.Opening, Changes: v.Changes}
		for _, part := range v.Parts {
			if strings.EqualFold(part.Who, "you") {
				item.Parts = append(item.Parts, part)
			}
		}
		row.Shops = append(row.Shops, item)
	}
	return row
}
