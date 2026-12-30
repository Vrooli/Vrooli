package generation

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"scenario-to-desktop-api/signing"
)

// mockBuildStore implements BuildStore for testing QueueBuild.
type mockBuildStore struct {
	mu          sync.RWMutex
	createCalls int
	updateCalls int
	statuses    map[string]*BuildStatus
}

func newMockBuildStore() *mockBuildStore {
	return &mockBuildStore{
		statuses: make(map[string]*BuildStatus),
	}
}

func (m *mockBuildStore) Create(buildID string) *BuildStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.createCalls++
	status := &BuildStatus{
		BuildID:   buildID,
		Status:    "building",
		StartedAt: time.Now(),
		BuildLog:  []string{},
		ErrorLog:  []string{},
		Artifacts: map[string]string{},
		Metadata:  map[string]interface{}{},
	}
	m.statuses[buildID] = status
	return status
}

func (m *mockBuildStore) Get(buildID string) (*BuildStatus, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	status, ok := m.statuses[buildID]
	if !ok {
		return nil, false
	}
	return cloneBuildStatusForTest(status), true
}

func (m *mockBuildStore) Update(buildID string, fn func(status *BuildStatus)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.updateCalls++
	if status, ok := m.statuses[buildID]; ok {
		fn(status)
	}
}

func (m *mockBuildStore) callCounts() (int, int) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.createCalls, m.updateCalls
}

func cloneBuildStatusForTest(status *BuildStatus) *BuildStatus {
	clone := *status
	clone.BuildLog = append([]string(nil), status.BuildLog...)
	clone.ErrorLog = append([]string(nil), status.ErrorLog...)
	clone.Artifacts = make(map[string]string, len(status.Artifacts))
	for key, value := range status.Artifacts {
		clone.Artifacts[key] = value
	}
	clone.Metadata = make(map[string]interface{}, len(status.Metadata))
	for key, value := range status.Metadata {
		clone.Metadata[key] = value
	}
	if status.CompletedAt != nil {
		completedAt := *status.CompletedAt
		clone.CompletedAt = &completedAt
	}
	return &clone
}

// mockRecordStore implements RecordStore for testing.
type mockRecordStore struct {
	upsertCalls int
	records     map[string]*DesktopAppRecord
}

func newMockRecordStore() *mockRecordStore {
	return &mockRecordStore{
		records: make(map[string]*DesktopAppRecord),
	}
}

func (m *mockRecordStore) Upsert(record *DesktopAppRecord) error {
	m.upsertCalls++
	m.records[record.ID] = record
	return nil
}

func TestQueueBuild_SavesBuildToStore(t *testing.T) {
	buildStore := newMockBuildStore()
	recordStore := newMockRecordStore()

	service := NewService(
		WithVrooliRoot("/tmp/vrooli"),
		WithStagingRoot(func() (string, error) { return t.TempDir(), nil }),
		WithBuildStore(buildStore),
		WithRecordStore(recordStore),
	)

	config := &DesktopConfig{
		AppName:      "test-app",
		LocationMode: "proper",
	}

	// Call QueueBuild
	result := service.QueueBuild(config, nil, false)

	// Verify build ID was returned
	if result == nil {
		t.Fatal("expected non-nil build status")
	}
	if result.BuildID == "" {
		t.Fatal("expected build ID to be set")
	}

	// Verify Create was called (this is the critical fix)
	createCalls, updateCalls := buildStore.callCounts()
	if createCalls != 1 {
		t.Errorf("expected Create to be called once, got %d calls", createCalls)
	}

	// Verify Update was called after Create to set additional fields
	if updateCalls != 1 {
		t.Errorf("expected Update to be called once, got %d calls", updateCalls)
	}

	// Verify the build can be retrieved from the store
	stored, ok := buildStore.Get(result.BuildID)
	if !ok {
		t.Fatal("expected build to be retrievable from store after QueueBuild")
	}
	if stored.BuildID != result.BuildID {
		t.Errorf("stored build ID %q doesn't match result %q", stored.BuildID, result.BuildID)
	}
	selection, ok := result.Metadata["strategy_selection"].(*PackagingSelectionRecord)
	if !ok || selection.Selected.StrategyID != DefaultStrategyID || selection.Selected.Override {
		t.Fatalf("default strategy selection not recorded: %#v", result.Metadata["strategy_selection"])
	}
}

func TestQueueBuild_SetsOutputPath(t *testing.T) {
	buildStore := newMockBuildStore()

	service := NewService(
		WithVrooliRoot("/tmp/vrooli"),
		WithStagingRoot(func() (string, error) { return t.TempDir(), nil }),
		WithBuildStore(buildStore),
	)

	config := &DesktopConfig{
		AppName:      "test-app",
		LocationMode: "proper",
	}

	result := service.QueueBuild(config, nil, false)

	// Verify output path was set
	if result.OutputPath == "" {
		t.Error("expected OutputPath to be set")
	}
	if config.OutputPath != "" {
		t.Errorf("QueueBuild must not mutate the caller config, got OutputPath %q", config.OutputPath)
	}

	// Verify it's stored in the store
	stored, ok := buildStore.Get(result.BuildID)
	if !ok {
		t.Fatal("expected build to be in store")
	}
	if stored.OutputPath != result.OutputPath {
		t.Errorf("stored OutputPath %q doesn't match result %q", stored.OutputPath, result.OutputPath)
	}
}

func TestQueueBuild_WithMetadata(t *testing.T) {
	buildStore := newMockBuildStore()

	service := NewService(
		WithVrooliRoot("/tmp/vrooli"),
		WithStagingRoot(func() (string, error) { return t.TempDir(), nil }),
		WithBuildStore(buildStore),
	)

	config := &DesktopConfig{
		AppName:      "test-app",
		ServerType:   "external",
		LocationMode: "proper",
	}

	metadata := &ScenarioMetadata{
		Name:       "test-app",
		UIDistPath: "/path/to/dist",
		Category:   "utility",
		Version:    "1.0.0",
	}

	result := service.QueueBuild(config, metadata, true)

	stored, ok := buildStore.Get(result.BuildID)
	if !ok {
		t.Fatal("expected build to be in store")
	}

	// Verify metadata was stored
	if stored.Metadata["auto_detected"] != true {
		t.Error("expected auto_detected metadata to be true")
	}
	if stored.Metadata["ui_dist_path"] != "/path/to/dist" {
		t.Errorf("expected ui_dist_path metadata, got %v", stored.Metadata["ui_dist_path"])
	}
	if stored.Metadata["category"] != "utility" {
		t.Errorf("expected category metadata, got %v", stored.Metadata["category"])
	}
}

func TestQueueBuild_PersistsRecord(t *testing.T) {
	buildStore := newMockBuildStore()
	recordStore := newMockRecordStore()

	service := NewService(
		WithVrooliRoot("/tmp/vrooli"),
		WithStagingRoot(func() (string, error) { return t.TempDir(), nil }),
		WithBuildStore(buildStore),
		WithRecordStore(recordStore),
	)

	config := &DesktopConfig{
		AppName:        "test-app",
		AppDisplayName: "Test Application",
		TemplateType:   "universal",
		Framework:      "electron",
		LocationMode:   "proper",
		DeploymentMode: "proxy",
	}

	result := service.QueueBuild(config, nil, false)

	// Verify record was persisted
	if recordStore.upsertCalls != 1 {
		t.Errorf("expected Upsert to be called once, got %d calls", recordStore.upsertCalls)
	}

	record, ok := recordStore.records[result.BuildID]
	if !ok {
		t.Fatal("expected record to be in store")
	}
	if record.ScenarioName != "test-app" {
		t.Errorf("expected scenario name 'test-app', got %q", record.ScenarioName)
	}
	if record.AppDisplayName != "Test Application" {
		t.Errorf("expected display name 'Test Application', got %q", record.AppDisplayName)
	}
	if record.StrategyID != DefaultStrategyID || record.Selection == nil || record.Selection.Selected.StrategyID != DefaultStrategyID {
		t.Fatalf("strategy selection not persisted: %+v", record)
	}
}

func TestQueueBuildRecordsExplicitStrategyOverride(t *testing.T) {
	recordStore := newMockRecordStore()
	service := NewService(WithVrooliRoot("/tmp/vrooli"), WithRecordStore(recordStore))
	result := service.QueueBuild(&DesktopConfig{AppName: "test-app", StrategyID: DefaultStrategyID}, nil, false)
	if result.Status != "building" {
		t.Fatalf("build status=%+v", result)
	}
	selection, ok := result.Metadata["strategy_selection"].(*PackagingSelectionRecord)
	if !ok || !selection.Selected.Override || selection.Selected.StrategyID != DefaultStrategyID {
		t.Fatalf("build selection=%#v", result.Metadata["strategy_selection"])
	}
	record := recordStore.records[result.BuildID]
	if record == nil || record.Selection == nil || !record.Selection.Selected.Override {
		t.Fatalf("persisted record=%+v", record)
	}
}

func TestQueueBuild_GeneratesUniqueBuildIDs(t *testing.T) {
	buildStore := newMockBuildStore()

	service := NewService(
		WithVrooliRoot("/tmp/vrooli"),
		WithStagingRoot(func() (string, error) { return t.TempDir(), nil }),
		WithBuildStore(buildStore),
	)

	config := &DesktopConfig{
		AppName:      "test-app",
		LocationMode: "proper",
	}

	// Generate multiple builds
	ids := make(map[string]bool)
	for i := 0; i < 100; i++ {
		result := service.QueueBuild(config, nil, false)
		if ids[result.BuildID] {
			t.Errorf("duplicate build ID generated: %s", result.BuildID)
		}
		ids[result.BuildID] = true
	}

	// Verify we got 100 unique IDs
	if len(ids) != 100 {
		t.Errorf("expected 100 unique IDs, got %d", len(ids))
	}
}

func TestQueueBuild_LocationModes(t *testing.T) {
	tests := []struct {
		name          string
		locationMode  string
		expectStaging bool
	}{
		{"proper mode", "proper", false},
		{"temp mode", "temp", true},
		{"staging mode", "staging", true},
		{"custom mode", "custom", false},
		{"empty defaults to proper", "", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			buildStore := newMockBuildStore()
			recordStore := newMockRecordStore()

			service := NewService(
				WithVrooliRoot("/tmp/vrooli"),
				WithStagingRoot(func() (string, error) { return t.TempDir(), nil }),
				WithBuildStore(buildStore),
				WithRecordStore(recordStore),
			)

			config := &DesktopConfig{
				AppName:      "test-app",
				LocationMode: tc.locationMode,
			}

			result := service.QueueBuild(config, nil, false)

			record := recordStore.records[result.BuildID]
			if record == nil {
				t.Fatal("expected record to be created")
			}

			if tc.expectStaging {
				if record.StagingPath == "" {
					t.Error("expected StagingPath to be set for temp/staging mode")
				}
			}
		})
	}
}

func TestQueueBuild_NilBuildStore(t *testing.T) {
	// Verify QueueBuild works even without a build store
	service := NewService(
		WithVrooliRoot("/tmp/vrooli"),
		WithStagingRoot(func() (string, error) { return t.TempDir(), nil }),
	)

	config := &DesktopConfig{
		AppName:      "test-app",
		LocationMode: "proper",
	}

	// Should not panic
	result := service.QueueBuild(config, nil, false)

	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if result.BuildID == "" {
		t.Error("expected build ID even without store")
	}
}

func TestNewService_Defaults(t *testing.T) {
	service := NewService()

	if service == nil {
		t.Fatal("expected service to be created")
	}
	if service.logger == nil {
		t.Error("expected default logger to be set")
	}
}

func TestNewService_WithOptions(t *testing.T) {
	buildStore := newMockBuildStore()
	recordStore := newMockRecordStore()

	service := NewService(
		WithVrooliRoot("/custom/root"),
		WithTemplateDir("/custom/templates"),
		WithBuildStore(buildStore),
		WithRecordStore(recordStore),
	)

	if service.vrooliRoot != "/custom/root" {
		t.Errorf("expected vrooliRoot '/custom/root', got %q", service.vrooliRoot)
	}
	if service.templateDir != "/custom/templates" {
		t.Errorf("expected templateDir '/custom/templates', got %q", service.templateDir)
	}
}

func TestStandardOutputPath(t *testing.T) {
	service := NewService(
		WithVrooliRoot("/home/user/vrooli"),
	)

	path := service.StandardOutputPath("my-scenario")
	expected := "/home/user/vrooli/scenarios/my-scenario/platforms/electron"

	if path != expected {
		t.Errorf("expected %q, got %q", expected, path)
	}
}

func TestScenarioRoot(t *testing.T) {
	service := NewService(
		WithVrooliRoot("/home/user/vrooli"),
	)

	path := service.ScenarioRoot("my-scenario")
	expected := "/home/user/vrooli/scenarios/my-scenario"

	if path != expected {
		t.Errorf("expected %q, got %q", expected, path)
	}
}

type recordingIconSyncer struct {
	err   error
	calls int
}

func (s *recordingIconSyncer) SyncIcons(_ string, _ string, _ string, _ func(string, map[string]interface{})) error {
	s.calls++
	return s.err
}

type recordingBundlePackager struct {
	result *BundlePackageResult
	err    error
	calls  int
}

func (p *recordingBundlePackager) Package(_ string, _ string, _ []string) (*BundlePackageResult, error) {
	p.calls++
	return p.result, p.err
}

func TestPostGenerateStepsAppliesPreStagedAppImageSettings(t *testing.T) {
	// The pipeline runs bundle before generate. The wrapper service has
	// no packager to call again, and the generator has just written these
	// defaults over anything the earlier bundle stage could have selected.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bundle"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "bundle", "bundle.json")
	if err := os.WriteFile(manifest, []byte(`{"services":[{"id":"api","env":{"PLAYWRIGHT_BROWSERS_PATH":"resources/managed-browser"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(dir, "package.json")
	const defaults = `{"name":"device-control-desktop","build":{"appImage":{"license":null},"extraResources":[{"from":"bundle","to":"bundle"}]}}`
	if err := os.WriteFile(pkg, []byte(defaults), 0o600); err != nil {
		t.Fatal(err)
	}
	status := &BuildStatus{Status: "ready"}
	config := &DesktopConfig{DeploymentMode: "bundled", OutputPath: dir, BundleManifestPath: manifest, Platforms: []string{"linux"}}
	service := &DefaultService{}
	service.postGenerateSteps(config, status, nil)
	var output struct {
		DesktopName string
		Build       struct {
			Toolsets map[string]string
			AppImage struct {
				Compression    string
				ExecutableArgs []string
			}
			ExtraResources []any
		}
	}
	data, err := os.ReadFile(pkg)
	if err != nil || json.Unmarshal(data, &output) != nil {
		t.Fatalf("missing generated metadata: %v", err)
	}
	if status.Status != "ready" || output.Build.Toolsets["appimage"] != "1.0.3" ||
		output.DesktopName != "device-control-desktop.desktop" || output.Build.AppImage.Compression != "zstd" ||
		output.Build.AppImage.ExecutableArgs == nil || len(output.Build.AppImage.ExecutableArgs) != 0 || len(output.Build.ExtraResources) != 1 {
		t.Fatalf("generated wrapper lost staged Linux startup policy: %s", data)
	}
	if err := os.WriteFile(manifest, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	service.postGenerateSteps(config, status, nil)
	if status.Status != "failed" {
		t.Fatal("malformed staged manifest was ignored")
	}
}

func TestPostGenerateStepsRejectsIconFailureBeforePackaging(t *testing.T) {
	iconSyncer := &recordingIconSyncer{err: errors.New("icon unavailable")}
	packager := &recordingBundlePackager{result: &BundlePackageResult{
		BundleDir: "bundle", ManifestPath: "bundle.json", RuntimeBinaries: []string{"runtime"}, TotalSizeBytes: 42, TotalSizeHuman: "42 B",
		SizeWarning: &SizeWarning{Level: "warn", Message: "large bundle"},
	}}
	service := NewService(WithIconSyncer(iconSyncer), WithBundlePackager(packager))
	status := &BuildStatus{Status: "ready", Metadata: map[string]interface{}{}, BuildLog: []string{}}
	service.postGenerateSteps(&DesktopConfig{ScenarioName: "demo", OutputPath: "out", DeploymentMode: "bundled", BundleManifestPath: "bundle.json", Platforms: []string{"linux"}}, status, nil)
	if iconSyncer.calls != 1 || packager.calls != 0 || status.Status != "failed" || !strings.Contains(strings.Join(status.ErrorLog, " "), "icon unavailable") {
		t.Fatalf("invalid icon passed: %#v", status)
	}
	iconSyncer.err = nil
	status = &BuildStatus{Status: "ready", Metadata: map[string]interface{}{}}
	service.postGenerateSteps(&DesktopConfig{DeploymentMode: "bundled", BundleManifestPath: "bundle.json"}, status, nil)
	if iconSyncer.calls != 2 || packager.calls != 1 || status.Status != "ready" || status.Metadata["bundle_dir"] != "bundle" {
		t.Fatalf("post generation status = %#v; icon=%d package=%d", status, iconSyncer.calls, packager.calls)
	}

	packager.err = errors.New("package failed")
	failed := &BuildStatus{Status: "ready", Metadata: map[string]interface{}{}}
	service.postGenerateSteps(&DesktopConfig{DeploymentMode: "bundled", BundleManifestPath: "bundle.json"}, failed, nil)
	if failed.Status != "failed" || len(failed.ErrorLog) != 1 {
		t.Fatalf("bundle failure status = %#v", failed)
	}
}

func TestWriteConfigFileProducesInspectableJSON(t *testing.T) {
	builds := newMockBuildStore()
	builds.Create("build")
	service := NewService(WithBuildStore(builds))
	path, err := service.writeConfigFile("build", &DesktopConfig{AppName: "demo", Features: map[string]interface{}{"offline": true}})
	if err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"app_name": "demo"`) {
		t.Fatalf("config content = %s, %v", data, err)
	}
	if filepath.Dir(path) != os.TempDir() || !strings.HasPrefix(filepath.Base(path), "desktop-config-") || strings.Contains(filepath.Base(path), "build") {
		t.Fatalf("config path is not a confined opaque temporary file: %q", path)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config file mode = %v, %v; want owner-only 0600", info, err)
	}
	status, ok := builds.Get("build")
	if !ok {
		t.Fatal("build status missing")
	}
	wantDigest := fmt.Sprintf("%x", sha256.Sum256(data))
	if status.Artifacts["derived_config_sha256"] != wantDigest || status.Artifacts["derived_config_status"] != "ephemeral-not-retained" {
		t.Fatalf("derived config evidence = %#v, want actual-byte digest %s and ephemeral disposition", status.Artifacts, wantDigest)
	}
	if _, exists := status.Artifacts["config_path"]; exists {
		t.Fatal("temporary config advertised as a reusable artifact")
	}
}

func TestGenerateRecordsTemplateGeneratorSuccessAndFailure(t *testing.T) {
	builds := newMockBuildStore()
	iconSyncer := &recordingIconSyncer{}
	templateDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(templateDir, "build-tools", "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(templateDir, "build-tools", "dist", "template-generator.js"), []byte("// fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	buildTools := filepath.Join(templateDir, "build-tools")
	for name, contents := range map[string]string{"package.json": "{}\n", "tsconfig.json": "{}\n"} {
		if err := os.WriteFile(filepath.Join(buildTools, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	inputHash, err := templateGeneratorInputsHash(buildTools)
	if err != nil {
		t.Fatal(err)
	}
	stamp, err := json.Marshal(templateGeneratorBuildStamp{Schema: "scenario-to-desktop-template-generator-build-v1", InputsHash: inputHash})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(buildTools, "dist", ".build-stamp.json"), stamp, 0o644); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	writeNodeFixture(t, binDir, "printf 'generated %s\\n' \"$1\"")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	service := NewService(WithTemplateDir(templateDir), WithBuildStore(builds), WithIconSyncer(iconSyncer))
	builds.Create("success")
	output := t.TempDir()
	service.Generate("success", &DesktopConfig{ScenarioName: "demo", AppName: "demo", OutputPath: output})
	status, ok := builds.Get("success")
	if !ok || status.Status != "ready" || status.Artifacts["output_path"] != output || status.CompletedAt == nil || iconSyncer.calls != 1 {
		t.Fatalf("successful generation status = %#v; icon calls=%d", status, iconSyncer.calls)
	}
	if _, exists := status.Artifacts["config_path"]; exists {
		t.Fatal("completed generation retained a dead temporary input path")
	}
	if status.Artifacts["derived_config_status"] != "ephemeral-not-retained" || len(status.Artifacts["derived_config_sha256"]) != 64 {
		t.Fatalf("derived input evidence missing: %#v", status.Artifacts)
	}
	if _, err := os.Stat(filepath.Join(os.TempDir(), "desktop-config-success.json")); !os.IsNotExist(err) {
		t.Fatalf("predictable temporary input path exists: %v", err)
	}
	if !strings.Contains(strings.Join(status.BuildLog, "\n"), "generated") {
		t.Fatalf("generator output was not retained: %#v", status.BuildLog)
	}

	failureBinDir := t.TempDir()
	writeNodeFixture(t, failureBinDir, "echo generator-failed >&2; exit 7")
	t.Setenv("PATH", failureBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	builds.Create("failed")
	service.Generate("failed", &DesktopConfig{ScenarioName: "demo", AppName: "demo", OutputPath: output})
	status, ok = builds.Get("failed")
	if !ok || status.Status != "failed" || status.CompletedAt == nil || len(status.ErrorLog) < 2 || !strings.Contains(strings.Join(status.ErrorLog, "\n"), "generator-failed") {
		t.Fatalf("failed generation status = %#v", status)
	}
	if _, exists := status.Artifacts["config_path"]; exists {
		t.Fatal("failed generation retained a dead input path")
	}
	if status.Artifacts["derived_config_status"] != "ephemeral-not-retained" || len(status.Artifacts["derived_config_sha256"]) != 64 {
		t.Fatalf("failed generation lost input identity: %#v", status.Artifacts)
	}

}

func TestGenerateSigningArtifactsIsNoOpWhenDisabledAndWritesMacOSFiles(t *testing.T) {
	service := NewService()
	if err := service.generateSigningArtifacts(&DesktopConfig{}); err != nil {
		t.Fatalf("disabled signing generated an error: %v", err)
	}
	if err := service.generateSigningArtifacts(&DesktopConfig{CodeSigning: &signing.SigningConfig{Enabled: true}}); err == nil || !strings.Contains(err.Error(), "output path not set") {
		t.Fatalf("missing output path error = %v", err)
	}
	output := t.TempDir()
	config := &DesktopConfig{OutputPath: output, CodeSigning: &signing.SigningConfig{
		Enabled: true,
		MacOS:   &signing.MacOSSigningConfig{},
	}}
	if err := service.generateSigningArtifacts(config); err != nil {
		t.Fatalf("generate macOS signing artifacts: %v", err)
	}
	if config.CodeSigning.MacOS.EntitlementsFile != "entitlements.mac.plist" {
		t.Fatalf("default entitlements path = %q", config.CodeSigning.MacOS.EntitlementsFile)
	}
	if _, err := os.Stat(filepath.Join(output, "entitlements.mac.plist")); err != nil {
		t.Fatalf("entitlements artifact missing: %v", err)
	}
}

func TestGenerateSigningArtifactsWritesLinuxSignerHook(t *testing.T) {
	output := t.TempDir()
	config := &DesktopConfig{OutputPath: output, CodeSigning: &signing.SigningConfig{
		Enabled: true,
		Linux:   &signing.LinuxSigningConfig{GPGKeyID: "ABC123"},
	}}
	if err := NewService().generateSigningArtifacts(config); err != nil {
		t.Fatalf("generate Linux signing artifacts: %v", err)
	}
	if _, err := os.Stat(filepath.Join(output, "scripts", "sign-linux-artifacts.js")); err != nil {
		t.Fatalf("Linux signer hook missing: %v", err)
	}
}

func TestPrepareSigningConfigFailsClosedWhenLinuxSignerCannotBeGenerated(t *testing.T) {
	builds := newMockBuildStore()
	builds.Create("linux-invalid")
	service := NewService(WithBuildStore(builds))
	if err := service.prepareSigningConfig("linux-invalid", &DesktopConfig{
		OutputPath: t.TempDir(),
		CodeSigning: &signing.SigningConfig{
			Enabled: true,
			Linux:   &signing.LinuxSigningConfig{},
		},
	}); err == nil {
		t.Fatal("expected invalid Linux signing configuration to fail")
	}
	status, ok := builds.Get("linux-invalid")
	if !ok || status.Status != "failed" || len(status.ErrorLog) == 0 {
		t.Fatalf("signing failure was not terminal: %#v", status)
	}
}

func writeNodeFixture(t *testing.T, directory, body string) {
	t.Helper()
	path := filepath.Join(directory, "node")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestQueueBuildFailsWhenStagingResolutionFails(t *testing.T) {
	service := NewService(WithStagingRoot(func() (string, error) { return "", errors.New("storage unavailable") }))
	status := service.QueueBuild(&DesktopConfig{AppName: "app", LocationMode: "staging"}, nil, false)
	if status.Status != "failed" || status.OutputPath != "" || len(status.ErrorLog) == 0 {
		t.Fatalf("status=%+v", status)
	}
}

func TestHasLocalFeed(t *testing.T) {
	generic := func(url string) *UpdateConfig {
		return &UpdateConfig{Provider: "generic", Generic: &GenericUpdateConfig{URL: url}}
	}
	for name, tc := range map[string]struct {
		config *UpdateConfig
		want   bool
	}{
		"unset":            {nil, false},
		"public":           {generic("https://example.com/api/v1/updates/app"), false},
		"private network":  {generic("http://192.168.1.4/updates/app"), false},
		"lookalike domain": {generic("https://localhost.example.com/updates/app"), false},
		"ipv4 loopback":    {generic("http://127.0.0.1:39565/api/v1/updates/app"), true},
		"ipv6 loopback":    {generic("http://[::1]:8080/updates/app"), true},
		"localhost":        {generic("http://LOCALHOST:8080/updates/app"), true},
		"default provider": {&UpdateConfig{Generic: &GenericUpdateConfig{URL: "http://127.0.0.1/app"}}, true},
		"updates disabled": {&UpdateConfig{Provider: "none", Generic: &GenericUpdateConfig{URL: "http://127.0.0.1/app"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := tc.config.HasLocalFeed(); got != tc.want {
				t.Fatalf("HasLocalFeed() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestQueueBuildKeepsLocalUpdateFeedOutOfScenarioSource(t *testing.T) {
	local := "http://127.0.0.1:39565/api/v1/updates/app"
	for name, tc := range map[string]struct {
		mode, url string
		refused   bool
	}{
		"scenario folder by default": {"", local, true},
		"scenario folder":            {"proper", local, true},
		"custom without a path":      {"custom", local, true},
		"staging":                    {"staging", local, false},
		"public feed":                {"proper", "https://example.com/api/v1/updates/app", false},
	} {
		t.Run(name, func(t *testing.T) {
			staging := t.TempDir()
			service := NewService(WithVrooliRoot(t.TempDir()), WithStagingRoot(func() (string, error) { return staging, nil }))
			status := service.QueueBuild(&DesktopConfig{AppName: "app", LocationMode: tc.mode, UpdateConfig: &UpdateConfig{Provider: "generic", Generic: &GenericUpdateConfig{URL: tc.url}}}, nil, false)
			refused := status.Status == "failed" && len(status.ErrorLog) == 1 && strings.Contains(status.ErrorLog[0], "points at this computer")
			if refused != tc.refused {
				t.Fatalf("refused=%v, want %v; status=%+v", refused, tc.refused, status)
			}
		})
	}
}

func TestQueueBuildExposesTypedNativeExtensionCompatibilityReason(t *testing.T) {
	status := NewService().QueueBuild(&DesktopConfig{
		AppName:    "example",
		OutputPath: t.TempDir(),
		Framework:  "electron",
		Platforms:  []string{"windows-arm64"},
		NativeExtension: &NativeExtension{
			Version:     1,
			Module:      "presentation",
			Permissions: []string{"window.presentation"},
			Platforms:   []string{"linux"},
		},
	}, nil, false)
	if status.Status != "failed" || len(status.ErrorLog) != 1 || !strings.Contains(status.ErrorLog[0], "NATIVE_EXTENSION_TARGET_UNSUPPORTED") {
		t.Fatalf("status=%+v", status)
	}
}
