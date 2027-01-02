package wiring

import (
	"github.com/vrooli/vrooli/internal/config"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/fullsetup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// FullSetup joins the signed full/default/developer local setup to the real
// releaseinstall owner and to the person at this account. It reuses the same
// server-configured release source choices as the managed connection; no path,
// URL or key comes from the browser.
func FullSetup(computer func() *libraryv1.Computer) *fullsetup.Service {
	home, _ := config.HomeDir()
	return &fullsetup.Service{
		ThisComputer:     computer,
		Driver:           &fullsetup.LocalDriver{Home: home, Release: fullSetupSources()},
		Authorize:        currentAccountAuthority,
		SuggestedVersion: installation.SuggestedReleaseTag,
	}
}

func fullSetupSources() []fullsetup.Source {
	managed := managedReleaseSources()
	sources := make([]fullsetup.Source, 0, len(managed))
	for _, source := range managed {
		sources = append(sources, fullsetup.Source{
			ID: source.ID, Name: source.Name, Detail: source.Detail,
			ReleaseURL: source.BaseURL, Files: source.Files,
		})
	}
	return sources
}
