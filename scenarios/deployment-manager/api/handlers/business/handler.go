// Package business reads LPBS's aggregate checkout evidence and maintains
// support drafts locally. No provider credential or payment ID reaches the UI.
package business

import (
	"context"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/business"
	"deployment-manager/shared"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

type Handler struct {
	Planner func(*http.Request) (string, error)
	Inbox   business.Inbox
	Read    func(context.Context, string) (Sales, error)
}
type Total struct {
	App      string `json:"app"`
	Shop     string `json:"shop"`
	Currency string `json:"currency"`
	Live     *bool  `json:"live"`
	Orders   int64  `json:"orders"`
	Fees     *int64 `json:"fees,omitempty"`
	Gross    int64  `json:"gross"`
	Matched  *int64 `json:"matched"`
}
type Offer struct {
	Name     string   `json:"name"`
	Apps     []string `json:"apps"`
	Amount   int64    `json:"amount"`
	Currency string   `json:"currency"`
	Interval string   `json:"interval"`
}
type Activity struct {
	App       string `json:"app"`
	Downloads int64  `json:"downloads"`
	Updates   int64  `json:"updates"`
}

// Checkout counts sessions started during the month after a full day of
// observation. Paid can be zero. An absent payment count is unknown.
type Checkout struct {
	App     string `json:"app"`
	Shop    string `json:"shop"`
	Started int64  `json:"started"`
	Paid    *int64 `json:"paid"`
}

type Sales struct {
	Checkouts  []Checkout `json:"checkouts,omitempty"`
	Activity   []Activity `json:"activity"`
	Offers     []Offer    `json:"offers"`
	Month      string     `json:"month"`
	Sales      []Total    `json:"sales"`
	Unassigned int64      `json:"unassigned"`
}

func (h Handler) RegisterRoutes(r *mux.Router) {
	r.HandleFunc("/api/v1/business/money", h.money).Methods("GET")
	r.HandleFunc("/api/v1/business/people/repairs", h.repairs).Methods("GET")
	r.HandleFunc("/api/v1/business/people/planner", h.planner).Methods("GET")
	r.HandleFunc("/api/v1/business/people/pending", h.pending).Methods("GET")
	r.HandleFunc("/api/v1/business/people", h.people).Methods("GET", "POST", "PUT")
}

func send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, status int, reason string) {
	send(w, status, map[string]string{"message": reason})
}

func (h Handler) repairs(w http.ResponseWriter, r *http.Request) {
	if authz.RequireRead(r.Context()) != nil {
		fail(w, 403, "Permission to read shopper checks is required.")
		return
	}
	q := r.URL.Query()
	walks, err := h.Inbox.RepairChoices(r.Context(), q.Get("app"), q.Get("shop"))
	if errors.Is(err, business.InvalidLink) {
		fail(w, 400, "Choose an app and a registered shop.")
		return
	}
	if err != nil {
		fail(w, 503, "Could not verify the shopper checks.")
		return
	}
	send(w, 200, map[string][]shared.SupportWalk{"walks": walks})
}

func (h Handler) people(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		if authz.RequireRead(r.Context()) != nil {
			fail(w, 403, "Permission to read customer messages is required.")
			return
		}
		params := r.URL.Query()
		var rows []business.Question
		var err error
		if params.Has("refusals_for") {
			rows, err = h.Inbox.Refusals(r.Context(), params.Get("app"), params.Get("refusals_for"))
			if errors.Is(err, business.Invalid) {
				fail(w, 400, "Choose an app and shop to read store refusals.")
				return
			}
		} else {
			rows, err = h.Inbox.List(r.Context(), params.Get("app"))
		}
		if err != nil {
			fail(w, 503, "Could not read the inbox.")
			return
		}
		send(w, 200, rows)
		return
	}

	h.saveMessage(w, r)
}

func (h Handler) saveMessage(w http.ResponseWriter, r *http.Request) {
	if authz.RequireWrite(r.Context()) != nil {
		fail(w, 403, "Permission to save customer messages is required.")
		return
	}
	var q business.Question
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	dec.DisallowUnknownFields()
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		fail(w, 400, "Check the message fields.")
		return
	}
	if (q.LinkWalkID != nil || q.ConfirmSignIn != nil || q.Answered) && authz.RequireReleaseDecision(r.Context()) != nil {
		fail(w, 403, "Only a person can link a shopper check, confirm sign-in or mark a reply sent.")
		return
	}
	h.persistMessage(w, r, q)
}

func (h Handler) persistMessage(w http.ResponseWriter, r *http.Request, q business.Question) {
	var err error
	if r.Method == "POST" {
		err = h.Inbox.Add(r.Context(), q)
	} else {
		err = h.Inbox.Save(r.Context(), q)
	}
	switch {
	case errors.Is(err, business.InvalidLink), errors.Is(err, business.InvalidCheck), errors.Is(err, business.Invalid), errors.Is(err, business.InvalidWish), errors.Is(err, business.InvalidReview):
		fail(w, 400, err.Error())
	case errors.Is(err, business.Conflict):
		fail(w, 409, err.Error())
	case err != nil:
		fail(w, 503, "Could not save the message.")
	default:
		send(w, 200, map[string]bool{"saved": true})
	}
}

func (h Handler) money(w http.ResponseWriter, r *http.Request) {
	if authz.RequireRead(r.Context()) != nil {
		fail(w, 403, "Permission to read sales is required.")
		return
	}
	month := r.URL.Query().Get("month")
	if _, err := time.Parse("2006-01", month); err != nil {
		fail(w, 400, "Choose a calendar month.")
		return
	}
	read := h.Read
	if read == nil {
		read = readSales
	}
	data, err := read(r.Context(), month)
	if err != nil || data.Month != month || data.Sales == nil || data.Unassigned < 0 {
		fail(w, 503, "Couldn’t verify website sales. Check the website connection and metrics reader access.")
		return
	}
	for _, row := range data.Sales {
		if !row.valid() {
			fail(w, 502, "Website returned incomplete payment evidence.")
			return
		}
	}

	data.filterCheckouts()
	data.filterOffers()
	send(w, 200, data)
}

// A partial cohort must not become a zero conversion rate. Keep valid
// sales available if the optional session breakdown is inconsistent.
func (data *Sales) filterCheckouts() {
	seen := make(map[string]bool)
	for _, row := range data.Checkouts {
		if strings.TrimSpace(row.App) == "" || seen[row.App] || row.Shop != "website" || row.Started <= 0 || row.Started > 9007199254740991 || row.Paid == nil || *row.Paid < 0 || *row.Paid > row.Started {
			data.Checkouts = nil
			return
		}
		seen[row.App] = true
	}
}

func (row Total) valid() bool {
	return row.validCounts() && (row.Fees == nil || (*row.Fees >= 0 && *row.Fees <= row.Gross)) && row.App != "" && row.Shop == "website" && len(row.Currency) == 3 && strings.Trim(row.Currency, "abcdefghijklmnopqrstuvwxyz") == ""
}

func (row Total) validCounts() bool {
	return row.Live != nil && row.Matched != nil && *row.Matched >= 0 && *row.Matched <= row.Orders && row.Orders > 0 && row.Gross > 0 && row.Gross <= 9007199254740991
}

func (data *Sales) filterOffers() {
	for _, o := range data.Offers {
		if len(o.Apps) == 0 || o.Amount < 0 || len(o.Currency) != 3 || strings.Trim(strings.ToLower(o.Currency), "abcdefghijklmnopqrstuvwxyz") != "" || (o.Interval != "month" && o.Interval != "year") {
			data.Offers = nil
			break
		}
	}
}

func readSales(ctx context.Context, month string) (Sales, error) {
	var report Sales
	if database.IsTestMode(ctx) {
		return report, errors.New("test sessions cannot read production sales")
	}
	base, err := discovery.ResolveScenarioURLDefault(ctx, "landing-page-business-suite")
	if err != nil {
		return report, err
	}
	base, err = shared.ServiceOrigin(base)
	if err != nil {
		return report, err
	}
	period, err := time.Parse("2006-01", month)
	if err != nil {
		return report, err
	}
	provider, err := authority.Default()
	if err != nil {
		return report, err
	}
	token, err := provider.Require(authority.Identity("vrooli/landing-page-business-suite"), "metrics-reader-token")
	if err != nil {
		return report, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/metrics/shop-sales", nil)
	if err != nil {
		return report, err
	}
	req.URL.RawQuery = url.Values{"month": {period.Format("2006-01")}}.Encode()
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return report, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return report, errors.New("website sales are unavailable")
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&report)
	return report, err
}

func (h Handler) pending(w http.ResponseWriter, r *http.Request) {
	if authz.RequireRead(r.Context()) != nil {
		fail(w, 403, "Permission to read customer messages is required.")
		return
	}
	rows, err := h.Inbox.Pending(r.Context())
	if err != nil {
		fail(w, 503, "Could not read the inbox.")
		return
	}
	send(w, 200, rows)
}

// Resolve only the owner page. The reviewed title stays in a browser fragment.
func (h Handler) planner(w http.ResponseWriter, r *http.Request) {
	if authz.RequireRead(r.Context()) != nil {
		fail(w, 403, "Permission to read customer messages is required.")
		return
	}
	resolve := h.Planner
	if resolve == nil {
		resolve = func(req *http.Request) (string, error) {
			return discovery.DefaultResolver().OwnerUIResolver(req)(req.Context(), "plan-manager")
		}
	}
	base, err := resolve(r)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "Plan Manager is unavailable.")
		return
	}
	if base == "" {
		send(w, 200, map[string]string{})
		return
	}
	send(w, 200, map[string]string{"url": strings.TrimRight(base, "/") + "/authoring"})
}
