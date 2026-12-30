// Package releasecheck owns the explicit, human-initiated metadata check for
// one signed stable release on a server-configured source. It resolves advice
// only: it never installs, elevates, changes trust, grants permission or
// replaces the normal exact review and confirmation contract.
package releasecheck

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/vrooli/vrooli/internal/releaseinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"golang.org/x/mod/semver"
)

const (
	ProfileMinimal     = "minimal"
	ProfileDevelopment = "development"
	ProfileProduction  = "production"
)

type Outcome string

const (
	OutcomeFound           Outcome = "found"
	OutcomeNoStableRelease Outcome = "no_stable_release"
	OutcomeUnsupported     Outcome = "unsupported"
	OutcomeOffline         Outcome = "offline"
	OutcomeStale           Outcome = "stale"
	OutcomeRefused         Outcome = "refused"
)

const (
	detailNotPublished    = "No release has been published at that location yet. Check again later, or choose another release location."
	detailNoStableRelease = "No clean stable signed release was found. Check again later or choose another release location."
	detailUnsupported     = "That release location does not offer a supported signed release for this computer and setup type. Choose another release location or setup type."
	detailUnreachable     = "The release service could not be reached. Check your connection and try again."
	detailStale           = "That release changed since it was requested. Check again for the current stable release."
	detailRefused         = "The release at that location is incomplete or could not be verified. No recommendation was made."
	detailMalformed       = "The release service returned invalid release information. No recommendation was made."
	detailSourceInvalid   = "That release location is not configured correctly on this computer. No recommendation was made."
	detailInvalidInput    = "The release check details were not valid. Check them and try again."
)

// Source is one server-configured signed release location. ReleaseURL is the
// credential-free HTTPS directory that contains the signed metadata (the
// official latest source is the configured repository's
// releases/latest/download). Files is an absolute local media directory.
// Both come only from server configuration, never from a request.
type Source struct {
	ID         string
	Name       string
	Detail     string
	ReleaseURL string
	Files      string
}

type Request struct {
	SourceID string
	Profile  string
	Version  string
}

type Release struct {
	SourceID       string
	Version        string
	Revision       string
	Channel        string
	BuiltAt        string
	SourceDigest   string
	Publisher      string
	ManifestSHA256 string
	TargetOS       string
	TargetArch     string
	Profile        string
	Targets        []string
}

type Result struct {
	Outcome    Outcome
	Release    *Release
	AdviceOnly bool
	Detail     string
}

type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

type UnavailableError struct{ Message string }

func (e *UnavailableError) Error() string { return e.Message }

type DiscoverFunc func(context.Context, releaseinstall.ReleaseDiscoveryRequest) (releaseinstall.ReleaseDiscovery, error)

type Service struct {
	ThisComputer func() *libraryv1.Computer
	Sources      []Source
	Platform     publicbundle.Target
	Discover     DiscoverFunc
}

func (s *Service) platform() publicbundle.Target {
	if s.Platform.OS != "" || s.Platform.Arch != "" {
		return s.Platform
	}
	return publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
}

func (s *Service) source(id string) (Source, bool) {
	for _, source := range s.Sources {
		if source.ID == id {
			return source, true
		}
	}
	return Source{}, false
}

func validProfile(profile string) bool {
	switch profile {
	case ProfileMinimal, ProfileDevelopment, ProfileProduction:
		return true
	default:
		return false
	}
}

func exactStable(version string) bool {
	return semver.IsValid(version) && semver.Canonical(version) == version &&
		semver.Prerelease(version) == "" && semver.Build(version) == ""
}

func invalid(format string, args ...any) error {
	return &InvalidError{Message: strings.TrimSpace(fmt.Sprintf(format, args...))}
}

func validDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// Check resolves metadata only for one server-configured source. Invalid input
// is refused before any discovery. Discovery failures fail closed into a typed
// outcome with UI-safe detail and never return a partial release.
func (s *Service) Check(ctx context.Context, request Request) (Result, error) {
	if s == nil {
		return Result{}, &UnavailableError{Message: "The signed release check is not available on this computer."}
	}
	sourceID := strings.TrimSpace(request.SourceID)
	if sourceID == "" {
		return Result{}, invalid("Choose a signed release location from the server-configured list.")
	}
	source, found := s.source(sourceID)
	if !found {
		return Result{}, invalid("Choose a signed release location from the server-configured list.")
	}
	profile := strings.TrimSpace(request.Profile)
	if !validProfile(profile) {
		return Result{}, invalid("Choose a supported setup type for this release check.")
	}
	version := strings.TrimSpace(request.Version)
	if version != "" && !exactStable(version) {
		return Result{}, invalid("Choose an exact stable release tag such as v1.2.3.")
	}
	releaseURL := strings.TrimSpace(source.ReleaseURL)
	files := strings.TrimSpace(source.Files)
	if (releaseURL == "") == (files == "") {
		return refused(detailSourceInvalid), nil
	}
	discover := s.Discover
	if discover == nil {
		discover = releaseinstall.DiscoverRelease
	}
	target := s.platform()
	resolved, err := discover(ctx, releaseinstall.ReleaseDiscoveryRequest{
		Source:  releaseinstall.ReleaseDiscoverySource{ID: source.ID, ReleaseURL: releaseURL, Files: files},
		Target:  target,
		Profile: profile,
		Version: version,
	})
	if err != nil {
		return s.failure(err)
	}
	return s.verified(resolved, source, profile, version, target)
}

func refused(detail string) Result {
	return Result{Outcome: OutcomeRefused, Detail: detail}
}

func (s *Service) failure(err error) (Result, error) {
	switch {
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		return Result{}, err
	case errors.Is(err, releaseinstall.ErrReleaseAuthorityUnavailable):
		return Result{}, &UnavailableError{Message: "This build has no genuine compiled release authority, so the signed release check is unavailable."}
	case errors.Is(err, releaseinstall.ErrReleaseNotPublished):
		return Result{Outcome: OutcomeNoStableRelease, Detail: detailNotPublished}, nil
	case errors.Is(err, releaseinstall.ErrReleaseNoStable):
		return Result{Outcome: OutcomeNoStableRelease, Detail: detailNoStableRelease}, nil
	case errors.Is(err, releaseinstall.ErrReleaseUnsupported):
		return Result{Outcome: OutcomeUnsupported, Detail: detailUnsupported}, nil
	case errors.Is(err, releaseinstall.ErrReleaseStale):
		return Result{Outcome: OutcomeStale, Detail: detailStale}, nil
	case errors.Is(err, releaseinstall.ErrReleaseUnreachable):
		return Result{Outcome: OutcomeOffline, Detail: detailUnreachable}, nil
	case errors.Is(err, releaseinstall.ErrReleaseMalformed):
		return refused(detailMalformed), nil
	case errors.Is(err, releaseinstall.ErrReleaseIncomplete):
		return refused(detailRefused), nil
	case errors.Is(err, releaseinstall.ErrReleaseSourceInvalid):
		return refused(detailSourceInvalid), nil
	case errors.Is(err, releaseinstall.ErrReleaseInvalidInput):
		return refused(detailInvalidInput), nil
	default:
		return refused(detailRefused), nil
	}
}

func (s *Service) verified(result releaseinstall.ReleaseDiscovery, source Source, profile, pinned string, target publicbundle.Target) (Result, error) {
	if result.SourceID != source.ID || result.Profile != profile ||
		result.Target.OS != target.OS || result.Target.Arch != target.Arch {
		return refused(detailRefused), nil
	}
	publisher := strings.TrimPrefix(result.Publisher, "sha256:")
	if result.SchemaVersion != releaseinstall.ReleaseDiscoverySchemaVersion ||
		result.Channel != "release" || !exactStable(result.Version) ||
		strings.TrimSpace(result.Revision) == "" ||
		!strings.HasPrefix(result.Publisher, "sha256:") || !validDigest(publisher) ||
		!validDigest(result.ManifestSHA256) {
		return refused(detailRefused), nil
	}
	if pinned != "" && result.Version != pinned {
		return Result{Outcome: OutcomeStale, Detail: detailStale}, nil
	}
	return Result{
		Outcome: OutcomeFound,
		Release: &Release{
			SourceID: result.SourceID, Version: result.Version, Revision: result.Revision,
			Channel: result.Channel, BuiltAt: result.BuiltAt, SourceDigest: result.SourceDigest,
			Publisher: result.Publisher, ManifestSHA256: result.ManifestSHA256,
			TargetOS: result.Target.OS, TargetArch: result.Target.Arch, Profile: result.Profile,
			Targets: append([]string(nil), result.Targets...),
		},
		AdviceOnly: true,
	}, nil
}
