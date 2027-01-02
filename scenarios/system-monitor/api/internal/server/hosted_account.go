package server

import (
	"net/http"
	"os"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/vrooli/packages/credentialclient-go/hostedaccount"
)

func vegaInstallation() hostedaccount.Installation {
	return hostedaccount.Installation{
		Product: "system-monitor", Workspace: "vega",
		Source: os.Getenv("VEGA_HOSTED_ACCOUNT_SOURCE"),
		Origin: os.Getenv("VEGA_HOSTED_ORIGIN"),
		Issuer: os.Getenv("LPBS_URL"),
	}
}

func mountHostedAccount(mux *http.ServeMux) {
	cfg, err := authn.FromEnvironment(os.Getenv)
	if err != nil || !cfg.Enabled() {
		return
	}
	if flow, err := vegaInstallation().Open(nil); err == nil {
		mux.Handle("POST /api/v1/auth/hosted/account", authn.Middleware(cfg)(flow))
	}
}
