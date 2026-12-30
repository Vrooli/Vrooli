package wiring

import (
	"net/url"
	"strings"

	"github.com/vrooli/vrooli/internal/releaseinstall"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/releasecheck"
)

// ReleaseCheck joins the single explicit release metadata check to the same
// server-configured source list used by managed and full setup. The official
// web source resolves the configured vendor repository's
// releases/latest/download directory; local media reuses its server-configured
// absolute directory. No browser URL, path, key or argument reaches it.
func ReleaseCheck(computer func() *libraryv1.Computer) *releasecheck.Service {
	return &releasecheck.Service{
		ThisComputer: computer,
		Sources:      releaseCheckSources(),
		Discover:     releaseinstall.DiscoverRelease,
	}
}

func releaseCheckSources() []releasecheck.Source {
	configured := managedReleaseSources()
	sources := make([]releasecheck.Source, 0, len(configured))
	for _, source := range configured {
		sources = append(sources, releasecheck.Source{
			ID: source.ID, Name: source.Name, Detail: source.Detail,
			ReleaseURL: latestReleaseURL(source.BaseURL), Files: source.Files,
		})
	}
	return sources
}

// latestReleaseURL derives the credential-free metadata directory from the
// trusted configured per-version base. Any unexpected base shape yields no
// address so discovery fails closed instead of following an arbitrary locator.
func latestReleaseURL(base string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(base), "/")
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return ""
	}
	if strings.HasSuffix(trimmed, "/releases/latest/download") {
		return trimmed
	}
	if strings.HasSuffix(trimmed, "/releases/download") {
		return strings.TrimSuffix(trimmed, "/releases/download") + "/releases/latest/download"
	}
	return ""
}
