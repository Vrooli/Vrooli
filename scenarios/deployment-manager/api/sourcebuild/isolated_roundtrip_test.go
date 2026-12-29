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
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

const (
	isolatedRoundTripOptIn = "VROOLI_GIT_ISOLATED_ROUNDTRIP"
	isolatedSandboxURLEnv  = "VROOLI_GIT_ISOLATED_SANDBOX_URL"
	isolatedSelectedBranch = "release"
	isolatedScenario       = "tiny"
	isolatedVersion        = "1.0.0"
	isolatedRoundTripStamp = "2026-12-29"
)

type isolatedSelection struct {
	Scenario      string `json:"scenario"`
	Version       string `json:"version"`
	Branch        string `json:"branch"`
	Commit        string `json:"commit"`
	DefaultBranch string `json:"default_branch"`
	DefaultCommit string `json:"default_commit"`
}

// TestIsolatedRoundTripGitHandoffWorkflow joins the real local isolated source
// compilation proof with the two-process producer-to-library handoff. It starts
// an isolated Workspace Sandbox from source, runs the real sourcebuild service
// in a producer helper process with a clean local Git fixture selected branch
// through the protected trusted builder, and runs the real Onboarding gitsource
// client/service/package store/planner/appinstall in a separate consumer helper
// process with an isolated temp home. Only local throwaway test anchors are
// used; no live service, network, signing authority or publication is touched.
func TestIsolatedRoundTripGitHandoffWorkflow(t *testing.T) {
	if strings.TrimSpace(os.Getenv(isolatedRoundTripOptIn)) != "1" {
		t.Skip("set VROOLI_GIT_ISOLATED_ROUNDTRIP=1 to run the real isolated source-compile round trip")
	}
	builderRoot := strings.TrimSpace(os.Getenv(BuilderToolchainRootEnvVar))
	if builderRoot == "" {
		toolchain, err := ResolveTrustedBuilder()
		if err != nil {
			t.Fatalf("resolve trusted builder for isolated round trip (or set %s): %v", BuilderToolchainRootEnvVar, err)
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
			isolatedSandboxURLEnv,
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
		if role == "producer" {
			env = append(env, isolatedSandboxURLEnv+"="+sandboxURL)
		}
		return env
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	producerLog := &crossModuleLockedBuffer{}
	producer := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestIsolatedRoundTripProducerHelper$", "-test.v", "-test.timeout=300s")
	producer.Env = roleEnv("producer", paths["producerRoot"], paths["producerState"], paths["producerTemp"], paths["producerHome"])
	producer.Stdout = producerLog
	producer.Stderr = producerLog
	producerStdin, err := producer.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := producer.Start(); err != nil {
		t.Fatalf("start isolated producer helper: %v", err)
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
	var ready crossModuleReady
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if raw, readErr := os.ReadFile(readyPath); readErr == nil && len(raw) > 0 {
			if err := json.Unmarshal(raw, &ready); err != nil {
				t.Fatalf("decode isolated producer ready handshake: %v\n%s", err, producerLog.String())
			}
			break
		}
		select {
		case producerExit = <-producerDone:
			producerExited = true
			t.Fatalf("isolated producer exited before ready: %v\n%s", producerExit, producerLog.String())
		case <-ctx.Done():
			t.Fatalf("isolated producer did not become ready: %v\n%s", ctx.Err(), producerLog.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("isolated producer readiness timed out\n%s", producerLog.String())
		}
		time.Sleep(20 * time.Millisecond)
	}

	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate sourcebuild isolated roundtrip test file")
	}
	onboardingAPI := filepath.Join(filepath.Dir(sourceFile), "..", "..", "..", "vrooli-onboarding", "api")
	onboardingAPI, err = filepath.Abs(onboardingAPI)
	if err != nil {
		t.Fatal(err)
	}
	consumerBin := filepath.Join(control, "onboarding-gitsource-isolated.test")
	buildCtx, buildCancel := context.WithTimeout(ctx, 2*time.Minute)
	build := exec.CommandContext(buildCtx, "go", "test", "-mod=readonly", "-c", "-o", consumerBin, "./internal/gitsource")
	build.Dir = onboardingAPI
	build.Env = append(unset(append([]string(nil), os.Environ()...), crossModuleRoleEnv), "GOMAXPROCS=2")
	buildOutput, buildErr := build.CombinedOutput()
	buildCancel()
	if buildErr != nil {
		t.Fatalf("build onboarding isolated helper: %v\n%s", buildErr, buildOutput)
	}

	consumerLog := &crossModuleLockedBuffer{}
	consumer := exec.CommandContext(ctx, consumerBin, "-test.run=^TestIsolatedRoundTripConsumerHelper$", "-test.v", "-test.timeout=180s")
	consumer.Dir = filepath.Join(onboardingAPI, "internal", "gitsource")
	consumer.Env = roleEnv("consumer", paths["consumerRoot"], paths["consumerState"], paths["consumerTemp"], paths["consumerHome"])
	consumer.Stdout = consumerLog
	consumer.Stderr = consumerLog
	if err := consumer.Run(); err != nil {
		t.Fatalf("isolated consumer helper failed: %v\n%s\nproducer:\n%s", err, consumerLog.String(), producerLog.String())
	}
	stopProducer()
	if producerExit != nil {
		t.Fatalf("isolated producer helper exit: %v\n%s", producerExit, producerLog.String())
	}

	var selection isolatedSelection
	readCrossModuleJSON(t, filepath.Join(control, "isolated-selection.json"), &selection)
	if selection.Scenario != isolatedScenario || selection.Version != isolatedVersion ||
		selection.Branch != isolatedSelectedBranch || len(selection.Commit) < 40 ||
		selection.DefaultCommit == "" || selection.DefaultCommit == selection.Commit ||
		selection.Commit != ready.Commit || selection.Branch != ready.Branch {
		t.Fatalf("selected branch fixture was not pinned to its own immutable commit: %+v ready=%+v", selection, ready)
	}
	var result crossModuleResult
	readCrossModuleJSON(t, filepath.Join(control, "result.json"), &result)
	if result.ProducerRoot != ready.ProducerRoot || result.ProducerState != ready.ProducerState ||
		result.ConsumerRoot != paths["consumerRoot"] || result.ConsumerHome != paths["consumerHome"] ||
		result.ConsumerState != paths["consumerState"] {
		t.Fatalf("helper roots were not disjoint or mismatched: ready=%+v result=%+v", ready, result)
	}
	if result.Commit != selection.Commit || result.Branch != selection.Branch || result.Version != selection.Version ||
		result.Scenario != selection.Scenario || len(result.ArtifactSHA256) != 64 || len(result.EntrySHA256) != 64 ||
		result.ReleaseID == "" || result.Fingerprint == "" {
		t.Fatalf("isolated workflow identity mismatch: selection=%+v result=%+v", selection, result)
	}
	if !result.Installed || !result.Reopened || !result.SavedDataPreserved || !result.PlanReopened ||
		!result.WrongOwnerRefused || !result.WrongActorRefused || !result.UnauthorizedRefused ||
		!result.ProducerUnauthorizedRefused || !result.ChangedProducerRefused ||
		!result.ChangedConsumerRefused || !result.NoPrivateLeak {
		t.Fatalf("isolated workflow refusals or reopen checks incomplete: %+v", result)
	}
	t.Logf("isolated roundtrip verified: branch=%s commit=%s default_commit=%s artifact=%s release=%s",
		result.Branch, result.Commit, selection.DefaultCommit, result.ArtifactSHA256, result.ReleaseID)
}

// TestIsolatedRoundTripProducerHelper is the producer module's independent
// process for the isolated round trip. It runs the real sourcebuild service
// over an isolated Workspace Sandbox protected builder with a clean local Git
// fixture, selected branch pinned to an immutable commit, and a test-only
// release-owner signing seam using a throwaway local anchor.
func TestIsolatedRoundTripProducerHelper(t *testing.T) {
	if strings.TrimSpace(os.Getenv(crossModuleRoleEnv)) != "producer" {
		t.Skip("isolated roundtrip producer helper process only")
	}
	dir := strings.TrimSpace(os.Getenv(crossModuleDirEnv))
	root := strings.TrimSpace(os.Getenv(crossModuleRootEnv))
	stateDir := strings.TrimSpace(os.Getenv(crossModuleStateEnv))
	tempRoot := strings.TrimSpace(os.Getenv(crossModuleTempEnv))
	sandboxURL := strings.TrimSpace(os.Getenv(isolatedSandboxURLEnv))
	builderRoot := strings.TrimSpace(os.Getenv(BuilderToolchainRootEnvVar))
	if dir == "" || root == "" || stateDir == "" || tempRoot == "" || sandboxURL == "" || builderRoot == "" {
		t.Fatal("isolated producer helper needs handoff dir, root, state, temp, isolated sandbox URL and trusted builder root")
	}
	repo := makeBuildableLiveRepo(t, root)
	defaultBranch := gitCmd(t, repo, "symbolic-ref", "--short", "HEAD")
	selectedCommit := gitCmd(t, repo, "rev-parse", "HEAD")
	gitCmd(t, repo, "checkout", "-q", "-b", isolatedSelectedBranch)
	gitCmd(t, repo, "checkout", "-q", defaultBranch)
	writeTestFile(t, filepath.Join(repo, "scenarios", isolatedScenario, "README.md"), "default branch moved ahead of the selected branch\n")
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "advance default branch")
	defaultCommit := gitCmd(t, repo, "rev-parse", "HEAD")
	gitCmd(t, repo, "checkout", "-q", isolatedSelectedBranch)
	if selectedCommit == defaultCommit {
		t.Fatal("fixture selected branch and default branch point at the same commit")
	}
	writeCrossModuleJSON(t, filepath.Join(dir, "isolated-selection.json"), isolatedSelection{
		Scenario: isolatedScenario, Version: isolatedVersion, Branch: isolatedSelectedBranch,
		Commit: selectedCommit, DefaultBranch: defaultBranch, DefaultCommit: defaultCommit,
	})

	key := releasetest.NewKey(t)
	anchorPath := filepath.Join(dir, "publisher-anchor")
	if err := os.WriteFile(anchorPath, key.PublicPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	iso := &WorkspaceSandboxIsolation{BaseURL: sandboxURL, ToolchainRoot: builderRoot}
	svc := NewService(Config{
		StateDir: stateDir, TempRoot: tempRoot, LocalRoots: []string{root},
		Isolation: iso, PublisherAnchorPath: anchorPath, BuildTimeout: 3 * time.Minute,
		Authorize: func(ctx context.Context, _ Request) error { return authz.RequireWrite(ctx) },
	})
	signJobs := make(chan crossModuleSignJob)
	corruptJobs := make(chan crossModuleCorruptJob)
	router := mux.NewRouter()
	NewHandler(svc, func(ctx context.Context) error { return authz.RequireWrite(ctx) }).RegisterRoutes(router)
	router.HandleFunc(crossModuleReleasePath, func(w http.ResponseWriter, r *http.Request) {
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
		reply := make(chan crossModuleSignReply, 1)
		select {
		case signJobs <- crossModuleSignJob{digest: request.ArtifactSHA256, reply: reply}:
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
	writeCrossModuleJSON(t, filepath.Join(dir, "ready.json"), crossModuleReady{
		ProducerURL: server.URL, AnchorPEM: string(key.PublicPEM), Repository: repo, Commit: selectedCommit,
		Branch: isolatedSelectedBranch, Scenario: isolatedScenario, Version: isolatedVersion,
		ProducerRoot: root, ProducerState: stateDir, ProducerTemp: tempRoot,
	})
	stop := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		close(stop)
	}()
	for {
		select {
		case job := <-signJobs:
			result, err := isolatedRoundTripSignExistingStage(t, svc, job.digest, key)
			job.reply <- crossModuleSignReply{result: result, err: err}
		case job := <-corruptJobs:
			job.reply <- crossModuleCorruptStoredStage(svc, job.digest)
		case <-stop:
			return
		}
	}
}

func isolatedRoundTripSignExistingStage(t *testing.T, svc *Service, digest string, key releasetest.Key) (crossModuleSignResult, error) {
	t.Helper()
	stage, err := svc.OpenStage(digest)
	if err != nil {
		return crossModuleSignResult{}, err
	}
	raw, err := os.ReadFile(filepath.Join(stage.Dir, EntryFileName))
	if err != nil {
		return crossModuleSignResult{}, err
	}
	var entry component.Entry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return crossModuleSignResult{}, err
	}
	// The release owner chooses the delivery address for the signed release
	// media; the unsigned protected build stage carries no catalog address.
	if entry.ArtifactURL == "" {
		entry.ArtifactURL = "https://release-owner.invalid/isolated-roundtrip/" + isolatedRoundTripStamp + "/" + entry.ID + "/" + entry.SHA256
	}
	signed, err := json.Marshal(key.Entry(t, entry))
	if err != nil {
		return crossModuleSignResult{}, err
	}
	archive, err := os.ReadFile(stage.ArchivePath)
	if err != nil {
		return crossModuleSignResult{}, err
	}
	return crossModuleSignResult{
		EntrySigned:            signed,
		ComponentArchiveBase64: base64.StdEncoding.EncodeToString(archive),
	}, nil
}
