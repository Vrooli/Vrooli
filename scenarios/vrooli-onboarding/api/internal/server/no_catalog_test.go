package server

import (
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
)

func TestV2ReadModelsDegradeWhenCatalogRootIsAbsent(t *testing.T) {
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", "")
	server := New(fakecomputer.Auth())
	for _, procedure := range []string{hostList, checkReady, fakecomputer.LibraryService + "GetOverview", setupService + "GetSetup"} {
		requireCatalogProblem(t, server, procedure, "all")
	}
}
