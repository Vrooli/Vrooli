package module

import (
	"errors"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// CatalogError identifies a repairable installation problem without returning
// paths, environment variables or operator diagnostics to the browser.
func CatalogError(err error) *connect.Error {
	var missing *installation.CatalogMissing
	if !errors.As(err, &missing) {
		return nil
	}
	part, label := "all", "the files that describe this installation"
	switch missing.Missing {
	case "catalog/scenarios":
		part, label = "apps", "the list of apps"
	case "catalog/resources":
		part, label = "parts", "the list of shared parts"
	case "catalog/internal/tools":
		part, label = "tools", "the list of tools"
	case "catalog/internal/safeguards":
		part, label = "safeguards", "the list of safeguards"
	}
	problem := connect.NewError(connect.CodeFailedPrecondition, errors.New("Vrooli cannot read "+label+". Repair the installation on this computer, then try again."))
	problem.Meta().Set("Vrooli-Catalog-Missing", part)
	return problem
}
