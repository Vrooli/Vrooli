package sourcebuild

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"deployment-manager/internal/authz"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

const (
	crossModuleOptIn       = "VROOLI_GIT_HANDOFF_CROSS_MODULE"
	crossModuleRoleEnv     = "VROOLI_GIT_HANDOFF_ROLE"
	crossModuleDirEnv      = "VROOLI_GIT_HANDOFF_DIR"
	crossModuleRootEnv     = "VROOLI_GIT_HANDOFF_ROOT"
	crossModuleStateEnv    = "VROOLI_GIT_HANDOFF_STATE"
	crossModuleTempEnv     = "VROOLI_GIT_HANDOFF_TEMP"
	crossModuleHomeEnv     = "VROOLI_GIT_HANDOFF_HOME"
	crossModuleSession     = "handoff-session"
	crossModuleScenario    = "demo"
	crossModuleVersion     = "1.2.3"
	crossModuleReleasePath = "/__test__/release-sign"
	crossModuleCorruptPath = "/__test__/corrupt-stage"
)

// crossModuleReady is the handshake a producer helper publishes. It contains
// only loopback addresses, synthetic fixture identity and disjoint temp roots.
type crossModuleReady struct {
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
}

// crossModuleResult is written by the onboarding helper after it drives the real
// Onboarding Go client against the real sourcebuild HTTP owner.
type crossModuleResult struct {
	ProducerRoot                string `json:"producer_root"`
	ProducerState               string `json:"producer_state"`
	ConsumerRoot                string `json:"consumer_root"`
	ConsumerHome                string `json:"consumer_home"`
	ConsumerState               string `json:"consumer_state"`
	Scenario                    string `json:"scenario"`
	Version                     string `json:"version"`
	Branch                      string `json:"branch"`
	Commit                      string `json:"commit"`
	ArtifactSHA256              string `json:"artifact_sha256"`
	EntrySHA256                 string `json:"entry_sha256"`
	ReleaseID                   string `json:"release_id"`
	Fingerprint                 string `json:"fingerprint"`
	Installed                   bool   `json:"installed"`
	Reopened                    bool   `json:"reopened"`
	SavedDataPreserved          bool   `json:"saved_data_preserved"`
	PlanReopened                bool   `json:"plan_reopened"`
	WrongOwnerRefused           bool   `json:"wrong_owner_refused"`
	WrongActorRefused           bool   `json:"wrong_actor_refused"`
	UnauthorizedRefused         bool   `json:"unauthorized_refused"`
	ProducerUnauthorizedRefused bool   `json:"producer_unauthorized_refused"`
	ChangedProducerRefused      bool   `json:"changed_producer_refused"`
	ChangedConsumerRefused      bool   `json:"changed_consumer_refused"`
	NoPrivateLeak               bool   `json:"no_private_leak"`
}

type crossModuleSeamRequest struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
}

type crossModuleSignResult struct {
	EntrySigned            json.RawMessage `json:"entry_signed"`
	ComponentArchiveBase64 string          `json:"component_archive_base64"`
}

type crossModuleSignJob struct {
	digest string
	reply  chan crossModuleSignReply
}

type crossModuleSignReply struct {
	result crossModuleSignResult
	err    error
}

type crossModuleCorruptJob struct {
	digest string
	reply  chan error
}

type crossModuleLockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *crossModuleLockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *crossModuleLockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func writeCrossModuleJSON(t *testing.T, path string, value any) {
	t.Helper()
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	temp := path + ".tmp-" + fmt.Sprintf("%d", time.Now().UnixNano())
	if err := os.WriteFile(temp, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		t.Fatal(err)
	}
}

func readCrossModuleJSON(t *testing.T, path string, value any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, value); err != nil {
		t.Fatal(err)
	}
}

// TestCrossModuleGitHandoffWorkflow is the single opt-in owner proof for the
// sourcebuild POST API -> Onboarding gitsource Go client contract. It launches
// two independent `go test` helper binaries in their own modules, each with
// disjoint temp roots and a synthetic local session, connected only by
// loopback HTTP. The producer helper runs the real production sourcebuild
// handler; the onboarding helper runs the real production gitsource service,
// HTTP client, package store, planner and appinstall apply.
func TestCrossModuleGitHandoffWorkflow(t *testing.T) {
	if strings.TrimSpace(os.Getenv(crossModuleOptIn)) != "1" {
		t.Skip("set VROOLI_GIT_HANDOFF_CROSS_MODULE=1 to run the two-process git handoff workflow")
	}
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
	roleEnv := func(role string, root, state, temp, home string) []string {
		env := unset(append([]string(nil), os.Environ()...), crossModuleRoleEnv)
		env = unset(env, "HOME")
		env = unset(env, "TMPDIR")
		return append(env,
			"GOMAXPROCS=2",
			crossModuleRoleEnv+"="+role,
			crossModuleDirEnv+"="+control,
			crossModuleRootEnv+"="+root,
			crossModuleStateEnv+"="+state,
			crossModuleTempEnv+"="+temp,
			crossModuleHomeEnv+"="+home,
			"HOME="+home,
			"TMPDIR="+temp,
		)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	producerLog := &crossModuleLockedBuffer{}
	producer := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCrossModuleProducerHelper$", "-test.v", "-test.timeout=240s")
	producer.Env = roleEnv("producer", paths["producerRoot"], paths["producerState"], paths["producerTemp"], paths["producerHome"])
	producer.Stdout = producerLog
	producer.Stderr = producerLog
	producerStdin, err := producer.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := producer.Start(); err != nil {
		t.Fatalf("start producer helper: %v", err)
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
				t.Fatalf("decode producer ready handshake: %v\n%s", err, producerLog.String())
			}
			break
		}
		select {
		case producerExit = <-producerDone:
			producerExited = true
			t.Fatalf("producer helper exited before ready: %v\n%s", producerExit, producerLog.String())
		case <-ctx.Done():
			t.Fatalf("producer helper did not become ready: %v", ctx.Err())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("producer helper readiness timed out\n%s", producerLog.String())
		}
		time.Sleep(20 * time.Millisecond)
	}

	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate sourcebuild test file")
	}
	onboardingAPI := filepath.Join(filepath.Dir(sourceFile), "..", "..", "..", "vrooli-onboarding", "api")
	onboardingAPI, err = filepath.Abs(onboardingAPI)
	if err != nil {
		t.Fatal(err)
	}
	consumerBin := filepath.Join(control, "onboarding-gitsource.test")
	buildCtx, buildCancel := context.WithTimeout(ctx, 2*time.Minute)
	build := exec.CommandContext(buildCtx, "go", "test", "-mod=readonly", "-c", "-o", consumerBin, "./internal/gitsource")
	build.Dir = onboardingAPI
	build.Env = append(unset(append([]string(nil), os.Environ()...), crossModuleRoleEnv), "GOMAXPROCS=2")
	buildOutput, buildErr := build.CombinedOutput()
	buildCancel()
	if buildErr != nil {
		t.Fatalf("build onboarding helper: %v\n%s", buildErr, buildOutput)
	}

	consumerLog := &crossModuleLockedBuffer{}
	consumer := exec.CommandContext(ctx, consumerBin, "-test.run=^TestCrossModuleConsumerHelper$", "-test.v", "-test.timeout=120s")
	consumer.Dir = filepath.Join(onboardingAPI, "internal", "gitsource")
	consumer.Env = roleEnv("consumer", paths["consumerRoot"], paths["consumerState"], paths["consumerTemp"], paths["consumerHome"])
	consumer.Stdout = consumerLog
	consumer.Stderr = consumerLog
	if err := consumer.Run(); err != nil {
		t.Fatalf("consumer helper failed: %v\n%s\nproducer:\n%s", err, consumerLog.String(), producerLog.String())
	}
	// Keep producer alive through the whole consumer run, then stop it cleanly.
	stopProducer()
	if producerExit != nil {
		t.Fatalf("producer helper exit: %v\n%s", producerExit, producerLog.String())
	}

	var result crossModuleResult
	readCrossModuleJSON(t, filepath.Join(control, "result.json"), &result)
	if result.ProducerRoot != ready.ProducerRoot || result.ProducerState != ready.ProducerState ||
		result.ConsumerRoot != paths["consumerRoot"] || result.ConsumerHome != paths["consumerHome"] ||
		result.ConsumerState != paths["consumerState"] {
		t.Fatalf("helper roots were not disjoint or mismatched: ready=%+v result=%+v", ready, result)
	}
	if result.Commit != ready.Commit || result.Branch != ready.Branch || result.Version != ready.Version ||
		result.Scenario != ready.Scenario || len(result.ArtifactSHA256) != 64 || len(result.EntrySHA256) != 64 ||
		result.ReleaseID == "" || result.Fingerprint == "" {
		t.Fatalf("workflow identity mismatch: ready=%+v result=%+v", ready, result)
	}
	if !result.Installed || !result.Reopened || !result.SavedDataPreserved || !result.PlanReopened ||
		!result.WrongOwnerRefused || !result.WrongActorRefused || !result.UnauthorizedRefused ||
		!result.ProducerUnauthorizedRefused || !result.ChangedProducerRefused ||
		!result.ChangedConsumerRefused || !result.NoPrivateLeak {
		t.Fatalf("workflow refusals or reopen checks incomplete: %+v", result)
	}
	t.Logf("two-process handoff verified: commit=%s branch=%s artifact=%s release=%s", result.Commit, result.Branch, result.ArtifactSHA256, result.ReleaseID)
}

// TestCrossModuleProducerHelper is not an ordinary test: it is the producer
// module's independent helper process. It runs the real sourcebuild service and
// HTTP handler on an ephemeral loopback server and exposes only test seams for
// the separate release-owner signing fixture and post-proof content mutation.
func TestCrossModuleProducerHelper(t *testing.T) {
	if strings.TrimSpace(os.Getenv(crossModuleRoleEnv)) != "producer" {
		t.Skip("producer helper process only")
	}
	dir := strings.TrimSpace(os.Getenv(crossModuleDirEnv))
	root := strings.TrimSpace(os.Getenv(crossModuleRootEnv))
	stateDir := strings.TrimSpace(os.Getenv(crossModuleStateEnv))
	tempRoot := strings.TrimSpace(os.Getenv(crossModuleTempEnv))
	if dir == "" || root == "" || stateDir == "" || tempRoot == "" {
		t.Fatal("producer helper needs handoff dir, root, state and temp paths")
	}
	repo, commit := makeRepo(t, root, crossModuleScenario, crossModuleVersion, "handoff")
	branch := strings.TrimSpace(gitCmd(t, repo, "symbolic-ref", "--short", "HEAD"))
	key := releasetest.NewKey(t)
	anchorPath := filepath.Join(dir, "publisher-anchor")
	if err := os.WriteFile(anchorPath, key.PublicPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	iso := &fakeIsolation{t: t, scenario: crossModuleScenario, version: crossModuleVersion, osName: "linux"}
	svc := NewService(Config{
		StateDir: stateDir, TempRoot: tempRoot, LocalRoots: []string{root},
		Isolation: iso, PublisherAnchorPath: anchorPath,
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
		ProducerURL: server.URL, AnchorPEM: string(key.PublicPEM), Repository: repo, Commit: commit,
		Branch: branch, Scenario: crossModuleScenario, Version: crossModuleVersion,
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
			result, err := crossModuleSignExistingStage(t, svc, job.digest, key)
			job.reply <- crossModuleSignReply{result: result, err: err}
		case job := <-corruptJobs:
			job.reply <- crossModuleCorruptStoredStage(svc, job.digest)
		case <-stop:
			return
		}
	}
}

func crossModuleSignExistingStage(t *testing.T, svc *Service, digest string, key releasetest.Key) (crossModuleSignResult, error) {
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

func crossModuleCorruptStoredStage(svc *Service, digest string) error {
	stage, err := svc.OpenStage(digest)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(stage.ArchivePath)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return fmt.Errorf("stored stage archive is empty")
	}
	raw[len(raw)/2] ^= 0xff
	return os.WriteFile(stage.ArchivePath, raw, 0o600)
}
