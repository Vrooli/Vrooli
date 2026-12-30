package releasecheck

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/releaseinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

func fixtureSources() []Source {
	return []Source{
		{ID: "signed", Name: "Signed release", ReleaseURL: "https://github.com/Vrooli/Vrooli/releases/latest/download"},
		{ID: "media", Name: "Local files", Files: "/media/signed"},
		{ID: "broken", Name: "Broken"},
		{ID: "both", Name: "Both", ReleaseURL: "https://example.test/latest", Files: "/media/signed"},
	}
}

func fixtureResult(target publicbundle.Target, profile, version string) releaseinstall.ReleaseDiscovery {
	return fixtureResultWithSource("signed", target, profile, version)
}

func fixtureResultWithSource(source string, target publicbundle.Target, profile, version string) releaseinstall.ReleaseDiscovery {
	return releaseinstall.ReleaseDiscovery{
		SchemaVersion: releaseinstall.ReleaseDiscoverySchemaVersion, SourceID: source,
		Version: version, Revision: strings.Repeat("a", 40), Channel: "release",
		BuiltAt: "2026-12-29T00:00:00Z", SourceDigest: strings.Repeat("b", 64),
		Publisher: "sha256:" + strings.Repeat("c", 64), ManifestSHA256: strings.Repeat("d", 64),
		Target: target, Profile: profile, Targets: []string{"windows/amd64"},
	}
}

func TestCheckResolvesAdviceOnlyForManagedAndFullSetup(t *testing.T) {
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	for _, tc := range []struct {
		name    string
		profile string
		source  string
		version string
		pin     string
	}{
		{name: "managed minimal", profile: "minimal", source: "signed"},
		{name: "full development", profile: "development", source: "signed"},
		{name: "full production pin", profile: "production", source: "signed", version: "v1.2.3", pin: "v1.2.3"},
		{name: "local media", profile: "development", source: "media"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := fixtureResult(target, tc.profile, "v1.2.3")
			result.SourceID = tc.source
			var got releaseinstall.ReleaseDiscoveryRequest
			calls := 0
			service := &Service{
				ThisComputer: func() *libraryv1.Computer { return &libraryv1.Computer{Id: "studio"} },
				Sources:      fixtureSources(),
				Platform:     target,
				Discover: func(_ context.Context, request releaseinstall.ReleaseDiscoveryRequest) (releaseinstall.ReleaseDiscovery, error) {
					calls++
					got = request
					return result, nil
				},
			}
			answer, err := service.Check(t.Context(), Request{SourceID: tc.source, Profile: tc.profile, Version: tc.version})
			if err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("discovery calls = %d, want 1", calls)
			}
			if answer.Outcome != OutcomeFound || !answer.AdviceOnly || answer.Detail != "" || answer.Release == nil {
				t.Fatalf("answer = %+v", answer)
			}
			release := answer.Release
			if release.SourceID != tc.source || release.Version != "v1.2.3" || release.Revision == "" ||
				release.Channel != "release" || release.ManifestSHA256 != result.ManifestSHA256 ||
				release.Publisher != result.Publisher || release.Profile != tc.profile ||
				release.TargetOS != "windows" || release.TargetArch != "amd64" {
				t.Fatalf("release = %+v", release)
			}
			if got.Source.ID != tc.source || got.Target != target || got.Profile != tc.profile || got.Version != tc.pin {
				t.Fatalf("discovery request = %+v", got)
			}
			if strings.Contains(got.Source.ReleaseURL+got.Source.Files, "/v1.2.3") {
				t.Fatalf("discovery received a per-version or browser locator: %+v", got.Source)
			}
		})
	}
}

func TestCheckRefusesInvalidInputBeforeDiscovery(t *testing.T) {
	calls := 0
	service := &Service{
		Sources:  fixtureSources(),
		Platform: publicbundle.Target{OS: "windows", Arch: "amd64"},
		Discover: func(context.Context, releaseinstall.ReleaseDiscoveryRequest) (releaseinstall.ReleaseDiscovery, error) {
			calls++
			return releaseinstall.ReleaseDiscovery{}, errors.New("should not be called")
		},
	}
	for name, request := range map[string]Request{
		"missing source":     {Profile: "minimal"},
		"unknown source":     {SourceID: "other", Profile: "minimal"},
		"url as source":      {SourceID: "https://example.test/releases", Profile: "minimal"},
		"path as source":     {SourceID: `/media/releases`, Profile: "minimal"},
		"missing profile":    {SourceID: "signed"},
		"unknown profile":    {SourceID: "signed", Profile: "custom"},
		"profile alias":      {SourceID: "signed", Profile: "presence"},
		"floating version":   {SourceID: "signed", Profile: "minimal", Version: "latest"},
		"partial version":    {SourceID: "signed", Profile: "minimal", Version: "v1.2"},
		"prerelease version": {SourceID: "signed", Profile: "minimal", Version: "v1.2.3-beta.1"},
		"build metadata":     {SourceID: "signed", Profile: "minimal", Version: "v1.2.3+build"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := service.Check(t.Context(), request)
			var invalidErr *InvalidError
			if !errors.As(err, &invalidErr) {
				t.Fatalf("error = %v, want InvalidError", err)
			}
		})
	}
	for _, source := range []string{"broken", "both"} {
		t.Run("source "+source, func(t *testing.T) {
			result, err := service.Check(t.Context(), Request{SourceID: source, Profile: "development"})
			if err != nil {
				t.Fatal(err)
			}
			if result.Outcome != OutcomeRefused || result.Release != nil || result.AdviceOnly || result.Detail != detailSourceInvalid {
				t.Fatalf("result = %+v", result)
			}
		})
	}
	if calls != 0 {
		t.Fatalf("invalid input reached discovery %d times", calls)
	}
}

func TestCheckClassifiesDiscoveryFailuresClosed(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		outcome Outcome
		detail  string
	}{
		{name: "no stable release", err: fmt.Errorf("opaque: %w", releaseinstall.ErrReleaseNoStable), outcome: OutcomeNoStableRelease, detail: detailNoStableRelease},
		{name: "not published 404", err: fmt.Errorf("fetch failed: %w", releaseinstall.ErrReleaseNotPublished), outcome: OutcomeNoStableRelease, detail: detailNotPublished},
		{name: "unsupported target", err: fmt.Errorf("diagnostic: %w", releaseinstall.ErrReleaseUnsupported), outcome: OutcomeUnsupported, detail: detailUnsupported},
		{name: "unreachable source", err: fmt.Errorf("dial tcp: no route to host: %w", releaseinstall.ErrReleaseUnreachable), outcome: OutcomeOffline, detail: detailUnreachable},
		{name: "version changed", err: fmt.Errorf("diagnostic: %w", releaseinstall.ErrReleaseStale), outcome: OutcomeStale, detail: detailStale},
		{name: "malformed metadata", err: fmt.Errorf("unexpected token: %w", releaseinstall.ErrReleaseMalformed), outcome: OutcomeRefused, detail: detailMalformed},
		{name: "incomplete or unverifiable", err: fmt.Errorf("offline-looking text but unverifiable: %w", releaseinstall.ErrReleaseIncomplete), outcome: OutcomeRefused, detail: detailRefused},
		{name: "invalid source", err: fmt.Errorf("bad locator: %w", releaseinstall.ErrReleaseSourceInvalid), outcome: OutcomeRefused, detail: detailSourceInvalid},
		{name: "invalid input", err: fmt.Errorf("bad request: %w", releaseinstall.ErrReleaseInvalidInput), outcome: OutcomeRefused, detail: detailInvalidInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &Service{
				Sources:  fixtureSources(),
				Platform: publicbundle.Target{OS: "windows", Arch: "amd64"},
				Discover: func(context.Context, releaseinstall.ReleaseDiscoveryRequest) (releaseinstall.ReleaseDiscovery, error) {
					return releaseinstall.ReleaseDiscovery{}, tc.err
				},
			}
			result, err := service.Check(t.Context(), Request{SourceID: "signed", Profile: "minimal", Version: "v1.2.3"})
			if err != nil {
				t.Fatal(err)
			}
			if result.Outcome != tc.outcome || result.Detail != tc.detail || result.Release != nil || result.AdviceOnly {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}

func TestCheckRejectsStaleOrInconsistentDiscoveryResults(t *testing.T) {
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	for _, tc := range []struct {
		name    string
		mutate  func(*releaseinstall.ReleaseDiscovery)
		outcome Outcome
	}{
		{name: "pinned version changed", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.Version = "v1.2.4" }, outcome: OutcomeStale},
		{name: "source mismatch", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.SourceID = "media" }, outcome: OutcomeRefused},
		{name: "profile mismatch", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.Profile = "production" }, outcome: OutcomeRefused},
		{name: "target mismatch", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.Target = publicbundle.Target{OS: "linux", Arch: "amd64"} }, outcome: OutcomeRefused},
		{name: "non release channel", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.Channel = "nightly" }, outcome: OutcomeRefused},
		{name: "prerelease", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.Version = "v1.2.3-beta.1" }, outcome: OutcomeRefused},
		{name: "missing revision", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.Revision = "" }, outcome: OutcomeRefused},
		{name: "missing publisher", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.Publisher = "" }, outcome: OutcomeRefused},
		{name: "bad publisher", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.Publisher = "sha256:xyz" }, outcome: OutcomeRefused},
		{name: "bad schema", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.SchemaVersion = 0 }, outcome: OutcomeRefused},
		{name: "bad manifest digest", mutate: func(r *releaseinstall.ReleaseDiscovery) { r.ManifestSHA256 = "xyz" }, outcome: OutcomeRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := fixtureResult(target, "minimal", "v1.2.3")
			tc.mutate(&result)
			service := &Service{
				Sources:  fixtureSources(),
				Platform: target,
				Discover: func(context.Context, releaseinstall.ReleaseDiscoveryRequest) (releaseinstall.ReleaseDiscovery, error) {
					return result, nil
				},
			}
			answer, err := service.Check(t.Context(), Request{SourceID: "signed", Profile: "minimal", Version: "v1.2.3"})
			if err != nil {
				t.Fatal(err)
			}
			if answer.Outcome != tc.outcome || answer.Release != nil || answer.AdviceOnly || answer.Detail == "" {
				t.Fatalf("answer = %+v", answer)
			}
		})
	}
}

func TestCheckPropagatesCancellationAndUnavailableAnchor(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "canceled", err: context.Canceled},
		{name: "deadline", err: context.DeadlineExceeded},
		{name: "missing anchor", err: fmt.Errorf("opaque: %w", releaseinstall.ErrReleaseAuthorityUnavailable)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &Service{
				Sources:  fixtureSources(),
				Platform: publicbundle.Target{OS: "windows", Arch: "amd64"},
				Discover: func(context.Context, releaseinstall.ReleaseDiscoveryRequest) (releaseinstall.ReleaseDiscovery, error) {
					return releaseinstall.ReleaseDiscovery{}, tc.err
				},
			}
			_, err := service.Check(t.Context(), Request{SourceID: "signed", Profile: "minimal"})
			if tc.name == "missing anchor" {
				var unavailableErr *UnavailableError
				if !errors.As(err, &unavailableErr) {
					t.Fatalf("error = %v, want UnavailableError", err)
				}
				return
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("error = %v, want %v", err, tc.err)
			}
		})
	}
}
