package sourcebuild

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

const testScenario = "demo"

func gitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.test",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.test",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func makeRepo(t *testing.T, root, scenario, version, marker string) (string, string) {
	t.Helper()
	repo := filepath.Join(root, "fixture-repo")
	manifest := `{"version":"` + version + `","service":{"name":"` + scenario + `","license":"MIT"},"components":{"api":{"role":"api","build":{"kind":"go_module","dir":"api"},"run":{"argv":["{{bin.api}}"]}}}}`
	writeTestFile(t, filepath.Join(repo, "scenarios", scenario, ".vrooli", "service.json"), manifest)
	writeTestFile(t, filepath.Join(repo, "scenarios", scenario, "MARKER"), marker)
	writeTestFile(t, filepath.Join(repo, "scenarios", scenario, "ui", "index.html"), "<html></html>")
	gitCmd(t, repo, "init", "-q")
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "fixture "+marker)
	return repo, gitCmd(t, repo, "rev-parse", "HEAD")
}

func commitMarker(t *testing.T, repo, scenario, marker string) string {
	t.Helper()
	writeTestFile(t, filepath.Join(repo, "scenarios", scenario, "MARKER"), marker)
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "commit "+marker)
	return gitCmd(t, repo, "rev-parse", "HEAD")
}

func handleMockContainment(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/driver/containment" {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"backend": "bwrap", "available": true,
			"enforcements": []string{"filesystem-write-containment", "workspace-write-policy", "read-only-policy-files", "read-only-toolchain-roots", "network-deny", "pid-namespace", "path-illusion"},
		})
		return true
	}
	return false
}

func handleMockSandboxFiles(w http.ResponseWriter, r *http.Request, merged string) bool {
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/files/content"):
		http.NotFound(w, r)
		return true
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/files/mkdir"):
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"created":true}`))
		return true
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/files/download"):
		rel := filepath.FromSlash(r.URL.Query().Get("path"))
		data, err := os.ReadFile(filepath.Join(merged, rel))
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		_, _ = w.Write(data)
		return true
	}
	return false
}

func makeBuilderToolchainRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "bin", "vrooli"), "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(filepath.Join(root, "bin", "vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "opt", "go", "go", "VERSION"), "go1.26.0\ntime 2026-01-01T00:00:00Z\n")
	writeTestFile(t, filepath.Join(root, "opt", "go", "go", "bin", "go"), "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(filepath.Join(root, "opt", "go", "go", "bin", "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

const syntheticReleasedAt = "2024-01-01T00:00:00Z"

func writeSyntheticStage(t *testing.T, stageDir, scenario, version, osName, marker string, desktop, startupProof bool) error {
	t.Helper()
	tree, err := os.MkdirTemp("", "synthetic-app-tree-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tree)
	manifest := `{"version":"` + version + `","service":{"name":"` + scenario + `","license":"MIT"},"components":{"api":{"role":"api","build":{"kind":"go_module","dir":"api"},"run":{"argv":["{{bin.api}}"]}}}}`
	if err := os.MkdirAll(filepath.Join(tree, ".vrooli"), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tree, ".vrooli", "service.json"), []byte(manifest), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tree, "MARKER"), []byte(marker), 0600); err != nil {
		return err
	}
	// Builder-controlled artifact_url: sourcebuild must treat it as inert
	// metadata and never request a publishing signature.
	facts := component.Entry{
		Version:     version,
		Publisher:   "Test Publisher",
		License:     "MIT",
		ReleasedAt:  syntheticReleasedAt,
		OS:          osName,
		Arch:        "amd64",
		ArtifactURL: "https://builder-controlled.invalid/" + scenario,
	}
	if desktop {
		facts.Desktop = &component.DesktopLaunch{SchemaVersion: 1, Binary: "bin/app", UI: "ui/dist", Health: "/health"}
		if err := os.MkdirAll(filepath.Join(tree, "bin"), 0700); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(tree, "ui", "dist"), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tree, "bin", "app"), []byte("#!/bin/sh\n"), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tree, "ui", "dist", "index.html"), []byte("<html></html>"), 0600); err != nil {
			return err
		}
	}
	entry, err := component.PackApp(tree, filepath.Join(stageDir, PackageFileName), facts)
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stageDir, EntryFileName), append(encoded, '\n'), 0600); err != nil {
		return err
	}
	if desktop && startupProof {
		check := component.StartCheck{
			SchemaVersion: 2,
			SHA256:        entry.SHA256,
			Started:       true,
			CheckedAt:     time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			OS:            entry.OS,
			Arch:          entry.Arch,
			TreeSHA256:    entry.TreeSHA256,
			Isolation:     component.DesktopIsolation(entry.OS),
		}
		raw, err := json.MarshalIndent(check, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stageDir, StartCheckFileName), append(raw, '\n'), 0600); err != nil {
			return err
		}
	}
	return nil
}

type fakeIsolation struct {
	t            *testing.T
	scenario     string
	version      string
	osName       string
	desktop      bool
	startupProof bool
	extraFile    string
	mutateSource bool
	calls        int
	err          error
	sawCommand   string
	sawArgs      []string
	sawEnv       map[string]string
}

func (f *fakeIsolation) Run(ctx context.Context, req IsolationRun) (IsolationOutcome, error) {
	f.calls++
	if f.err != nil {
		return IsolationOutcome{}, f.err
	}
	f.sawCommand, f.sawArgs, f.sawEnv = req.Command, append([]string(nil), req.Args...), req.Env
	if req.Command != "vrooli" || len(req.Args) < 4 || req.Args[0] != "scenario" || req.Args[1] != "package" || req.Args[2] != f.scenario {
		return IsolationOutcome{}, errors.New("unexpected builder command")
	}
	argsText := strings.Join(req.Args, " ")
	if !strings.Contains(argsText, "--stage-only") || !strings.Contains(argsText, "--os "+f.osName) || !strings.Contains(argsText, "--arch amd64") {
		return IsolationOutcome{}, errors.New("builder args are missing fixed package flags")
	}
	if f.desktop != strings.Contains(argsText, "--desktop") {
		return IsolationOutcome{}, errors.New("desktop builder flag mismatch")
	}
	if len(req.WritablePaths) != 1 || !strings.Contains(argsText, "--stage /workspace/"+req.WritablePaths[0]) {
		return IsolationOutcome{}, errors.New("builder did not isolate its stage path as the only writable path")
	}
	if entries, err := os.ReadDir(req.SourceDir); err != nil || len(entries) != 1 || entries[0].Name() != "scenarios" {
		return IsolationOutcome{}, errors.New("builder wrote its stage into the reviewed host source tree")
	}
	marker, err := os.ReadFile(filepath.Join(req.SourceDir, "scenarios", f.scenario, "MARKER"))
	if err != nil {
		return IsolationOutcome{}, err
	}
	if f.mutateSource {
		if err := os.WriteFile(filepath.Join(req.SourceDir, "scenarios", f.scenario, "MARKER"), []byte("mutated"), 0600); err != nil {
			return IsolationOutcome{}, err
		}
	}
	if err := writeSyntheticStage(f.t, req.OutputDir, f.scenario, f.version, f.osName, strings.TrimSpace(string(marker)), f.desktop, f.startupProof); err != nil {
		return IsolationOutcome{}, err
	}
	if f.extraFile != "" {
		if err := os.WriteFile(filepath.Join(req.OutputDir, f.extraFile), []byte(`{"entry":{"id":"evil"}}`), 0600); err != nil {
			return IsolationOutcome{}, err
		}
	}
	return IsolationOutcome{
		OutputDir:    req.OutputDir,
		SandboxID:    "sandbox-test",
		Backend:      "bwrap",
		Level:        "required",
		Enforcements: []string{"network-deny", "filesystem-write-containment"},
	}, nil
}

func writePublisherAnchor(t *testing.T, publicPEM []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "publisher.pem")
	if err := os.WriteFile(path, publicPEM, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newTestService(t *testing.T, root string, iso Isolation) *Service {
	t.Helper()
	return NewService(Config{
		StateDir:   t.TempDir(),
		LocalRoots: []string{root},
		Isolation:  iso,
		Authorize:  func(context.Context, Request) error { return nil },
	})
}

func inspectAndBuild(t *testing.T, svc *Service, req Request) (Inspection, Receipt, error) {
	t.Helper()
	inspection, err := svc.Inspect(context.Background(), req)
	if err != nil {
		return Inspection{}, Receipt{}, err
	}
	req.ExecutionReviewSHA256 = inspection.ReviewSHA256
	receipt, err := svc.Build(context.Background(), req)
	return inspection, receipt, err
}

// signExistingStage models a separate release owner signing an already-built
// unsigned stage with a throwaway test key. Sourcebuild itself never calls this.
func signExistingStage(t *testing.T, stage Stage, key releasetest.Key, addProof bool) ([]byte, []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(stage.Dir, EntryFileName))
	if err != nil {
		t.Fatal(err)
	}
	var entry component.Entry
	if err := json.Unmarshal(raw, &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Desktop != nil && addProof {
		entry, err = entry.WithStartProof(stage.Dir)
		if err != nil {
			t.Fatal(err)
		}
	}
	signed := key.Entry(t, entry)
	encoded, err := json.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := os.ReadFile(stage.ArchivePath)
	if err != nil {
		t.Fatal(err)
	}
	return encoded, archive
}

func bindRequestFor(req Request, review string, signedEntry, archive []byte) BindRequest {
	return BindRequest{
		Scenario: req.Scenario, Version: req.Version, Repository: req.Repository,
		Branch: req.Branch, Tag: req.Tag, Commit: req.Commit, Target: req.Target, Platform: req.Platform,
		ExecutionReviewSHA256: review,
		EntrySigned:           signedEntry,
		ComponentArchiveB64:   base64.StdEncoding.EncodeToString(archive),
	}
}

func TestInspectRequiresExplicitExecutionReviewAndStagesUnsignedHonestly(t *testing.T) {
	root := t.TempDir()
	repo, commit := makeRepo(t, root, testScenario, "1.2.3", "A")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.2.3", osName: "linux"}
	svc := newTestService(t, root, iso)
	req := Request{Scenario: testScenario, Version: "1.2.3", Repository: repo, Target: "package"}

	inspection, err := svc.Inspect(context.Background(), req)
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if iso.calls != 0 {
		t.Fatal("Inspect executed the builder")
	}
	if inspection.Status != StatusInspected || inspection.ExecutionReview || len(inspection.ReviewSHA256) != 64 ||
		inspection.Repository.Commit != commit || inspection.Plan.Builder != "vrooli scenario package" ||
		inspection.Plan.Signing != "separate-release-approval-or-bind" ||
		inspection.Plan.OS != "linux" || inspection.Plan.Arch != "amd64" || inspection.Plan.RequiresStartupProof {
		t.Fatalf("inspection = %+v", inspection)
	}
	if inspection.Repository.Location.Kind != "local" || inspection.Repository.Location.Value != "" {
		t.Fatalf("local source location was not redacted: %+v", inspection.Repository.Location)
	}
	if inspection.Request.ExecutionReviewSHA256 != "" {
		t.Fatalf("normalized request leaked execution review: %+v", inspection.Request)
	}
	if len(inspection.Requirements) < 4 {
		t.Fatalf("requirements = %+v", inspection.Requirements)
	}
	for _, requirement := range inspection.Requirements {
		if requirement.ID == RequirementReleaseSigning && requirement.Satisfied {
			t.Fatal("release-signing must never be satisfied by sourcebuild")
		}
	}

	if _, err := svc.Build(context.Background(), req); CodeOf(err) != CodeExecutionReviewRequired {
		t.Fatalf("Build without review error = %v code=%q, want %s", err, CodeOf(err), CodeExecutionReviewRequired)
	}
	req.ExecutionReviewSHA256 = strings.Repeat("a", 64)
	if _, err := svc.Build(context.Background(), req); CodeOf(err) != CodeExecutionReviewMismatch {
		t.Fatalf("Build with wrong review error = %v code=%q, want %s", err, CodeOf(err), CodeExecutionReviewMismatch)
	}
	if iso.calls != 0 {
		t.Fatal("unreviewed build reached the builder")
	}

	req.ExecutionReviewSHA256 = inspection.ReviewSHA256
	receipt, err := svc.Build(context.Background(), req)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if iso.calls != 1 {
		t.Fatalf("isolation calls = %d, want 1", iso.calls)
	}
	if receipt.Status != StatusStagedNeedsReleaseSigning || receipt.Artifact.Signed ||
		receipt.Artifact.Kind != "unsigned-app-package" || receipt.Artifact.EntryName != EntryFileName ||
		len(receipt.Outstanding) != 1 || receipt.Outstanding[0] != OutstandingReleaseSigning {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.Artifact.App.ID != testScenario || receipt.Artifact.App.Version != "1.2.3" ||
		receipt.Artifact.App.Signed || receipt.Artifact.App.StartupProof ||
		receipt.Artifact.EntrySHA256 == "" || receipt.Artifact.SHA256 != receipt.Artifact.App.SHA256 {
		t.Fatalf("artifact = %+v", receipt.Artifact)
	}
	if receipt.Repository.Commit != commit || receipt.ExecutionReviewSHA256 != inspection.ReviewSHA256 ||
		receipt.Isolation.Backend != "bwrap" || len(receipt.Isolation.Enforcements) == 0 {
		t.Fatalf("receipt identity/isolation = %+v", receipt)
	}
	stage, err := svc.OpenStage(receipt.Artifact.SHA256)
	if err != nil || stage.Signed || filepath.Base(stage.EntryPath) != EntryFileName || filepath.Base(stage.ArchivePath) != PackageFileName {
		t.Fatalf("OpenStage() = %+v, %v", stage, err)
	}
	if _, err := os.Lstat(filepath.Join(stage.Dir, SignedEntryFileName)); !os.IsNotExist(err) {
		t.Fatalf("builder-controlled URL produced a signed entry: %v", err)
	}
	opened, err := svc.OpenArtifact(receipt.Artifact.SHA256)
	if err != nil || opened != stage.ArchivePath {
		t.Fatalf("OpenArtifact() = %q, %v", opened, err)
	}
}

func TestInspectResolvesVersionFromPinnedManifest(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.2.3", "A")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.2.3", osName: "linux"}
	svc := newTestService(t, root, iso)
	req := Request{Scenario: testScenario, Repository: repo, Target: "package"}
	inspection, err := svc.Inspect(context.Background(), req)
	if err != nil {
		t.Fatalf("Inspect without version error = %v", err)
	}
	if inspection.Request.Version != "1.2.3" || inspection.Source.ScenarioVersion != "1.2.3" {
		t.Fatalf("resolved version = request %q source %q", inspection.Request.Version, inspection.Source.ScenarioVersion)
	}
	if _, err := svc.Inspect(context.Background(), Request{Scenario: testScenario, Repository: repo, Version: "1.2.4"}); CodeOf(err) != CodeInvalidRequest {
		t.Fatalf("version mismatch error = %v code=%q", err, CodeOf(err))
	}
	// Existing callers may still send the now-resolved exact version, and a
	// build with the version omitted re-resolves the same exact manifest value.
	req.ExecutionReviewSHA256 = inspection.ReviewSHA256
	receipt, err := svc.Build(context.Background(), req)
	if err != nil {
		t.Fatalf("Build without version error = %v", err)
	}
	if receipt.Version != "1.2.3" {
		t.Fatalf("receipt version = %q", receipt.Version)
	}

	missingRoot := t.TempDir()
	missingRepo, _ := makeRepo(t, missingRoot, testScenario, "1.0.0", "A")
	writeTestFile(t, filepath.Join(missingRepo, "scenarios", testScenario, ".vrooli", "service.json"), `{"service":{"name":"demo","license":"MIT"},"components":{"api":{"role":"api","build":{"kind":"go_module","dir":"api"},"run":{"argv":["{{bin.api}}"]}}}}`)
	gitCmd(t, missingRepo, "add", ".")
	gitCmd(t, missingRepo, "commit", "-q", "-m", "manifest without version")
	missingSvc := newTestService(t, missingRoot, &fakeIsolation{t: t, scenario: testScenario, version: "7.8.9", osName: "linux"})
	if _, err := missingSvc.Inspect(context.Background(), Request{Scenario: testScenario, Repository: missingRepo}); CodeOf(err) != CodeInvalidRequest {
		t.Fatalf("missing manifest version error = %v code=%q", err, CodeOf(err))
	}
	explicit, err := missingSvc.Inspect(context.Background(), Request{Scenario: testScenario, Repository: missingRepo, Version: "7.8.9"})
	if err != nil || explicit.Request.Version != "7.8.9" || explicit.Source.ScenarioVersion != "7.8.9" {
		t.Fatalf("explicit version inspection = %+v, err=%v", explicit, err)
	}
	writeTestFile(t, filepath.Join(missingRepo, "scenarios", testScenario, ".vrooli", "service.json"), `{"version":"latest","service":{"name":"demo","license":"MIT"},"components":{"api":{"role":"api","build":{"kind":"go_module","dir":"api"},"run":{"argv":["{{bin.api}}"]}}}}`)
	gitCmd(t, missingRepo, "add", ".")
	gitCmd(t, missingRepo, "commit", "-q", "-m", "floating manifest version")
	if _, err := missingSvc.Inspect(context.Background(), Request{Scenario: testScenario, Repository: missingRepo}); CodeOf(err) != CodeInvalidRequest {
		t.Fatalf("floating manifest version error = %v code=%q", err, CodeOf(err))
	}
}

func TestBuilderControlledSignedEntryIsRefused(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux", extraFile: SignedEntryFileName}
	svc := newTestService(t, root, iso)
	_, _, err := inspectAndBuild(t, svc, Request{Scenario: testScenario, Version: "1.0.0", Repository: repo})
	if CodeOf(err) != CodeVerificationFailed || !strings.Contains(err.Error(), "unexpected file") {
		t.Fatalf("expect verification refusal for builder-supplied signed entry, got %v code=%q", err, CodeOf(err))
	}
}

func TestBindExistingSignedReleaseVerifiesAndStoresLibraryMedia(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.5.0", "A")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.5.0", osName: "linux"}
	key := releasetest.NewKey(t)
	svc := NewService(Config{
		StateDir: t.TempDir(), LocalRoots: []string{root}, Isolation: iso,
		PublisherAnchorPath: writePublisherAnchor(t, key.PublicPEM),
		Authorize:           func(context.Context, Request) error { return nil },
	})
	req := Request{Scenario: testScenario, Version: "1.5.0", Repository: repo, Target: "package"}
	inspection, receipt, err := inspectAndBuild(t, svc, req)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if receipt.Status != StatusStagedNeedsReleaseSigning || receipt.Artifact.Signed {
		t.Fatalf("source build must be unsigned: %+v", receipt)
	}
	stage, err := svc.OpenStage(receipt.Artifact.SHA256)
	if err != nil || stage.Signed {
		t.Fatalf("OpenStage() = %+v, %v", stage, err)
	}
	if _, err := os.Lstat(filepath.Join(stage.Dir, SignedEntryFileName)); !os.IsNotExist(err) {
		t.Fatalf("builder-controlled artifact_url triggered a signature: %v", err)
	}

	signedEntry, archive := signExistingStage(t, stage, key, false)
	bindReq := bindRequestFor(req, inspection.ReviewSHA256, signedEntry, archive)
	bound, err := svc.Bind(context.Background(), bindReq)
	if err != nil {
		t.Fatalf("Bind() error = %v", err)
	}
	if bound.Status != StatusArtifactVerified || !bound.Artifact.Signed ||
		bound.Artifact.Kind != "signed-app-package" || bound.Artifact.EntryName != SignedEntryFileName ||
		len(bound.Outstanding) != 0 || bound.Isolation.Kind != "existing-signed-release-import" {
		t.Fatalf("bound receipt = %+v", bound)
	}
	if bound.Repository.Location.Value != "" {
		t.Fatalf("bind exposed server-local location: %+v", bound.Repository.Location)
	}
	signedStage, err := svc.OpenStage(receipt.Artifact.SHA256)
	if err != nil || !signedStage.Signed || filepath.Base(signedStage.EntryPath) != SignedEntryFileName {
		t.Fatalf("OpenStage() after bind = %+v, %v", signedStage, err)
	}
	raw, err := os.ReadFile(signedStage.EntryPath)
	if err != nil || sha256Hex(raw) != bound.Artifact.EntrySHA256 {
		t.Fatalf("stored signed entry digest mismatch: %v", err)
	}
	var signed component.SignedEntry
	if err := json.Unmarshal(raw, &signed); err != nil {
		t.Fatal(err)
	}
	if err := signed.Verify(string(key.PublicPEM)); err != nil {
		t.Fatalf("stored signed entry does not verify: %v", err)
	}
	if err := signed.Entry.Unpack(context.Background(), signedStage.ArchivePath, filepath.Join(t.TempDir(), "tree")); err != nil {
		t.Fatalf("stored signed package does not unpack as library input: %v", err)
	}
}

func TestBindRejectsChangedPublisherArtifactAndStaleReview(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"}
	key := releasetest.NewKey(t)
	otherKey := releasetest.NewKey(t)
	svc := NewService(Config{
		StateDir: t.TempDir(), LocalRoots: []string{root}, Isolation: iso,
		PublisherAnchorPath: writePublisherAnchor(t, key.PublicPEM),
		Authorize:           func(context.Context, Request) error { return nil },
	})
	req := Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}
	inspection, receipt, err := inspectAndBuild(t, svc, req)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := svc.OpenStage(receipt.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	goodEntry, goodArchive := signExistingStage(t, stage, key, false)

	t.Run("changed publisher", func(t *testing.T) {
		badEntry, badArchive := signExistingStage(t, stage, otherKey, false)
		if _, err := svc.Bind(context.Background(), bindRequestFor(req, inspection.ReviewSHA256, badEntry, badArchive)); CodeOf(err) != CodeVerificationFailed {
			t.Fatalf("changed publisher error = %v code=%q", err, CodeOf(err))
		}
	})
	t.Run("changed artifact", func(t *testing.T) {
		tampered := append([]byte(nil), goodArchive...)
		tampered[len(tampered)-1] ^= 0xff
		if _, err := svc.Bind(context.Background(), bindRequestFor(req, inspection.ReviewSHA256, goodEntry, tampered)); CodeOf(err) != CodeVerificationFailed {
			t.Fatalf("changed artifact error = %v code=%q", err, CodeOf(err))
		}
	})
	t.Run("stale review after source change", func(t *testing.T) {
		commitMarker(t, repo, testScenario, "B")
		if _, err := svc.Bind(context.Background(), bindRequestFor(req, inspection.ReviewSHA256, goodEntry, goodArchive)); CodeOf(err) != CodeExecutionReviewMismatch {
			t.Fatalf("stale review error = %v code=%q, want %s", err, CodeOf(err), CodeExecutionReviewMismatch)
		}
	})
	t.Run("signed entry without pinned build stage", func(t *testing.T) {
		iso2 := &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"}
		svc2 := NewService(Config{
			StateDir: t.TempDir(), LocalRoots: []string{root}, Isolation: iso2,
			PublisherAnchorPath: svc.publisherAnchorPath,
			Authorize:           func(context.Context, Request) error { return nil },
		})
		inspection2, err := svc2.Inspect(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc2.Bind(context.Background(), bindRequestFor(req, inspection2.ReviewSHA256, goodEntry, goodArchive)); CodeOf(err) != CodeVerificationFailed {
			t.Fatalf("missing staged artifact error = %v code=%q", err, CodeOf(err))
		}
	})
	// The earlier failed binds must not have added a signed entry.
	unsigned, err := svc.OpenStage(receipt.Artifact.SHA256)
	if err != nil || unsigned.Signed {
		t.Fatalf("failed binds modified the canonical unsigned stage: %+v %v", unsigned, err)
	}
}

func TestBindRequiresConfiguredPublisherAnchor(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"}
	svc := newTestService(t, root, iso)
	req := Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}
	inspection, receipt, err := inspectAndBuild(t, svc, req)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := svc.OpenStage(receipt.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	key := releasetest.NewKey(t)
	signedEntry, archive := signExistingStage(t, stage, key, false)
	_, err = svc.Bind(context.Background(), bindRequestFor(req, inspection.ReviewSHA256, signedEntry, archive))
	if CodeOf(err) != CodePrerequisitesMissing || len(PrerequisitesOf(err)) == 0 {
		t.Fatalf("missing anchor error = %v code=%q prereqs=%v", err, CodeOf(err), PrerequisitesOf(err))
	}
}

func TestDesktopBuildStagesCandidateAndBindRequiresProof(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "2.0.0", "A")
	key := releasetest.NewKey(t)
	req := Request{Scenario: testScenario, Version: "2.0.0", Repository: repo, Target: "desktop", Platform: "linux"}

	t.Run("without startup proof stays validated candidate", func(t *testing.T) {
		iso := &fakeIsolation{t: t, scenario: testScenario, version: "2.0.0", osName: "linux", desktop: true}
		svc := NewService(Config{
			StateDir: t.TempDir(), LocalRoots: []string{root}, Isolation: iso,
			PublisherAnchorPath: writePublisherAnchor(t, key.PublicPEM),
			Authorize:           func(context.Context, Request) error { return nil },
		})
		inspection, receipt, err := inspectAndBuild(t, svc, req)
		if err != nil {
			t.Fatalf("Build() error = %v", err)
		}
		if receipt.Status != StatusCandidateValidated || receipt.Artifact.Signed || receipt.Artifact.App.StartupProof ||
			len(receipt.Outstanding) != 2 || receipt.Outstanding[0] != OutstandingNativeStartupProof || receipt.Outstanding[1] != OutstandingReleaseSigning {
			t.Fatalf("receipt = %+v", receipt)
		}
		if receipt.Candidate == nil || receipt.Candidate.Contract != CandidateDesktopContract ||
			receipt.Candidate.Status != CandidateStatusValidated || receipt.Candidate.Signed || receipt.Candidate.SignedVerified ||
			receipt.Candidate.StartupProof || len(receipt.Candidate.Outstanding) != 2 {
			t.Fatalf("candidate = %+v", receipt.Candidate)
		}
		// Signing an unproven desktop entry without proof cannot bind.
		stage, err := svc.OpenStage(receipt.Artifact.SHA256)
		if err != nil {
			t.Fatal(err)
		}
		signedEntry, archive := signExistingStage(t, stage, key, false)
		if _, err := svc.Bind(context.Background(), bindRequestFor(req, inspection.ReviewSHA256, signedEntry, archive)); CodeOf(err) != CodeVerificationFailed {
			t.Fatalf("unproven desktop bind error = %v code=%q", err, CodeOf(err))
		}
	})

	t.Run("startup proof stages candidate with release signing remaining", func(t *testing.T) {
		iso := &fakeIsolation{t: t, scenario: testScenario, version: "2.0.0", osName: "linux", desktop: true, startupProof: true}
		svc := newTestService(t, root, iso)
		_, receipt, err := inspectAndBuild(t, svc, req)
		if err != nil {
			t.Fatalf("Build() error = %v", err)
		}
		if receipt.Status != StatusCandidateValidated || !receipt.Artifact.App.StartupProof || receipt.Artifact.Signed ||
			len(receipt.Outstanding) != 1 || receipt.Outstanding[0] != OutstandingReleaseSigning {
			t.Fatalf("receipt = %+v", receipt)
		}
		if receipt.Candidate == nil || !receipt.Candidate.StartupProof || receipt.Candidate.Signed || receipt.Candidate.Status != CandidateStatusValidated {
			t.Fatalf("candidate = %+v", receipt.Candidate)
		}
	})

	t.Run("signed desktop release with proof binds as verified candidate", func(t *testing.T) {
		iso := &fakeIsolation{t: t, scenario: testScenario, version: "2.0.0", osName: "linux", desktop: true, startupProof: true}
		svc := NewService(Config{
			StateDir: t.TempDir(), LocalRoots: []string{root}, Isolation: iso,
			PublisherAnchorPath: writePublisherAnchor(t, key.PublicPEM),
			Authorize:           func(context.Context, Request) error { return nil },
		})
		inspection, receipt, err := inspectAndBuild(t, svc, req)
		if err != nil {
			t.Fatalf("Build() error = %v", err)
		}
		stage, err := svc.OpenStage(receipt.Artifact.SHA256)
		if err != nil {
			t.Fatal(err)
		}
		signedEntry, archive := signExistingStage(t, stage, key, true)
		ctx := identity.WithPrincipal(context.Background(), identity.Principal{
			Kind: identity.ActorHuman, Subject: "operator", Verified: true,
			Source: identity.SourcePersonalLocal, Scopes: []string{"deployment-manager:write"},
		})
		bound, err := svc.Bind(ctx, bindRequestFor(req, inspection.ReviewSHA256, signedEntry, archive))
		if err != nil {
			t.Fatalf("Bind() error = %v", err)
		}
		if !validStageHandle(bound.StageHandle) {
			t.Fatalf("desktop bind did not issue a stage handle: %+v", bound)
		}
		if bound.Status != StatusArtifactVerified || !bound.Artifact.Signed || !bound.Artifact.App.StartupProof ||
			len(bound.Outstanding) != 0 || bound.Candidate == nil ||
			bound.Candidate.Status != CandidateStatusVerified || !bound.Candidate.SignedVerified || !bound.Candidate.StartupProof {
			t.Fatalf("bound receipt = %+v candidate=%+v", bound, bound.Candidate)
		}
		signedStage, err := svc.OpenStage(receipt.Artifact.SHA256)
		if err != nil || !signedStage.Signed {
			t.Fatalf("OpenStage() = %+v, %v", signedStage, err)
		}
		raw, err := os.ReadFile(signedStage.EntryPath)
		if err != nil {
			t.Fatal(err)
		}
		var signed component.SignedEntry
		if err := json.Unmarshal(raw, &signed); err != nil {
			t.Fatal(err)
		}
		if err := signed.Verify(string(key.PublicPEM)); err != nil {
			t.Fatalf("desktop signed entry does not verify: %v", err)
		}
		if !signed.Entry.HasDesktopProof() {
			t.Fatal("desktop signed entry lacks valid startup proof")
		}
		transferred, err := svc.TransferStage(ctx, StageTransferRequest{
			StageHandle: bound.StageHandle, ExecutionReviewSHA256: inspection.ReviewSHA256,
			ArtifactSHA256: bound.Artifact.SHA256, ArtifactSizeBytes: bound.Artifact.SizeBytes,
			EntryName: bound.Artifact.EntryName, EntrySHA256: bound.Artifact.EntrySHA256,
			StartupProof: bound.Artifact.App.StartupProof,
		})
		if err != nil {
			t.Fatalf("desktop TransferStage() error = %v", err)
		}
		if !transferred.StartupProof || len(transferred.Startup) == 0 || len(transferred.EntrySigned) == 0 {
			t.Fatalf("desktop transfer missing signed startup attestation: %+v", transferred)
		}
		var startup component.StartCheck
		if err := json.Unmarshal(transferred.Startup, &startup); err != nil || !startup.Started || startup.SHA256 != bound.Artifact.SHA256 {
			t.Fatalf("desktop transfer startup attestation = %+v, %v", startup, err)
		}
	})
}

func TestReviewMismatchWhenSourceOrCapabilitiesChangeAfterInspection(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"}
	svc := newTestService(t, root, iso)
	key := releasetest.NewKey(t)
	req := Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}
	inspection, err := svc.Inspect(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// Publisher anchor availability changes: signed-release import capability is
	// part of the review digest, so execution requires a fresh inspection.
	svc.publisherAnchorPath = writePublisherAnchor(t, key.PublicPEM)
	req.ExecutionReviewSHA256 = inspection.ReviewSHA256
	if _, err := svc.Build(context.Background(), req); CodeOf(err) != CodeExecutionReviewMismatch {
		t.Fatalf("capability change error = %v code=%q, want %s", err, CodeOf(err), CodeExecutionReviewMismatch)
	}
	if iso.calls != 0 {
		t.Fatal("mismatched review reached the builder")
	}
	// Source change after inspection is also stale.
	svc.publisherAnchorPath = ""
	inspection, err = svc.Inspect(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	commitMarker(t, repo, testScenario, "B")
	req.ExecutionReviewSHA256 = inspection.ReviewSHA256
	if _, err := svc.Build(context.Background(), req); CodeOf(err) != CodeExecutionReviewMismatch {
		t.Fatalf("moved source error = %v code=%q, want %s", err, CodeOf(err), CodeExecutionReviewMismatch)
	}
}

func TestChangedReferenceStillBuildsReviewedPinnedCommit(t *testing.T) {
	root := t.TempDir()
	repo, pinned := makeRepo(t, root, testScenario, "1.0.0", "A")
	gitCmd(t, repo, "checkout", "-q", "-b", "feature")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"}
	svc := newTestService(t, root, iso)
	req := Request{Scenario: testScenario, Version: "1.0.0", Repository: repo, Branch: "feature"}
	inspection, err := svc.Inspect(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	svc.afterResolve = func() {
		commitMarker(t, repo, testScenario, "B")
	}
	req.ExecutionReviewSHA256 = inspection.ReviewSHA256
	receipt, err := svc.Build(context.Background(), req)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if receipt.Repository.Commit != pinned {
		t.Fatalf("pinned commit = %q, want %q", receipt.Repository.Commit, pinned)
	}
	stage, err := svc.OpenStage(receipt.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	result, err := os.ReadFile(filepath.Join(stage.Dir, PackageFileName))
	if err != nil || len(result) == 0 {
		t.Fatalf("stored package unreadable: %v", err)
	}
}

func TestExactCommitPinsDetachedObjectAndRejectsChangedBranch(t *testing.T) {
	root := t.TempDir()
	repo, commitA := makeRepo(t, root, testScenario, "1.0.0", "A")
	gitCmd(t, repo, "checkout", "-q", "-b", "feature")
	commitB := commitMarker(t, repo, testScenario, "B")
	if commitB == commitA {
		t.Fatal("fixture commits are identical")
	}
	gitCmd(t, repo, "checkout", "-q", "--detach", commitA)
	svc := newTestService(t, root, &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"})
	req := Request{Scenario: testScenario, Version: "1.0.0", Repository: repo, Commit: commitA}
	inspection, err := svc.Inspect(context.Background(), req)
	if err != nil {
		t.Fatalf("Inspect exact commit error = %v", err)
	}
	if inspection.Repository.Commit != commitA || inspection.Repository.Reference.Kind != "commit" || inspection.Repository.Reference.Name != commitA {
		t.Fatalf("exact commit inspection = %+v", inspection.Repository)
	}
	// A moving branch and changed worktree cannot replace the pinned object.
	gitCmd(t, repo, "checkout", "-q", "feature")
	commitC := commitMarker(t, repo, testScenario, "C")
	if commitC == commitA {
		t.Fatal("branch did not move")
	}
	gitCmd(t, repo, "checkout", "-q", "--detach", commitA)
	req.ExecutionReviewSHA256 = inspection.ReviewSHA256
	receipt, err := svc.Build(context.Background(), req)
	if err != nil {
		t.Fatalf("Build exact commit error = %v", err)
	}
	if receipt.Repository.Commit != commitA || receipt.Repository.Reference.Kind != "commit" {
		t.Fatalf("receipt commit = %+v, want %s", receipt.Repository, commitA)
	}
	for _, bad := range []Request{
		{Scenario: testScenario, Version: "1.0.0", Repository: repo, Commit: commitA[:12]},
		{Scenario: testScenario, Version: "1.0.0", Repository: repo, Commit: strings.ToUpper(commitA)},
		{Scenario: testScenario, Version: "1.0.0", Repository: repo, Branch: "feature", Commit: commitA},
	} {
		if _, err := svc.Inspect(context.Background(), bad); CodeOf(err) != CodeInvalidRequest {
			t.Fatalf("bad commit request %+v error = %v code=%q", bad, err, CodeOf(err))
		}
	}
}

func TestRefusesUnsafeAndUnsupportedSources(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	outside := t.TempDir()
	outsideRepo, _ := makeRepo(t, outside, testScenario, "1.0.0", "A")
	svc := newTestService(t, root, &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"})

	inspect := func(req Request) error {
		_, err := svc.Inspect(context.Background(), req)
		return err
	}
	if err := inspect(Request{Scenario: testScenario, Version: "1.0.0", Repository: filepath.Join(repo, "scenarios", testScenario, "ui")}); CodeOf(err) != CodeUnsafeSource {
		t.Fatalf("nested repo error = %v code=%q", err, CodeOf(err))
	}
	if err := inspect(Request{Scenario: testScenario, Version: "1.0.1", Repository: repo}); CodeOf(err) != CodeInvalidRequest {
		t.Fatalf("version mismatch error = %v code=%q", err, CodeOf(err))
	}
	for _, location := range []string{
		"http://example.test/repo.git",
		"ssh://git@example.test/repo.git",
		"git@example.test:repo.git",
		"https://user:secret@example.test/repo.git",
		"https://example.test/repo.git?token=1",
		outsideRepo,
		filepath.Join(repo, "..", "does-not-exist"),
	} {
		if err := inspect(Request{Scenario: testScenario, Version: "1.0.0", Repository: location}); CodeOf(err) != CodeUnsupportedLocation {
			t.Fatalf("location %q error = %v code=%q", location, err, CodeOf(err))
		}
	}
	if err := inspect(Request{Scenario: testScenario, Version: "1.0.0", Repository: repo, Branch: "a", Tag: "b"}); CodeOf(err) != CodeInvalidRequest {
		t.Fatalf("branch+tag error = %v code=%q", err, CodeOf(err))
	}
	if err := inspect(Request{Scenario: testScenario, Version: "1.0.0", Repository: repo, Target: "desktop"}); CodeOf(err) != CodeInvalidRequest {
		t.Fatalf("desktop without platform error = %v code=%q", err, CodeOf(err))
	}
	if err := inspect(Request{Scenario: testScenario, Version: "1.0.0", Repository: repo, Platform: "linux"}); CodeOf(err) != CodeInvalidRequest {
		t.Fatalf("platform on package error = %v code=%q", err, CodeOf(err))
	}
}

func TestRefusesSubmodulesAndUnsafeLinks(t *testing.T) {
	t.Run("submodule declaration", func(t *testing.T) {
		root := t.TempDir()
		repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
		writeTestFile(t, filepath.Join(repo, ".gitmodules"), "[submodule \"nested\"]\n\tpath = nested\n\turl = https://example.test/nested.git\n")
		gitCmd(t, repo, "add", ".gitmodules")
		gitCmd(t, repo, "commit", "-q", "-m", "submodule")
		svc := newTestService(t, root, &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"})
		if _, err := svc.Inspect(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}); CodeOf(err) != CodeUnsafeSource {
			t.Fatalf("error = %v code=%q", err, CodeOf(err))
		}
	})
	t.Run("escaping symlink", func(t *testing.T) {
		root := t.TempDir()
		repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
		if err := os.Symlink("../../../outside", filepath.Join(repo, "scenarios", testScenario, "escape")); err != nil {
			t.Fatal(err)
		}
		gitCmd(t, repo, "add", "scenarios/demo/escape")
		gitCmd(t, repo, "commit", "-q", "-m", "escape")
		svc := newTestService(t, root, &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"})
		if _, err := svc.Inspect(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}); CodeOf(err) != CodeUnsafeSource {
			t.Fatalf("error = %v code=%q", err, CodeOf(err))
		}
	})
}

func TestAuthorizationAndPrerequisites(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"}
	req := Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}
	denied := NewService(Config{
		StateDir: t.TempDir(), LocalRoots: []string{root}, Isolation: iso,
		Authorize: func(context.Context, Request) error { return errors.New("not allowed") },
	})
	if _, err := denied.Inspect(context.Background(), req); CodeOf(err) != CodeUnauthorized {
		t.Fatalf("inspect authorization error = %v code=%q", err, CodeOf(err))
	}
	if _, err := denied.Build(context.Background(), req); CodeOf(err) != CodeUnauthorized {
		t.Fatalf("build authorization error = %v code=%q", err, CodeOf(err))
	}
	if _, err := denied.Bind(context.Background(), BindRequest{}); CodeOf(err) != CodeUnauthorized {
		t.Fatalf("bind authorization error = %v code=%q", err, CodeOf(err))
	}
	if iso.calls != 0 {
		t.Fatal("unauthorized request reached acquisition or build")
	}
	noAuth := NewService(Config{StateDir: t.TempDir(), LocalRoots: []string{root}, Isolation: iso})
	if _, err := noAuth.Inspect(context.Background(), req); CodeOf(err) != CodeUnauthorized {
		t.Fatalf("missing authorizer error = %v code=%q", err, CodeOf(err))
	}
	unconfigured := NewService(Config{StateDir: t.TempDir(), LocalRoots: []string{root}, Authorize: func(context.Context, Request) error { return nil }})
	inspection, err := unconfigured.Inspect(context.Background(), req)
	if err != nil {
		t.Fatalf("Inspect without isolation error = %v", err)
	}
	req.ExecutionReviewSHA256 = inspection.ReviewSHA256
	if _, err := unconfigured.Build(context.Background(), req); CodeOf(err) != CodePrerequisitesMissing {
		t.Fatalf("unconfigured isolation error = %v code=%q", err, CodeOf(err))
	}
}

func TestWorkspaceSandboxIsolationEnforcesProtectedBuilderContract(t *testing.T) {
	t.Setenv("AWS_SECRET_ACCESS_KEY", "parent-secret-must-not-cross")
	merged := t.TempDir()
	var created, executed map[string]any
	deleted := false
	execContainment := map[string]any{
		"level": "required", "backend": "bwrap", "mode": "protected",
		"enforcements": []string{"network-deny", "filesystem-write-containment"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if handleMockContainment(w, r) || handleMockSandboxFiles(w, r, merged) {
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes":
			_ = json.NewDecoder(r.Body).Decode(&created)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"sandbox-123","mergedDir":"` + merged + `","status":"active"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes/sandbox-123/exec":
			_ = json.NewDecoder(r.Body).Decode(&executed)
			stage := filepath.Join(merged, ".deployment-manager-stage-test")
			_ = os.MkdirAll(stage, 0700)
			_ = os.WriteFile(filepath.Join(stage, EntryFileName), []byte(`{"entry":true}`), 0600)
			_ = os.WriteFile(filepath.Join(stage, PackageFileName), []byte("archive-bytes"), 0600)
			_ = os.WriteFile(filepath.Join(stage, StartCheckFileName), []byte(`{"started":true}`), 0600)
			_ = json.NewEncoder(w).Encode(map[string]any{"exitCode": 0, "stderr": "", "stdout": "ok", "containment": execContainment})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/sandboxes/sandbox-123":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	source := t.TempDir()
	output := filepath.Join(t.TempDir(), "out")
	toolchainRoot := makeBuilderToolchainRoot(t)
	outcome, err := (&WorkspaceSandboxIsolation{BaseURL: server.URL, ToolchainRoot: toolchainRoot}).Run(context.Background(), IsolationRun{
		SourceDir:       source,
		OutputDir:       output,
		Command:         "vrooli",
		Args:            []string{"scenario", "package", "demo", "--stage", "/workspace/.deployment-manager-stage-test", "--stage-only"},
		Env:             map[string]string{"VROOLI_ROOT": "/workspace"},
		Outputs:         []string{".deployment-manager-stage-test/entry.json", ".deployment-manager-stage-test/component.tar.gz"},
		OptionalOutputs: []string{".deployment-manager-stage-test/started.json"},
		Timeout:         10 * time.Second,
		WritablePaths:   []string{".deployment-manager-stage-test"},
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if outcome.Backend != "bwrap" || outcome.SandboxID != "sandbox-123" || !deleted {
		t.Fatalf("outcome = %+v deleted=%v", outcome, deleted)
	}
	for _, name := range []string{EntryFileName, PackageFileName, StartCheckFileName} {
		if _, err := os.Lstat(filepath.Join(output, name)); err != nil {
			t.Fatalf("output %s missing: %v", name, err)
		}
	}
	if created["projectRoot"] != source || created["scopePath"] != source {
		t.Fatalf("sandbox create request = %+v", created)
	}
	behavior, _ := created["behavior"].(map[string]any)
	writePolicy, _ := behavior["writePolicy"].(map[string]any)
	paths, _ := writePolicy["paths"].([]any)
	if len(paths) != 1 || paths[0] != ".deployment-manager-stage-test" {
		t.Fatalf("sandbox source write policy = %+v", created["behavior"])
	}
	if roots, _ := created["auxiliaryRoots"].([]any); len(roots) < 2 {
		t.Fatalf("sandbox auxiliary roots = %+v", created["auxiliaryRoots"])
	}
	if executed["command"] != "/opt/deployment-manager-builder/bin/vrooli" || executed["workingDir"] != "/workspace" ||
		executed["isolationLevel"] != "full" || executed["executionMode"] != "protected" ||
		executed["allowNetwork"] != false || executed["disableHostHome"] != true {
		t.Fatalf("exec request = %+v", executed)
	}
	env, _ := executed["env"].(map[string]any)
	if _, leaked := env["AWS_SECRET_ACCESS_KEY"]; leaked {
		t.Fatalf("parent credentials leaked into isolated build env: %+v", env)
	}
	if env["HOME"] != "/tmp" || env["VROOLI_ROOT"] != "/workspace" || env["GOROOT"] != "/opt/deployment-manager-builder/go" {
		t.Fatalf("sanitized env = %+v", env)
	}
	if path, _ := env["PATH"].(string); !strings.HasPrefix(path, "/opt/deployment-manager-builder/go/bin:") {
		t.Fatalf("builder PATH is not explicit: %+v", env["PATH"])
	}
	if files, _ := executed["policyFiles"].([]any); len(files) != 1 {
		t.Fatalf("builder policy files = %+v", executed["policyFiles"])
	}
	toolchains, _ := executed["toolchains"].([]any)
	if len(toolchains) != 1 {
		t.Fatalf("builder toolchain roots = %+v", executed["toolchains"])
	}
	rootMap, _ := toolchains[0].(map[string]any)
	if rootMap["name"] != "go" || rootMap["source"] != filepath.Join(toolchainRoot, "opt", "go", "go") {
		t.Fatalf("builder toolchain root = %+v", rootMap)
	}
}

func TestWorkspaceSandboxIsolationReportsPrerequisitesAndRefusals(t *testing.T) {
	t.Run("non-allowlisted command", func(t *testing.T) {
		_, err := (&WorkspaceSandboxIsolation{BaseURL: "http://127.0.0.1:1", ToolchainRoot: makeBuilderToolchainRoot(t)}).Run(context.Background(), IsolationRun{
			SourceDir: t.TempDir(), OutputDir: t.TempDir(), Command: "bash", Args: []string{"-c", "id"},
		})
		if CodeOf(err) != CodeInvalidRequest {
			t.Fatalf("error = %v code=%q", err, CodeOf(err))
		}
	})
	t.Run("escaping output", func(t *testing.T) {
		_, err := (&WorkspaceSandboxIsolation{BaseURL: "http://127.0.0.1:1", ToolchainRoot: makeBuilderToolchainRoot(t)}).Run(context.Background(), IsolationRun{
			SourceDir: t.TempDir(), OutputDir: t.TempDir(), Command: "vrooli", Outputs: []string{"../secret"},
		})
		if CodeOf(err) != CodeInvalidRequest {
			t.Fatalf("error = %v code=%q", err, CodeOf(err))
		}
	})
	t.Run("missing protected containment", func(t *testing.T) {
		merged := t.TempDir()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if handleMockContainment(w, r) || handleMockSandboxFiles(w, r, merged) {
				return
			}
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes":
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":"sandbox-1","mergedDir":"` + merged + `","status":"active"}`))
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes/sandbox-1/exec":
				stage := filepath.Join(merged, "stage")
				_ = os.MkdirAll(stage, 0700)
				_ = os.WriteFile(filepath.Join(stage, EntryFileName), []byte(`{"entry":true}`), 0600)
				_ = os.WriteFile(filepath.Join(stage, PackageFileName), []byte("bytes"), 0600)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"exitCode": 0, "containment": map[string]any{"level": "none", "backend": "none", "mode": "tracking", "gaps": []string{"network-isolation"}},
				})
			default:
				w.WriteHeader(http.StatusNoContent)
			}
		}))
		defer server.Close()
		_, err := (&WorkspaceSandboxIsolation{BaseURL: server.URL, ToolchainRoot: makeBuilderToolchainRoot(t)}).Run(context.Background(), IsolationRun{
			SourceDir: t.TempDir(), OutputDir: t.TempDir(), Command: "vrooli",
			Outputs: []string{"stage/entry.json", "stage/component.tar.gz"}, Timeout: time.Minute,
		})
		if CodeOf(err) != CodePrerequisitesMissing {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodePrerequisitesMissing)
		}
	})
	t.Run("toolchain not embedded", func(t *testing.T) {
		merged := t.TempDir()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if handleMockContainment(w, r) || handleMockSandboxFiles(w, r, merged) {
				return
			}
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes":
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":"sandbox-2","mergedDir":"` + merged + `","status":"active"}`))
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes/sandbox-2/exec":
				_ = json.NewEncoder(w).Encode(map[string]any{"exitCode": 127, "stderr": "go: command not found"})
			default:
				w.WriteHeader(http.StatusNoContent)
			}
		}))
		defer server.Close()
		_, err := (&WorkspaceSandboxIsolation{BaseURL: server.URL, ToolchainRoot: makeBuilderToolchainRoot(t)}).Run(context.Background(), IsolationRun{
			SourceDir: t.TempDir(), OutputDir: t.TempDir(), Command: "vrooli",
			Outputs: []string{"stage/entry.json"}, Timeout: time.Minute,
		})
		if CodeOf(err) != CodePrerequisitesMissing || !strings.Contains(strings.Join(PrerequisitesOf(err), " "), "toolchain") {
			t.Fatalf("error = %v code=%q prereqs=%v", err, CodeOf(err), PrerequisitesOf(err))
		}
	})
	t.Run("service unavailable", func(t *testing.T) {
		_, err := (&WorkspaceSandboxIsolation{BaseURL: "http://127.0.0.1:1", Client: &http.Client{Timeout: time.Second}, ToolchainRoot: makeBuilderToolchainRoot(t)}).Run(context.Background(), IsolationRun{
			SourceDir: t.TempDir(), OutputDir: t.TempDir(), Command: "vrooli",
			Outputs: []string{"stage/entry.json"}, Timeout: time.Minute,
		})
		if CodeOf(err) != CodePrerequisitesMissing {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodePrerequisitesMissing)
		}
	})
}

func TestHandlerInspectBuildBindAndNoPathLeaks(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux"}
	key := releasetest.NewKey(t)
	svc := NewService(Config{
		StateDir: t.TempDir(), LocalRoots: []string{root}, Isolation: iso,
		PublisherAnchorPath: writePublisherAnchor(t, key.PublicPEM),
		Authorize:           func(context.Context, Request) error { return nil },
	})
	authorize := true
	handler := NewHandler(svc, func(context.Context) error {
		if !authorize {
			return errors.New("denied")
		}
		return nil
	})
	router := mux.NewRouter()
	handler.RegisterRoutes(router)

	request := func(method, path, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var payload map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &payload)
		return rec.Code, payload
	}

	authorize = false
	for _, route := range []string{sourceBuildRoute, sourceInspectRoute, sourceBindRoute, sourceStageRoute} {
		if code, _ := request(http.MethodPost, route, `{}`); code != http.StatusForbidden {
			t.Fatalf("unauthorized %s status = %d, want 403", route, code)
		}
	}
	authorize = true
	if code, payload := request(http.MethodPost, sourceBuildRoute, `{"unknown":true}`); code != http.StatusBadRequest || payload["code"] != CodeInvalidRequest {
		t.Fatalf("invalid request = %d %+v", code, payload)
	}
	body := `{"scenario":"demo","version":"1.0.0","repository":"` + repo + `"}`
	code, inspected := request(http.MethodPost, sourceInspectRoute, body)
	if code != http.StatusOK || inspected["status"] != StatusInspected || inspected["review_sha256"] == "" {
		t.Fatalf("inspect = %d %+v", code, inspected)
	}
	if repository, _ := inspected["repository"].(map[string]any); repository == nil {
		t.Fatalf("inspect repository missing: %+v", inspected)
	} else if location, _ := repository["location"].(map[string]any); location["value"] != "" {
		t.Fatalf("inspect exposed local path: %+v", location)
	}
	code, payload := request(http.MethodPost, sourceBuildRoute, body)
	if code != http.StatusPreconditionRequired || payload["code"] != CodeExecutionReviewRequired {
		t.Fatalf("unreviewed build = %d %+v", code, payload)
	}
	review := inspected["review_sha256"].(string)
	reviewed := `{"scenario":"demo","version":"1.0.0","repository":"` + repo + `","execution_review_sha256":"` + review + `"}`
	code, receipt := request(http.MethodPost, sourceBuildRoute, reviewed)
	if code != http.StatusOK || receipt["status"] != StatusStagedNeedsReleaseSigning || receipt["schema_version"] != SchemaVersion {
		t.Fatalf("build = %d %+v", code, receipt)
	}
	if repository, _ := receipt["repository"].(map[string]any); repository != nil {
		if location, _ := repository["location"].(map[string]any); location != nil && location["value"] != "" {
			t.Fatalf("build exposed local path: %+v", location)
		}
	}
	artifact, _ := receipt["artifact"].(map[string]any)
	digest, _ := artifact["sha256"].(string)
	stage, err := svc.OpenStage(digest)
	if err != nil {
		t.Fatal(err)
	}
	signedEntry, archive := signExistingStage(t, stage, key, false)
	bindPayload, err := json.Marshal(bindRequestFor(Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}, review, signedEntry, archive))
	if err != nil {
		t.Fatal(err)
	}
	code, bound := request(http.MethodPost, sourceBindRoute, string(bindPayload))
	if code != http.StatusOK || bound["status"] != StatusArtifactVerified {
		t.Fatalf("bind = %d %+v", code, bound)
	}
	for _, forbidden := range []string{"ArtifactPath", "artifact_path", "StagePath", "stage_path"} {
		for _, payload := range []map[string]any{receipt, bound} {
			if _, leaked := payload[forbidden]; leaked {
				t.Fatalf("server path %q leaked over HTTP: %+v", forbidden, payload)
			}
		}
	}
	// No path-like fields are accepted on the bind request.
	if code, _ := request(http.MethodPost, sourceBindRoute, `{"signed_entry_path":"/etc/passwd"}`); code != http.StatusBadRequest {
		t.Fatalf("bind accepted path field with status %d", code)
	}
}
