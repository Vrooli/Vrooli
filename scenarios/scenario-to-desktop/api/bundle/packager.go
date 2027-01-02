package bundle

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	harnesscatalog "github.com/vrooli/cli-core/agentcatalog/harness"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/assets"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
	bundlemanifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/telemetry"
)

// DefaultPackager is the default implementation of Packager.
type DefaultPackager struct {
	runtimeResolver RuntimeResolver
	runtimeBuilder  RuntimeBuilder
	serviceCompiler ServiceCompiler
	cliStager       CLIStager
	sizeCalculator  SizeCalculator
	platform        PlatformResolver
	fileOps         FileOperations
}

// PackagerOption configures a DefaultPackager.
type PackagerOption func(*DefaultPackager)

// WithRuntimeResolver sets a custom runtime resolver.
func WithRuntimeResolver(resolver RuntimeResolver) PackagerOption {
	return func(p *DefaultPackager) {
		p.runtimeResolver = resolver
	}
}

// WithRuntimeBuilder sets a custom runtime builder.
func WithRuntimeBuilder(builder RuntimeBuilder) PackagerOption {
	return func(p *DefaultPackager) {
		p.runtimeBuilder = builder
	}
}

// WithServiceCompiler sets a custom service compiler.
func WithServiceCompiler(compiler ServiceCompiler) PackagerOption {
	return func(p *DefaultPackager) {
		p.serviceCompiler = compiler
	}
}

// WithCLIStager sets a custom CLI stager.
func WithCLIStager(stager CLIStager) PackagerOption {
	return func(p *DefaultPackager) {
		p.cliStager = stager
	}
}

// WithSizeCalculator sets a custom size calculator.
func WithSizeCalculator(calc SizeCalculator) PackagerOption {
	return func(p *DefaultPackager) {
		p.sizeCalculator = calc
	}
}

// WithPlatformResolver sets a custom platform resolver.
func WithPlatformResolver(resolver PlatformResolver) PackagerOption {
	return func(p *DefaultPackager) {
		p.platform = resolver
	}
}

// WithFileOperations sets custom file operations.
func WithFileOperations(ops FileOperations) PackagerOption {
	return func(p *DefaultPackager) {
		p.fileOps = ops
	}
}

// NewPackager creates a new bundle packager with default implementations.
func NewPackager(opts ...PackagerOption) *DefaultPackager {
	p := &DefaultPackager{
		runtimeResolver: &defaultRuntimeResolver{},
		runtimeBuilder:  &defaultRuntimeBuilder{},
		sizeCalculator:  &defaultSizeCalculator{},
		platform:        &defaultPlatformResolver{},
		fileOps:         &defaultFileOperations{},
	}

	// Service compiler needs access to the platform resolver
	p.serviceCompiler = &defaultServiceCompiler{platform: p.platform, fileOps: p.fileOps}
	p.cliStager = &defaultCLIStager{fileOps: p.fileOps, runtimeResolver: p.runtimeResolver}

	for _, opt := range opts {
		opt(p)
	}
	if stager, ok := p.cliStager.(*defaultCLIStager); ok {
		stager.runtimeResolver = p.runtimeResolver
	}

	return p
}

// packagePaths holds resolved absolute paths for packaging.
type packagePaths struct {
	appAbs        string
	outputRootAbs string
	manifestAbs   string
}

// resolvePackagePaths validates and resolves all input paths for packaging.
func resolvePackagePaths(appPath, manifestPath string, outputRoot []string) (*packagePaths, error) {
	if appPath == "" || manifestPath == "" {
		return nil, errors.New("app_path and bundle_manifest_path are required")
	}

	appAbs, err := filepath.Abs(appPath)
	if err != nil {
		return nil, fmt.Errorf("resolve app path: %w", err)
	}
	if info, err := os.Stat(appAbs); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("app_path must be an existing directory: %w", err)
	}

	outputRootAbs := appAbs
	if len(outputRoot) > 0 && outputRoot[0] != "" {
		rootAbs, err := filepath.Abs(outputRoot[0])
		if err != nil {
			return nil, fmt.Errorf("resolve output root: %w", err)
		}
		outputRootAbs = rootAbs
	}

	manifestAbs, err := filepath.Abs(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("resolve manifest path: %w", err)
	}
	if _, err := os.Stat(manifestAbs); err != nil {
		return nil, fmt.Errorf("manifest path invalid: %w", err)
	}

	return &packagePaths{
		appAbs:        appAbs,
		outputRootAbs: outputRootAbs,
		manifestAbs:   manifestAbs,
	}, nil
}

// stageAllServices stages all service binaries and assets into the bundle directory.
func (p *DefaultPackager) stageAllServices(m *bundlemanifest.Manifest, platforms []string, appAbs, bundleDir, manifestRoot, peerSourceRoot string) ([]string, map[string]string, error) {
	var copied []string
	stagedServices := make(map[string]string)
	for _, svc := range m.Services {
		if isUIService(svc.Type) {
			uiRoot := appAbs
			if m.DesktopLayoutSHA256 != "" {
				// A target-specific release supplies its own complete renderer
				// beside the manifest, independently of any live checkout build.
				uiRoot = manifestRoot
			}
			uiCopied, err := p.stageUIService(svc, uiRoot, bundleDir, manifestRoot, peerSourceRoot)
			if err != nil {
				return nil, nil, err
			}
			copied = append(copied, uiCopied...)
			continue
		}

		binCopied, binArtifacts, err := p.stageServiceBinariesDetailed(svc, platforms, bundleDir, manifestRoot, appAbs, peerSourceRoot)
		if err != nil {
			return nil, nil, err
		}
		copied = append(copied, binCopied...)
		for key, path := range binArtifacts {
			stagedServices[key] = path
		}

		assetCopied, err := p.stageServiceAssets(svc, bundleDir, manifestRoot, appAbs, peerSourceRoot)
		if err != nil {
			return nil, nil, err
		}
		copied = append(copied, assetCopied...)
	}
	return copied, stagedServices, nil
}

func (p *DefaultPackager) stageEmbeddedPeerSourceInputs(m *bundlemanifest.Manifest, appAbs, stagingRoot string) error {
	peers := make(map[string]struct{})
	for _, peer := range append(append([]bundlemanifest.Peer(nil), m.Peers...), m.ProgramBindingPeers...) {
		if peer.BundlePolicy == "embed" || peer.BundlePolicy == "either" {
			peers[peer.Scenario] = struct{}{}
		}
	}
	if len(peers) == 0 {
		return nil
	}
	scenariosRoot := filepath.Dir(appAbs)
	repoRoot := filepath.Dir(scenariosRoot)
	// Peer go.mod files may use the same repository-relative replace paths as
	// their source-tree locations. Make those workspace roots visible at the
	// corresponding overlay paths during compilation without copying them into
	// the final bundle.
	for _, sourceRoot := range []string{"go.mod", "go.sum", "packages", "internal"} {
		source := filepath.Join(repoRoot, sourceRoot)
		if _, err := os.Stat(source); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("inspect workspace source root %s: %w", source, err)
		}
		link := filepath.Join(stagingRoot, sourceRoot)
		if err := os.Symlink(source, link); err != nil {
			return fmt.Errorf("link workspace source root %s into peer compile overlay: %w", source, err)
		}
	}
	staged := make(map[string]struct{})
	copyInput := func(peerName, bundlePath string, required bool) error {
		if strings.TrimSpace(peerName) == "" || !filepath.IsLocal(peerName) || strings.ContainsAny(peerName, `/\\`) {
			return fmt.Errorf("invalid embedded peer name %q", peerName)
		}
		relativeSource, ok := embeddedPeerSourceRelative(peerName, bundlePath)
		if !ok {
			return fmt.Errorf("embedded peer %s input %q is outside peers/%s", peerName, bundlePath, peerName)
		}
		sourceRoot := filepath.Join(scenariosRoot, peerName)
		source := filepath.Join(sourceRoot, filepath.FromSlash(relativeSource))
		if err := validateEmbeddedPeerInputSymlinks(peerName, sourceRoot, source); err != nil {
			if !required && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if required && errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("required embedded peer input %s is missing: %w", source, err)
			}
			return err
		}
		if _, err := os.Stat(source); err != nil {
			if required {
				return fmt.Errorf("required embedded peer input %s is missing: %w", source, err)
			}
			return nil
		}
		destination := filepath.Join(stagingRoot, filepath.FromSlash(bundlePath))
		// Copying a distribution also stages its individual hashed files.
		// Keep the containment and existence checks above for every entry.
		for entry := destination; entry != stagingRoot && entry != filepath.Dir(entry); entry = filepath.Dir(entry) {
			if _, exists := staged[entry]; exists {
				return nil
			}
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return fmt.Errorf("create peer input directory for %s: %w", bundlePath, err)
		}
		if err := p.fileOps.CopyPath(source, destination); err != nil {
			return fmt.Errorf("copy embedded peer input %s: %w", bundlePath, err)
		}
		staged[destination] = struct{}{}
		return nil
	}

	linkedPeers := make(map[string]bool)
	for _, service := range m.Services {
		peer, embedded := embeddedPeerForService(peers, service.ID)
		if embedded {
			if err := stagePeerService(peer, service, copyInput); err != nil {
				return err
			}
			// An API module can import packages in its parent scenario via
			// replace <root module> => ../../.. . Retain the canonical Go
			// import path in the compiler's temporary overlay only, scoped
			// to peers whose source directory passed validation above.
			if !isUIService(service.Type) && service.Build != nil && strings.TrimSpace(service.Build.SourceDir) != "" && !linkedPeers[peer] {
				link := filepath.Join(stagingRoot, "scenarios", peer)
				if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
					return fmt.Errorf("create peer compile overlay: %w", err)
				}
				if err := os.Symlink(filepath.Join(scenariosRoot, peer), link); err != nil {
					return fmt.Errorf("link scenario %s into peer compile overlay: %w", peer, err)
				}
				linkedPeers[peer] = true
			}
		}
	}
	return nil
}

func stagePeerService(peerName string, service bundlemanifest.Service, copyInput func(string, string, bool) error) error {
	// UI services consume the prebuilt distribution, never the source
	// tree. A pnpm workspace can contain platform-specific links and
	// development dependencies outside that distribution.
	if !isUIService(service.Type) && service.Build != nil && strings.TrimSpace(service.Build.SourceDir) != "" {
		if err := copyInput(peerName, service.Build.SourceDir, true); err != nil {
			return err
		}
	}
	for _, binary := range service.Binaries {
		if strings.HasPrefix(filepath.ToSlash(binary.Path), "peers/") {
			if err := copyInput(peerName, binary.Path, isUIService(service.Type)); err != nil {
				return err
			}
		}
	}
	if service.DistRoot != "" && strings.HasPrefix(filepath.ToSlash(service.DistRoot), "peers/") {
		if err := copyInput(peerName, service.DistRoot, true); err != nil {
			return err
		}
	}
	for _, asset := range service.Assets {
		if err := copyInput(peerName, asset.Path, true); err != nil {
			return err
		}
	}
	for _, assetDir := range service.AssetDirs {
		if err := copyInput(peerName, assetDir, true); err != nil {
			return err
		}
	}
	return nil
}

func validateEmbeddedPeerInputSymlinks(peerName, peerRoot, inputPath string) error {
	resolvedScenariosRoot, err := filepath.EvalSymlinks(filepath.Dir(peerRoot))
	if err != nil {
		return fmt.Errorf("resolve scenario source root for embedded peer %s: %w", peerName, err)
	}
	resolvedPeerRoot, err := filepath.EvalSymlinks(peerRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return err
		}
		return fmt.Errorf("resolve source root for embedded peer %s: %w", peerName, err)
	}
	if !pathWithin(resolvedScenariosRoot, resolvedPeerRoot) {
		return fmt.Errorf("embedded peer %s source root %s resolves outside scenarios root %s", peerName, peerRoot, resolvedScenariosRoot)
	}

	peerRootAbs, err := filepath.Abs(peerRoot)
	if err != nil {
		return fmt.Errorf("resolve source root for embedded peer %s: %w", peerName, err)
	}
	inputAbs, err := filepath.Abs(inputPath)
	if err != nil {
		return fmt.Errorf("resolve input path for embedded peer %s: %w", peerName, err)
	}
	rel, err := filepath.Rel(peerRootAbs, inputAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("embedded peer %s input %s is outside its source root %s", peerName, inputPath, peerRoot)
	}

	current := peerRootAbs
	if rel != "." {
		for _, component := range strings.Split(rel, string(filepath.Separator)) {
			current = filepath.Join(current, component)
			info, err := os.Lstat(current)
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink == 0 {
				continue
			}
			resolved, err := filepath.EvalSymlinks(current)
			if err != nil {
				return fmt.Errorf("embedded peer %s input %s has dangling symlink %s: %v", peerName, inputPath, current, err)
			}
			resolved, err = filepath.Abs(resolved)
			if err != nil {
				return fmt.Errorf("resolve symlink %s for embedded peer %s: %w", current, peerName, err)
			}
			if !pathWithin(resolvedPeerRoot, resolved) {
				return fmt.Errorf("embedded peer %s input %s has symlink %s resolving outside peer source root to %s", peerName, inputPath, current, resolved)
			}
		}
	}

	resolvedInput, err := filepath.EvalSymlinks(inputAbs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return err
		}
		return fmt.Errorf("resolve embedded peer %s input %s: %w", peerName, inputPath, err)
	}
	seenDirs := make(map[string]struct{})
	var inspect func(string) error
	inspect = func(root string) error {
		info, err := os.Stat(root)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return nil
		}
		root, err = filepath.Abs(root)
		if err != nil {
			return err
		}
		if _, ok := seenDirs[root]; ok {
			return nil
		}
		seenDirs[root] = struct{}{}
		return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type()&os.ModeSymlink == 0 {
				return nil
			}
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				return fmt.Errorf("embedded peer %s input %s has dangling symlink %s: %v", peerName, inputPath, path, err)
			}
			resolved, err = filepath.Abs(resolved)
			if err != nil {
				return fmt.Errorf("resolve symlink %s for embedded peer %s: %w", path, peerName, err)
			}
			if !pathWithin(resolvedPeerRoot, resolved) {
				return fmt.Errorf("embedded peer %s input %s has symlink %s resolving outside peer source root to %s", peerName, inputPath, path, resolved)
			}
			targetInfo, err := os.Stat(resolved)
			if err != nil {
				return fmt.Errorf("inspect symlink target %s for embedded peer %s: %w", path, peerName, err)
			}
			if targetInfo.IsDir() {
				return inspect(resolved)
			}
			return nil
		})
	}
	return inspect(resolvedInput)
}

func pathWithin(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func embeddedPeerSourceRelative(peerName, bundlePath string) (string, bool) {
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.TrimSpace(bundlePath))))
	prefix := "peers/" + peerName + "/"
	if !strings.HasPrefix(clean, prefix) {
		return "", false
	}
	relative := strings.TrimPrefix(clean, prefix)
	if relative == "" || !filepath.IsLocal(filepath.FromSlash(relative)) {
		return "", false
	}
	return relative, true
}

func embeddedPeerForService(peers map[string]struct{}, serviceID string) (string, bool) {
	for peerName := range peers {
		if strings.HasPrefix(serviceID, peerName+"--") {
			return peerName, true
		}
	}
	return "", false
}

// Package packages a bundle from the given app path and manifest.
// framework specifies the target framework (e.g., "electron") which determines the bundle output path.
// outputRoot optionally overrides where the bundle is written (defaults to appPath).
func (p DefaultPackager) Package(appPath, manifestPath, framework string, requestedPlatforms []string, outputRoot ...string) (*PackageResult, error) {
	if framework == "" {
		framework = "electron"
	}

	paths, err := resolvePackagePaths(appPath, manifestPath, outputRoot)
	if err != nil {
		return nil, err
	}

	m, err := bundlemanifest.LoadManifest(paths.manifestAbs)
	if err != nil {
		return nil, fmt.Errorf("load manifest: %w", err)
	}

	if err := m.ValidateDistribution(); err != nil {
		return nil, err
	}

	platformMatrix, platforms, err := p.planPlatformMatrix(m, requestedPlatforms, filepath.Dir(paths.manifestAbs))
	if err != nil {
		return nil, err
	}

	bundleDir := filepath.Join(paths.outputRootAbs, "platforms", framework, "bundle")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		return nil, fmt.Errorf("create bundle dir: %w", err)
	}
	peerSourceRoot, err := os.MkdirTemp(filepath.Dir(bundleDir), ".peer-source-inputs-")
	if err != nil {
		return nil, fmt.Errorf("create peer source staging root: %w", err)
	}
	defer os.RemoveAll(peerSourceRoot)
	if compiler, ok := p.serviceCompiler.(*defaultServiceCompiler); ok {
		privateCompiler := *compiler
		privateCompiler.buildRoot = peerSourceRoot
		p.serviceCompiler = &privateCompiler
	}
	manifestRoot := filepath.Dir(paths.manifestAbs)
	included, err := p.prepareApplicationCatalog(m, platforms, manifestRoot, bundleDir)
	if err != nil {
		return nil, err
	}
	if err := p.stageEmbeddedPeerSourceInputs(m, paths.appAbs, peerSourceRoot); err != nil {
		return nil, fmt.Errorf("stage embedded peer source inputs: %w", err)
	}

	destManifest := filepath.Join(bundleDir, "bundle.json")
	if err := p.fileOps.CopyFile(paths.manifestAbs, destManifest); err != nil {
		return nil, fmt.Errorf("copy manifest: %w", err)
	}

	copied := append([]string{destManifest}, included...)

	carried, err := p.stageCarriedPrograms(m, paths.appAbs, bundleDir, peerSourceRoot)
	if err != nil {
		return nil, err
	}
	copied = append(copied, carried...)

	svcCopied, stagedServices, err := p.stageAllServices(m, platforms, paths.appAbs, bundleDir, manifestRoot, peerSourceRoot)
	if err != nil {
		return nil, err
	}
	copied = append(copied, svcCopied...)
	for _, svc := range m.Services {
		if svc.Env["PLAYWRIGHT_DRIVER_DIR"] != "" || svc.Env["PLAYWRIGHT_BROWSERS_PATH"] != "" {
			if err := assets.ValidateBrowserPayload(bundleDir, svc, platforms); err != nil {
				return nil, fmt.Errorf("validate staged browser for %s: %w", svc.ID, err)
			}
		}
	}

	// Desktop applications do not receive VROOLI_ROOT. Stage a deliberately
	// narrow, read-only manifest catalog so manifest-driven applications (such
	// as Vrooli Onboarding) remain functional without copying a working tree or
	// any operator configuration into the artifact.
	catalogCopied, err := p.stageManifestCatalogForRequirements(paths.appAbs, bundleDir, m.CatalogRequirements)
	if err != nil {
		return nil, err
	}
	copied = append(copied, catalogCopied...)
	if err := p.verifyStagedApplications(m, platforms, bundleDir); err != nil {
		return nil, err
	}

	if err := p.stageCLIHelpers(platforms, bundleDir); err != nil {
		return nil, err
	}

	runtimeBinaries, runtimeCopied, err := p.buildRuntimes(platforms, bundleDir, m.DesktopLayoutSHA256 == "")
	if err != nil {
		return nil, err
	}
	copied = append(copied, runtimeCopied...)
	platformMatrix.markSelectedBundlesComplete(bundleDir, runtimeBinaries, stagedServices)
	matrixPath, err := writePlatformMatrix(bundleDir, platformMatrix)
	if err != nil {
		return nil, err
	}
	copied = append(copied, matrixPath)

	if err := ConfigureBundlePackage(filepath.Dir(bundleDir)); err != nil {
		return nil, fmt.Errorf("update package.json: %w", err)
	}

	sort.Strings(copied)

	totalSize, largeFiles := p.sizeCalculator.Calculate(bundleDir)
	sizeWarning := p.sizeCalculator.CheckWarning(totalSize, largeFiles)

	var manifestContent map[string]interface{}
	manifestData, err := os.ReadFile(destManifest)
	if err != nil {
		return nil, fmt.Errorf("read staged manifest: %w", err)
	}
	if err := json.Unmarshal(manifestData, &manifestContent); err != nil {
		return nil, fmt.Errorf("decode staged manifest: %w", err)
	}
	channel, explicit := manifestContent["distribution"]
	if (explicit || m.Distribution != "") && (channel != m.Distribution || m.Distribution == "") {
		return nil, fmt.Errorf("invalid or changed distribution in staged manifest")
	}

	return &PackageResult{
		BundleDir:       bundleDir,
		ManifestPath:    destManifest,
		ManifestContent: manifestContent,
		RuntimeBinaries: runtimeBinaries,
		CopiedArtifacts: copied,
		TotalSizeBytes:  totalSize,
		TotalSizeHuman:  HumanReadableSize(totalSize),
		SizeWarning:     sizeWarning,
	}, nil
}

// stageManifestCatalog copies only declarative manifests from a repository-
// shaped scenario path. It intentionally excludes every config directory,
// generated file, executable, and secret-bearing operator state. The internal
// tool and safeguard catalogs are included because onboarding resolves host
// requirements from those declarations while running without VROOLI_ROOT.
// Synthetic and standalone scenarios have no repository catalog and simply
// receive no catalog.
func (p *DefaultPackager) stageManifestCatalog(appPath, bundleDir string) ([]string, error) {
	return p.stageManifestCatalogForRequirements(appPath, bundleDir, nil)
}

// stageManifestCatalogForRequirements stages either the complete declarative
// catalog (legacy callers pass no requirements) or the exact union selected by
// the bundle manifest. A category root such as catalog/scenarios permits all
// entries in that category; catalog/scenarios/foo permits only foo.
func (p *DefaultPackager) stageManifestCatalogForRequirements(appPath, bundleDir string, requirements []string) ([]string, error) {
	scenariosRoot := filepath.Dir(appPath)
	if filepath.Base(scenariosRoot) != "scenarios" {
		return nil, nil
	}
	repoRoot := filepath.Dir(scenariosRoot)
	resourcesRoot := filepath.Join(repoRoot, "resources")
	if info, err := os.Stat(resourcesRoot); err != nil || !info.IsDir() {
		return nil, nil
	}

	var copied []string
	for _, root := range []struct {
		source string
		file   string
		dest   string
	}{
		{source: scenariosRoot, file: filepath.Join(".vrooli", "service.json"), dest: "scenarios"},
		{source: resourcesRoot, file: "resource.json", dest: "resources"},
		{source: filepath.Join(repoRoot, "internal", "tools"), file: "tool.json", dest: filepath.Join("internal", "tools")},
		{source: filepath.Join(repoRoot, "internal", "safeguards"), file: "safeguard.json", dest: filepath.Join("internal", "safeguards")},
	} {
		allowed, unrestricted := catalogRequirementFilter(requirements, root.dest)
		if len(requirements) > 0 && !unrestricted && len(allowed) == 0 {
			continue
		}
		if info, err := os.Stat(root.source); err != nil || !info.IsDir() {
			if err != nil && !os.IsNotExist(err) {
				return nil, fmt.Errorf("stat manifest catalog %s: %w", root.source, err)
			}
			continue
		}
		entries, err := os.ReadDir(root.source)
		if err != nil {
			return nil, fmt.Errorf("read manifest catalog %s: %w", root.source, err)
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			if !unrestricted && !allowed[entry.Name()] {
				continue
			}
			src := filepath.Join(root.source, entry.Name(), root.file)
			if _, err := os.Stat(src); os.IsNotExist(err) {
				continue
			} else if err != nil {
				return nil, fmt.Errorf("stat manifest catalog entry %s: %w", src, err)
			}
			dst := filepath.Join(bundleDir, "catalog", root.dest, entry.Name(), root.file)
			if err := p.fileOps.CopyFile(src, dst); err != nil {
				return nil, fmt.Errorf("copy manifest catalog entry %s: %w", src, err)
			}
			copied = append(copied, dst)
		}
	}
	// Identify this as a shipped manifest catalog without copying the whole
	// repository contract into an application bundle.
	marker := filepath.Join(repoRoot, "packages", "cli-core", "agentcatalog", "harness", "catalog-marker.json")
	if _, err := os.Stat(marker); err != nil {
		return nil, fmt.Errorf("stat harness catalog marker: %w", err)
	}
	destination := filepath.Join(bundleDir, "catalog", filepath.FromSlash(harnesscatalog.CatalogRootMarkerPath))
	if err := p.fileOps.CopyFile(marker, destination); err != nil {
		return nil, fmt.Errorf("copy harness catalog marker: %w", err)
	}
	copied = append(copied, destination)
	return copied, nil
}

func catalogRequirementFilter(requirements []string, category string) (map[string]bool, bool) {
	if len(requirements) == 0 {
		return nil, true
	}
	root := filepath.Join("catalog", filepath.FromSlash(category))
	allowed := map[string]bool{}
	for _, raw := range requirements {
		requirement := filepath.Clean(filepath.FromSlash(raw))
		if requirement == root {
			return nil, true
		}
		prefix := root + string(filepath.Separator)
		if strings.HasPrefix(requirement, prefix) {
			name := strings.TrimPrefix(requirement, prefix)
			if name != "" && !strings.ContainsRune(name, filepath.Separator) {
				allowed[name] = true
			}
		}
	}
	return allowed, false
}

// stageServiceBinaries resolves or compiles binaries for a single service across all requested platforms,
// then copies them into the bundle directory. Returns the list of copied destination paths.
func (p *DefaultPackager) stageServiceBinaries(svc bundlemanifest.Service, platforms []string, bundleDir, manifestRoot, appAbs string, peerSourceRoots ...string) ([]string, error) {
	copied, _, err := p.stageServiceBinariesDetailed(svc, platforms, bundleDir, manifestRoot, appAbs, peerSourceRoots...)
	return copied, err
}

func (p *DefaultPackager) stageServiceBinariesDetailed(svc bundlemanifest.Service, platforms []string, bundleDir, manifestRoot, appAbs string, peerSourceRoots ...string) ([]string, map[string]string, error) {
	var copied []string
	staged := make(map[string]string, len(platforms))
	for _, platform := range platforms {
		bin, ok := p.platform.ResolveBinaryForPlatform(svc, platform)
		var src string

		if ok {
			// Try to resolve existing binary
			resolved, err := resolveManifestPath(p.fileOps, manifestRoot, bin.Path)
			if err != nil {
				return nil, nil, fmt.Errorf("resolve binary for %s: %w", svc.ID, err)
			}
			if _, statErr := os.Stat(resolved); statErr == nil && !rebuildGoService(svc) {
				src = resolved
			}
		}

		// Declared Go services always build from source, even if an older
		// binary exists. Never fall back to that file when compilation fails.
		if src == "" {
			if svc.Build == nil {
				if !ok {
					return nil, nil, fmt.Errorf("service %s missing binary for %s and no build config", svc.ID, platform)
				}
				return nil, nil, fmt.Errorf("service %s binary not found at %s and no build config", svc.ID, bin.Path)
			}

			// Compile the service binary (source dirs are relative to scenario root, not manifest)
			compileRoot := appAbs
			if len(peerSourceRoots) > 0 && strings.HasPrefix(filepath.ToSlash(svc.Build.SourceDir), "peers/") {
				compileRoot = peerSourceRoots[0]
			}
			compiledPath, err := p.serviceCompiler.Compile(svc, platform, compileRoot)
			if err != nil {
				return nil, nil, fmt.Errorf("compile binary for %s (%s): %w", svc.ID, platform, err)
			}
			src = compiledPath
			// Node bundles are assembled as a directory so their launcher,
			// dist/, and production dependencies travel together. The runtime
			// manifest must point at the executable launcher inside that
			// directory, never at the directory itself.
			if info, statErr := os.Stat(compiledPath); statErr == nil && info.IsDir() {
				launcher := filepath.Join(compiledPath, "run.sh")
				if platformHasWindowsSuffix(platform) {
					launcher = filepath.Join(compiledPath, "run.cmd")
				}
				if _, launcherErr := os.Stat(launcher); launcherErr != nil {
					return nil, nil, fmt.Errorf("service %s compiled directory has no launcher: %w", svc.ID, launcherErr)
				}
				src = launcher
				compiledPath = launcher
			}

			// Update the manifest path whenever compilation supplied the binary.
			// This also repairs stale directory-shaped paths from older manifests.
			if !ok || filepath.Ext(compiledPath) == ".sh" || filepath.Ext(compiledPath) == ".cmd" {
				if svc.Binaries == nil {
					svc.Binaries = make(map[string]bundlemanifest.Binary)
				}
				relPath, _ := filepath.Rel(manifestRoot, compiledPath)
				svc.Binaries[platform] = bundlemanifest.Binary{Path: relPath}
				bin = svc.Binaries[platform]
			}
		}

		// Normalize the destination path by stripping any parent directory traversal
		dstPath := p.fileOps.NormalizeBundlePath(bin.Path)
		dst, err := resolveBundlePath(p.fileOps, bundleDir, dstPath)
		if err != nil {
			return nil, nil, fmt.Errorf("stage binary for %s: %w", svc.ID, err)
		}
		if err := p.fileOps.CopyPath(src, dst); err != nil {
			return nil, nil, fmt.Errorf("copy binary for %s: %w", svc.ID, err)
		}
		copied = append(copied, dst)
		staged[serviceArtifactID(svc.ID, platform)] = dst
	}
	return copied, staged, nil
}

func platformHasWindowsSuffix(platform string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(platform)), "win")
}

// stageServiceAssets copies all declared assets for a single service into the bundle directory.
func (p *DefaultPackager) stageServiceAssets(svc bundlemanifest.Service, bundleDir, manifestRoot string, appRoots ...string) ([]string, error) {
	var copied []string
	for _, asset := range svc.Assets {
		src, err := resolveManifestPath(p.fileOps, manifestRoot, asset.Path)
		if err != nil || !pathExists(src) {
			for _, appRoot := range appRoots {
				candidate := filepath.Join(appRoot, asset.Path)
				if pathExists(candidate) {
					if err := ensureResolvedPathWithin(appRoot, candidate, "scenario"); err != nil {
						return nil, fmt.Errorf("resolve asset %s: %w", asset.Path, err)
					}
					src = candidate
					err = nil
					break
				}
			}
			if err != nil || !pathExists(src) {
				if err == nil {
					err = os.ErrNotExist
				}
				return nil, fmt.Errorf("resolve asset %s: %w", asset.Path, err)
			}
		}
		assetDstPath := p.fileOps.NormalizeBundlePath(asset.Path)
		dst, err := resolveBundlePath(p.fileOps, bundleDir, assetDstPath)
		if err != nil {
			return nil, fmt.Errorf("stage asset %s: %w", asset.Path, err)
		}
		if err := p.fileOps.CopyPath(src, dst); err != nil {
			return nil, fmt.Errorf("copy asset %s: %w", asset.Path, err)
		}
		copied = append(copied, dst)
	}
	for _, assetDir := range svc.AssetDirs {
		src, err := resolveManifestPath(p.fileOps, manifestRoot, assetDir)
		if err != nil || !pathExists(src) {
			for _, appRoot := range appRoots {
				candidate := filepath.Join(appRoot, assetDir)
				if pathExists(candidate) {
					if err := ensureResolvedPathWithin(appRoot, candidate, "scenario"); err != nil {
						return nil, fmt.Errorf("resolve asset directory %s: %w", assetDir, err)
					}
					src = candidate
					err = nil
					break
				}
			}
			if err != nil || !pathExists(src) {
				if err == nil {
					err = os.ErrNotExist
				}
				return nil, fmt.Errorf("resolve asset directory %s: %w", assetDir, err)
			}
		}
		dstPath := p.fileOps.NormalizeBundlePath(assetDir)
		dst, err := resolveBundlePath(p.fileOps, bundleDir, dstPath)
		if err != nil {
			return nil, fmt.Errorf("stage asset directory %s: %w", assetDir, err)
		}
		if err := p.fileOps.CopyPath(src, dst); err != nil {
			return nil, fmt.Errorf("copy asset directory %s: %w", assetDir, err)
		}
		copied = append(copied, dst)
	}
	return copied, nil
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// stageCLIHelpers stages CLI helper binaries for each requested platform.
func (p *DefaultPackager) stageCLIHelpers(platforms []string, bundleDir string) error {
	for _, platform := range platforms {
		runtimePlatform := p.platform.NormalizeRuntime(platform)
		if err := p.cliStager.Stage(bundleDir, runtimePlatform); err != nil {
			return fmt.Errorf("stage CLI helpers: %w", err)
		}
	}
	return nil
}

// buildRuntimes preserves standalone runtimectl for legacy bundles. Catalog
// bundles include its commands in the runtime behind the native bin/vrooli.
// Returns the runtime binary paths map and the list of all copied paths.
func (p *DefaultPackager) buildRuntimes(platforms []string, bundleDir string, standaloneControl bool) (map[string]string, []string, error) {
	runtimeDir, err := p.runtimeResolver.Resolve()
	if err != nil {
		return nil, nil, err
	}

	runtimeBinaries := map[string]string{}
	var copied []string
	for _, platform := range platforms {
		runtimePlatform := p.platform.NormalizeRuntime(platform)
		goos, goarch, err := p.platform.ParseKey(runtimePlatform)
		if err != nil {
			return nil, nil, err
		}
		outDir := filepath.Join(bundleDir, "runtime", runtimePlatform)
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return nil, nil, fmt.Errorf("create runtime dir: %w", err)
		}

		runtimePath := filepath.Join(outDir, p.platform.RuntimeBinaryName(goos))
		if err := p.runtimeBuilder.Build(runtimeDir, runtimePath, goos, goarch, "runtime"); err != nil {
			return nil, nil, fmt.Errorf("build runtime (%s): %w", platform, err)
		}
		runtimeBinaries[platform] = runtimePath

		if standaloneControl {
			runtimectlPath := filepath.Join(outDir, p.platform.RuntimeCtlBinaryName(goos))
			if err := p.runtimeBuilder.Build(runtimeDir, runtimectlPath, goos, goarch, "runtimectl"); err == nil {
				copied = append(copied, runtimectlPath)
			}

		}
		copied = append(copied, runtimePath)
	}
	return runtimeBinaries, copied, nil
}

// validateManifestForPlatforms validates a manifest has required binaries or build config for all platforms.
func (p *DefaultPackager) validateManifestForPlatforms(m *bundlemanifest.Manifest, platforms []string) error {
	_, _, err := p.planPlatformMatrix(m, platforms, "")
	return err
}

func validateEmbeddedPeerServices(m *bundlemanifest.Manifest) error {
	for _, peer := range append(append([]bundlemanifest.Peer(nil), m.Peers...), m.ProgramBindingPeers...) {
		if peer.BundlePolicy != "embed" {
			continue
		}
		prefix := peer.Scenario + "--"
		found := false
		for _, service := range m.Services {
			if strings.HasPrefix(service.ID, prefix) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("required embedded peer %s has no bundled services", peer.Scenario)
		}
	}
	return nil
}

// Helper functions

// UI binaries describe the same static entry point on every platform.
// Use the confined asset transfer once and verify the bytes actually staged.
func (p *DefaultPackager) stageUIService(svc bundlemanifest.Service, appPath, bundleDir, manifestRoot string, additionalRoots ...string) ([]string, error) {
	declared := make(map[string]bool, len(svc.Assets))
	for _, asset := range svc.Assets {
		declared[asset.Path] = true
	}
	for _, bin := range svc.Binaries {
		if bin.Path != "" && !declared[bin.Path] {
			svc.Assets = append(svc.Assets, bundlemanifest.Asset{Path: bin.Path})
			declared[bin.Path] = true
		}
	}
	roots := append([]string{manifestRoot}, additionalRoots...)
	copied, err := p.stageServiceAssets(svc, bundleDir, appPath, roots...)
	if err != nil {
		return nil, fmt.Errorf("stage UI %s: %w", svc.ID, err)
	}
	verifier := assets.NewVerifier(bundleDir, infra.RealFileSystem{}, telemetry.NopRecorder{})
	if err := verifier.EnsureAssets(svc); err != nil {
		return nil, fmt.Errorf("verify staged UI %s: %w", svc.ID, err)
	}
	if svc.DistRoot != "" && svc.DistRoot != "." && len(svc.AssetDirs) == 0 && len(svc.Assets) > 0 {
		root, err := resolveManifestPath(p.fileOps, bundleDir, svc.DistRoot)
		if err != nil {
			return nil, err
		}
		if err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(bundleDir, path)
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 || !declared[filepath.ToSlash(rel)] {
				return fmt.Errorf("unexpected file in staged UI %s: %s. Use a clean staging directory", svc.ID, rel)
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return copied, nil
}

// isUIService returns true if the service type indicates a UI/frontend service.
// UI services contain pre-built static assets rather than compiled binaries,
// and are handled differently during bundling (see stageUIService).
func isUIService(serviceType string) bool {
	switch serviceType {
	case "ui", "ui-bundle", "frontend", "web":
		return true
	default:
		return false
	}
}

func collectPlatforms(m bundlemanifest.Manifest) []string {
	seen := map[string]bool{}
	for _, svc := range m.Services {
		for key := range svc.Binaries {
			seen[key] = true
		}
	}
	var out []string
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func resolveManifestPath(fileOps FileOperations, root, rel string) (string, error) {
	clean := bundlemanifest.ResolvePath(root, rel)
	if !fileOps.WithinBase(root, clean) {
		return "", fmt.Errorf("path escapes manifest root: %s", rel)
	}
	if err := ensureResolvedPathWithin(root, clean, "manifest"); err != nil {
		return "", fmt.Errorf("path escapes manifest root through symlink: %s: %w", rel, err)
	}
	return clean, nil
}

func ensureResolvedPathWithin(root, target, label string) error {
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("resolve %s root: %w", label, err)
	}
	resolvedTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		// Missing paths are reported by the caller. There cannot be a copied
		// symlink target unless the complete path resolves.
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("resolve source path: %w", err)
	}
	if !pathWithin(resolvedRoot, resolvedTarget) {
		return fmt.Errorf("resolved path %s is outside %s root %s", resolvedTarget, label, resolvedRoot)
	}
	return nil
}

func resolveBundlePath(fileOps FileOperations, root, rel string) (string, error) {
	clean := bundlemanifest.ResolvePath(root, rel)
	if !fileOps.WithinBase(root, clean) {
		return "", fmt.Errorf("path escapes bundle root: %s", rel)
	}
	if err := os.MkdirAll(filepath.Dir(clean), 0o755); err != nil {
		return "", err
	}
	return clean, nil
}

var browserLanguage = regexp.MustCompile(`^[A-Za-z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)

// ConfigureBundlePackage reconciles the generated builder settings with the
// staged payload. Generation can run before packaging or after it in a pipeline.
func ConfigureBundlePackage(desktopPath string) error {
	pkgPath := filepath.Join(desktopPath, "package.json")

	// Skip if no package.json (Go-only scenarios, etc.)
	if _, err := os.Stat(pkgPath); os.IsNotExist(err) {
		return nil
	}

	data, err := os.ReadFile(pkgPath)
	if err != nil {
		return fmt.Errorf("read package.json: %w", err)
	}

	var pkg map[string]interface{}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return fmt.Errorf("parse package.json: %w", err)
	}

	build, _ := pkg["build"].(map[string]interface{})
	if build == nil {
		build = map[string]interface{}{}
	}

	extra, _ := build["extraResources"].([]interface{})
	if !bundleExtraExists(extra) {
		entry := map[string]interface{}{
			"from":   "bundle",
			"to":     "bundle",
			"filter": []interface{}{"**/*"},
		}
		extra = append(extra, entry)
	}
	build["extraResources"] = extra
	manifest, err := bundlemanifest.LoadManifest(filepath.Join(desktopPath, "bundle", "bundle.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect staged desktop payload: %w", err)
	}
	if manifest != nil {
		if len(manifest.ElectronLanguages) > 0 {
			for _, language := range manifest.ElectronLanguages {
				if !browserLanguage.MatchString(language) {
					return fmt.Errorf("invalid Electron locale %q", language)
				}
			}
			build["electronLanguages"] = manifest.ElectronLanguages
		}
		for _, service := range manifest.Services {
			if service.Env["PLAYWRIGHT_BROWSERS_PATH"] != "" {
				configureBrowserAppImage(pkg, build)
				break
			}
		}
	}
	pkg["build"] = build

	updated, err := json.MarshalIndent(pkg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal package.json: %w", err)
	}
	updated = append(updated, '\n')
	return os.WriteFile(pkgPath, updated, 0o644)
}

// electron-builder's legacy AppImage runtime requires libfuse2 and emits
// --no-sandbox in the desktop shortcut. The static runtime mounts via FUSE
// directly and uses the same zstd image for explicit extract-and-run.
func configureBrowserAppImage(pkg, build map[string]any) {
	section := func(name string) map[string]any {
		options, _ := build[name].(map[string]any)
		if options == nil {
			options = make(map[string]any)
			build[name] = options
		}
		return options
	}
	section("toolsets")["appimage"] = "1.0.3"
	image := section("appImage")
	image["compression"] = "zstd"
	if _, ok := image["executableArgs"]; !ok {
		image["executableArgs"] = []string{}
	}
	if name, _ := pkg["name"].(string); name != "" {
		if _, ok := pkg["desktopName"]; !ok {
			pkg["desktopName"] = name + ".desktop"
		}
		section("linux")["syncDesktopName"] = true
	}
}

func bundleExtraExists(entries []interface{}) bool {
	for _, entry := range entries {
		m, ok := entry.(map[string]interface{})
		if !ok {
			continue
		}
		from, _ := m["from"].(string)
		to, _ := m["to"].(string)
		if from == "bundle" || to == "bundle" {
			return true
		}
	}
	return false
}

// HumanReadableSize converts bytes to human-readable format.
func HumanReadableSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}
