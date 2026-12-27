package entitlement

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	clients "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"golang.org/x/text/currency"
	"image-tools/internal/httpx"
)

// Both the public catalog and checkout live at the origin in the trusted
// package. Neither a browser request nor a signed receipt can redirect them.
func shopOriginOK(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || "https://"+u.Host != raw || strings.HasSuffix(raw, ":") {
		return false
	}
	if u.Port() == "" {
		return true
	}
	n, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && n > 0
}

type offer struct {
	Price    string `json:"price_id"`
	Amount   int64  `json:"amount_cents"`
	Currency string `json:"currency"`
	Test     bool   `json:"test"`
}

var priceID = regexp.MustCompile(`^price_[A-Za-z0-9_-]+$`)

// Public prices are quoted in cents. Only show an unambiguous offer for
// this app's actual paid operation. Never pick the first plan in a bundle.
func findOffer(c *shared.PricingOverview) *offer {
	bundle := c.GetBundle()
	if bundle.GetBundleKey() == "" || (bundle.Environment != "production" && bundle.Environment != "test") {
		return nil
	}
	var result *offer
	for _, p := range c.HouseholdLicenses {
		if !p.GetDisplayEnabled() || p.BundleKey != bundle.BundleKey || p.PlanTier != "household" ||
			p.Kind != shared.PlanKind_PLAN_KIND_HOUSEHOLD_LICENSE || p.BillingInterval != shared.BillingInterval_BILLING_INTERVAL_ONE_TIME ||
			p.IntroEnabled || p.IsVariableAmount || p.VariableAmount != nil || p.MonthlyIncludedCredits != 0 || p.OneTimeBonusCredits != 0 ||
			p.AmountCents <= 0 || p.AmountCents > 1<<53-1 || !priceID.MatchString(p.StripePriceId) {
			continue
		}
		unit, err := currency.ParseISO(p.Currency)
		scale, _ := currency.Standard.Rounding(unit)
		if err != nil || scale != 2 {
			continue
		}
		apps := p.Metadata["app_entitlements"].GetObjectValue().GetFields()
		grant := apps["image-tools"].GetObjectValue().GetFields()
		if len(apps) != 1 || len(grant["limits"].GetObjectValue().GetFields()) != 0 {
			continue
		}
		for _, feature := range grant["features"].GetListValue().GetValues() {
			if feature.GetStringValue() == Batch {
				if result != nil {
					return nil
				}
				result = &offer{Price: p.StripePriceId, Amount: p.AmountCents, Currency: unit.String(), Test: bundle.Environment == "test"}
				break
			}
		}
	}
	if result != nil {
		// The shop starts a checkout by price ID alone. Even an archived
		// or mismatched record must not share this ID.
		found := false
		for _, group := range [][]*shared.PlanOption{c.HouseholdLicenses, c.Monthly, c.Yearly, c.CreditTopups, c.SupporterContributions} {
			for _, p := range group {
				if p.GetStripePriceId() == result.Price {
					if found {
						return nil
					}
					found = true
				}
			}
		}
	}
	return result
}

func (s *Store) offer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/json")
	if s == nil || s.shopOrigin == "" || !owner(r.Context()) {
		httpx.WriteError(w, 403, httpx.CodeForbidden, "This installation has no shop for this user.")
		return
	}
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64))
	var params map[string]json.RawMessage
	if kind != "application/json" || err != nil || json.Unmarshal(b, &params) != nil || params == nil || len(params) != 0 {
		httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "Check the price from this installation’s shop.")
		return
	}
	// New, empty public request. No cookies, library context or license.
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	catalog := clients.NewPricingServiceClient(client, s.shopOrigin, connect.WithReadMaxBytes(1<<20))
	response, err := catalog.GetPricing(r.Context(), connect.NewRequest(&lpbs.GetPricingRequest{}))
	if err != nil {
		httpx.WriteError(w, 503, httpx.CodeUnavailable, "Could not reach the shop. Check your connection and try again.")
		return
	}
	selected := findOffer(response.Msg.Pricing)
	if selected == nil {
		httpx.WriteError(w, 404, httpx.CodeNotFound, "The shop has no matching household offer right now.")
		return
	}
	_ = json.NewEncoder(w).Encode(selected)
}
