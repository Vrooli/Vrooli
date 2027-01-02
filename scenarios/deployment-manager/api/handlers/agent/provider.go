package agent

import (
	"context"
	"net/http"
	"time"

	"deployment-manager/internal/authz"
	"deployment-manager/internal/office"
	"deployment-manager/internal/storepackage"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
)

type providerLinks struct {
	storepackage.Dashboard
	Account string `json:"account"`
	Vault   string `json:"vault_url,omitempty"`
	Devices string `json:"settings_url,omitempty"`
}

// Use the same console and enrollment record as Store Setup. An operator
// keeps the live provider tab. The offline run gets no browser or vault grant.
func (o owner) provider(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if authz.HumanReporter(r.Context()) == "" {
		shared.JSONError(w, "Sign in as an operator to open account setup.", 403)
		return
	}
	shop := mux.Vars(r)["shop"]
	setup := office.SetupFor(nil, shop, "", false)
	if shop == "mac" {
		shop = "mas"
	}
	dashboard, ok := storepackage.Dashboards()[shop]
	if setup == nil || !ok {
		shared.JSONError(w, "Choose a store with a developer account.", 400)
		return
	}
	links := providerLinks{Dashboard: dashboard, Account: setup.Account}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	if base, err := o.vault(r.WithContext(ctx)); err == nil {
		if origin, err := discovery.ParseHTTPOrigin(base); err == nil {
			links.Vault = origin.String() + "/vault"
			links.Devices = origin.String() + "/settings"
		}
	}
	shared.JSONOK(w, links)
}
