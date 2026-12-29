// Package shops joins destination rules with listing drafts, receipts and the
// release owner. Listing edits never mutate the public catalog.
package shops

import (
	"context"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/office"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/shops"
	"deployment-manager/releases"
	"deployment-manager/shared"
	"encoding/json"
	"errors"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"io"
	"net/http"
	"slices"
	"time"
)

type Handler struct {
	Office   *office.Service
	Ledger   shops.Ledger
	Listings *listing.Service
	Catalog  []ramp.Shop
	Adapters map[string]ramp.ShopAdapter
}
type View struct {
	DesktopCandidate *releases.DesktopCandidate `json:"desktop_candidate,omitempty"`
	PrivateInstaller bool                       `json:"private_installer,omitempty"`
	StoreSetup       *office.StoreSetup         `json:"store_setup,omitempty"`
	MacAppStore      *StoreReview               `json:"mac_app_store,omitempty"`
	StoreReview      *StoreReview               `json:"store_review,omitempty"`
	WalkHistory      string                     `json:"walk_history,omitempty"`
	StorePage        *listing.StorePage         `json:"store_page,omitempty"`
	CompletedFields  []string                   `json:"completed_fields,omitzero"`
	TrialProfile     string                     `json:"trial_profile,omitempty"`
	ChromeItem       string                     `json:"chrome_item,omitempty"`
	Platform         string                     `json:"platform"`
	Opening          *office.Opening            `json:"opening,omitempty"`
	Changes          []office.QuestionChange    `json:"changes,omitempty"`
	Profile          string                     `json:"profile,omitempty"`
	ApprovalID       string                     `json:"approval_id,omitempty"`
	ReleaseID        string                     `json:"release_id,omitempty"`
	ramp.Shop
	State      string            `json:"state"`
	Version    string            `json:"version"`
	Digest     string            `json:"digest"`
	Parts      []ramp.Part       `json:"parts"`
	Actions    []string          `json:"actions"`
	CheckAgain bool              `json:"check_again"`
	Receipt    *ramp.ShopReceipt `json:"receipt,omitempty"`
}

func (h *Handler) RegisterRoutes(r *mux.Router) {
	r.HandleFunc("/api/v1/website", websiteStatus).Methods("GET")
	r.HandleFunc("/api/v1/website/mode", h.websiteMode).Methods("POST")
	r.HandleFunc("/api/v1/shops/activity", h.activity).Methods("GET")
	r.HandleFunc("/api/v1/shops/source", committedSource).Methods("GET")
	r.HandleFunc("/api/v1/shops/portfolio", h.portfolio).Methods("GET")
	r.HandleFunc("/api/v1/apps/{app}/icon", Icon).Methods("GET")
	r.HandleFunc("/api/v1/shops/website/destination", h.desktopDestination).Methods("POST")
	r.HandleFunc("/api/v1/shops/{shop}/installer", h.installer).Methods("GET")
	r.HandleFunc("/api/v1/shops/{shop}/trial", h.trial).Methods("GET")
	r.HandleFunc("/api/v1/shops/{shop}/notes", h.notes).Methods("POST")
	r.HandleFunc("/api/v1/shops", h.list).Methods("GET")
	r.HandleFunc("/api/v1/shops/dir/preparation", h.pluginSetup).Methods("GET", "POST")
	r.HandleFunc("/api/v1/shops/{shop}/{action}", h.call).Methods("POST")
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	params := r.URL.Query()
	app, platform, channel := params.Get("app"), params.Get("platform"), params.Get("channel")
	if channel == "" {
		channel = "stable"
	}
	var draft *ramp.Listing
	var err error
	result := map[string]any{}
	if app == "" {
		apps, err := shops.AvailableApps()
		if err != nil {
			result["apps_error"] = "Could not read the app catalog."
		}
		result["apps"] = apps
	} else {
		draft, err = h.Listings.Get(r.Context(), app)
		if err != nil {
			shared.JSONError(w, "Cannot read this listing.", 400)
			return
		}
	}
	var settings office.State
	var papers []office.Paper
	if draft != nil && h.Office != nil {
		settings, papers, err = h.Office.Requirements(r.Context())
		if err != nil {
			shared.JSONError(w, "Cannot check seller papers.", 503)
			return
		}
	}

	views, reason := h.shopViews(r.Context(), app, platform, channel, params.Get("profile"), draft, settings, papers)
	if reason != "" {
		shared.JSONError(w, reason, 503)
		return
	}
	result["shops"] = views
	result["listing"] = draft
	shared.JSONOK(w, result)
}

func (h *Handler) shopViews(ctx context.Context, app, platform, channel, profile string, draft *ramp.Listing, settings office.State, papers []office.Paper) ([]View, string) {
	reviews := h.storeReviews(ctx, app, profile)
	views := make([]View, 0, len(h.Catalog))
	now := time.Now()
	for _, raw := range h.Catalog {
		shop, changes := office.ChangeNotices(raw, draft, now)
		platform := platform
		if platform == "" {
			platform = "linux"
			if shop.ID == "website" {
				platform = h.websitePlatform(ctx, app, profile)
			}
		}
		if len(shop.Accepts) == 1 {
			platform = shop.Accepts[0]
		}
		v := View{Platform: platform, Changes: changes, Profile: profile, Shop: shop, State: "none", Actions: []string{"check"}, Parts: []ramp.Part{}, CheckAgain: shop.CheckAgain(time.Now())}
		if draft != nil {
			v.Parts, v.CompletedFields = listing.Check(draft, shop)
			v.StorePage = listing.PlayPage(draft, shop, v.CompletedFields)
			if h.Office != nil {
				v.StoreSetup = office.SetupFor(papers, shop.ID, platform, draft.Price.MonthlyCents > 0)
				v.Opening = office.Estimate(settings, papers, shop.ID, app, platform, draft.Price.MonthlyCents > 0, now)
				v.Parts = append(v.Parts, v.Opening.TestParts()...)
				needs := office.RequiredParts(settings.Seller, papers, shop.ID, platform, draft.Price.MonthlyCents > 0)
				v.Parts = append(v.Parts, needs...)
			}
		}
		h.offeredActions(&v, reviews[shop.ID])
		// Mac direct downloads and the Mac App Store have different signing,
		// submission and installation evidence. Never reuse the ZIP for review.
		if shop.ID == "mac" {
			v.MacAppStore = reviews["mas"]
		}
		if reason := h.projectShop(ctx, &v, app, platform, channel); reason != "" {
			return nil, reason
		}
		if app != "" && v.State == "open" {
			v.WalkHistory = shopper.New(h.Ledger.DB, nil).History(ctx, shopper.Candidate{App: app, Shop: v.ID, Platform: platform, Version: v.Version, Digest: v.Digest})
		}
		views = append(views, v)
	}

	return views, ""
}

func (h *Handler) offeredActions(v *View, review *StoreReview) {
	if review != nil && h.Adapters[v.ID] == nil {
		v.StoreReview = review
		v.Actions = []string{}
	} else if h.Adapters[v.ID] == nil {
		v.Parts = append(v.Parts, ramp.Part{What: "Connect this shop", Who: "agent", Proof: "A working shop adapter"})
	} else if slices.Contains(v.Accepts, v.Platform) {
		v.Actions = []string{"check", "pack"}
	}
}

func (h *Handler) projectShop(ctx context.Context, v *View, app, platform, channel string) string {
	shop := v.Shop
	if app != "" {
		receipt, err := h.Ledger.Latest(ctx, app, shop.ID, platform, channel, v.Profile)
		if err != nil {
			return "Could not check the latest shop receipt."
		}
		if receipt != nil {
			v.Receipt = receipt
			v.Profile = receipt.Profile
			v.State = receipt.State
			v.Version = receipt.Version
			v.Digest = receipt.Digest
		}
	}
	if adapter, ok := h.Adapters[shop.ID].(interface {
		Project(context.Context, *View, string, string, string) error
	}); ok && app != "" && slices.Contains(shop.Accepts, platform) {
		if err := adapter.Project(ctx, v, app, platform, channel); err != nil {
			return "Could not check shop evidence."
		}
	}

	return ""
}

type checkedAdapter struct {
	office   *office.Service
	shop     ramp.Shop
	listings *listing.Service
	adapter  ramp.ShopAdapter
}

func (a checkedAdapter) Call(ctx context.Context, q ramp.ShopRequest) (string, string, string, error) {
	d, err := a.listings.Get(ctx, q.App)
	if err != nil {
		return "refused", "Check the app name and listing.", "", nil
	}

	switch q.Action {
	case "check", "open", "submit", "restore":
		if a.office == nil {
			return "refused", "Cannot check the seller.", "", nil
		}
		parts, err := a.office.ReleaseParts(ctx, a.shop.ID, q.Platform, d)
		if err != nil {
			return "refused", "Cannot check the seller and listing.", "", nil
		}
		if len(parts) > 0 {
			return "refused", parts[0].What, "", nil
		}
	}
	if a.adapter == nil {
		return "refused", "This shop has no connected adapter.", "", nil
	}
	if !slices.Contains(a.shop.Accepts, q.Platform) {
		return "refused", "This shop does not accept that platform.", "", nil
	}
	if site, ok := a.adapter.(Website); ok && q.Action == "pack" {
		return site.pack(ctx, q)
	}
	state, message, err := a.adapter.Call(ctx, q)
	return state, message, "", err
}

func (h *Handler) call(w http.ResponseWriter, r *http.Request) {
	var q ramp.ShopRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		shared.JSONError(w, "Expected one shop request.", 400)
		return
	}
	q.Shop = mux.Vars(r)["shop"]
	q.Action = mux.Vars(r)["action"]
	if q.Channel == "" {
		q.Channel = "stable"
	}
	if q.Platform == "" {
		q.Platform = "linux"
	}
	if err := validateAudience(q); err != nil {
		shared.JSONError(w, err.Error(), 400)
		return
	}

	if reason := h.deniedAction(r.Context(), q); reason != "" {
		shared.JSONError(w, reason, 403)
		return
	}
	h.execute(w, r, q)
}

func needsDecision(q ramp.ShopRequest) bool {
	return slices.Contains([]string{"open", "withdraw", "halt", "restore", "submit"}, q.Action) || q.Action == "put" && (q.Shop == "chrome" || q.Shop == "vrooli")
}

func (h *Handler) deniedAction(ctx context.Context, q ramp.ShopRequest) string {
	if needsDecision(q) {
		if err := authz.RequireReleaseDecision(ctx); err != nil {
			return "A verified operator must confirm this change."
		}
	} else if q.Action != "check" && q.Action != "report" && authz.RequireWrite(ctx) != nil {
		return "Deployment permission is required."
	}
	if q.Action == "pack" && authz.RequireReleaseDecision(ctx) != nil && (h.Office == nil || h.Office.Permit(ctx, "pack") != nil) {
		return "Ask the operator before preparing a build."
	}
	return ""
}

func (h *Handler) execute(w http.ResponseWriter, r *http.Request, q ramp.ShopRequest) {
	for _, shop := range h.Catalog {
		if shop.ID != q.Shop {
			continue
		}
		ctx := r.Context()
		if q.Shop == "vrooli" || q.Shop == "dir" {
			ctx = context.WithValue(ctx, ownerSession{}, authn.SignedInBearer(r.Header))
		}
		adapter := checkedAdapter{h.Office, shop, h.Listings, h.Adapters[q.Shop]}
		receipt, err := h.Ledger.CallTracked(ctx, q, adapter.Call)
		switch {
		case errors.Is(err, shops.ErrInvalid):
			shared.JSONError(w, err.Error(), 400)
		case errors.Is(err, shops.ErrConflict):
			shared.JSONError(w, err.Error(), 409)
		case err != nil:
			shared.JSONError(w, "Could not save the shop receipt. Check the shop before retrying.", 503)
		default:
			shared.JSONOK(w, receipt)
		}
		return
	}
	shared.JSONError(w, "Unknown shop.", 404)
}
