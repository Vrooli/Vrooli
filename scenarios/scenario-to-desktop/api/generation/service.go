package generation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"scenario-to-desktop-api/bundle"
	"scenario-to-desktop-api/signing"
	"scenario-to-desktop-api/storagepaths"

	"github.com/google/uuid"

	signinggeneration "scenario-to-desktop-api/signing/generation"
)

// DefaultService is the default implementation of the generation Service.
type DefaultService struct {
	removeTemplateSnapshot func(string) error
	stagingRoot            func() (string, error)
	vrooliRoot             string
	templateDir            string
	builds                 BuildStore
	records                RecordStore
	analyzer               ScenarioAnalyzer
	iconSyncer             IconSyncer
	bundlePackager         BundlePackager
	signingStore           signingStore
	defaultSigning         func(context.Context, string) (*signing.SigningConfig, error)
	logger                 *slog.Logger
}

// signingStore is the read/write seam for a scenario's signing.json.
type signingStore interface {
	Get(ctx context.Context, scenario string) (*signing.SigningConfig, error)
	Save(ctx context.Context, scenario string, config *signing.SigningConfig) error
}

// RecordStore persists desktop app records.
type RecordStore interface {
	Upsert(record *DesktopAppRecord) error
}

// DesktopAppRecord represents a persisted desktop generation record.
type DesktopAppRecord struct {
	ID                  string
	BuildID             string
	ScenarioName        string
	AppDisplayName      string
	TemplateType        string
	Framework           string
	StrategyID          string
	Selection           *PackagingSelectionRecord
	OptimizationProfile *ElectronOptimizationProfile
	LocationMode        string
	OutputPath          string
	DestinationPath     string
	StagingPath         string
	CustomPath          string
	DeploymentMode      string
	Icon                string
}

// BundlePackager packages bundles for bundled deployment mode.
type BundlePackager interface {
	Package(outputPath, manifestPath string, platforms []string) (*BundlePackageResult, error)
}

// BundlePackageResult contains bundle packaging results.
type BundlePackageResult struct {
	BundleDir       string
	ManifestPath    string
	RuntimeBinaries []string
	TotalSizeBytes  int64
	TotalSizeHuman  string
	SizeWarning     *SizeWarning
}

// SizeWarning indicates a potential issue with bundle size.
type SizeWarning struct {
	Level   string
	Message string
}

// ServiceOption configures a DefaultService.
type ServiceOption func(*DefaultService)

// WithVrooliRoot sets the vrooli root directory.
func WithVrooliRoot(root string) ServiceOption {
	return func(s *DefaultService) {
		s.vrooliRoot = root
	}
}

// WithStagingRoot supplies the canonical staging root, including isolated test storage.
func WithStagingRoot(resolve func() (string, error)) ServiceOption {
	return func(s *DefaultService) { s.stagingRoot = resolve }
}

// WithTemplateDir sets the template directory.
func WithTemplateDir(dir string) ServiceOption {
	return func(s *DefaultService) {
		s.templateDir = dir
	}
}

// WithBuildStore sets the build store.
func WithBuildStore(store BuildStore) ServiceOption {
	return func(s *DefaultService) {
		s.builds = store
	}
}

// WithRecordStore sets the record store.
func WithRecordStore(store RecordStore) ServiceOption {
	return func(s *DefaultService) {
		s.records = store
	}
}

// WithAnalyzer sets the scenario analyzer.
func WithAnalyzer(analyzer ScenarioAnalyzer) ServiceOption {
	return func(s *DefaultService) {
		s.analyzer = analyzer
	}
}

// WithIconSyncer sets the icon syncer.
func WithIconSyncer(syncer IconSyncer) ServiceOption {
	return func(s *DefaultService) {
		s.iconSyncer = syncer
	}
}

// WithBundlePackager sets the bundle packager.
func WithBundlePackager(packager BundlePackager) ServiceOption {
	return func(s *DefaultService) {
		s.bundlePackager = packager
	}
}

// WithLogger sets the logger.
func WithLogger(logger *slog.Logger) ServiceOption {
	return func(s *DefaultService) {
		s.logger = logger
	}
}

// WithSigningStore overrides how a scenario's signing.json is read and written.
// Production uses the file repository; tests inject an in-memory store.
func WithSigningStore(store signingStore) ServiceOption {
	return func(s *DefaultService) {
		s.signingStore = store
	}
}

// WithDefaultSigningResolver overrides how the shared default signing key is
// resolved. Production uses signing.DefaultManagedLinuxConfig.
func WithDefaultSigningResolver(resolver func(context.Context, string) (*signing.SigningConfig, error)) ServiceOption {
	return func(s *DefaultService) {
		s.defaultSigning = resolver
	}
}

// NewService creates a new generation service.
func NewService(opts ...ServiceOption) *DefaultService {
	s := &DefaultService{
		logger: slog.Default(),
	}
	for _, opt := range opts {
		opt(s)
	}

	// Create default analyzer if not provided
	if s.analyzer == nil && s.vrooliRoot != "" {
		s.analyzer = NewAnalyzer(s.vrooliRoot)
	}

	// Create default icon syncer if not provided
	if s.iconSyncer == nil {
		s.iconSyncer = NewIconSyncer(s.vrooliRoot)
	}

	if s.signingStore == nil {
		s.signingStore = signing.NewFileRepository()
	}
	if s.defaultSigning == nil {
		s.defaultSigning = signing.DefaultManagedLinuxConfig
	}

	return s
}

// QueueBuild queues a desktop build and returns the initial status.
func (s *DefaultService) QueueBuild(config *DesktopConfig, metadata *ScenarioMetadata, includeMetadata bool) *BuildStatus {
	// Generation continues asynchronously after this method returns. Give the
	// worker ownership of the request so callers can safely reuse or release
	// their request object while the build is running.
	config = cloneDesktopConfigForExecution(config)
	explicitStrategy := config.StrategyID != ""
	if config.StrategyID == "" {
		config.StrategyID = DefaultStrategyID
	}
	if err := ValidateOptimizationProfile(config.StrategyID, config.OptimizationProfile); err != nil {
		return &BuildStatus{Status: "failed", ErrorLog: []string{err.Error()}, Metadata: map[string]interface{}{}}
	}
	strategy, strategyOK := PackagingStrategies().Resolve(config.StrategyID)
	if !strategyOK {
		return &BuildStatus{Status: "failed", ErrorLog: []string{fmt.Sprintf("unknown packaging strategy %q", config.StrategyID)}, Metadata: map[string]interface{}{}}
	}
	platforms := config.Platforms
	if len(platforms) == 0 {
		platforms = []string{"linux-x64"}
	}
	for _, platform := range platforms {
		if err := ValidateSelectedStrategyHostTools(config.StrategyID, platform); err != nil {
			return &BuildStatus{Status: "failed", ErrorLog: []string{err.Error()}, Metadata: map[string]interface{}{}}
		}
	}
	if config.Framework != "" && config.Framework != strategy.Shell {
		return &BuildStatus{Status: "failed", ErrorLog: []string{fmt.Sprintf("framework %q conflicts with strategy %q", config.Framework, config.StrategyID)}, Metadata: map[string]interface{}{}}
	}
	config.Framework = strategy.Shell
	override := ""
	if explicitStrategy {
		override = config.StrategyID
	}
	selection, selectionErr := ResolvePackagingSelection(s.ScenarioRoot(config.AppName), override, "")
	if selectionErr != nil {
		return &BuildStatus{Status: "failed", ErrorLog: []string{selectionErr.Error()}, Metadata: map[string]interface{}{}}
	}
	config.Selection = selection
	buildID := uuid.New().String()

	outputPath, destinationPath, pathErr := s.resolveOutputPath(config, buildID)
	config.OutputPath = outputPath

	buildStatus := &BuildStatus{
		BuildID:    buildID,
		Status:     "building",
		OutputPath: config.OutputPath,
		StartedAt:  time.Now(),
		BuildLog:   []string{},
		ErrorLog:   []string{},
		Artifacts:  map[string]string{},
		Metadata:   map[string]interface{}{},
	}

	if pathErr == nil {
		pathErr = config.ValidateNativeExtension()
	}
	if pathErr == nil && config.UpdateConfig.HasLocalFeed() && filepath.Clean(outputPath) == filepath.Clean(destinationPath) {
		// The scenario's own platforms folder is what later builds ship from, so a
		// validation feed left there reaches customers.
		pathErr = fmt.Errorf("update URL %q points at this computer and cannot be written to %s: use location mode staging for validation, or the public update URL", config.UpdateConfig.FeedURL(), destinationPath)
	}
	if pathErr != nil {
		buildStatus.Status = "failed"
		buildStatus.ErrorLog = append(buildStatus.ErrorLog, pathErr.Error())
		return buildStatus
	}

	if metadata != nil {
		buildStatus.Metadata["auto_detected"] = includeMetadata
		buildStatus.Metadata["ui_dist_path"] = metadata.UIDistPath
		buildStatus.Metadata["has_api"] = config.ServerType == "external"
		buildStatus.Metadata["category"] = metadata.Category
		buildStatus.Metadata["source_version"] = metadata.Version
	} else if includeMetadata {
		buildStatus.Metadata["auto_detected"] = true
	}
	buildStatus.Metadata["strategy_selection"] = config.Selection
	if config.OptimizationProfile != nil {
		buildStatus.Metadata["optimization_profile"] = config.OptimizationProfile
		buildStatus.Metadata["optimization_profile_identity"] = config.OptimizationProfile.Identity()
	}
	if config.LocationMode != "" {
		buildStatus.Metadata["location_mode"] = config.LocationMode
	}
	buildStatus.Metadata["destination_path"] = destinationPath

	if s.builds != nil {
		// Create the build entry first (Update only works for existing builds)
		s.builds.Create(buildID)
		// Then update with the full status including metadata
		s.builds.Update(buildID, func(status *BuildStatus) {
			status.OutputPath = buildStatus.OutputPath
			status.StartedAt = buildStatus.StartedAt
			status.BuildLog = buildStatus.BuildLog
			status.ErrorLog = buildStatus.ErrorLog
			status.Artifacts = buildStatus.Artifacts
			status.Metadata = buildStatus.Metadata
		})
	}

	// Persist record
	if s.records != nil {
		record := &DesktopAppRecord{
			ID:                  buildID,
			BuildID:             buildID,
			ScenarioName:        config.AppName,
			AppDisplayName:      config.AppDisplayName,
			TemplateType:        config.TemplateType,
			Framework:           config.Framework,
			StrategyID:          config.StrategyID,
			Selection:           config.Selection,
			OptimizationProfile: config.OptimizationProfile,
			LocationMode:        config.LocationMode,
			OutputPath:          outputPath,
			DestinationPath:     destinationPath,
			DeploymentMode:      config.DeploymentMode,
			Icon:                config.Icon,
		}
		switch config.LocationMode {
		case "temp", "staging":
			record.StagingPath = outputPath
		case "custom":
			record.CustomPath = outputPath
		}
		if err := s.records.Upsert(record); err != nil {
			s.logger.Warn("failed to persist desktop record", "error", err)
		}
	}

	go s.generateOwned(buildID, config)

	return buildStatus
}

// ValidateOptimizationProfile rejects a strategy and toggles that cannot run together.
func ValidateOptimizationProfile(strategyID string, profile *ElectronOptimizationProfile) error {
	if strategyID == OptimizedStrategyID && (profile == nil || profile.Empty()) {
		return fmt.Errorf("electron-optimized requires at least one explicit optimization toggle")
	}
	if strategyID != OptimizedStrategyID && profile != nil && !profile.Empty() {
		return fmt.Errorf("optimization toggles require the electron-optimized strategy")
	}
	return nil
}

func cloneDesktopConfigForExecution(config *DesktopConfig) *DesktopConfig {
	if config == nil {
		return nil
	}
	clone := *config
	clone.desktopCustomizationDigest = ""
	clone.Platforms = append([]string(nil), config.Platforms...)
	clone.Features = cloneInterfaceMap(config.Features)
	clone.Window = cloneInterfaceMap(config.Window)
	if config.OptimizationProfile != nil {
		profile := *config.OptimizationProfile
		clone.OptimizationProfile = &profile
	}
	clone.Styling = cloneInterfaceMap(config.Styling)
	if config.Ports != nil {
		clone.Ports = make(map[string]PortConfig, len(config.Ports))
		for key, value := range config.Ports {
			clone.Ports[key] = value
		}
	}
	if config.NativeExtension != nil {
		extension := *config.NativeExtension
		extension.Permissions = append([]string(nil), config.NativeExtension.Permissions...)
		extension.Platforms = append([]string(nil), config.NativeExtension.Platforms...)
		extension.HelperProviders = append([]HelperProvider(nil), config.NativeExtension.HelperProviders...)
		clone.NativeExtension = &extension
	}
	if config.BundleIPC != nil {
		bundleIPC := *config.BundleIPC
		clone.BundleIPC = &bundleIPC
	}
	if config.UpdateConfig != nil {
		update := *config.UpdateConfig
		if config.UpdateConfig.GitHub != nil {
			github := *config.UpdateConfig.GitHub
			update.GitHub = &github
		}
		if config.UpdateConfig.Generic != nil {
			generic := *config.UpdateConfig.Generic
			update.Generic = &generic
		}
		clone.UpdateConfig = &update
	}
	if config.CodeSigning != nil {
		signing := *config.CodeSigning
		if config.CodeSigning.Windows != nil {
			windows := *config.CodeSigning.Windows
			signing.Windows = &windows
		}
		if config.CodeSigning.MacOS != nil {
			macOS := *config.CodeSigning.MacOS
			signing.MacOS = &macOS
		}
		if config.CodeSigning.Linux != nil {
			linux := *config.CodeSigning.Linux
			signing.Linux = &linux
		}
		clone.CodeSigning = &signing
	}
	return &clone
}

func cloneInterfaceMap(values map[string]interface{}) map[string]interface{} {
	if values == nil {
		return nil
	}
	clone := make(map[string]interface{}, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}

// Generate resolves scenario-owned defaults and signing state against an owned
// copy of config, so generating for one scenario never mutates a caller's
// shared configuration for another scenario.
func (s *DefaultService) Generate(buildID string, config *DesktopConfig) {
	s.generateOwned(buildID, cloneDesktopConfigForExecution(config))
}

// generateOwned runs generation with a config already owned by this attempt.
func (s *DefaultService) generateOwned(buildID string, config *DesktopConfig) {
	defer func() {
		if r := recover(); r != nil {
			s.updateBuildStatus(buildID, func(status *BuildStatus) {
				status.Status = "failed"
				status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("Panic: %v", r))
				now := time.Now()
				status.CompletedAt = &now
			})
		}
	}()

	var artwork desktopArtwork
	err := config.ValidateNativeExtension()
	if err == nil && config.StrategyID != WailsStrategyID {
		artwork, err = s.prepareDesktopArtwork(config)
	}
	if err != nil {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, err.Error())
			now := time.Now()
			status.CompletedAt = &now
		})
		return
	}
	if err := s.prepareSigningConfig(buildID, config); err != nil {
		return
	}

	configPath, err := s.writeConfigFile(buildID, config)
	if err != nil {
		return // error already recorded in writeConfigFile
	}
	defer os.Remove(configPath)

	s.runTemplateGenerator(buildID, config, configPath, artwork)
}

// prepareSigningConfig loads and applies signing configuration if needed.
func (s *DefaultService) prepareSigningConfig(buildID string, config *DesktopConfig) error {
	scenarioName := config.sourceScenarioName()
	if config.CodeSigning == nil && scenarioName != "" {
		signingConfig, err := s.loadSigningConfig(scenarioName)
		switch {
		case err != nil:
			s.updateBuildStatus(buildID, func(status *BuildStatus) {
				status.BuildLog = append(status.BuildLog, fmt.Sprintf("Note: Could not load signing config: %v", err))
			})
		case signingConfig != nil && signingConfig.Enabled:
			config.CodeSigning = signingConfig
			s.updateBuildStatus(buildID, func(status *BuildStatus) {
				status.BuildLog = append(status.BuildLog, "Loaded signing configuration from scenario")
			})
		case signingConfig == nil:
			// No explicit scenario signing configuration. Apply the shared
			// publisher key when the credential authority holds it, so every
			// generated app is signed without per-scenario setup. An explicit
			// signing.json with enabled=false remains an opt-out.
			s.applyDefaultSigning(buildID, scenarioName, config)
		}
	}

	if config.CodeSigning == nil || !config.CodeSigning.Enabled {
		return nil
	}
	if err := s.generateSigningArtifacts(config); err != nil {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("Failed to generate signing artifacts: %v", err))
			now := time.Now()
			status.CompletedAt = &now
		})
		return err
	} else {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.BuildLog = append(status.BuildLog, "Generated signing artifacts")
		})
	}
	return nil
}

// writeConfigFile marshals config to a temp JSON file, returning the path.
// On failure it records the error in the build status and returns an error.
func (s *DefaultService) writeConfigFile(buildID string, config *DesktopConfig) (string, error) {
	configJSON, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("Failed to marshal config: %v", err))
		})
		return "", err
	}

	configPath, err := writePrivateConfigFile(configJSON)
	if err != nil {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("Failed to write config file: %v", err))
		})
		return "", err
	}
	digest := sha256.Sum256(configJSON)
	s.updateBuildStatus(buildID, func(status *BuildStatus) {
		if status.Artifacts == nil {
			status.Artifacts = make(map[string]string)
		}
		// The file is removed after this generation attempt. Retain its exact
		// byte identity without advertising a dead path or persisting its values.
		delete(status.Artifacts, "config_path")
		status.Artifacts["derived_config_sha256"] = fmt.Sprintf("%x", digest)
		status.Artifacts["derived_config_status"] = "ephemeral-not-retained"
	})
	return configPath, nil
}

// writePrivateConfigFile creates an exclusive owner-only temporary file and
// removes it if any part of the write fails.
func writePrivateConfigFile(configJSON []byte) (string, error) {
	file, err := os.CreateTemp("", "desktop-config-*.json")
	if err != nil {
		return "", err
	}
	configPath := file.Name()
	if _, err := file.Write(configJSON); err != nil {
		_ = file.Close()
		_ = os.Remove(configPath)
		return "", err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(configPath)
		return "", err
	}
	return configPath, nil
}

// runTemplateGenerator executes the Node template generator and processes the result.
func (s *DefaultService) runTemplateGenerator(buildID string, config *DesktopConfig, configPath string, artwork desktopArtwork) {
	if config.StrategyID == WailsStrategyID {
		s.runWailsProjectGenerator(buildID, config)
		return
	}
	if err := verifyTemplateGeneratorStamp(s.templateDir); err != nil {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			now := time.Now()
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, err.Error())
			status.CompletedAt = &now
		})
		return
	}
	originalHash, err := templateTreeHash(s.templateDir)
	if err != nil {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, err.Error())
			status.CompletedAt = ptrTime(time.Now())
		})
		return
	}
	snapshotDir, err := os.MkdirTemp(filepath.Dir(configPath), "template-snapshot-")
	if err != nil {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("create template snapshot failed: %v", err))
			status.CompletedAt = ptrTime(time.Now())
		})
		return
	}
	snapshotCleaned := false
	cleanupSnapshot := func() error {
		if snapshotCleaned {
			return nil
		}
		snapshotCleaned = true
		remove := s.removeTemplateSnapshot
		if remove == nil {
			remove = os.RemoveAll
		}
		if err := remove(snapshotDir); err != nil {
			return fmt.Errorf("template snapshot cleanup failed: %w", err)
		}
		return nil
	}
	// Early failures still retire their private input. Normal completion settles
	// cleanup before publishing a terminal state that a pipeline can consume.
	defer func() {
		if err := cleanupSnapshot(); err != nil {
			s.updateBuildStatus(buildID, func(status *BuildStatus) {
				status.Status = "failed"
				status.ErrorLog = append(status.ErrorLog, err.Error())
				status.CompletedAt = ptrTime(time.Now())
			})
		}
	}()
	if err := copyTemplateTree(s.templateDir, snapshotDir); err != nil {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("template snapshot failed: %v", err))
			status.CompletedAt = ptrTime(time.Now())
		})
		return
	}
	snapshotHash, err := templateTreeHash(snapshotDir)
	if err != nil {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, err.Error())
			status.CompletedAt = ptrTime(time.Now())
		})
		return
	}
	s.updateBuildStatus(buildID, func(status *BuildStatus) {
		if status.Artifacts == nil {
			status.Artifacts = make(map[string]string)
		}
		status.Artifacts["template_snapshot_hash"] = snapshotHash
	})
	templateGeneratorPath := filepath.Join(snapshotDir, "build-tools", "dist", "template-generator.js")
	cmd := exec.Command("node", templateGeneratorPath, configPath)

	output, err := cmd.CombinedOutput()
	outputStr := string(output)
	if currentHash, hashErr := templateTreeHash(s.templateDir); hashErr != nil {
		err = hashErr
	} else if currentHash != originalHash {
		err = fmt.Errorf("template tree changed during generation (snapshot %s; current %s)", snapshotHash, currentHash)
	}

	err = errors.Join(err, cleanupSnapshot())
	if err == nil {
		err = artwork.sync(config.OutputPath)
	}

	s.updateBuildStatus(buildID, func(status *BuildStatus) {
		status.BuildLog = append(status.BuildLog, outputStr)

		if err != nil {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("Generation failed: %v", err))
			status.ErrorLog = append(status.ErrorLog, outputStr)
		} else {
			status.Status = "ready"
			status.Artifacts["output_path"] = config.OutputPath
			// The generated layout flag alone cannot distinguish two scenes.
			// Record the exact inputs staged for this attempt, without rereading
			// the scenario after the template process returns.
			status.Artifacts["desktop_customization_sha256"] = config.desktopCustomizationDigest
			for name, data := range artwork {
				status.Artifacts["artwork_sha256:"+name] = fmt.Sprintf("%x", sha256.Sum256(data))
			}
			s.postGenerateSteps(config, status, artwork)
		}

		now := time.Now()
		status.CompletedAt = &now
	})
}

func ptrTime(value time.Time) *time.Time { return &value }

func copyTemplateTree(source, destination string) error {
	resolvedRoot, err := filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	return copyTemplateTreeContents(resolvedRoot, destination, resolvedRoot)
}

func copyTemplateTreeContents(source, destination, allowedRoot string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == "node_modules" {
			return fs.SkipDir
		}
		if entry.Type()&os.ModeSymlink != 0 {
			resolved, resolveErr := filepath.EvalSymlinks(path)
			if resolveErr != nil {
				return resolveErr
			}
			rel, relErr := filepath.Rel(allowedRoot, resolved)
			if relErr != nil || !filepath.IsLocal(rel) {
				return fmt.Errorf("template symlink %q resolves outside template root", path)
			}
			info, statErr := os.Stat(resolved)
			if statErr != nil {
				return statErr
			}
			relative, relErr := filepath.Rel(source, path)
			if relErr != nil {
				return relErr
			}
			target := filepath.Join(destination, relative)
			if info.IsDir() {
				return copyTemplateTreeContents(resolved, target, allowedRoot)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			data, err := os.ReadFile(resolved)
			if err != nil {
				return err
			}
			return os.WriteFile(target, data, 0o644)
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func templateTreeHash(root string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == "node_modules" {
			return fs.SkipDir
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, _ = h.Write([]byte(filepath.ToSlash(rel)))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(data)
		_, _ = h.Write([]byte{0})
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("hash template snapshot: %w", err)
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil)), nil
}

// postGenerateSteps runs icon sync, default installer artwork and bundle packaging after successful generation.
func (s *DefaultService) postGenerateSteps(config *DesktopConfig, status *BuildStatus, artwork desktopArtwork) {
	if s.iconSyncer != nil {
		if err := s.iconSyncer.SyncIcons(config.sourceScenarioName(), config.OutputPath, config.Icon, func(msg string, fields map[string]interface{}) {
			s.logger.Info(msg, "fields", fields)
		}); err != nil {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("Desktop icon: %v", err))
			return
		}
	}
	if err := ensureDefaultInstallerArtwork(s, config, artwork, status); err != nil {
		status.Status = "failed"
		status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("Default installer artwork: %v", err))
		return
	}

	if config.DeploymentMode != "bundled" {
		return
	}
	if config.BundleManifestPath == "" || s.bundlePackager == nil {
		// The pipeline stages the payload before generating the wrapper.
		// Only now does the final package.json exist.
		if err := bundle.ConfigureBundlePackage(config.OutputPath); err != nil {
			status.Status = "failed"
			status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("Configure bundled desktop: %v", err))
		}
		return
	}

	pkgResult, pkgErr := s.bundlePackager.Package(config.OutputPath, config.BundleManifestPath, config.Platforms)
	if pkgErr != nil {
		status.Status = "failed"
		status.ErrorLog = append(status.ErrorLog, fmt.Sprintf("Bundle packaging failed: %v", pkgErr))
		return
	}

	status.Metadata["bundle_dir"] = pkgResult.BundleDir
	status.Metadata["bundle_manifest"] = pkgResult.ManifestPath
	status.Metadata["runtime_binaries"] = pkgResult.RuntimeBinaries
	status.Metadata["total_size_bytes"] = pkgResult.TotalSizeBytes
	status.Metadata["total_size_human"] = pkgResult.TotalSizeHuman
	if pkgResult.SizeWarning != nil {
		status.Metadata["size_warning"] = pkgResult.SizeWarning
		status.BuildLog = append(status.BuildLog,
			fmt.Sprintf("[%s] %s", pkgResult.SizeWarning.Level, pkgResult.SizeWarning.Message))
	}
}

// GetAnalyzer returns the scenario analyzer.
func (s *DefaultService) GetAnalyzer() ScenarioAnalyzer {
	return s.analyzer
}

// StandardOutputPath returns the canonical electron output path for a scenario.
func (s *DefaultService) StandardOutputPath(appName string) string {
	return s.StandardStrategyOutputPath(appName, DefaultStrategyID)
}

func (s *DefaultService) StandardStrategyOutputPath(appName, strategyID string) string {
	name, err := StrategyOutputName(strategyID)
	if err != nil {
		return ""
	}
	return filepath.Join(s.vrooliRoot, "scenarios", appName, "platforms", name)
}

// ScenarioRoot returns the absolute path to a scenario directory.
func (s *DefaultService) ScenarioRoot(appName string) string {
	return filepath.Join(s.vrooliRoot, "scenarios", appName)
}

// updateBuildStatus updates the build status in the store.
func (s *DefaultService) updateBuildStatus(buildID string, fn func(status *BuildStatus)) {
	if s.builds == nil {
		return
	}
	s.builds.Update(buildID, fn)
}

// resolveOutputPath determines where to write the generated app.
func (s *DefaultService) resolveOutputPath(config *DesktopConfig, buildID string) (string, string, error) {
	destinationPath := s.StandardStrategyOutputPath(config.AppName, config.StrategyID)
	if destinationPath == "" {
		return "", "", fmt.Errorf("cannot resolve strategy output path for %q", config.StrategyID)
	}
	mode := config.LocationMode
	if mode == "" {
		mode = "proper"
	}

	switch mode {
	case "temp", "staging":
		if config.OutputPath != "" {
			return config.OutputPath, destinationPath, nil
		}
		path, err := s.stagingOutputPath(config.AppName, buildID)
		return path, destinationPath, err
	case "custom":
		if config.OutputPath != "" {
			return config.OutputPath, destinationPath, nil
		}
		return destinationPath, destinationPath, nil
	default: // "proper"
		if config.OutputPath != "" {
			return config.OutputPath, destinationPath, nil
		}
		return destinationPath, destinationPath, nil
	}
}

// stagingOutputPath resolves temporary outputs through the shared storage locator.
func (s *DefaultService) stagingOutputPath(appName, buildID string) (string, error) {
	resolve := s.stagingRoot
	if resolve == nil {
		locator, err := storagepaths.NewLocator()
		if err != nil {
			return "", err
		}
		resolve = locator.StagingRoot
	}
	root, err := resolve()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("staging root must be absolute")
	}
	return filepath.Join(root, appName, buildID), nil
}

// scenarioDirExists reports whether a scenario directory exists under the
// configured repository root. Without a configured root the name is not
// trustworthy, so automatic signing stays off.
func (s *DefaultService) scenarioDirExists(scenarioName string) bool {
	root := strings.TrimSpace(s.vrooliRoot)
	if root == "" || strings.TrimSpace(scenarioName) == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(root, "scenarios", scenarioName))
	return err == nil && info.IsDir()
}

// sourceScenarioName selects the scenario that owns artwork, icons and signing.
func (config *DesktopConfig) sourceScenarioName() string {
	if strings.TrimSpace(config.ScenarioName) != "" {
		return strings.TrimSpace(config.ScenarioName)
	}
	return strings.TrimSpace(config.AppName)
}

// applyDefaultSigning resolves and persists the shared publisher signing
// configuration. Absence of an available key is not a generation failure; it is
// reported so an operator can provision the key and regenerate. A persisted
// signing.json is what the build stage later reads to materialize the key.
func (s *DefaultService) applyDefaultSigning(buildID, scenarioName string, config *DesktopConfig) {
	if s.defaultSigning == nil {
		return
	}
	// Only a real scenario carries a signing config. This also keeps tests and
	// speculative generations from writing signing.json for a name that does
	// not exist in the repository.
	if !s.scenarioDirExists(scenarioName) {
		return
	}
	autoConfig, err := s.defaultSigning(context.Background(), scenarioName)
	switch {
	case err != nil:
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.BuildLog = append(status.BuildLog, fmt.Sprintf("Note: Automatic desktop signing unavailable: %v", err))
		})
		return
	case autoConfig == nil:
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.BuildLog = append(status.BuildLog,
				"Note: No shared desktop signing key is configured; this build is unsigned. Provision "+signing.DefaultSharedLogicalID+" and regenerate to sign.")
		})
		return
	}

	config.CodeSigning = autoConfig
	if saveErr := s.saveSigningConfig(scenarioName, autoConfig); saveErr != nil {
		s.updateBuildStatus(buildID, func(status *BuildStatus) {
			status.BuildLog = append(status.BuildLog,
				fmt.Sprintf("Note: Applied shared desktop signing key %s but could not persist signing.json: %v", autoConfig.Linux.GPGKeyID, saveErr))
		})
		return
	}
	fingerprint := autoConfig.Linux.GPGKeyID
	identity := autoConfig.Linux.ManagedKey.LogicalID
	s.updateBuildStatus(buildID, func(status *BuildStatus) {
		status.BuildLog = append(status.BuildLog,
			fmt.Sprintf("Applied shared desktop signing key %s (identity %s)", fingerprint, identity))
	})
}

// loadSigningConfig loads the signing configuration for a scenario.
func (s *DefaultService) loadSigningConfig(scenarioName string) (*signing.SigningConfig, error) {
	if s.signingStore == nil {
		return nil, nil
	}
	config, err := s.signingStore.Get(context.Background(), scenarioName)
	if err != nil {
		return nil, fmt.Errorf("failed to load signing config: %w", err)
	}
	return config, nil
}

// saveSigningConfig persists the signing configuration for a scenario.
func (s *DefaultService) saveSigningConfig(scenarioName string, config *signing.SigningConfig) error {
	if s.signingStore == nil {
		return fmt.Errorf("signing store is not configured")
	}
	return s.signingStore.Save(context.Background(), scenarioName, config)
}

// generateSigningArtifacts generates signing-related files in the output directory.
func (s *DefaultService) generateSigningArtifacts(config *DesktopConfig) error {
	if config.CodeSigning == nil || !config.CodeSigning.Enabled {
		return nil
	}

	outputPath := config.OutputPath
	if outputPath == "" {
		return fmt.Errorf("output path not set")
	}

	if err := os.MkdirAll(outputPath, 0o755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	if config.CodeSigning.MacOS != nil || config.CodeSigning.Linux != nil {
		opts := &signinggeneration.Options{
			OutputDir:               outputPath,
			EntitlementsPath:        "entitlements.mac.plist",
			NotarizeScriptPath:      "scripts/notarize.js",
			LinuxArtifactSignerPath: "scripts/sign-linux-artifacts.js",
		}

		generator := signinggeneration.NewGenerator(opts)
		files, err := generator.GenerateAll(config.CodeSigning)
		if err != nil {
			return fmt.Errorf("failed to generate signing artifacts: %w", err)
		}

		for relPath, content := range files {
			fullPath := relPath
			if !filepath.IsAbs(fullPath) {
				fullPath = filepath.Join(outputPath, fullPath)
			}
			fullPath = filepath.Clean(fullPath)
			relToOutput, err := filepath.Rel(outputPath, fullPath)
			if err != nil || relToOutput == ".." || strings.HasPrefix(relToOutput, ".."+string(filepath.Separator)) {
				return fmt.Errorf("generated signing artifact path escapes output directory: %s", relPath)
			}
			dir := filepath.Dir(fullPath)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("failed to create directory %s: %w", dir, err)
			}
			if err := os.WriteFile(fullPath, content, 0o644); err != nil {
				return fmt.Errorf("failed to write %s: %w", relPath, err)
			}
		}

		if config.CodeSigning.MacOS != nil && config.CodeSigning.MacOS.EntitlementsFile == "" {
			config.CodeSigning.MacOS.EntitlementsFile = "entitlements.mac.plist"
		}
	}

	return nil
}
