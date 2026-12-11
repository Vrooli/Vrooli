package runtimecmd

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/packages/capacity"
	llamabuild "github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/build"
	"github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/models"
	modelruntime "github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/runtime"
)

// candidateBroker is the part of the host capacity broker a candidate uses:
// admission for serve-candidate and reattachment for candidate-identity.
type candidateBroker interface {
	llamabuild.Broker
	ReattachResources(ctx context.Context, ownerID string, ramBytes, cpuMilli int64) (capacity.RenewableLease, bool, error)
	Close() error
}

// openCandidateBroker opens the shared capacity ledger. Tests replace it.
var openCandidateBroker = func(ctx context.Context) (candidateBroker, error) {
	return capacity.NewBroker(ctx, "")
}

type candidateProcessReceipt struct {
	serverProcessReceipt
	CandidateID      string `json:"candidate_id"`
	ImportReceiptRef string `json:"import_receipt_ref"`
	ImportReceiptSHA string `json:"import_receipt_sha256"`
	BuildReceiptRef  string `json:"build_receipt_ref"`
	BuildReceiptSHA  string `json:"build_receipt_sha256"`
}

type candidateState struct {
	Schema            string                         `json:"schema"`
	CandidateID       string                         `json:"candidate_id"`
	Status            string                         `json:"status"`
	ImportReceiptRef  string                         `json:"import_receipt_ref"`
	ImportReceiptSHA  string                         `json:"import_receipt_sha256"`
	Model             modelruntime.ModelRecord       `json:"model"`
	ProcessReceiptRef string                         `json:"process_receipt_ref"`
	BuildReceiptRef   string                         `json:"build_receipt_ref"`
	BuildReceiptSHA   string                         `json:"build_receipt_sha256"`
	HostCapacity      llamabuild.HostCapacityReceipt `json:"host_capacity"`
	Lease             modelruntime.Lease             `json:"lease"`
	Endpoint          string                         `json:"endpoint"`
	ContextTokens     int                            `json:"context_tokens"`
	UpdatedAt         time.Time                      `json:"updated_at"`
}

// runServeCandidate is deliberately separate from runtime serve: it consumes
// one immutable inactive import receipt and writes only candidate-scoped state.
func runServeCandidate(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("runtime serve-candidate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	importPath := fs.String("import-receipt", "", "Exact inactive managed model import receipt")
	portText := fs.String("port", "", "Explicit loopback TCP port reserved for this candidate")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*importPath) == "" || strings.TrimSpace(*portText) == "" {
		return errors.New("--import-receipt and --port are required; positional arguments are not accepted")
	}
	port, err := strconv.Atoi(*portText)
	if err != nil || port < 1 || port > 65535 {
		return errors.New("--port must be an explicit TCP port in [1,65535]")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	if dataDir == "" {
		return errors.New("RESOURCE_DATA_DIR is required")
	}
	root, err := filepath.Abs(dataDir)
	if err != nil || filepath.Clean(root) != root {
		return errors.New("RESOURCE_DATA_DIR must be canonical and absolute")
	}
	if resolved, err := filepath.EvalSymlinks(root); err != nil || resolved != root {
		return errors.New("RESOURCE_DATA_DIR must not resolve through symlinks")
	}
	model, importSHA, err := readInactiveCandidateImport(root, *importPath)
	if err != nil {
		return err
	}
	buildReceipt, buildPath, pin, buildSHA, err := readCandidateBuild(root)
	if err != nil {
		return err
	}
	_ = buildReceipt
	if err := modelruntime.VerifyArtifact(model); err != nil {
		return fmt.Errorf("verify inactive candidate artifact: %w", err)
	}
	if err := pin.Validate(); err != nil {
		return err
	}
	if conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", *portText), 150*time.Millisecond); err == nil {
		_ = conn.Close()
		return fmt.Errorf("candidate loopback port %s is already occupied", *portText)
	}
	candidateID, err := newCandidateID()
	if err != nil {
		return err
	}
	runtimeDir := filepath.Join(root, "runtime")
	if resolved, err := filepath.EvalSymlinks(runtimeDir); err != nil || resolved != runtimeDir {
		return errors.New("managed runtime directory must not resolve through symlinks")
	}
	candidatesRoot := filepath.Join(runtimeDir, "candidates")
	if info, err := os.Lstat(candidatesRoot); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("candidate receipt directory must be a real directory")
		}
	} else if os.IsNotExist(err) {
		if err := os.Mkdir(candidatesRoot, 0o700); err != nil && !os.IsExist(err) {
			return fmt.Errorf("create candidate receipt directory: %w", err)
		}
	} else {
		return fmt.Errorf("inspect candidate receipt directory: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(candidatesRoot); err != nil || resolved != candidatesRoot {
		return errors.New("candidate receipt directory must not resolve through symlinks")
	}
	candidateDir := filepath.Join(candidatesRoot, candidateID)
	owner := resourceName + ":candidate-" + candidateID
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sig := make(chan os.Signal, 2)
	signalNotify(sig)
	defer signal.Stop(sig)
	broker, err := openCandidateBroker(ctx)
	if err != nil {
		return fmt.Errorf("open capacity broker: %w", err)
	}
	defer broker.Close()
	host, err := llamabuild.AdmitBuildHostCapacity(ctx, owner, broker)
	if err != nil {
		return fmt.Errorf("candidate host capacity admission refused: %w", err)
	}
	settled := false
	defer func() {
		if !settled {
			cleanupCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer stop()
			_ = host.Release(cleanupCtx)
		}
	}()
	if resolved, err := filepath.EvalSymlinks(filepath.Dir(candidateDir)); err != nil || resolved != filepath.Dir(candidateDir) {
		return errors.New("candidate receipt directory changed to a symlink after capacity admission")
	}
	if err := os.Mkdir(candidateDir, 0o700); err != nil {
		return fmt.Errorf("create unique candidate runtime directory: %w", err)
	}
	hostCapacity := host.Receipt()
	lease := modelruntime.Lease{ReservationID: candidateID, ClaimID: hostCapacity.RAM.ClaimID, RequestedBytes: llamabuild.BuildRAMBytes, AdmittedBytes: hostCapacity.RAM.Amount, ExpiresAt: time.Now().UTC().Add(capacity.OperationLeaseTTL)}
	if err := lease.Validate(time.Now().UTC()); err != nil {
		return err
	}
	endpoint := "http://127.0.0.1:" + strconv.Itoa(port)
	childArgs := []string{"--model", model.Path, "--alias", model.ServedID, "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--n-gpu-layers", "0", "--ctx-size", "4096", "--parallel", "1"}
	cmd := exec.Command(pin.ExecutablePath, childArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	cmd.Stdout, cmd.Stderr = os.Stdout, stderr
	cmd.Env = append(os.Environ(), "CUDA_VISIBLE_DEVICES=-1", "ROCR_VISIBLE_DEVICES=-1", "GGML_VK_VISIBLE_DEVICES=-1")
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start pinned candidate llama-server child: %w", err)
	}
	parentInc, err := process.Incarnation(os.Getpid())
	if err != nil {
		stopCandidateChild(cmd)
		return err
	}
	childInc, err := process.Incarnation(cmd.Process.Pid)
	if err != nil {
		stopCandidateChild(cmd)
		return err
	}
	processPath := filepath.Join(candidateDir, "server-process.json")
	procReceipt := candidateProcessReceipt{serverProcessReceipt: serverProcessReceipt{
		Schema: "llama-cpp-server.candidate-process/v1", ParentPID: os.Getpid(), ParentIncarnation: parentInc,
		ChildPID: cmd.Process.Pid, ChildIncarnation: childInc, ExecutablePath: pin.ExecutablePath,
		ExecutableSHA256: pin.ExecutableSHA256, ModelPath: model.Path, ModelSHA256: model.SHA256,
		ServedID: model.ServedID, Endpoint: endpoint, StartedAt: time.Now().UTC(),
	}, CandidateID: candidateID, ImportReceiptRef: *importPath, ImportReceiptSHA: importSHA, BuildReceiptRef: buildPath, BuildReceiptSHA: buildSHA}
	if err := writeJSON(processPath, procReceipt); err != nil {
		stopCandidateChild(cmd)
		return err
	}
	statePath := filepath.Join(candidateDir, "candidate.json")
	state := candidateState{Schema: "llama-cpp-server.candidate/v1", CandidateID: candidateID, Status: "starting", ImportReceiptRef: *importPath,
		ImportReceiptSHA: importSHA, Model: model, ProcessReceiptRef: processPath, BuildReceiptRef: buildPath, BuildReceiptSHA: buildSHA,
		HostCapacity: hostCapacity, Lease: lease, Endpoint: endpoint, ContextTokens: 4096, UpdatedAt: time.Now().UTC()}
	if err := writeJSON(statePath, state); err != nil {
		stopCandidateChild(cmd)
		_ = os.Remove(processPath)
		return err
	}
	if err := waitCandidateReady(ctx, pin, model, lease, procReceipt, cmd, sig); err != nil {
		stopCandidateChild(cmd)
		_ = writeJSON(statePath, candidateState{Schema: state.Schema, CandidateID: candidateID, Status: "failed", ImportReceiptRef: *importPath, ImportReceiptSHA: importSHA, Model: model, ProcessReceiptRef: processPath, BuildReceiptRef: buildPath, HostCapacity: hostCapacity, Lease: lease, Endpoint: endpoint, ContextTokens: 4096, UpdatedAt: time.Now().UTC()})
		return err
	}
	state.Status, state.UpdatedAt = "ready", time.Now().UTC()
	if err := writeJSON(statePath, state); err != nil {
		stopCandidateChild(cmd)
		return err
	}
	_, _ = fmt.Fprintf(stderr, "candidate %s ready at %s\n", candidateID, endpoint)
	if err := json.NewEncoder(stdout).Encode(map[string]any{"candidate_id": candidateID, "endpoint": endpoint, "candidate_state_ref": statePath, "process_receipt_ref": processPath, "import_receipt_ref": *importPath, "build_receipt_ref": buildPath, "reservation_id": lease.ReservationID, "capacity_claim_id": lease.ClaimID, "capacity_requested_bytes": lease.RequestedBytes, "capacity_admitted_bytes": lease.AdmittedBytes, "lease_expires_at": lease.ExpiresAt}); err != nil {
		stopCandidateChild(cmd)
		state.Status, state.UpdatedAt = "failed", time.Now().UTC()
		_ = writeJSON(statePath, state)
		return fmt.Errorf("emit candidate start receipt: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	renewal := &candidateRenewal{host: host, path: statePath, state: state}
	scope := capacity.Maintain(ctx, renewal)
	defer scope.StopRenew()
	for {
		select {
		case <-sig:
			stopErr := stopCandidateAndWait(cmd, done)
			scope.StopRenew()
			releaseErr := renewal.settle("stopped")
			settled = releaseErr == nil
			return errors.Join(stopErr, releaseErr)
		case err := <-done:
			scope.StopRenew()
			releaseErr := renewal.settle("stopped")
			settled = releaseErr == nil
			if err != nil {
				return errors.Join(fmt.Errorf("candidate llama-server exited: %w", err), releaseErr)
			}
			return releaseErr
		case <-scope.Context().Done():
			stopErr := stopCandidateAndWait(cmd, done)
			return errors.Join(fmt.Errorf("candidate capacity lost; server stopped: %w", scope.Lost()), stopErr)
		}
	}
}

// candidateRenewal renews the candidate's host claims and keeps the lease
// expiry in its state file current. It is the only writer of that file once
// the candidate is serving.
type candidateRenewal struct {
	mu    sync.Mutex
	host  llamabuild.HostAdmission
	path  string
	state candidateState
}

// Heartbeat renews the claims, then records the new expiry. A failure of
// either is the loss of admission.
func (r *candidateRenewal) Heartbeat(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.host.Heartbeat(ctx); err != nil {
		return err
	}
	r.state.Lease.ExpiresAt, r.state.UpdatedAt = time.Now().UTC().Add(capacity.OperationLeaseTTL), time.Now().UTC()
	if err := writeJSON(r.path, r.state); err != nil {
		return fmt.Errorf("persist candidate capacity heartbeat: %w", err)
	}
	return nil
}

func (r *candidateRenewal) Release(ctx context.Context) error { return r.host.Release(ctx) }

// settle records the final status and releases the claims. Renewal must be
// stopped first.
func (r *candidateRenewal) settle(status string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state.Status, r.state.UpdatedAt = status, time.Now().UTC()
	_ = writeJSON(r.path, r.state)
	cleanupCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	return r.host.Release(cleanupCtx)
}

// signalNotify is a small seam to keep candidate process lifecycle construction
// isolated from the normal resident service path.
var signalNotify = func(ch chan<- os.Signal) { signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM) }

func runCandidateIdentity(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("runtime candidate-identity", flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.String("candidate-id", "", "Candidate ID emitted by serve-candidate")
	jsonOutput := fs.Bool("json", false, "Emit LM23 candidate runtime identity JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" || !*jsonOutput {
		return errors.New("--candidate-id and --json are required")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	if dataDir == "" {
		return errors.New("RESOURCE_DATA_DIR is required")
	}
	dataDir, err := filepath.Abs(dataDir)
	if err != nil || filepath.Clean(dataDir) != dataDir {
		return errors.New("RESOURCE_DATA_DIR must be canonical and absolute")
	}
	if resolved, err := filepath.EvalSymlinks(dataDir); err != nil || resolved != dataDir {
		return errors.New("RESOURCE_DATA_DIR must not resolve through symlinks")
	}
	if !candidateIDPattern.MatchString(*id) {
		return errors.New("candidate ID is unsafe")
	}
	for _, dir := range []string{filepath.Join(dataDir, "runtime"), filepath.Join(dataDir, "runtime", "candidates"), filepath.Join(dataDir, "runtime", "candidates", *id)} {
		if resolved, err := filepath.EvalSymlinks(dir); err != nil || resolved != dir {
			return errors.New("candidate runtime paths must exist and must not resolve through symlinks")
		}
	}
	statePath := filepath.Join(dataDir, "runtime", "candidates", *id, "candidate.json")
	state, err := readCandidateState(statePath)
	if err != nil {
		return err
	}
	if state.CandidateID != *id || state.Status != "ready" {
		return errors.New("candidate is not in ready state")
	}
	stateDir := filepath.Dir(statePath)
	if resolved, err := filepath.EvalSymlinks(stateDir); err != nil || resolved != stateDir {
		return errors.New("candidate state directory must not resolve through symlinks")
	}
	if state.ProcessReceiptRef != filepath.Join(stateDir, "server-process.json") || state.BuildReceiptRef != filepath.Join(dataDir, "runtime", "active-build.json") || state.ImportReceiptRef != filepath.Join(dataDir, "runtime", "imports", state.Model.Name+".json") {
		return errors.New("candidate state receipt paths are outside their owner-managed locations")
	}
	verifiedModel, verifiedImportSHA, err := readInactiveCandidateImport(dataDir, state.ImportReceiptRef)
	if err != nil || verifiedImportSHA != state.ImportReceiptSHA || verifiedModel != state.Model {
		return errors.New("candidate model and import receipt no longer match the owner-managed inactive artifact")
	}
	buildReceipt, buildPath, pin, buildSHA, err := readCandidateBuild(dataDir)
	if err != nil {
		return err
	}
	if buildPath != state.BuildReceiptRef || buildSHA != state.BuildReceiptSHA {
		return errors.New("candidate runtime build receipt changed since candidate start")
	}
	_ = buildReceipt
	procReceipt, err := readCandidateProcess(state.ProcessReceiptRef)
	if err != nil {
		return err
	}
	_, currentImportSHA, err := readCandidateFile(state.ImportReceiptRef)
	if err != nil || currentImportSHA != state.ImportReceiptSHA || procReceipt.CandidateID != state.CandidateID || procReceipt.ImportReceiptRef != state.ImportReceiptRef || procReceipt.ImportReceiptSHA != state.ImportReceiptSHA || procReceipt.BuildReceiptRef != state.BuildReceiptRef || procReceipt.BuildReceiptSHA != state.BuildReceiptSHA {
		return errors.New("candidate import or process receipt changed since serving admission")
	}
	observed, err := observeCandidateProcess(procReceipt, pin, state.Model, state.ContextTokens)
	if err != nil {
		return err
	}
	if err := refreshCandidateCapacity(context.Background(), &state); err != nil {
		return err
	}
	observed, err = observeCandidateProcess(procReceipt, pin, state.Model, state.ContextTokens)
	if err != nil {
		return err
	}
	if _, err := modelruntime.VerifyReadiness(context.Background(), nil, state.Model, pin, state.Lease, observed, time.Now().UTC()); err != nil {
		return fmt.Errorf("candidate readiness refused: %w", err)
	}
	req := modelruntime.CandidateIdentityRequest{RuntimeID: resourceName, RuntimePin: pin, ModelImportReceiptRef: state.ImportReceiptRef,
		ModelReceiptRef: state.ImportReceiptRef, BuildReceiptRef: state.BuildReceiptRef, ProcessReceiptRef: state.ProcessReceiptRef,
		Endpoint: state.Endpoint, Placement: "cpu", Slots: 1, ContextTokens: state.ContextTokens, Lease: state.Lease}
	envelope, err := modelruntime.BuildCandidateIdentityEnvelope(req, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(envelope)
}

func readInactiveCandidateImport(dataDir, path string) (modelruntime.ModelRecord, string, error) {
	root, err := filepath.Abs(dataDir)
	if err != nil {
		return modelruntime.ModelRecord{}, "", err
	}
	importsRoot := filepath.Join(root, "runtime", "imports")
	if resolved, err := filepath.EvalSymlinks(importsRoot); err != nil || resolved != importsRoot {
		return modelruntime.ModelRecord{}, "", errors.New("managed candidate imports directory must exist and must not resolve through symlinks")
	}
	abs, err := filepath.Abs(path)
	if err != nil || !filepath.IsAbs(path) || filepath.Clean(path) != path || abs != filepath.Clean(abs) {
		return modelruntime.ModelRecord{}, "", errors.New("candidate import receipt path must be canonical absolute")
	}
	rel, err := filepath.Rel(importsRoot, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return modelruntime.ModelRecord{}, "", errors.New("candidate import receipt must be inside the managed runtime imports directory")
	}
	if resolved, err := filepath.EvalSymlinks(abs); err != nil || resolved != abs {
		return modelruntime.ModelRecord{}, "", errors.New("candidate import receipt path must not resolve through a symlink")
	}
	body, digest, err := readCandidateFile(abs)
	if err != nil {
		return modelruntime.ModelRecord{}, "", err
	}
	var imported models.ImportReceipt
	if err := json.Unmarshal(body, &imported); err != nil {
		return modelruntime.ModelRecord{}, "", err
	}
	if imported.Status != "ready" || imported.ActiveForRuntime || imported.Model.Name == "" || imported.Model.ServedID != imported.Model.Name || imported.ImportReceiptSHA256 != "" && imported.ImportReceiptSHA256 != digest {
		return modelruntime.ModelRecord{}, "", errors.New("candidate import receipt must be exact, ready, inactive, and self-bound")
	}
	model := imported.Model
	if err := modelruntime.ValidateModelID(model.Name); err != nil || model.ServedID != model.Name {
		return modelruntime.ModelRecord{}, "", errors.New("candidate import receipt has an unsafe or mismatched model ID")
	}
	modelsRoot := filepath.Join(root, "models")
	if resolved, err := filepath.EvalSymlinks(modelsRoot); err != nil || resolved != modelsRoot {
		return modelruntime.ModelRecord{}, "", errors.New("managed candidate model directory must exist and must not resolve through symlinks")
	}
	modelRel, err := filepath.Rel(modelsRoot, model.Path)
	if err != nil || modelRel == "." || modelRel == ".." || strings.HasPrefix(modelRel, ".."+string(filepath.Separator)) {
		return modelruntime.ModelRecord{}, "", errors.New("candidate model path escapes the managed model directory")
	}
	if !filepath.IsAbs(model.Path) || filepath.Clean(model.Path) != model.Path {
		return modelruntime.ModelRecord{}, "", errors.New("candidate model path must be canonical absolute")
	}
	if resolved, err := filepath.EvalSymlinks(model.Path); err != nil || resolved != model.Path {
		return modelruntime.ModelRecord{}, "", errors.New("candidate model path must not resolve through a symlink")
	}
	if imported.ModelPath != model.Path || imported.ArtifactSHA256 != model.SHA256 || imported.ArtifactBytes != model.SizeBytes || imported.DiskJob.ID == "" || imported.DiskJob.Status != "completed" {
		return modelruntime.ModelRecord{}, "", errors.New("candidate import receipt does not bind exact artifact bytes and completed owner DiskJob")
	}
	return model, digest, nil
}

func readCandidateBuild(dataDir string) (llamabuild.Receipt, string, modelruntime.RuntimePin, string, error) {
	path := filepath.Join(dataDir, "runtime", "active-build.json")
	body, receiptSHA, err := readCandidateFile(path)
	if err != nil {
		return llamabuild.Receipt{}, "", modelruntime.RuntimePin{}, "", err
	}
	var receipt llamabuild.Receipt
	if err := json.Unmarshal(body, &receipt); err != nil {
		return receipt, "", modelruntime.RuntimePin{}, "", err
	}
	if receipt.Status != "ready" || receipt.SourceRepo != llamabuild.SourceRepo || receipt.SourceCommit != llamabuild.SourceCommit || !receipt.SourceClean || !sourceTreePattern.MatchString(receipt.SourceTree) || receipt.BinaryPath == "" || receipt.BinarySHA256 == "" || receipt.BinaryBytes <= 0 || receipt.DiskJob.ID == "" || receipt.DiskJob.Status != "completed" {
		return receipt, "", modelruntime.RuntimePin{}, "", errors.New("active runtime build is not ready at the pinned source commit with a completed owner DiskJob")
	}
	pathAbs, err := filepath.Abs(receipt.BinaryPath)
	if err != nil || filepath.Clean(pathAbs) != pathAbs {
		return receipt, "", modelruntime.RuntimePin{}, "", errors.New("candidate server binary path is not canonical absolute")
	}
	buildsRoot := filepath.Join(dataDir, "runtime", "builds")
	rel, err := filepath.Rel(buildsRoot, pathAbs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return receipt, "", modelruntime.RuntimePin{}, "", errors.New("candidate server binary is outside the resource-owned runtime build directory")
	}
	if resolved, err := filepath.EvalSymlinks(buildsRoot); err != nil || resolved != buildsRoot {
		return receipt, "", modelruntime.RuntimePin{}, "", errors.New("runtime build directory must not resolve through symlinks")
	}
	if resolved, err := filepath.EvalSymlinks(pathAbs); err != nil || resolved != pathAbs {
		return receipt, "", modelruntime.RuntimePin{}, "", errors.New("candidate server binary path must not resolve through symlinks")
	}
	got, err := sha256File(pathAbs)
	if err != nil || got != receipt.BinarySHA256 {
		return receipt, "", modelruntime.RuntimePin{}, "", errors.New("candidate server binary digest differs from active build receipt")
	}
	info, err := os.Lstat(pathAbs)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != receipt.BinaryBytes {
		return receipt, "", modelruntime.RuntimePin{}, "", errors.New("candidate server binary bytes differ from active build receipt")
	}
	versionCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	version, err := exec.CommandContext(versionCtx, pathAbs, "--version").CombinedOutput()
	cancel()
	if err != nil || firstLine(string(version)) != receipt.RuntimeVersion {
		return receipt, "", modelruntime.RuntimePin{}, "", errors.New("candidate server executable version differs from active build receipt")
	}
	pin := modelruntime.RuntimePin{SourceCommit: receipt.SourceCommit, Version: receipt.RuntimeVersion, ExecutablePath: pathAbs, ExecutableSHA256: receipt.BinarySHA256}
	return receipt, path, pin, receiptSHA, nil
}

func waitCandidateReady(ctx context.Context, pin modelruntime.RuntimePin, model modelruntime.ModelRecord, lease modelruntime.Lease, proc candidateProcessReceipt, cmd *exec.Cmd, sig <-chan os.Signal) error {
	deadline := time.NewTimer(2 * time.Minute)
	defer deadline.Stop()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		observed, err := observeCandidateProcess(proc, pin, model, 4096)
		if err == nil {
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, err = modelruntime.VerifyReadiness(probeCtx, nil, model, pin, lease, observed, time.Now().UTC())
			cancel()
			if err == nil {
				return nil
			}
		}
		select {
		case <-deadline.C:
			return fmt.Errorf("candidate server did not become ready on its explicit loopback endpoint: %w", err)
		case <-ctx.Done():
			return ctx.Err()
		case <-sig:
			return errors.New("candidate server was interrupted before readiness")
		case <-tick.C:
			if _, processErr := process.Incarnation(proc.ChildPID); processErr != nil {
				return fmt.Errorf("candidate server exited before exact model readiness: %w", processErr)
			}
		}
	}
}

func observeCandidateProcess(receipt candidateProcessReceipt, pin modelruntime.RuntimePin, model modelruntime.ModelRecord, contextTokens int) (modelruntime.Observation, error) {
	if receipt.Schema != "llama-cpp-server.candidate-process/v1" || receipt.ChildPID <= 0 || receipt.ParentPID <= 0 {
		return modelruntime.Observation{}, errors.New("candidate process receipt is incomplete")
	}
	childInc, err := process.Incarnation(receipt.ChildPID)
	if err != nil || childInc != receipt.ChildIncarnation {
		return modelruntime.Observation{}, errors.New("candidate child process is absent or has changed incarnation")
	}
	parentInc, err := process.Incarnation(receipt.ParentPID)
	if err != nil || parentInc != receipt.ParentIncarnation {
		return modelruntime.Observation{}, errors.New("candidate supervisor process is absent or has changed incarnation")
	}
	childExe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", receipt.ChildPID))
	if err != nil {
		return modelruntime.Observation{}, err
	}
	childExe = strings.TrimSuffix(childExe, " (deleted)")
	childExe, err = filepath.EvalSymlinks(childExe)
	if err != nil {
		return modelruntime.Observation{}, err
	}
	childExe, err = filepath.Abs(childExe)
	if err != nil || childExe != pin.ExecutablePath {
		return modelruntime.Observation{}, errors.New("candidate process executable differs from pinned runtime")
	}
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", receipt.ChildPID))
	if err != nil || !procStatusHasParent(status, receipt.ParentPID) {
		return modelruntime.Observation{}, errors.New("candidate child is no longer owned by its recorded supervisor")
	}
	cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", receipt.ChildPID))
	if err != nil {
		return modelruntime.Observation{}, err
	}
	argv := splitNUL(cmdline)
	port := strings.TrimPrefix(receipt.Endpoint, "http://127.0.0.1:")
	if !flagValue(argv, "--model", model.Path) || !flagValue(argv, "--alias", model.ServedID) || !flagValue(argv, "--host", "127.0.0.1") || !flagValue(argv, "--port", port) || !flagValue(argv, "--n-gpu-layers", "0") || !flagValue(argv, "--ctx-size", strconv.Itoa(contextTokens)) || !flagValue(argv, "--parallel", "1") {
		return modelruntime.Observation{}, errors.New("candidate command line does not match pinned model, endpoint, CPU placement, or context")
	}
	return modelruntime.Observation{Process: modelruntime.ProcessIdentity{PID: receipt.ChildPID, Incarnation: childInc, ExecutablePath: childExe, ExecutableSHA256: pin.ExecutableSHA256, Running: true}, Endpoint: receipt.Endpoint, Version: pin.Version, SourceCommit: pin.SourceCommit, Placement: "cpu"}, nil
}

// refreshCandidateCapacity renews the exact claims serve-candidate admitted.
// It reattaches by owner, requires the ledger's claims to be the ones the state
// recorded, and extends them without admitting anything new.
func refreshCandidateCapacity(ctx context.Context, state *candidateState) error {
	if state == nil || !candidateIDPattern.MatchString(state.CandidateID) || state.Lease.ClaimID == "" || state.Lease.ReservationID != state.CandidateID || state.Lease.RequestedBytes != llamabuild.BuildRAMBytes || state.Lease.ClaimID != state.HostCapacity.RAM.ClaimID || state.ContextTokens != 4096 {
		return errors.New("candidate capacity lease is incomplete")
	}
	claims := []llamabuild.HostClaim{state.HostCapacity.RAM, state.HostCapacity.CPU}
	owner := resourceName + ":candidate-" + state.CandidateID
	if claims[0].ResourceKind != "ram" || claims[1].ResourceKind != "cpu" || claims[0].OwnerID != owner || claims[1].OwnerID != owner || claims[0].ClaimID != state.Lease.ClaimID || claims[0].Amount < state.Lease.RequestedBytes || claims[1].Amount < llamabuild.BuildCPUMilli {
		return errors.New("candidate host admission does not match its lease")
	}
	for _, item := range claims {
		if item.ClaimID == "" || item.Generation <= 0 || item.Status != "granted" {
			return errors.New("candidate host capacity claim is incomplete")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	broker, err := openCandidateBroker(ctx)
	if err != nil {
		return fmt.Errorf("open capacity broker: %w", err)
	}
	defer broker.Close()
	lease, found, err := broker.ReattachResources(ctx, owner, claims[0].Amount, claims[1].Amount)
	if err != nil {
		return fmt.Errorf("reattach candidate capacity claims: %w", err)
	}
	if !found || lease == nil {
		return errors.New("candidate capacity claims are no longer held")
	}
	held, ok := lease.(capacity.ClaimedLease)
	if !ok {
		return errors.New("candidate capacity lease does not list its claims")
	}
	identity := map[string]int64{}
	for _, ref := range held.Claims() {
		identity[ref.ID] = ref.Generation
	}
	for _, item := range claims {
		if generation, ok := identity[item.ClaimID]; !ok || generation != item.Generation {
			return fmt.Errorf("candidate %s capacity claim no longer has its recorded identity", item.ResourceKind)
		}
	}
	if err := lease.Heartbeat(ctx); err != nil {
		return fmt.Errorf("refresh candidate capacity claims: %w", err)
	}
	state.Lease.ExpiresAt = time.Now().UTC().Add(capacity.OperationLeaseTTL)
	return state.Lease.Validate(time.Now().UTC())
}

func readCandidateState(path string) (candidateState, error) {
	var state candidateState
	body, _, err := readCandidateFile(path)
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(body, &state); err != nil {
		return state, err
	}
	if state.Schema != "llama-cpp-server.candidate/v1" || state.CandidateID == "" || state.Endpoint == "" || state.ProcessReceiptRef == "" || state.BuildReceiptRef == "" || state.ImportReceiptRef == "" {
		return state, errors.New("candidate state receipt is incomplete")
	}
	return state, nil
}

func readCandidateProcess(path string) (candidateProcessReceipt, error) {
	var receipt candidateProcessReceipt
	body, _, err := readCandidateFile(path)
	if err != nil {
		return receipt, err
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		return receipt, err
	}
	return receipt, nil
}

func readCandidateFile(path string) ([]byte, string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 8<<20 {
		return nil, "", errors.New("candidate receipt must be a regular non-symlink file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, "", errors.New("candidate receipt changed while opening")
	}
	body, err := io.ReadAll(io.LimitReader(f, 8<<20+1))
	if err != nil || len(body) > 8<<20 {
		return nil, "", errors.New("candidate receipt read failed or exceeded the size limit")
	}
	named, err := os.Lstat(path)
	if err != nil || !os.SameFile(opened, named) || named.Mode()&os.ModeSymlink != 0 {
		return nil, "", errors.New("candidate receipt changed while reading")
	}
	return body, digestBytes(body), nil
}

func digestBytes(body []byte) string { return fmt.Sprintf("%x", sha256Sum(body)) }
func sha256Sum(body []byte) [32]byte { return sha256.Sum256(body) }

func newCandidateID() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func stopCandidateChild(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}
func stopCandidateAndWait(cmd *exec.Cmd, done <-chan error) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-done:
		return expectedCandidateStopError(err)
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		return expectedCandidateStopError(<-done)
	}
}

func expectedCandidateStopError(err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == -1 {
		return nil
	}
	return err
}

var candidateIDPattern = regexp.MustCompile(`^[a-f0-9]{24}$`)
var sourceTreePattern = regexp.MustCompile(`^[a-f0-9]{40}$`)
