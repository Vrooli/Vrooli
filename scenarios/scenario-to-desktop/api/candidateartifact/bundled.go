package candidateartifact

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/deploy"
)

// BundledProject supplies the peer sources and runtime omitted from the VPS
// archive and generates the wrapper inside an isolated checkout. The desktop
// builder never consumes an existing developer wrapper or private installer.
type BundledProject interface {
	Checkout(ctx context.Context, commit, dest string) error
	Check(ctx context.Context, root, scenario, platform string) error
	Generate(ctx context.Context, root, scenario, platform string) error
}

func (s *Service) WithBundledProject(project BundledProject) *Service { s.project = project; return s }

func (s *Service) bundledInstaller(ctx context.Context, archiveRoot string, intent CandidateIntent, metadata ReleaseMetadata) (string, artifactcustody.BuildIdentity, error) {
	var empty artifactcustody.BuildIdentity
	if s.project == nil {
		return "", empty, errors.New("bundled desktop candidate builder unavailable")
	}
	root := filepath.Join(filepath.Dir(archiveRoot), "desktop-source")
	if err := s.project.Checkout(ctx, metadata.SourceCommit, root); err != nil {
		return "", empty, err
	}
	platform := intent.Targets[0].OS + "-amd64"
	if err := s.project.Check(ctx, root, intent.Scenario, platform); err != nil {
		return "", empty, err
	}
	relative := filepath.Join("scenarios", intent.Scenario)
	app := filepath.Join(root, relative)
	archived := filepath.Join(archiveRoot, relative)
	// Cloud assembly canonicalizes JSON and assigns fixed ports. Desktop
	// uses its own loopback ports, but must retain every other declaration.
	service, err := readJSONMap(filepath.Join(app, ".vrooli", "service.json"))
	if err != nil {
		return "", empty, err
	}
	cloud, err := readJSONMap(filepath.Join(archived, ".vrooli", "service.json"))
	if err != nil {
		return "", empty, err
	}
	delete(service, "ports")
	delete(cloud, "ports")
	meta, _ := service["service"].(map[string]any)
	if meta["name"] != intent.Scenario || !reflect.DeepEqual(service, cloud) {
		return "", empty, errors.New("pinned app declaration differs from the source release")
	}
	anchors := []string{"LICENSE", "ui/package.json", "ui/pnpm-lock.yaml", "ui/desktop/electron-lock.json"}
	_, expected, err := digestSourceFiles(archived, anchors)
	if err != nil {
		return "", empty, fmt.Errorf("select a commit with the publisher notice, desktop lock and UI sources: %w", err)
	}
	_, actual, err := digestSourceFiles(app, anchors)
	if err != nil || !reflect.DeepEqual(expected, actual) {
		return "", empty, errors.New("desktop sources disagree with the immutable source release")
	}
	distribution, err := deploy.PinnedMonetization(archived)
	if err != nil {
		return "", empty, err
	}
	if checkout, err := deploy.PinnedMonetization(app); err != nil || checkout != distribution {
		return "", empty, errors.New("desktop distribution differs from the immutable source release")
	}
	desktop := filepath.Join(app, "platforms", "electron")
	if _, err := os.Lstat(desktop); !os.IsNotExist(err) {
		return "", empty, errors.New("the pinned checkout must not contain a generated desktop wrapper")
	}
	if err := s.ui.Build(ctx, app); err != nil {
		return "", empty, fmt.Errorf("build pinned desktop UI: %w", err)
	}
	if err := s.project.Generate(ctx, root, intent.Scenario, platform); err != nil {
		return "", empty, fmt.Errorf("prepare production desktop bundle: %w", err)
	}
	pkg, err := readJSONMap(filepath.Join(desktop, "package.json"))
	if err != nil {
		return "", empty, err
	}
	build, _ := pkg["build"].(map[string]any)
	payload, err := readJSONMap(filepath.Join(desktop, "bundle", "bundle.json"))
	if err != nil {
		return "", empty, err
	}
	appInfo, _ := payload["app"].(map[string]any)
	if pkg["name"] != intent.Scenario+"-desktop" || pkg["main"] != "dist/main.js" || build["appId"] != "com.vrooli."+intent.Scenario || build["afterAllArtifactBuild"] != nil || appInfo["scenario"] != intent.Scenario {
		return "", empty, errors.New("generated Electron project does not match the reviewed bundled app")
	}
	lock, err := os.ReadFile(filepath.Join(app, "ui", "desktop", "electron-lock.json"))
	if err != nil {
		return "", empty, err
	}
	if err := os.WriteFile(filepath.Join(desktop, "package-lock.json"), lock, 0600); err != nil {
		return "", empty, err
	}
	lockDigest, hashes, err := digestSourceFiles(app, []string{"ui/pnpm-lock.yaml", "platforms/electron/package-lock.json"})
	if err != nil || hashes["platforms/electron/package-lock.json"] != expected["ui/desktop/electron-lock.json"] || hashes["ui/pnpm-lock.yaml"] != expected["ui/pnpm-lock.yaml"] {
		return "", empty, errors.New("pinned dependency locks changed during preparation")
	}
	notice, err := publisherNotice(app, intent.Targets[0].OS)
	if err != nil {
		return "", empty, err
	}
	// The installed runtime reports the bundle version while the updater reads
	// the Electron package. Never sign a candidate with two release identities.
	if version, _ := appInfo["version"].(string); version == "" || version != notice["desktop.version"] {
		return "", empty, errors.New("bundle version differs from the reviewed desktop package version")
	}
	if notice["desktop.license"] != meta["license"] || notice["desktop.notice_sha256"] != expected["LICENSE"] ||
		notice["desktop.monetization"] != distribution {
		return "", empty, errors.New("the publisher notice or distribution changed during desktop generation")
	}
	if intent.Targets[0].OS == "windows" {
		windows, ok := s.builder.(WindowsInstallerBuilder)
		if !ok {
			return "", empty, errors.New("a reviewed Windows installer owner is required")
		}
		if err := windows.PrepareWindows(ctx, intent.Scenario, intent.SignerRef(), desktop); err != nil {
			return "", empty, err
		}
	}
	files := []string{"src/main.ts", "package.json", "bundle/bundle.json", "package-lock.json"}
	_, inputs, err := digestSourceFiles(desktop, files)
	if err != nil {
		return "", empty, err
	}
	identity := artifactcustody.BuildIdentity{DependencyLockDigest: lockDigest, BuildInputs: map[string]string{
		"desktop.mode": "bundled", "desktop.entry_sha256": inputs["src/main.ts"], "desktop.bundle_manifest_sha256": inputs["bundle/bundle.json"],
		"electron.package_manifest_sha256": inputs["package.json"], "electron.package_lock_sha256": hashes["platforms/electron/package-lock.json"],
		"ui.pnpm_lock_sha256": hashes["ui/pnpm-lock.yaml"], "ui.package_manifest_sha256": expected["ui/package.json"],
		"source.release_digest": metadata.ReleaseDigest, "source.commit": metadata.SourceCommit, "source.bundle_sha256": metadata.BundleSHA256,
	}}
	maps.Copy(identity.BuildInputs, notice)
	path, err := s.builder.Build(ctx, intent.Scenario, desktop, intent.Targets[0].ID)
	if err != nil {
		return "", empty, err
	}
	if err := verifyPublisherNotice(app, intent.Targets[0].OS, notice); err != nil {
		return "", empty, err
	}
	_, after, err := digestSourceFiles(desktop, files)
	if err != nil || !reflect.DeepEqual(inputs, after) {
		return "", empty, errors.New("the Electron inputs changed during the isolated build")
	}
	_, afterUI, err := digestSourceFiles(app, anchors)
	if err != nil || !reflect.DeepEqual(expected, afterUI) {
		return "", empty, errors.New("the pinned UI and desktop locks changed during the isolated build")
	}
	if filepath.Dir(path) != filepath.Join(desktop, "dist-electron") || !strings.HasSuffix(path, installerExtension(intent.Targets[0].OS)) {
		return "", empty, errors.New("installer is outside the isolated build")
	}
	return path, identity, nil
}
