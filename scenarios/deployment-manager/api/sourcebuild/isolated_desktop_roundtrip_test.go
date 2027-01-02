package sourcebuild

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"deployment-manager/internal/authz"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

const (
	isolatedDesktopOptIn        = "VROOLI_GIT_DESKTOP_ROUNDTRIP"
	isolatedDesktopAppCheckEnv  = "VROOLI_GIT_DESKTOP_APP_CHECK"
	isolatedDesktopCatalogEnv   = "VROOLI_GIT_DESKTOP_CATALOG_TOOL"
	isolatedDesktopSandboxEnv   = "VROOLI_GIT_DESKTOP_SANDBOX_URL"
	isolatedDesktopReleasePath  = "/__test__/desktop-release-sign"
	isolatedDesktopBranch       = "release"
	isolatedDesktopScenario     = "desk"
	isolatedDesktopVersion      = "1.0.0"
	isolatedDesktopReleaseStamp = "2026-12-29"
)

type isolatedDesktopSignResult struct {
	EntrySigned            json.RawMessage `json:"entry_signed"`
	ComponentArchiveBase64 string          `json:"component_archive_base64"`
	Startup                json.RawMessage `json:"startup"`
}

// isolatedDesktopReady extends the shared cross-module handshake with the
// producer-staged bundled desktop catalog and its layout pin, matching how the
// desktop packager links the pin into the onboarding app.
type isolatedDesktopReady struct {
	ProducerURL   string `json:"producer_url"`
	AnchorPEM     string `json:"anchor_pem"`
	Repository    string `json:"repository"`
	Commit        string `json:"commit"`
	Branch        string `json:"branch"`
	Scenario      string `json:"scenario"`
	Version       string `json:"version"`
	ProducerRoot  string `json:"producer_root"`
	ProducerState string `json:"producer_state"`
	ProducerTemp  string `json:"producer_temp"`
	CatalogRoot   string `json:"catalog_root"`
	CatalogPin    string `json:"catalog_pin"`
}

type isolatedDesktopSignJob struct {
	digest string
	reply  chan isolatedDesktopSignReply
}

type isolatedDesktopSignReply struct {
	result isolatedDesktopSignResult
	err    error
}

type isolatedDesktopResult struct {
	ProducerRoot                  string `json:"producer_root"`
	ProducerState                 string `json:"producer_state"`
	ConsumerRoot                  string `json:"consumer_root"`
	ConsumerHome                  string `json:"consumer_home"`
	ConsumerState                 string `json:"consumer_state"`
	Scenario                      string `json:"scenario"`
	Version                       string `json:"version"`
	Branch                        string `json:"branch"`
	Commit                        string `json:"commit"`
	ArtifactSHA256                string `json:"artifact_sha256"`
	EntrySHA256                   string `json:"entry_sha256"`
	StartupSHA256                 string `json:"startup_sha256"`
	ReleaseID                     string `json:"release_id"`
	Fingerprint                   string `json:"fingerprint"`
	CandidateValidated            bool   `json:"candidate_validated"`
	BundledMode                   bool   `json:"bundled_mode"`
	MissingStartupRefused         bool   `json:"missing_startup_refused"`
	WrongStartupRefused           bool   `json:"wrong_startup_refused"`
	Installed                     bool   `json:"installed"`
	QualifiedProof                bool   `json:"qualified_proof"`
	Reopened                      bool   `json:"reopened"`
	SavedDataPreserved            bool   `json:"saved_data_preserved"`
	PlanReopened                  bool   `json:"plan_reopened"`
	WrongOwnerRefused             bool   `json:"wrong_owner_refused"`
	WrongActorRefused             bool   `json:"wrong_actor_refused"`
	UnauthorizedRefused           bool   `json:"unauthorized_refused"`
	ProducerUnauthorizedRefused   bool   `json:"producer_unauthorized_refused"`
	ChangedProducerRefused        bool   `json:"changed_producer_refused"`
	ChangedConsumerRefused        bool   `json:"changed_consumer_refused"`
	ChangedConsumerStartupRefused bool   `json:"changed_consumer_startup_refused"`
	PublicConnectHandler          bool   `json:"public_connect_handler"`
	GeneratedConnectClient        bool   `json:"generated_connect_client"`
	NoPrivateLeak                 bool   `json:"no_private_leak"`
}

// TestIsolatedDesktopRoundTripGitHandoffWorkflow proves the bundled Cepheus
// desktop mode end to end: a clean local Git fixture desktop app builds through
// the protected trusted builder into an unsigned candidate, the real trusted
// apppackage startup checker qualifies the exact staged package on Linux in an
// isolated namespace, a throwaway release anchor signs the proved entry, the
// signed media attaches the real started.json to the exact stored sourcebuild
// stage, and the bundled Onboarding library reviews/imports/reopens it in an
// isolated temp home through the real public Onboarding Git Connect handler and
// generated Connect client while refusing tampering and missing proofs.
func TestIsolatedDesktopRoundTripGitHandoffWorkflow(t *testing.T) {
	if strings.TrimSpace(os.Getenv(isolatedDesktopOptIn)) != "1" {
		t.Skip("set VROOLI_GIT_DESKTOP_ROUNDTRIP=1 to run the real isolated desktop source-build round trip")
	}
	builderRoot := strings.TrimSpace(os.Getenv(BuilderToolchainRootEnvVar))
	if builderRoot == "" {
		toolchain, err := ResolveTrustedBuilder()
		if err != nil {
			t.Fatalf("resolve trusted builder for isolated desktop round trip (or set %s): %v", BuilderToolchainRootEnvVar, err)
		}
		builderRoot = toolchain.Root
	}
	sandboxURL := startIsolatedWorkspaceSandbox(t)

	control := t.TempDir()
	paths := map[string]string{
		"producerRoot":  filepath.Join(control, "producer", "root"),
		"producerState": filepath.Join(control, "producer", "state"),
		"producerTemp":  filepath.Join(control, "producer", "tmp"),
		"producerHome":  filepath.Join(control, "producer", "home"),
		"consumerRoot":  filepath.Join(control, "consumer", "root"),
		"consumerState": filepath.Join(control, "consumer", "state"),
		"consumerTemp":  filepath.Join(control, "consumer", "tmp"),
		"consumerHome":  filepath.Join(control, "consumer", "home"),
	}
	for _, dir := range paths {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	unset := func(env []string, key string) []string {
		out := env[:0]
		for _, item := range env {
			if !strings.HasPrefix(item, key+"=") {
				out = append(out, item)
			}
		}
		return out
	}
	roleEnv := func(role, root, state, temp, home string) []string {
		env := append([]string(nil), os.Environ()...)
		for _, key := range []string{
			crossModuleRoleEnv, "HOME", "TMPDIR", "VROOLI_HOME", "VROOLI_ROOT",
			"VROOLI_API_BASE_URL", "VROOLI_API_PORT", "VROOLI_AUTH_SOCKET",
			"VROOLI_RESOURCE_STORAGE_ROOT", "VROOLI_RESOURCE_ARTIFACT_DIR",
			"XDG_RUNTIME_DIR", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
			"http_proxy", "https_proxy", "all_proxy", "no_proxy",
			isolatedDesktopSandboxEnv, isolatedDesktopAppCheckEnv, isolatedDesktopCatalogEnv,
		} {
			env = unset(env, key)
		}
		env = append(env,
			"GOMAXPROCS=2",
			"GOWORK=off",
			"GOPROXY=off",
			"VROOLI_LOCAL_REFRESH=0",
			BuilderToolchainRootEnvVar+"="+builderRoot,
			crossModuleRoleEnv+"="+role,
			crossModuleDirEnv+"="+control,
			crossModuleRootEnv+"="+root,
			crossModuleStateEnv+"="+state,
			crossModuleTempEnv+"="+temp,
			crossModuleHomeEnv+"="+home,
			"HOME="+home,
			"TMPDIR="+temp,
		)
		return env
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate sourcebuild isolated desktop test file")
	}
	repoRoot := filepath.Join(filepath.Dir(sourceFile), "..", "..", "..", "..")
	repoRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	appCheckBin := filepath.Join(control, "vrooli-app-check")
	buildCheckCtx, buildCheckCancel := context.WithTimeout(ctx, 3*time.Minute)
	buildCheck := exec.CommandContext(buildCheckCtx, "go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-o", appCheckBin, "./cmd/vrooli-app-check")
	buildCheck.Dir = repoRoot
	buildCheck.Env = append(unset(append([]string(nil), os.Environ()...), crossModuleRoleEnv), "GOMAXPROCS=2", "GOWORK=off", "GOPROXY=off")
	if out, err := buildCheck.CombinedOutput(); err != nil {
		buildCheckCancel()
		t.Fatalf("build trusted apppackage startup checker: %v\n%s", err, out)
	}
	catalogTool := filepath.Join(control, "desktop-catalog")
	buildCatalog := exec.CommandContext(buildCheckCtx, "go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-o", catalogTool, "./internal/applist/cmd/desktop-catalog")
	buildCatalog.Dir = repoRoot
	buildCatalog.Env = buildCheck.Env
	if out, err := buildCatalog.CombinedOutput(); err != nil {
		buildCheckCancel()
		t.Fatalf("build desktop catalog owner tool: %v\n%s", err, out)
	}
	buildCheckCancel()

	producerLog := &crossModuleLockedBuffer{}
	producer := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestIsolatedDesktopRoundTripProducerHelper$", "-test.v", "-test.timeout=420s")
	producer.Env = append(roleEnv("producer", paths["producerRoot"], paths["producerState"], paths["producerTemp"], paths["producerHome"]),
		isolatedDesktopSandboxEnv+"="+sandboxURL, isolatedDesktopAppCheckEnv+"="+appCheckBin, isolatedDesktopCatalogEnv+"="+catalogTool)
	producer.Stdout = producerLog
	producer.Stderr = producerLog
	producerStdin, err := producer.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := producer.Start(); err != nil {
		t.Fatalf("start isolated desktop producer helper: %v", err)
	}
	producerDone := make(chan error, 1)
	go func() { producerDone <- producer.Wait() }()
	producerExited := false
	var producerExit error
	stopProducer := func() {
		if producerExited {
			return
		}
		_ = producerStdin.Close()
		select {
		case producerExit = <-producerDone:
		case <-time.After(10 * time.Second):
			_ = producer.Process.Kill()
			producerExit = <-producerDone
		}
		producerExited = true
	}
	defer stopProducer()

	readyPath := filepath.Join(control, "ready.json")
	var ready isolatedDesktopReady
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if raw, readErr := os.ReadFile(readyPath); readErr == nil && len(raw) > 0 {
			if err := json.Unmarshal(raw, &ready); err != nil {
				t.Fatalf("decode isolated desktop producer ready handshake: %v\n%s", err, producerLog.String())
			}
			break
		}
		select {
		case producerExit = <-producerDone:
			producerExited = true
			t.Fatalf("isolated desktop producer exited before ready: %v\n%s", producerExit, producerLog.String())
		case <-ctx.Done():
			t.Fatalf("isolated desktop producer did not become ready: %v\n%s", ctx.Err(), producerLog.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("isolated desktop producer readiness timed out\n%s", producerLog.String())
		}
		time.Sleep(20 * time.Millisecond)
	}

	if strings.TrimSpace(ready.CatalogRoot) == "" || strings.TrimSpace(ready.CatalogPin) == "" {
		t.Fatalf("isolated desktop producer did not stage a pinned bundled desktop catalog: %+v", ready)
	}
	onboardingAPI := filepath.Join(repoRoot, "scenarios", "vrooli-onboarding", "api")
	consumerBin := filepath.Join(control, "onboarding-gitsource-desktop.test")
	buildCtx, buildCancel := context.WithTimeout(ctx, 2*time.Minute)
	build := exec.CommandContext(buildCtx, "go", "test", "-mod=readonly",
		"-ldflags", "-X github.com/vrooli/vrooli/internal/applist.DesktopLayoutSHA256="+ready.CatalogPin,
		"-c", "-o", consumerBin, "./internal/gitsource")
	build.Dir = onboardingAPI
	build.Env = append(unset(append([]string(nil), os.Environ()...), crossModuleRoleEnv), "GOMAXPROCS=2")
	buildOutput, buildErr := build.CombinedOutput()
	buildCancel()
	if buildErr != nil {
		t.Fatalf("build onboarding desktop helper: %v\n%s", buildErr, buildOutput)
	}

	consumerLog := &crossModuleLockedBuffer{}
	consumer := exec.CommandContext(ctx, consumerBin, "-test.run=^TestIsolatedDesktopRoundTripConsumerHelper$", "-test.v", "-test.timeout=300s")
	consumer.Dir = filepath.Join(onboardingAPI, "internal", "gitsource")
	consumer.Env = roleEnv("consumer", paths["consumerRoot"], paths["consumerState"], paths["consumerTemp"], paths["consumerHome"])
	consumer.Stdout = consumerLog
	consumer.Stderr = consumerLog
	if err := consumer.Run(); err != nil {
		t.Fatalf("isolated desktop consumer helper failed: %v\n%s\nproducer:\n%s", err, consumerLog.String(), producerLog.String())
	}
	stopProducer()
	if producerExit != nil {
		t.Fatalf("isolated desktop producer helper exit: %v\n%s", producerExit, producerLog.String())
	}

	var selection isolatedSelection
	readCrossModuleJSON(t, filepath.Join(control, "isolated-selection.json"), &selection)
	if selection.Scenario != isolatedDesktopScenario || selection.Version != isolatedDesktopVersion ||
		selection.Branch != isolatedDesktopBranch || len(selection.Commit) < 40 ||
		selection.DefaultCommit == "" || selection.DefaultCommit == selection.Commit ||
		selection.Commit != ready.Commit || selection.Branch != ready.Branch {
		t.Fatalf("selected branch desktop fixture was not pinned to its own immutable commit: %+v ready=%+v", selection, ready)
	}
	var result isolatedDesktopResult
	readCrossModuleJSON(t, filepath.Join(control, "result.json"), &result)
	if result.ProducerRoot != ready.ProducerRoot || result.ProducerState != ready.ProducerState ||
		result.ConsumerRoot != paths["consumerRoot"] || result.ConsumerHome != paths["consumerHome"] ||
		result.ConsumerState != paths["consumerState"] {
		t.Fatalf("helper roots were not disjoint or mismatched: ready=%+v result=%+v", ready, result)
	}
	if result.Commit != selection.Commit || result.Branch != selection.Branch || result.Version != selection.Version ||
		result.Scenario != selection.Scenario || len(result.ArtifactSHA256) != 64 || len(result.EntrySHA256) != 64 ||
		len(result.StartupSHA256) != 64 || result.ReleaseID == "" || result.Fingerprint == "" {
		t.Fatalf("isolated desktop workflow identity mismatch: selection=%+v result=%+v", selection, result)
	}
	if !result.CandidateValidated || !result.BundledMode || !result.MissingStartupRefused || !result.WrongStartupRefused ||
		!result.Installed || !result.QualifiedProof || !result.Reopened || !result.SavedDataPreserved || !result.PlanReopened ||
		!result.WrongOwnerRefused || !result.WrongActorRefused || !result.UnauthorizedRefused ||
		!result.ProducerUnauthorizedRefused || !result.ChangedProducerRefused ||
		!result.ChangedConsumerRefused || !result.ChangedConsumerStartupRefused ||
		!result.PublicConnectHandler || !result.GeneratedConnectClient || !result.NoPrivateLeak {
		t.Fatalf("isolated desktop workflow checks incomplete: %+v", result)
	}
	t.Logf("isolated desktop roundtrip verified: branch=%s commit=%s default_commit=%s artifact=%s startup=%s release=%s",
		result.Branch, result.Commit, selection.DefaultCommit, result.ArtifactSHA256, result.StartupSHA256, result.ReleaseID)
}

// TestIsolatedDesktopRoundTripProducerHelper runs the real sourcebuild service
// against a fresh isolated Workspace Sandbox and protected trusted builder. Its
// test-only release-owner seam runs the existing trusted apppackage startup
// checker (isolated Linux bwrap trial) on a scratch copy of the exact stored
// unsigned stage, then signs the proved entry with a throwaway local anchor and
// returns the real started.json content with the signed media.
func TestIsolatedDesktopRoundTripProducerHelper(t *testing.T) {
	if strings.TrimSpace(os.Getenv(crossModuleRoleEnv)) != "producer" {
		t.Skip("isolated desktop producer helper process only")
	}
	dir := strings.TrimSpace(os.Getenv(crossModuleDirEnv))
	root := strings.TrimSpace(os.Getenv(crossModuleRootEnv))
	stateDir := strings.TrimSpace(os.Getenv(crossModuleStateEnv))
	tempRoot := strings.TrimSpace(os.Getenv(crossModuleTempEnv))
	sandboxURL := strings.TrimSpace(os.Getenv(isolatedDesktopSandboxEnv))
	builderRoot := strings.TrimSpace(os.Getenv(BuilderToolchainRootEnvVar))
	appCheck := strings.TrimSpace(os.Getenv(isolatedDesktopAppCheckEnv))
	catalogTool := strings.TrimSpace(os.Getenv(isolatedDesktopCatalogEnv))
	if dir == "" || root == "" || stateDir == "" || tempRoot == "" || sandboxURL == "" || builderRoot == "" || appCheck == "" || catalogTool == "" {
		t.Fatal("isolated desktop producer helper needs handoff dir, root, state, temp, isolated sandbox URL, trusted builder root, app checker and catalog tool")
	}
	repo := makeBuildableDesktopRepo(t, root)
	defaultBranch := gitCmd(t, repo, "symbolic-ref", "--short", "HEAD")
	selectedCommit := gitCmd(t, repo, "rev-parse", "HEAD")
	gitCmd(t, repo, "checkout", "-q", "-b", isolatedDesktopBranch)
	gitCmd(t, repo, "checkout", "-q", defaultBranch)
	writeTestFile(t, filepath.Join(repo, "scenarios", isolatedDesktopScenario, "README.md"), "default branch moved ahead of the selected desktop branch\n")
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "advance default branch")
	defaultCommit := gitCmd(t, repo, "rev-parse", "HEAD")
	gitCmd(t, repo, "checkout", "-q", isolatedDesktopBranch)
	if selectedCommit == defaultCommit {
		t.Fatal("fixture selected branch and default branch point at the same commit")
	}
	writeCrossModuleJSON(t, filepath.Join(dir, "isolated-selection.json"), isolatedSelection{
		Scenario: isolatedDesktopScenario, Version: isolatedDesktopVersion, Branch: isolatedDesktopBranch,
		Commit: selectedCommit, DefaultBranch: defaultBranch, DefaultCommit: defaultCommit,
	})

	key := releasetest.NewKey(t)
	anchorPath := filepath.Join(dir, "publisher-anchor")
	if err := os.WriteFile(anchorPath, key.PublicPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	catalogRoot, catalogPin := stageIsolatedDesktopCatalog(t, root, key.PublicPEM, catalogTool)
	iso := &WorkspaceSandboxIsolation{BaseURL: sandboxURL, ToolchainRoot: builderRoot}
	svc := NewService(Config{
		StateDir: stateDir, TempRoot: tempRoot, LocalRoots: []string{root},
		Isolation: iso, PublisherAnchorPath: anchorPath, BuildTimeout: 4 * time.Minute,
		Authorize: func(ctx context.Context, _ Request) error { return authz.RequireWrite(ctx) },
	})
	signJobs := make(chan isolatedDesktopSignJob)
	corruptJobs := make(chan crossModuleCorruptJob)
	router := mux.NewRouter()
	NewHandler(svc, func(ctx context.Context) error { return authz.RequireWrite(ctx) }).RegisterRoutes(router)
	router.HandleFunc(isolatedDesktopReleasePath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := authz.RequireWrite(r.Context()); err != nil {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		var request crossModuleSeamRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&request); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		reply := make(chan isolatedDesktopSignReply, 1)
		select {
		case signJobs <- isolatedDesktopSignJob{digest: request.ArtifactSHA256, reply: reply}:
		case <-r.Context().Done():
			return
		}
		answer := <-reply
		if answer.err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": answer.err.Error(), "code": CodeVerificationFailed})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(answer.result)
	}).Methods(http.MethodPost)
	router.HandleFunc(crossModuleCorruptPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := authz.RequireWrite(r.Context()); err != nil {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		var request crossModuleSeamRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&request); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		reply := make(chan error, 1)
		select {
		case corruptJobs <- crossModuleCorruptJob{digest: request.ArtifactSHA256, reply: reply}:
		case <-r.Context().Done():
			return
		}
		if err := <-reply; err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"mutated":true}`))
	}).Methods(http.MethodPost)
	auth := transferAuthConfig(crossModuleSession)
	server := httptest.NewServer(authn.Middleware(auth)(router))
	defer server.Close()
	writeCrossModuleJSON(t, filepath.Join(dir, "ready.json"), isolatedDesktopReady{
		ProducerURL: server.URL, AnchorPEM: string(key.PublicPEM), Repository: repo, Commit: selectedCommit,
		Branch: isolatedDesktopBranch, Scenario: isolatedDesktopScenario, Version: isolatedDesktopVersion,
		ProducerRoot: root, ProducerState: stateDir, ProducerTemp: tempRoot,
		CatalogRoot: catalogRoot, CatalogPin: catalogPin,
	})
	stop := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		close(stop)
	}()
	for {
		select {
		case job := <-signJobs:
			result, err := isolatedDesktopSignExistingStage(t, svc, job.digest, key, appCheck, tempRoot)
			job.reply <- isolatedDesktopSignReply{result: result, err: err}
		case job := <-corruptJobs:
			job.reply <- crossModuleCorruptStoredStage(svc, job.digest)
		case <-stop:
			return
		}
	}
}

func isolatedDesktopSignExistingStage(t *testing.T, svc *Service, digest string, key releasetest.Key, appCheck, tempRoot string) (isolatedDesktopSignResult, error) {
	t.Helper()
	stage, err := svc.OpenStage(digest)
	if err != nil {
		return isolatedDesktopSignResult{}, err
	}
	if stage.Signed {
		return isolatedDesktopSignResult{}, newError(CodeVerificationFailed, "desktop release seam expects the unsigned staged build", nil)
	}
	rawEntry, err := os.ReadFile(filepath.Join(stage.Dir, EntryFileName))
	if err != nil {
		return isolatedDesktopSignResult{}, err
	}
	var entry component.Entry
	if err := json.Unmarshal(rawEntry, &entry); err != nil {
		return isolatedDesktopSignResult{}, err
	}
	archive, err := os.ReadFile(stage.ArchivePath)
	if err != nil {
		return isolatedDesktopSignResult{}, err
	}
	scratch, err := os.MkdirTemp(tempRoot, "desktop-start-check-")
	if err != nil {
		return isolatedDesktopSignResult{}, err
	}
	defer os.RemoveAll(scratch)
	if err := os.Chmod(scratch, 0o700); err != nil {
		return isolatedDesktopSignResult{}, err
	}
	if err := os.WriteFile(filepath.Join(scratch, EntryFileName), rawEntry, 0o600); err != nil {
		return isolatedDesktopSignResult{}, err
	}
	if err := os.WriteFile(filepath.Join(scratch, PackageFileName), archive, 0o600); err != nil {
		return isolatedDesktopSignResult{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	check := exec.CommandContext(ctx, appCheck, "check", "--stage", scratch)
	check.Env = []string{
		"HOME=" + strings.TrimSpace(os.Getenv("HOME")),
		"TMPDIR=" + strings.TrimSpace(os.Getenv("TMPDIR")),
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"LC_ALL=C", "LANG=C",
	}
	output, err := check.CombinedOutput()
	if err != nil {
		return isolatedDesktopSignResult{}, newError(CodeBuildFailed, "trusted apppackage startup check failed: "+strings.TrimSpace(string(output)), err)
	}
	startedRaw, err := os.ReadFile(filepath.Join(scratch, StartCheckFileName))
	if err != nil {
		return isolatedDesktopSignResult{}, err
	}
	proved, err := entry.WithStartProof(scratch)
	if err != nil || !proved.HasDesktopProof() {
		return isolatedDesktopSignResult{}, newError(CodeVerificationFailed, "trusted startup check did not qualify the exact desktop package", err)
	}
	if proved.ArtifactURL == "" {
		proved.ArtifactURL = "https://release-owner.invalid/isolated-desktop/" + isolatedDesktopReleaseStamp + "/" + proved.ID + "/" + proved.SHA256
	}
	signed, err := json.Marshal(key.Entry(t, proved))
	if err != nil {
		return isolatedDesktopSignResult{}, err
	}
	return isolatedDesktopSignResult{
		EntrySigned:            signed,
		ComponentArchiveBase64: base64.StdEncoding.EncodeToString(archive),
		Startup:                json.RawMessage(startedRaw),
	}, nil
}

// stageIsolatedDesktopCatalog stages the bundled desktop catalog fixture in the
// producer process through the owner's desktop-catalog command. The consumer
// test binary is built with the returned layout pin linked in, just like the
// desktop packager links it into the onboarding app.
func stageIsolatedDesktopCatalog(t *testing.T, root string, anchor []byte, catalogTool string) (string, string) {
	t.Helper()
	sourceRoot := filepath.Join(root, "desktop-catalog-source")
	if err := os.MkdirAll(filepath.Join(sourceRoot, "install"), 0o700); err != nil {
		t.Fatal(err)
	}
	repocontracttest.WriteRepoContract(t, sourceRoot, "scenarios")
	if err := os.WriteFile(filepath.Join(sourceRoot, "install", "vrooli-release.pub"), anchor, 0o600); err != nil {
		t.Fatal(err)
	}
	catalogRoot := filepath.Join(root, "desktop-catalog")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, catalogTool, "stage", "--root", sourceRoot, "--catalog", catalogRoot, "--os", "linux", "--arch", "amd64")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("stage bundled desktop catalog: %v\n%s", err, output)
	}
	var staged struct {
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(output, &staged); err != nil || len(staged.SHA256) != 64 {
		t.Fatalf("decode staged desktop catalog pin: %v\n%s", err, output)
	}
	for _, dir := range []string{filepath.Join(catalogRoot, "scenarios"), filepath.Join(catalogRoot, "resources")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return catalogRoot, staged.SHA256
}

func makeBuildableDesktopRepo(t *testing.T, root string) string {
	t.Helper()
	repo := filepath.Join(root, "desktop-fixture-repo")
	manifest := `{
  "version": "1.0.0",
  "service": {"name": "` + isolatedDesktopScenario + `", "version": "` + isolatedDesktopVersion + `", "license": "MIT"},
  "components": {
    "api": {"role": "api", "build": {"kind": "go_module", "dir": "api"}, "run": {"argv": ["{{bin.api}}"], "cwd": "api"}},
    "ui": {"role": "ui", "build": {"kind": "pnpm_vite", "dir": "ui"}, "run": {"argv": ["node", "server.js"], "cwd": "ui"}}
  },
  "lifecycle": {"health": {"endpoints": {"api": "/health"}}}
}`
	writeTestFile(t, filepath.Join(repo, "scenarios", isolatedDesktopScenario, ".vrooli", "service.json"), manifest)
	for _, dir := range []string{"templates", "resources", "packages", "cmd", "internal"} {
		writeTestFile(t, filepath.Join(repo, dir, ".keep"), "keep\n")
	}
	contractPath := filepath.Join("..", "..", "..", "..", ".vrooli", "repo-contract.json")
	contract, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatalf("read repository contract fixture %s: %v", contractPath, err)
	}
	writeTestFile(t, filepath.Join(repo, ".vrooli", "repo-contract.json"), string(contract))
	writeTestFile(t, filepath.Join(repo, "go.mod"), "module github.com/vrooli/vrooli\n\ngo 1.21\n")
	writeTestFile(t, filepath.Join(repo, "scenarios", isolatedDesktopScenario, "api", "go.mod"), "module desk-api\n\ngo 1.21\n")
	writeTestFile(t, filepath.Join(repo, "scenarios", isolatedDesktopScenario, "api", "main.go"), `package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	tokenRaw, _ := os.ReadFile(os.Getenv("VROOLI_DESKTOP_APP_TOKEN_FILE"))
	token := strings.TrimSpace(string(tokenRaw))
	port := strings.TrimSpace(os.Getenv("API_PORT"))
	if port == "" {
		port = "8080"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if token == "" || r.Header.Get("X-Vrooli-Desktop-App-Token") != token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	})
	server := &http.Server{Addr: "127.0.0.1:" + port, Handler: mux}
	go func() { _ = server.ListenAndServe() }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
}
`)
	writeTestFile(t, filepath.Join(repo, "scenarios", isolatedDesktopScenario, "ui", "package.json"), `{"name":"desk-ui","private":true}`)
	writeTestFile(t, filepath.Join(repo, "scenarios", isolatedDesktopScenario, "ui", "dist", "index.html"), "<html><body>desk</body></html>\n")
	gitCmd(t, repo, "init", "-q")
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "desktop fixture")
	return repo
}
