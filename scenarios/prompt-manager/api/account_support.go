package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
)

// supporterAccount is the supporter record every Vrooli app on this computer
// shares (monetization.Supporter).
type supporterAccount interface {
	Current(context.Context) (entitlementclient.Support, error)
	Refresh(context.Context) (entitlementclient.Support, error)
	SignedIn(context.Context) bool
}

type accountSupportResponse struct {
	Supporter bool       `json:"supporter"`
	Through   string     `json:"through"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
	SignedIn  bool       `json:"signedIn"`
	// SignInURL is where this computer is signed in, for every app at once.
	SignInURL string `json:"signInUrl,omitempty"`
}

// computerSignInPage is the one place this computer is signed in to a Vrooli
// account. Empty when it cannot be found, and then nothing is linked.
func computerSignInPage(r *http.Request) string {
	page, err := discovery.ResolveExternalURL(r.Context(), "vrooli-onboarding", discovery.ExternalHost(r))
	if err != nil || page == "" {
		return ""
	}
	return strings.TrimRight(page, "/") + "/account"
}

// mountAccountSupport tells the UI whether this person supports Vrooli. A nil
// account (no credential store) answers no.
func mountAccountSupport(v1 *mux.Router, account supporterAccount, signInPage func(*http.Request) string) {
	answer := func(ask func(context.Context) (entitlementclient.Support, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			var response accountSupportResponse
			if account != nil {
				support, err := ask(r.Context())
				// Reading never fails the page: an untrusted record is no support.
				if err != nil && r.Method == http.MethodPost {
					writeAccountOfferError(w, http.StatusServiceUnavailable, "Vrooli could not be reached. Try again later.")
					return
				}
				if err != nil {
					support = entitlementclient.Support{}
				}
				response = accountSupportResponse{Supporter: support.Supporter, Through: support.Through, SignedIn: account.SignedIn(r.Context())}
				if !support.CheckedAt.IsZero() {
					response.CheckedAt = &support.CheckedAt
				}
				if !response.SignedIn {
					response.SignInURL = signInPage(r)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(response)
		}
	}
	var current, refresh func(context.Context) (entitlementclient.Support, error)
	if account != nil {
		current, refresh = account.Current, account.Refresh
	}
	v1.HandleFunc("/account/support", answer(current)).Methods(http.MethodGet)
	v1.HandleFunc("/account/support/refresh", answer(refresh)).Methods(http.MethodPost)
}
