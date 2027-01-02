package main

import (
	"net/http"
	"os"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	credentials "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/packages/credentialclient-go/hostedaccount"
)

// server.Run authenticates before dispatching to this router.
func mountHostedAccount(v1 *mux.Router, cfg authn.Config, client credentials.Client) {
	if !cfg.Enabled() {
		return
	}
	if flow, err := promptManagerInstallation().Open(client); err == nil {
		v1.Handle("/auth/hosted/account", flow).Methods(http.MethodPost)
	}
}

func promptManagerInstallation() hostedaccount.Installation {
	return hostedaccount.Installation{
		Product: "prompt-manager", Workspace: "prompt-manager",
		Source: os.Getenv("PROMPT_MANAGER_HOSTED_ACCOUNT_SOURCE"),
		Origin: os.Getenv("PROMPT_MANAGER_HOSTED_ORIGIN"),
		Issuer: os.Getenv("LPBS_URL"),
	}
}
