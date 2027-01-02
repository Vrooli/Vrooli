package sourcebuild

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveTrustedBuilderUsesExplicitManagedLayoutAndPinnedFiles(t *testing.T) {
	root := makeBuilderToolchainRoot(t)
	builder, err := ResolveTrustedBuilder(root)
	if err != nil {
		t.Fatalf("ResolveTrustedBuilder() error = %v", err)
	}
	if builder.Executable != "/opt/deployment-manager-builder/bin/vrooli" {
		t.Fatalf("builder executable = %q", builder.Executable)
	}
	if len(builder.PolicyFiles) != 1 || builder.PolicyFiles[0].Source != filepath.Join(root, "bin", "vrooli") || len(builder.PolicyHashes[builder.PolicyFiles[0].Source]) != 64 {
		t.Fatalf("builder policy files = %+v hashes=%+v", builder.PolicyFiles, builder.PolicyHashes)
	}
	if len(builder.ToolchainRoots) != 1 || builder.ToolchainRoots[0].Name != "go" || builder.ToolchainRoots[0].Source != filepath.Join(root, "opt", "go", "go") {
		t.Fatalf("builder toolchain roots = %+v", builder.ToolchainRoots)
	}
	if len(builder.Identity) != 64 || len(builder.GoRootDigest) != 64 || len(builder.BuilderSHA256) != 64 || builder.GoVersion != "go1.26.0" {
		t.Fatalf("builder identity = %+v", builder)
	}
	if builder.Env["GOROOT"] != "/opt/deployment-manager-builder/go" || builder.Env["GOTOOLCHAIN"] != "local" {
		t.Fatalf("builder env = %+v", builder.Env)
	}
	if got, want := builder.Env["PATH"], "/opt/deployment-manager-builder/go/bin:/opt/deployment-manager-builder/bin:/usr/local/go/bin:/usr/bin:/bin"; got != want {
		t.Fatalf("builder PATH = %q, want fixed %q", got, want)
	}
}

func TestResolveTrustedBuilderHonorsExplicitEnvironmentRoot(t *testing.T) {
	root := makeBuilderToolchainRoot(t)
	t.Setenv(BuilderToolchainRootEnvVar, root)
	builder, err := ResolveTrustedBuilder()
	if err != nil {
		t.Fatalf("ResolveTrustedBuilder() error = %v", err)
	}
	if builder.Root != root {
		t.Fatalf("builder root = %q, want %q", builder.Root, root)
	}
}

func TestResolveTrustedBuilderRejectsUnprovisionedOrTamperedLayout(t *testing.T) {
	t.Run("missing binary", func(t *testing.T) {
		root := makeBuilderToolchainRoot(t)
		if err := os.Remove(filepath.Join(root, "bin", "vrooli")); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveTrustedBuilder(root); err == nil {
			t.Fatal("builder without vrooli binary was accepted")
		}
	})
	t.Run("invalid go version", func(t *testing.T) {
		root := makeBuilderToolchainRoot(t)
		if err := os.WriteFile(filepath.Join(root, "opt", "go", "go", "VERSION"), []byte("not-a-go-release\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveTrustedBuilder(root); err == nil {
			t.Fatal("builder with invalid Go VERSION was accepted")
		}
	})
	t.Run("symlink builder", func(t *testing.T) {
		root := makeBuilderToolchainRoot(t)
		real := filepath.Join(root, "bin", "vrooli-real")
		if err := os.Rename(filepath.Join(root, "bin", "vrooli"), real); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, filepath.Join(root, "bin", "vrooli")); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveTrustedBuilder(root); err == nil {
			t.Fatal("symlink builder executable was accepted")
		}
	})
}

func TestWorkspaceSandboxIsolationRequiresProvisionedBuilder(t *testing.T) {
	_, err := (&WorkspaceSandboxIsolation{
		BaseURL:       "http://127.0.0.1:1",
		ToolchainRoot: filepath.Join(t.TempDir(), "absent"),
	}).Run(context.Background(), IsolationRun{
		SourceDir: t.TempDir(), OutputDir: t.TempDir(), Command: "vrooli",
		Outputs: []string{"stage/entry.json"}, Timeout: 1,
	})
	if CodeOf(err) != CodePrerequisitesMissing || !strings.Contains(strings.Join(PrerequisitesOf(err), " "), "toolchain") {
		t.Fatalf("missing trusted builder error = %v code=%q prereqs=%v", err, CodeOf(err), PrerequisitesOf(err))
	}
}

func TestServiceRefusesBuilderThatMutatesReviewedSource(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.0.0", osName: "linux", mutateSource: true}
	svc := newTestService(t, root, iso)
	inspection, err := svc.Inspect(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo})
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	_, err = svc.Build(context.Background(), Request{Scenario: testScenario, Version: "1.0.0", Repository: repo, ExecutionReviewSHA256: inspection.ReviewSHA256})
	if CodeOf(err) != CodeExecutionReviewMismatch || !strings.Contains(strings.ToLower(err.Error()), "source changed") {
		t.Fatalf("builder source mutation error = %v code=%q", err, CodeOf(err))
	}
}

func TestWorkspaceSandboxIsolationEnforcesReadOnlySourceWritePolicy(t *testing.T) {
	// The protected builder request must carry both the stage-only write
	// policy and the trusted toolchain mounts; a source tree without them is
	// never treated as writable by default.
	root := makeBuilderToolchainRoot(t)
	toolchain, err := ResolveTrustedBuilder(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateTrustedBuilder(toolchain); err != nil {
		t.Fatalf("resolved builder invalid: %v", err)
	}
	if err := validateWritablePaths([]string{".deployment-manager-stage-abc"}); err != nil {
		t.Fatalf("stage path rejected: %v", err)
	}
	for _, bad := range [][]string{{"../escape"}, {"a/b"}, {""}, {"."}} {
		if err := validateWritablePaths(bad); err == nil {
			t.Fatalf("unsafe writable path %v was accepted", bad)
		}
	}
}

func TestResolveTrustedBuilderIdentityChangesWithContent(t *testing.T) {
	root := makeBuilderToolchainRoot(t)
	before, err := ResolveTrustedBuilder(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "opt", "go", "go", "VERSION"), []byte("go1.26.1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	afterVersion, err := ResolveTrustedBuilder(root)
	if err != nil {
		t.Fatal(err)
	}
	if afterVersion.Identity == before.Identity || afterVersion.GoVersion == before.GoVersion {
		t.Fatalf("Go version change was not bound to identity: before=%+v after=%+v", before, afterVersion)
	}
	if err := os.WriteFile(filepath.Join(root, "opt", "go", "go", "VERSION"), []byte("go1.26.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "opt", "go", "go", "extra.txt"), []byte("extra"), 0600); err != nil {
		t.Fatal(err)
	}
	afterContent, err := ResolveTrustedBuilder(root)
	if err != nil {
		t.Fatal(err)
	}
	if afterContent.Identity == before.Identity || afterContent.GoRootDigest == before.GoRootDigest {
		t.Fatalf("Go content change was not bound to identity: before=%+v after=%+v", before, afterContent)
	}
	if err := os.WriteFile(filepath.Join(root, "bin", "vrooli"), []byte("#!/bin/sh\necho changed\n"), 0755); err != nil {
		t.Fatal(err)
	}
	afterBuilder, err := ResolveTrustedBuilder(root)
	if err != nil {
		t.Fatal(err)
	}
	if afterBuilder.Identity == afterContent.Identity || afterBuilder.BuilderSHA256 == afterContent.BuilderSHA256 {
		t.Fatalf("builder binary change was not bound to identity: before=%+v after=%+v", afterContent, afterBuilder)
	}
}

func TestWorkspaceSandboxIsolationRejectsIncompatibleServiceBeforeCreatingSandbox(t *testing.T) {
	created := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/driver/containment" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"backend": "bwrap", "available": true,
				"enforcements": []string{"filesystem-write-containment", "read-only-policy-files", "network-deny"},
			})
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes" {
			created = true
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	_, err := (&WorkspaceSandboxIsolation{BaseURL: server.URL, ToolchainRoot: makeBuilderToolchainRoot(t)}).Run(context.Background(), IsolationRun{
		SourceDir: t.TempDir(), OutputDir: t.TempDir(), Command: "vrooli",
		Outputs: []string{"stage/entry.json"}, WritablePaths: []string{".stage"}, Timeout: time.Minute,
	})
	if CodeOf(err) != CodePrerequisitesMissing || !strings.Contains(err.Error(), "incompatible") || !strings.Contains(err.Error(), "read-only-toolchain-roots") {
		t.Fatalf("incompatible service error = %v code=%q", err, CodeOf(err))
	}
	if created {
		t.Fatal("incompatible service received a sandbox create request")
	}
}

func TestServiceBindsBuilderIdentityIntoReviewAndRefusesChangeAfterConsent(t *testing.T) {
	root := t.TempDir()
	repo, _ := makeRepo(t, root, testScenario, "1.0.0", "A")
	builderRoot := makeBuilderToolchainRoot(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/driver/containment" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"backend": "bwrap", "available": true,
				"enforcements": []string{"filesystem-write-containment", "workspace-write-policy", "read-only-policy-files", "read-only-toolchain-roots", "network-deny", "pid-namespace", "path-illusion"},
			})
			return
		}
		http.Error(w, "unexpected create/exec after review mismatch", http.StatusInternalServerError)
	}))
	defer server.Close()
	iso := &WorkspaceSandboxIsolation{BaseURL: server.URL, ToolchainRoot: builderRoot}
	svc := NewService(Config{StateDir: t.TempDir(), LocalRoots: []string{root}, Isolation: iso, Authorize: func(context.Context, Request) error { return nil }})
	req := Request{Scenario: testScenario, Version: "1.0.0", Repository: repo}
	inspection, err := svc.Inspect(context.Background(), req)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	identity, err := iso.BuilderToolchainIdentity(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	foundIdentity := false
	for _, requirement := range inspection.Requirements {
		if requirement.ID == RequirementBuilderToolchain {
			if !requirement.Satisfied || !strings.Contains(requirement.Detail, "identity_sha256="+identity) {
				t.Fatalf("builder requirement does not bind identity: %+v identity=%s", requirement, identity)
			}
			foundIdentity = true
		}
	}
	if !foundIdentity {
		t.Fatal("builder-toolchain requirement missing")
	}
	if err := os.WriteFile(filepath.Join(builderRoot, "opt", "go", "go", "extra.txt"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	req.ExecutionReviewSHA256 = inspection.ReviewSHA256
	_, err = svc.Build(context.Background(), req)
	if CodeOf(err) != CodeExecutionReviewMismatch {
		t.Fatalf("changed builder after review error = %v code=%q", err, CodeOf(err))
	}
	changedInspection, err := svc.Inspect(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if changedInspection.ReviewSHA256 == inspection.ReviewSHA256 {
		t.Fatal("execution review digest did not change when builder content changed")
	}
}

func TestWorkspaceSandboxIsolationRefusesBuilderChangeDuringBuild(t *testing.T) {
	builderRoot := makeBuilderToolchainRoot(t)
	merged := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/driver/containment":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"backend": "bwrap", "available": true,
				"enforcements": []string{"filesystem-write-containment", "workspace-write-policy", "read-only-policy-files", "read-only-toolchain-roots", "network-deny", "pid-namespace", "path-illusion"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sandboxes":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "sb", "mergedDir": merged, "status": "active"})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/files/content"):
			http.NotFound(w, r)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/files/mkdir"):
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/exec"):
			_ = os.WriteFile(filepath.Join(builderRoot, "opt", "go", "go", "changed-during-build.txt"), []byte("changed"), 0600)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"exitCode": 0,
				"containment": map[string]any{
					"level": "required", "backend": "bwrap", "mode": "protected",
					"enforcements": []string{"network-deny", "filesystem-write-containment", "read-only-toolchain-roots"},
				},
			})
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	toolchain, err := ResolveTrustedBuilder(builderRoot)
	if err != nil {
		t.Fatal(err)
	}
	_, err = (&WorkspaceSandboxIsolation{BaseURL: server.URL, ToolchainRoot: builderRoot}).Run(context.Background(), IsolationRun{
		SourceDir: t.TempDir(), OutputDir: t.TempDir(), Command: "vrooli",
		Outputs: []string{"stage/entry.json"}, WritablePaths: []string{".stage"}, Timeout: time.Minute,
		ExpectedToolchainIdentity: toolchain.Identity,
	})
	if CodeOf(err) != CodeExecutionReviewMismatch || !strings.Contains(strings.ToLower(err.Error()), "changed during") {
		t.Fatalf("changed-during-build error = %v code=%q", err, CodeOf(err))
	}
}
