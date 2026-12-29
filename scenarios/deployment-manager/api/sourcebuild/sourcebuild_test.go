package sourcebuild

import (
	"context"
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

// makeRepo creates a disposable local Git repository under a configured local
// source root. MARKER records which commit the isolated packager saw.
func makeRepo(t *testing.T, root, scenario, version, marker string) (string, string) {
	t.Helper()
	repo := filepath.Join(root, "fixture-repo")
	if err := os.MkdirAll(filepath.Join(repo, "scenarios", scenario, ".vrooli"), 0700); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(repo, "scenarios", scenario, ".vrooli", "service.json"),
		`{"version":"`+version+`","service":{"name":"`+scenario+`"}}`)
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

type fakeIsolation struct {
	scenario string
	calls    int
	err      error
}

func (f *fakeIsolation) Run(ctx context.Context, req IsolationRun) (IsolationOutcome, error) {
	f.calls++
	if f.err != nil {
		return IsolationOutcome{}, f.err
	}
	marker, err := os.ReadFile(filepath.Join(req.SourceDir, "scenarios", f.scenario, "MARKER"))
	if err != nil {
		return IsolationOutcome{}, err
	}
	if err := os.WriteFile(req.OutputPath, append([]byte("package:"), marker...), 0600); err != nil {
		return IsolationOutcome{}, err
	}
	return IsolationOutcome{
		ArtifactPath: req.OutputPath,
		SandboxID:    "sandbox-test",
		Backend:      "bwrap",
		Level:        "required",
		Enforcements: []string{"network-deny", "filesystem-write-containment"},
	}, nil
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

func TestBuildDefaultBranchProducesPinnedSourcePackage(t *testing.T) {
	root := t.TempDir()
	repo, commit := makeRepo(t, root, testScenario, "1.2.3", "A")
	iso := &fakeIsolation{scenario: testScenario}
	svc := newTestService(t, root, iso)

	receipt, err := svc.Build(context.Background(), Request{
		Scenario: testScenario, Version: "1.2.3", Repository: repo, Target: "package",
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if receipt.Status != StatusSourceBuilt || receipt.Repository.Commit != commit {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.Repository.Reference.Kind != "default" || receipt.Repository.Reference.Name == "" {
		t.Fatalf("default reference = %+v", receipt.Repository.Reference)
	}
	if receipt.Repository.Location.Kind != "local" || receipt.Source.Snapshot != SourceSnapshotPinned {
		t.Fatalf("source identity = %+v / %+v", receipt.Repository.Location, receipt.Source)
	}
	if len(receipt.Source.ContentManifestSHA256) != 64 || len(receipt.Source.ScenarioTreeSHA256) != 64 || len(receipt.Artifact.SHA256) != 64 {
		t.Fatalf("digests are incomplete: %+v / %+v", receipt.Source, receipt.Artifact)
	}
	if receipt.Source.ScenarioVersion != "1.2.3" || receipt.Source.ScenarioRoot != "scenarios/demo" || receipt.Source.FileCount != 3 {
		t.Fatalf("source = %+v", receipt.Source)
	}
	if receipt.Candidate != nil {
		t.Fatalf("package target unexpectedly prepared desktop candidate: %+v", receipt.Candidate)
	}
	if iso.calls != 1 {
		t.Fatalf("isolation calls = %d, want 1", iso.calls)
	}
	data, err := os.ReadFile(receipt.ArtifactPath)
	if err != nil || string(data) != "package:A" {
		t.Fatalf("artifact = %q err=%v", string(data), err)
	}
	opened, err := svc.OpenArtifact(receipt.Artifact.SHA256)
	if err != nil || opened != receipt.ArtifactPath {
		t.Fatalf("OpenArtifact() = %q, %v", opened, err)
	}
}

func TestBuildSelectedBranchAndDesktopCandidate(t *testing.T) {
	root := t.TempDir()
	repo, first := makeRepo(t, root, testScenario, "2.0.0", "A")
	gitCmd(t, repo, "checkout", "-q", "-b", "release/next")
	second := commitMarker(t, repo, testScenario, "B")
	gitCmd(t, repo, "checkout", "-q", "-")
	iso := &fakeIsolation{scenario: testScenario}
	svc := newTestService(t, root, iso)

	receipt, err := svc.Build(context.Background(), Request{
		Scenario: testScenario, Version: "2.0.0", Repository: repo, Branch: "release/next", Target: "desktop", Platform: "linux",
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if receipt.Repository.Commit != second || receipt.Repository.Commit == first {
		t.Fatalf("commit = %q, want branch commit %q (default %q)", receipt.Repository.Commit, second, first)
	}
	if receipt.Repository.Reference != (ReferenceReceipt{Kind: "branch", Name: "release/next"}) {
		t.Fatalf("reference = %+v", receipt.Repository.Reference)
	}
	data, err := os.ReadFile(receipt.ArtifactPath)
	if err != nil || string(data) != "package:B" {
		t.Fatalf("artifact = %q err=%v", string(data), err)
	}
	if receipt.Candidate == nil || receipt.Candidate.Contract != CandidateSourceContract ||
		receipt.Candidate.SourceCommit != second || receipt.Candidate.Platform != "linux" ||
		receipt.Candidate.Status != CandidatePreparedIntake || receipt.Candidate.SourcePackageSHA256 != receipt.Artifact.SHA256 {
		t.Fatalf("candidate = %+v", receipt.Candidate)
	}
}

func TestChangedReferenceStillBuildsResolvedPinnedCommit(t *testing.T) {
	root := t.TempDir()
	repo, pinned := makeRepo(t, root, testScenario, "1.0.0", "A")
	gitCmd(t, repo, "checkout", "-q", "-b", "feature")
	svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
	svc.afterResolve = func() {
		commitMarker(t, repo, testScenario, "B")
	}

	receipt, err := svc.Build(context.Background(), Request{
		Scenario: testScenario, Version: "1.0.0", Repository: repo, Branch: "feature",
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if receipt.Repository.Commit != pinned {
		t.Fatalf("pinned commit = %q, want resolved %q", receipt.Repository.Commit, pinned)
	}
	if tip := gitCmd(t, repo, "rev-parse", "feature"); tip == pinned {
		t.Fatal("fixture reference did not move")
	}
	data, err := os.ReadFile(receipt.ArtifactPath)
	if err != nil || string(data) != "package:A" {
		t.Fatalf("artifact = %q err=%v, want pinned content", string(data), err)
	}
}

func TestRefusesNestedRepositorySources(t *testing.T) {
	t.Run("local path nested inside another repository", func(t *testing.T) {
		root := t.TempDir()
		repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
		nested := filepath.Join(repo, "scenarios", testScenario, "ui")
		svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
		_, err := svc.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: nested})
		if CodeOf(err) != CodeUnsafeSource {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodeUnsafeSource)
		}
	})
	t.Run("tracked submodule declaration", func(t *testing.T) {
		root := t.TempDir()
		repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
		writeTestFile(t, filepath.Join(repo, ".gitmodules"), "[submodule \"nested\"]\n\tpath = nested\n\turl = https://example.test/nested.git\n")
		gitCmd(t, repo, "add", ".gitmodules")
		gitCmd(t, repo, "commit", "-q", "-m", "submodule")
		svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
		_, err := svc.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo})
		if CodeOf(err) != CodeUnsafeSource {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodeUnsafeSource)
		}
	})
	t.Run("gitlink without submodule declaration", func(t *testing.T) {
		root := t.TempDir()
		repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
		gitCmd(t, repo, "update-index", "--add", "--cacheinfo", "160000,1111111111111111111111111111111111111111,nested")
		gitCmd(t, repo, "commit", "-q", "-m", "gitlink")
		svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
		_, err := svc.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo})
		if CodeOf(err) != CodeUnsafeSource {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodeUnsafeSource)
		}
	})
}

func TestRefusesUnsafeSources(t *testing.T) {
	t.Run("escaping symlink", func(t *testing.T) {
		root := t.TempDir()
		repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
		if err := os.Symlink("../../../outside", filepath.Join(repo, "scenarios", testScenario, "escape")); err != nil {
			t.Fatal(err)
		}
		gitCmd(t, repo, "add", "scenarios/demo/escape")
		gitCmd(t, repo, "commit", "-q", "-m", "escape")
		svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
		_, err := svc.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo})
		if CodeOf(err) != CodeUnsafeSource {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodeUnsafeSource)
		}
	})
	t.Run("absolute symlink", func(t *testing.T) {
		root := t.TempDir()
		repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
		if err := os.Symlink("/etc/passwd", filepath.Join(repo, "scenarios", testScenario, "absolute")); err != nil {
			t.Fatal(err)
		}
		gitCmd(t, repo, "add", "scenarios/demo/absolute")
		gitCmd(t, repo, "commit", "-q", "-m", "absolute")
		svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
		_, err := svc.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo})
		if CodeOf(err) != CodeUnsafeSource {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodeUnsafeSource)
		}
	})
	t.Run("version mismatch", func(t *testing.T) {
		root := t.TempDir()
		repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
		svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
		_, err := svc.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.1", Repository: repo})
		if CodeOf(err) != CodeInvalidRequest {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodeInvalidRequest)
		}
	})
	t.Run("manifest scenario mismatch", func(t *testing.T) {
		root := t.TempDir()
		repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
		writeTestFile(t, filepath.Join(repo, "scenarios", testScenario, ".vrooli", "service.json"),
			`{"version":"1.0.0","service":{"name":"other"}}`)
		gitCmd(t, repo, "add", ".")
		gitCmd(t, repo, "commit", "-q", "-m", "wrong scenario")
		svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
		_, err := svc.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo})
		if CodeOf(err) != CodeInvalidRequest {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodeInvalidRequest)
		}
	})
	t.Run("required request fields", func(t *testing.T) {
		root := t.TempDir()
		repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
		svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
		cases := []Request{
			{Scenario: testScenario, Version: "latest", Repository: repo},
			{Scenario: "Bad/Name", Version: "1.0.0", Repository: repo},
			{Scenario: testScenario, Version: "1.0.0", Repository: repo, Branch: "a", Tag: "b"},
			{Scenario: testScenario, Version: "1.0.0", Repository: repo, Target: "desktop"},
			{Scenario: testScenario, Version: "1.0.0", Repository: repo, Platform: "linux"},
			{Scenario: testScenario, Version: "1.0.0", Repository: repo, Branch: "-evil"},
		}
		for _, req := range cases {
			if _, err := svc.Build(context.Background(), req); CodeOf(err) != CodeInvalidRequest {
				t.Fatalf("request %+v error = %v code=%q, want %s", req, err, CodeOf(err), CodeInvalidRequest)
			}
		}
	})
}

func TestRefusesUnsupportedRepositoryLocations(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	outside := t.TempDir()
	outsideRepo, _ := makeRepo(t, outside, testScenario, "1.0.0", "A")
	svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
	cases := []string{
		"http://example.test/repo.git",
		"ssh://git@example.test/repo.git",
		"git@example.test:repo.git",
		"https://user:secret@example.test/repo.git",
		"https://example.test/repo.git?token=1",
		filepath.Join(repo, "..", "does-not-exist"),
		outsideRepo,
	}
	for _, location := range cases {
		_, err := svc.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: location})
		if CodeOf(err) != CodeUnsupportedLocation {
			t.Fatalf("location %q error = %v code=%q, want %s", location, err, CodeOf(err), CodeUnsupportedLocation)
		}
	}
	// Local repositories are refused until an explicit local root exists.
	closed := NewService(Config{
		StateDir:  t.TempDir(),
		Isolation: &fakeIsolation{scenario: testScenario},
		Authorize: func(context.Context, Request) error { return nil },
	})
	if _, err := closed.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}); CodeOf(err) != CodeUnsupportedLocation {
		t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodeUnsupportedLocation)
	}
}

func TestWorkAuthorizationAndPrerequisites(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	iso := &fakeIsolation{scenario: testScenario}
	denied := NewService(Config{
		StateDir:   t.TempDir(),
		LocalRoots: []string{root},
		Isolation:  iso,
		Authorize:  func(context.Context, Request) error { return errors.New("not allowed") },
	})
	if _, err := denied.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}); CodeOf(err) != CodeUnauthorized {
		t.Fatalf("authorization error = %v code=%q", err, CodeOf(err))
	}
	if iso.calls != 0 {
		t.Fatal("unauthorized request reached acquisition or build")
	}
	noAuth := NewService(Config{StateDir: t.TempDir(), LocalRoots: []string{root}, Isolation: iso})
	if _, err := noAuth.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}); CodeOf(err) != CodeUnauthorized {
		t.Fatalf("missing authorizer error = %v code=%q", err, CodeOf(err))
	}

	missing := newTestService(t, root, &fakeIsolation{scenario: testScenario, err: newPrerequisite("workspace-sandbox managed isolation is unavailable")})
	_, err := missing.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo})
	if CodeOf(err) != CodePrerequisitesMissing || len(PrerequisitesOf(err)) != 1 {
		t.Fatalf("prerequisite error = %v code=%q prereqs=%v", err, CodeOf(err), PrerequisitesOf(err))
	}
	unconfigured := NewService(Config{
		StateDir: t.TempDir(), LocalRoots: []string{root},
		Authorize: func(context.Context, Request) error { return nil },
	})
	if _, err := unconfigured.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}); CodeOf(err) != CodePrerequisitesMissing {
		t.Fatalf("unconfigured isolation error = %v code=%q", err, CodeOf(err))
	}
}

func TestWorkspaceSandboxIsolationEnforcesContract(t *testing.T) {
	t.Setenv("AWS_SECRET_ACCESS_KEY", "parent-secret-must-not-cross")
	merged := t.TempDir()
	artifactBytes := []byte("isolated-package-bytes")
	var created, executed map[string]any
	deleted := false
	execContainment := map[string]any{
		"level": "required", "backend": "bwrap", "mode": "protected",
		"enforcements": []string{"network-deny", "filesystem-write-containment"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes":
			_ = json.NewDecoder(r.Body).Decode(&created)
			w.WriteHeader(http.StatusCreated)
			_, _ = io_WriteString(w, `{"id":"sandbox-123","mergedDir":"`+merged+`","status":"active"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes/sandbox-123/exec":
			_ = json.NewDecoder(r.Body).Decode(&executed)
			if err := os.WriteFile(filepath.Join(merged, sandboxOutputFileName), artifactBytes, 0600); err != nil {
				t.Errorf("write exec artifact: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"exitCode": 0, "stderr": "", "containment": execContainment})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/sandboxes/sandbox-123":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	source := t.TempDir()
	output := filepath.Join(t.TempDir(), PackageFileName)
	outcome, err := (&WorkspaceSandboxIsolation{BaseURL: server.URL}).Run(context.Background(), IsolationRun{
		SourceDir: source, OutputPath: output, Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	data, err := os.ReadFile(output)
	if err != nil || string(data) != string(artifactBytes) {
		t.Fatalf("artifact = %q err=%v", string(data), err)
	}
	if outcome.Backend != "bwrap" || outcome.SandboxID != "sandbox-123" || !deleted {
		t.Fatalf("outcome = %+v deleted=%v", outcome, deleted)
	}
	if created["projectRoot"] != source || created["scopePath"] != source {
		t.Fatalf("sandbox create request = %+v", created)
	}
	if executed["command"] != "tar" || executed["workingDir"] != "/workspace" ||
		executed["isolationLevel"] != "full" || executed["executionMode"] != "protected" ||
		executed["allowNetwork"] != false || executed["disableHostHome"] != true {
		t.Fatalf("exec request = %+v", executed)
	}
	env, _ := executed["env"].(map[string]any)
	if _, leaked := env["AWS_SECRET_ACCESS_KEY"]; leaked {
		t.Fatalf("parent credentials leaked into isolated build env: %+v", env)
	}
}

func io_WriteString(w http.ResponseWriter, value string) (int, error) {
	w.Header().Set("Content-Type", "application/json")
	return w.Write([]byte(value))
}

func TestWorkspaceSandboxIsolationReportsPrerequisites(t *testing.T) {
	t.Run("missing protected containment", func(t *testing.T) {
		merged := t.TempDir()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes":
				w.WriteHeader(http.StatusCreated)
				_, _ = io_WriteString(w, `{"id":"sandbox-1","mergedDir":"`+merged+`","status":"active"}`)
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes/sandbox-1/exec":
				_ = os.WriteFile(filepath.Join(merged, sandboxOutputFileName), []byte("bytes"), 0600)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"exitCode": 0,
					"containment": map[string]any{
						"level": "none", "backend": "none", "mode": "tracking",
						"gaps": []string{"network-isolation"},
					},
				})
			default:
				w.WriteHeader(http.StatusNoContent)
			}
		}))
		defer server.Close()
		_, err := (&WorkspaceSandboxIsolation{BaseURL: server.URL}).Run(context.Background(), IsolationRun{
			SourceDir: t.TempDir(), OutputPath: filepath.Join(t.TempDir(), PackageFileName), Timeout: time.Minute,
		})
		if CodeOf(err) != CodePrerequisitesMissing {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodePrerequisitesMissing)
		}
	})
	t.Run("toolchain not embedded", func(t *testing.T) {
		merged := t.TempDir()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes":
				w.WriteHeader(http.StatusCreated)
				_, _ = io_WriteString(w, `{"id":"sandbox-2","mergedDir":"`+merged+`","status":"active"}`)
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes/sandbox-2/exec":
				_ = json.NewEncoder(w).Encode(map[string]any{"exitCode": 127, "stderr": "tar: not found"})
			default:
				w.WriteHeader(http.StatusNoContent)
			}
		}))
		defer server.Close()
		_, err := (&WorkspaceSandboxIsolation{BaseURL: server.URL}).Run(context.Background(), IsolationRun{
			SourceDir: t.TempDir(), OutputPath: filepath.Join(t.TempDir(), PackageFileName), Timeout: time.Minute,
		})
		if CodeOf(err) != CodePrerequisitesMissing || !strings.Contains(strings.Join(PrerequisitesOf(err), " "), "tar") {
			t.Fatalf("error = %v code=%q prereqs=%v", err, CodeOf(err), PrerequisitesOf(err))
		}
	})
	t.Run("service unavailable", func(t *testing.T) {
		_, err := (&WorkspaceSandboxIsolation{BaseURL: "http://127.0.0.1:1", Client: &http.Client{Timeout: time.Second}}).Run(context.Background(), IsolationRun{
			SourceDir: t.TempDir(), OutputPath: filepath.Join(t.TempDir(), PackageFileName), Timeout: time.Minute,
		})
		if CodeOf(err) != CodePrerequisitesMissing {
			t.Fatalf("error = %v code=%q, want %s", err, CodeOf(err), CodePrerequisitesMissing)
		}
	})
}

func TestHandlerAuthorizationAndResponses(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	svc := newTestService(t, root, &fakeIsolation{scenario: testScenario})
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
	if code, _ := request(http.MethodPost, sourceBuildRoute, `{}`); code != http.StatusForbidden {
		t.Fatalf("unauthorized status = %d, want 403", code)
	}
	authorize = true
	if code, payload := request(http.MethodPost, sourceBuildRoute, `{"unknown":true}`); code != http.StatusBadRequest || payload["code"] != CodeInvalidRequest {
		t.Fatalf("invalid request = %d %+v", code, payload)
	}
	body := `{"scenario":"demo","version":"1.0.0","repository":"` + repo + `"}`
	code, payload := request(http.MethodPost, sourceBuildRoute, body)
	if code != http.StatusOK || payload["status"] != StatusSourceBuilt || payload["schema_version"] != SchemaVersion {
		t.Fatalf("success = %d %+v", code, payload)
	}
	if _, leaked := payload["ArtifactPath"]; leaked {
		t.Fatalf("host artifact path leaked over HTTP: %+v", payload)
	}
	if _, leaked := payload["artifact_path"]; leaked {
		t.Fatalf("host artifact path leaked over HTTP: %+v", payload)
	}
}
