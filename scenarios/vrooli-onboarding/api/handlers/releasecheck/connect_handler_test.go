package releasecheckhandler

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	managedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/releasecheck"
)

func fixtureService(discover releasecheck.DiscoverFunc) *releasecheck.Service {
	return &releasecheck.Service{
		ThisComputer: func() *libraryv1.Computer { return &libraryv1.Computer{Id: "studio", Target: "local"} },
		Sources:      []releasecheck.Source{{ID: "signed", Name: "Signed release", ReleaseURL: "https://github.com/Vrooli/Vrooli/releases/latest/download"}},
		Platform:     publicbundle.Target{OS: "windows", Arch: "amd64"},
		Discover:     discover,
	}
}

func TestCheckReleaseMapsFoundAdviceAndRefusesRemoteTarget(t *testing.T) {
	calls := 0
	service := fixtureService(func(_ context.Context, request releaseinstall.ReleaseDiscoveryRequest) (releaseinstall.ReleaseDiscovery, error) {
		calls++
		if request.Source.ID != "signed" || request.Profile != "minimal" || request.Version != "" ||
			request.Target.OS != "windows" || request.Target.Arch != "amd64" {
			t.Fatalf("discovery request = %+v", request)
		}
		return releaseinstall.ReleaseDiscovery{
			SchemaVersion: releaseinstall.ReleaseDiscoverySchemaVersion, SourceID: "signed",
			Version: "v1.2.3", Revision: strings.Repeat("a", 40), Channel: "release",
			BuiltAt: "2026-12-29T00:00:00Z", SourceDigest: strings.Repeat("b", 64),
			Publisher: "sha256:" + strings.Repeat("c", 64), ManifestSHA256: strings.Repeat("d", 64),
			Target: request.Target, Profile: request.Profile, Targets: []string{"windows/amd64"},
		}, nil
	})
	handler := NewConnectHandler(service)
	if _, err := handler.CheckRelease(t.Context(), connect.NewRequest(&managedv1.CheckReleaseRequest{
		Target: "other", SourceId: "signed", Profile: "minimal",
	})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("remote target error = %v", err)
	}
	if calls != 0 {
		t.Fatal("remote target reached discovery")
	}

	response, err := handler.CheckRelease(t.Context(), connect.NewRequest(&managedv1.CheckReleaseRequest{
		Target: "local", SourceId: "signed", Profile: "minimal",
	}))
	if err != nil {
		t.Fatal(err)
	}
	msg := response.Msg
	if msg.GetComputer().GetId() != "studio" || msg.GetOutcome() != managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_FOUND || !msg.GetAdviceOnly() || msg.GetDetail() != "" {
		t.Fatalf("response = %+v", msg)
	}
	release := msg.GetRelease()
	if release.GetSourceId() != "signed" || release.GetVersion() != "v1.2.3" || release.GetRevision() == "" ||
		release.GetChannel() != "release" || release.GetPublisher() == "" || release.GetManifestSha256() == "" ||
		release.GetTargetOs() != "windows" || release.GetTargetArch() != "amd64" || release.GetProfile() != "minimal" ||
		len(release.GetTargets()) != 1 {
		t.Fatalf("release = %+v", release)
	}
	if strings.Contains(msg.String(), "https://") {
		t.Fatalf("response leaked a locator: %+v", msg)
	}
}

func TestCheckReleaseMapsClosedOutcomesAndTransportFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		outcome managedv1.ReleaseCheckOutcome
	}{
		{name: "no stable", err: fmt.Errorf("opaque: %w", releaseinstall.ErrReleaseNoStable), outcome: managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_NO_STABLE_RELEASE},
		{name: "not published", err: fmt.Errorf("opaque diagnostic: %w", releaseinstall.ErrReleaseNotPublished), outcome: managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_NO_STABLE_RELEASE},
		{name: "unsupported", err: fmt.Errorf("opaque: %w", releaseinstall.ErrReleaseUnsupported), outcome: managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_UNSUPPORTED},
		{name: "offline", err: fmt.Errorf("opaque: %w", releaseinstall.ErrReleaseUnreachable), outcome: managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_OFFLINE},
		{name: "stale", err: fmt.Errorf("opaque: %w", releaseinstall.ErrReleaseStale), outcome: managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_STALE},
		{name: "malformed", err: fmt.Errorf("opaque: %w", releaseinstall.ErrReleaseMalformed), outcome: managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_REFUSED},
		{name: "unverifiable", err: fmt.Errorf("offline wording but unverified: %w", releaseinstall.ErrReleaseIncomplete), outcome: managedv1.ReleaseCheckOutcome_RELEASE_CHECK_OUTCOME_REFUSED},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := NewConnectHandler(fixtureService(func(context.Context, releaseinstall.ReleaseDiscoveryRequest) (releaseinstall.ReleaseDiscovery, error) {
				return releaseinstall.ReleaseDiscovery{}, tc.err
			}))
			response, err := handler.CheckRelease(t.Context(), connect.NewRequest(&managedv1.CheckReleaseRequest{
				SourceId: "signed", Profile: "development", Version: "v1.2.3",
			}))
			if err != nil {
				t.Fatal(err)
			}
			msg := response.Msg
			if msg.GetOutcome() != tc.outcome || msg.GetRelease() != nil || msg.GetAdviceOnly() || msg.GetDetail() == "" {
				t.Fatalf("response = %+v", msg)
			}
			if strings.Contains(msg.GetDetail(), "http") || strings.Contains(msg.GetDetail(), tc.err.Error()) {
				t.Fatalf("detail leaked raw or locator text: %q", msg.GetDetail())
			}
		})
	}

	handler := NewConnectHandler(fixtureService(nil))
	if _, err := handler.CheckRelease(t.Context(), connect.NewRequest(&managedv1.CheckReleaseRequest{
		SourceId: "missing", Profile: "minimal",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid source code = %v", connect.CodeOf(err))
	}
	if _, err := handler.CheckRelease(t.Context(), connect.NewRequest(&managedv1.CheckReleaseRequest{
		SourceId: "signed", Profile: "minimal", Version: "v1.2.3-beta.1",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("prerelease code = %v", connect.CodeOf(err))
	}
	if _, err := handler.CheckRelease(t.Context(), connect.NewRequest(&managedv1.CheckReleaseRequest{
		SourceId: "signed", Profile: "custom",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("profile code = %v", connect.CodeOf(err))
	}
}

func TestCheckReleaseMapsCanceledAndUnavailable(t *testing.T) {
	handler := NewConnectHandler(fixtureService(func(context.Context, releaseinstall.ReleaseDiscoveryRequest) (releaseinstall.ReleaseDiscovery, error) {
		return releaseinstall.ReleaseDiscovery{}, context.Canceled
	}))
	if _, err := handler.CheckRelease(t.Context(), connect.NewRequest(&managedv1.CheckReleaseRequest{
		SourceId: "signed", Profile: "minimal",
	})); connect.CodeOf(err) != connect.CodeCanceled {
		t.Fatalf("canceled code = %v", connect.CodeOf(err))
	}
	handler = NewConnectHandler(fixtureService(func(context.Context, releaseinstall.ReleaseDiscoveryRequest) (releaseinstall.ReleaseDiscovery, error) {
		return releaseinstall.ReleaseDiscovery{}, fmt.Errorf("opaque: %w", releaseinstall.ErrReleaseAuthorityUnavailable)
	}))
	if _, err := handler.CheckRelease(t.Context(), connect.NewRequest(&managedv1.CheckReleaseRequest{
		SourceId: "signed", Profile: "minimal",
	})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("unavailable code = %v", connect.CodeOf(err))
	}
}
