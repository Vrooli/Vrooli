package wiring

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/managed"
)

var releaseRepository = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// Managed joins the optional current-account Windows connection to the real
// installed release authority and to the person who may change this computer.
func Managed(computer func() *libraryv1.Computer) *managed.Service {
	home, _ := config.HomeDir()
	driver := &managed.LocalDriver{Home: home, InstallDir: managedInstallDir(home), Release: managedReleaseSources()}
	return &managed.Service{
		ThisComputer:     computer,
		Driver:           driver,
		Authorize:        currentAccountAuthority,
		SuggestedVersion: installation.SuggestedReleaseTag,
		Companion:        CompanionChoice(),
	}
}

func managedInstallDir(home string) string {
	if strings.TrimSpace(home) == "" {
		return ""
	}
	return publicbundle.RuntimeBinDir(home)
}

// managedReleaseSources are server-trusted locations. The browser chooses by
// id only and never supplies a path or release address.
func managedReleaseSources() []managed.ReleaseSource {
	repository := strings.TrimSpace(os.Getenv("VROOLI_GITHUB_REPOSITORY"))
	if !releaseRepository.MatchString(repository) {
		repository = "Vrooli/Vrooli"
	}
	anchor := sha256.Sum256(bytes.TrimSpace(installtrust.ReleasePublicKey()))
	publisher := "sha256:" + hex.EncodeToString(anchor[:])
	sources := []managed.ReleaseSource{{
		ID: "signed", Name: "Signed Vrooli release",
		Detail:  "Downloads the signed files for this exact release, proven by publisher " + publisher + ".",
		BaseURL: "https://github.com/" + repository + "/releases/download",
	}}
	if media := strings.TrimSpace(os.Getenv("VROOLI_MANAGED_RELEASE_FILES")); filepath.IsAbs(media) && filepath.Clean(media) == media {
		sources = append(sources, managed.ReleaseSource{
			ID: "media", Name: "Files already on this computer",
			Detail: "Uses signed release files already on this computer, checked against publisher " + publisher + ".", Files: media,
		})
	}
	return sources
}

// currentAccountAuthority is the explicit person-and-account check for a
// permanent change to the installed connection. The release receipt itself is
// also bound to the current OS account by the installer.
func currentAccountAuthority(ctx context.Context) error {
	if err := authz.RequireMutation(ctx); err != nil {
		return err
	}
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsHuman() || principal.Subject == "" {
		return connect.NewError(connect.CodePermissionDenied, errors.New("the person at this computer has to confirm this release"))
	}
	return nil
}
