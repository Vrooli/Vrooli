package bundle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/components"
	bundlemanifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"scenario-to-desktop-api/internal/buildflags"
)

func desktopBuildFlags(digest string) []string {
	return []string{"-ldflags", "-s -w -X github.com/vrooli/vrooli/internal/applist.DesktopLayoutSHA256=" + digest}
}

// Verify and select a single catalog before compiling. The build manifest
// contains only the digest. The public key and signed package list are
// carried next to it in catalog/. Never copy the entire source directory.
func (p *DefaultPackager) prepareApplicationCatalog(m *bundlemanifest.Manifest, platforms []string, root, bundle string) ([]string, error) {
	pin := m.DesktopLayoutSHA256
	if pin == "" {
		return nil, nil
	}
	if len(platforms) != 1 {
		return nil, errors.New("application catalog requires one target")
	}
	if entries, err := os.ReadDir(bundle); err != nil || len(entries) != 0 {
		return nil, errors.New("application catalog requires a clean staging directory")
	}
	system, arch, err := p.platform.ParseKey(platforms[0])
	if err != nil {
		return nil, err
	}
	source := filepath.Join(root, "catalog")
	files, err := components.VerifiedApplicationFiles(context.Background(), source, pin, system, arch)
	if err != nil {
		return nil, fmt.Errorf("verify application catalog: %w", err)
	}
	if err := p.bindApplicationBuild(m); err != nil {
		return nil, err
	}
	var copied []string
	for _, file := range files {
		src, err := resolveManifestPath(p.fileOps, source, file)
		if err != nil {
			return nil, err
		}
		dest := filepath.Join(bundle, "catalog", filepath.FromSlash(file))
		if err := p.fileOps.CopyFile(src, dest); err != nil {
			return nil, fmt.Errorf("stage application catalog: %w", err)
		}
		copied = append(copied, dest)
	}
	return copied, nil
}

func (p *DefaultPackager) verifyStagedApplications(m *bundlemanifest.Manifest, platforms []string, bundle string) error {
	if m.DesktopLayoutSHA256 == "" {
		return nil
	}
	system, arch, err := p.platform.ParseKey(platforms[0])
	if err != nil {
		return err
	}
	_, err = components.VerifiedApplicationFiles(context.Background(), filepath.Join(bundle, "catalog"), m.DesktopLayoutSHA256, system, arch)
	if err != nil {
		return fmt.Errorf("verify staged applications: %w", err)
	}
	return nil
}

// Bind the same checked digest into the service and the runtime. Only
// the in-memory compile plan gets the additional flags.
func (p *DefaultPackager) bindApplicationBuild(m *bundlemanifest.Manifest) error {
	pin := m.DesktopLayoutSHA256
	if _, ok := p.runtimeBuilder.(*defaultRuntimeBuilder); !ok {
		return errors.New("application catalog requires the Go runtime builder")
	}
	if _, ok := p.serviceCompiler.(*defaultServiceCompiler); !ok {
		return errors.New("application catalog requires the native service compiler")
	}
	bound := false
	for i, svc := range m.Services {
		if svc.ID != "api" {
			continue
		}
		if svc.Build == nil || !strings.EqualFold(svc.Build.Type, "go") {
			return errors.New("application catalog requires an API built from Go source")
		}
		build := *svc.Build
		// The catalog owns linker options for its API. The compiler adds
		// declared runtime metadata after this boundary.
		if buildflags.HasLDFlags(build.Args) {
			return errors.New("application catalog owns native linker options")
		}
		build.Args = append(append([]string(nil), build.Args...), desktopBuildFlags(pin)...)
		m.Services[i].Build = &build
		bound = true
	}
	if !bound {
		return errors.New("application catalog needs an owning API")
	}
	p.runtimeBuilder = &defaultRuntimeBuilder{desktopLayout: pin}
	return nil
}
