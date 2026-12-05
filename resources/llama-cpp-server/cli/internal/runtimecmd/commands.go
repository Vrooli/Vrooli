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
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/process"
	managedresources "github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/packages/capacity"
	llamabuild "github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/build"
	"github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/models"
	modelruntime "github.com/vrooli/vrooli/resources/llama-cpp-server/cli/internal/runtime"
)

const (
	resourceName     = "llama-cpp-server"
	requestedRAM     = int64(12 << 30)
	reservationTTL   = 15 * time.Minute
	reservationStore = "runtime/model-reservation.json"
	leaseStore       = "runtime/confirmed-lease.json"
	leaseReceiptsDir = "runtime/leases"
	readinessDir     = "runtime/readiness"
)

type RuntimeIdentity struct {
	RuntimeID                  string `json:"runtime_id"`
	RuntimeVersion             string `json:"runtime_version"`
	RuntimeCommit              string `json:"runtime_commit"`
	RuntimeSHA256              string `json:"runtime_sha256"`
	Model                      string `json:"model"`
	ArtifactSHA256             string `json:"artifact_sha256"`
	ProcessIncarnation         string `json:"process_incarnation"`
	Endpoint                   string `json:"endpoint"`
	Placement                  string `json:"placement"`
	Slots                      int    `json:"slots"`
	ContextTokens              int    `json:"context_tokens"`
	Ready                      bool   `json:"ready"`
	BuildReceiptRef            string `json:"build_receipt_ref"`
	BuildReceiptSHA256         string `json:"build_receipt_sha256"`
	ProcessReceiptRef          string `json:"process_receipt_ref"`
	ProcessReceiptSHA256       string `json:"process_receipt_sha256"`
	ModelReceiptRef            string `json:"model_receipt_ref"`
	ModelReceiptSHA256         string `json:"model_receipt_sha256"`
	ModelImportReceiptRef      string `json:"model_import_receipt_ref"`
	ModelImportReceiptSHA256   string `json:"model_import_receipt_sha256"`
	CapacityClaimID            string `json:"capacity_claim_id"`
	CapacityLeaseReceiptRef    string `json:"capacity_lease_receipt_ref"`
	CapacityLeaseReceiptSHA256 string `json:"capacity_lease_receipt_sha256"`
	ReadinessReceiptRef        string `json:"readiness_receipt_ref"`
	ReadinessReceiptSHA256     string `json:"readiness_receipt_sha256"`
}

type serverProcessReceipt struct {
	Schema            string    `json:"schema"`
	ParentPID         int       `json:"parent_pid"`
	ParentIncarnation string    `json:"parent_incarnation"`
	ChildPID          int       `json:"child_pid"`
	ChildIncarnation  string    `json:"child_incarnation"`
	ExecutablePath    string    `json:"executable_path"`
	ExecutableSHA256  string    `json:"executable_sha256"`
	ModelPath         string    `json:"model_path"`
	ModelSHA256       string    `json:"model_sha256"`
	ServedID          string    `json:"served_id"`
	Endpoint          string    `json:"endpoint"`
	StartedAt         time.Time `json:"started_at"`
}

type Reservation struct {
	ID        string    `json:"id"`
	Role      string    `json:"role"`
	Model     string    `json:"model"`
	Requested int64     `json:"requested_bytes"`
	ExpiresAt time.Time `json:"expires_at"`
}

type claim struct {
	ClaimID      string `json:"claim_id"`
	OwnerKind    string `json:"owner_kind"`
	OwnerID      string `json:"owner_id"`
	ResourceKind string `json:"resource_kind"`
	AmountBytes  int64  `json:"amount_bytes"`
	Status       string `json:"status"`
}

type claimList struct {
	Claims []claim `json:"claims"`
}

func Commands(getEnv func(string) string, stdout, stderr io.Writer) cliapp.SubcommandGroup {
	if getEnv == nil {
		getEnv = os.Getenv
	}
	return cliapp.SubcommandGroup{Name: "runtime", Description: "Inspect and verify the managed llama.cpp server", Subcommands: []cliapp.Command{
		{Name: "build", Description: "Build the pinned CPU runtime from an already staged clean source checkout under host and disk admission", Usage: "resource-llama-cpp-server runtime build --source <staged-checkout> --json", Run: func(args []string) error { return runBuild(args, getEnv, stdout, stderr) }},
		{Name: "serve", Description: "Run the resource-owned pinned llama-server child under managed-service supervision", Usage: "resource-llama-cpp-server runtime serve", Run: func(args []string) error { return runServe(args, getEnv, stderr) }},
		{Name: "serve-candidate", Description: "Serve one exact inactive managed import receipt on an isolated loopback port under fresh host admission", Usage: "resource-llama-cpp-server runtime serve-candidate --import-receipt PATH --port PORT", Run: func(args []string) error { return runServeCandidate(args, getEnv, stdout, stderr) }},
		{Name: "candidate-identity", Description: "Refresh candidate capacity and verify the exact current process, build, import, endpoint, and served model", Usage: "resource-llama-cpp-server runtime candidate-identity --candidate-id ID --json", Run: func(args []string) error { return runCandidateIdentity(args, getEnv, stdout, stderr) }},
		{Name: "identity", Description: "Verify exact build, model, lease, process, placement and loopback readiness", Usage: "resource-llama-cpp-server runtime identity --json", Run: func(args []string) error { return runIdentity(args, getEnv, stdout, stderr) }},
		{Name: "doctor", Description: "Check resident service and artifact identity", Usage: "resource-llama-cpp-server runtime doctor --json", Run: func(args []string) error { return runHealth(args, getEnv, stdout, stderr) }},
	}}
}

func runBuild(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("runtime build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	source := fs.String("source", "", "LM7-staged clean llama.cpp checkout at the exact PR head")
	jsonOutput := fs.Bool("json", false, "emit the exact build receipt JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*source) == "" || !*jsonOutput {
		return errors.New("--source and --json are required; positional arguments are not accepted")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	if dataDir == "" {
		return errors.New("RESOURCE_DATA_DIR is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Minute)
	defer cancel()
	jobID := llamabuild.NewBuildJobID(time.Now().UTC())
	host, err := llamabuild.AdmitBuildHostCapacity(ctx, llamabuild.BuildOwner+":"+jobID, nil)
	if err != nil {
		return fmt.Errorf("host capacity admission refused pinned runtime build: %w", err)
	}
	broker, err := capacity.NewBroker(ctx, "")
	if err != nil {
		cleanupCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		cleanupErr := host.Release(cleanupCtx)
		stop()
		return errors.Join(fmt.Errorf("open shared disk capacity broker: %w", err), cleanupErr)
	}
	defer broker.Close()
	receipt, err := llamabuild.Build(ctx, jobID, *source, dataDir, broker, host, nil, time.Now().UTC())
	if encodeErr := json.NewEncoder(stdout).Encode(receipt); encodeErr != nil {
		return errors.Join(err, encodeErr)
	}
	return err
}

func runServe(args []string, getEnv func(string) string, stderr io.Writer) error {
	if len(args) != 0 {
		return errors.New("runtime serve accepts no positional arguments")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	if dataDir == "" {
		return errors.New("RESOURCE_DATA_DIR is required")
	}
	var buildReceipt llamabuild.Receipt
	body, err := os.ReadFile(filepath.Join(dataDir, "runtime", "active-build.json"))
	if err != nil {
		return fmt.Errorf("read pinned active runtime build: %w", err)
	}
	if err := json.Unmarshal(body, &buildReceipt); err != nil {
		return err
	}
	if buildReceipt.Status != "ready" || buildReceipt.SourceCommit != llamabuild.SourceCommit || buildReceipt.BinarySHA256 == "" || buildReceipt.BinaryPath == "" {
		return errors.New("active runtime build is absent or differs from the pinned source commit")
	}
	model, err := readModel(dataDir)
	if err != nil {
		return err
	}
	if err := modelruntime.VerifyArtifact(model); err != nil {
		return fmt.Errorf("refuse to start with an unverified model artifact: %w", err)
	}
	digest, err := sha256File(buildReceipt.BinaryPath)
	if err != nil {
		return err
	}
	if digest != buildReceipt.BinarySHA256 {
		return errors.New("active llama-server binary digest differs from its build receipt")
	}
	port := strings.TrimSpace(getEnv("RESOURCE_PORT_HTTP"))
	if port == "" {
		port = "11435"
	}
	if _, err := strconv.Atoi(port); err != nil {
		return errors.New("RESOURCE_PORT_HTTP must be a valid TCP port")
	}
	ctx := strings.TrimSpace(getEnv("LLAMA_CPP_CONTEXT"))
	if ctx == "" {
		ctx = "4096"
	}
	if ctx != "4096" {
		return errors.New("initial managed profile pins context to 4096 tokens")
	}
	args = []string{"--model", model.Path, "--alias", model.ServedID, "--host", "127.0.0.1", "--port", port, "--n-gpu-layers", "0", "--ctx-size", ctx, "--parallel", "1"}
	cmd := exec.Command(buildReceipt.BinaryPath, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, stderr
	cmd.Env = append(os.Environ(), "CUDA_VISIBLE_DEVICES=-1", "ROCR_VISIBLE_DEVICES=-1", "GGML_VK_VISIBLE_DEVICES=-1")
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start pinned llama-server child: %w", err)
	}
	parentIncarnation, err := process.Incarnation(os.Getpid())
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	childIncarnation, err := process.Incarnation(cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	receipt := serverProcessReceipt{
		Schema: "llama-cpp-server.process/v1", ParentPID: os.Getpid(), ParentIncarnation: parentIncarnation,
		ChildPID: cmd.Process.Pid, ChildIncarnation: childIncarnation, ExecutablePath: buildReceipt.BinaryPath,
		ExecutableSHA256: buildReceipt.BinarySHA256, ModelPath: model.Path, ModelSHA256: model.SHA256,
		ServedID: model.ServedID, Endpoint: "http://127.0.0.1:" + port, StartedAt: time.Now().UTC(),
	}
	if err := writeJSON(filepath.Join(dataDir, "runtime", "server-process.json"), receipt); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case s := <-sig:
		_ = cmd.Process.Signal(s)
		err = <-done
	case err = <-done:
	}
	_ = os.Remove(filepath.Join(dataDir, "runtime", "server-process.json"))
	signal.Stop(sig)
	if err != nil {
		return fmt.Errorf("pinned llama-server child exited: %w", err)
	}
	return nil
}

func CapacityCommands(getEnv func(string) string, stdout, stderr io.Writer) cliapp.SubcommandGroup {
	if getEnv == nil {
		getEnv = os.Getenv
	}
	return cliapp.SubcommandGroup{Name: "capacity", Description: "Reserve and confirm exact model-load capacity", Subcommands: []cliapp.Command{
		{Name: "reserve-model", Description: "Record a short model-load reservation before resource start", Usage: "resource-llama-cpp-server capacity reserve-model --role code.local --json", Run: func(args []string) error { return reserve(args, getEnv, stdout, stderr) }},
		{Name: "confirm-model-reservation", Description: "Bind a fresh reservation to the resource's active shared capacity claim", Usage: "resource-llama-cpp-server capacity confirm-model-reservation --id ID --json", Run: func(args []string) error { return confirm(args, getEnv, stdout, stderr) }},
		{Name: "release-model-reservation", Description: "End the short preparation reservation after successful selection", Usage: "resource-llama-cpp-server capacity release-model-reservation --id ID --json", Run: func(args []string) error { return release(args, getEnv, stdout, stderr) }},
	}}
}

func HealthReadyCommand() cliapp.Command {
	return cliapp.Command{Name: "health-ready", Description: "Fail closed unless the resident model and managed service identity are ready", Usage: "resource-llama-cpp-server health-ready", Run: func(args []string) error {
		return runHealth(args, os.Getenv, os.Stdout, os.Stderr)
	}}
}

func runIdentity(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("runtime identity", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOutput := fs.Bool("json", false, "Write the verified runtime identity JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || !*jsonOutput {
		return errors.New("--json is required and positional arguments are not accepted")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	model, err := readModel(dataDir)
	if err != nil {
		return err
	}
	reservation, err := readReservation(dataDir)
	if err != nil {
		return err
	}
	lease, err := readLease(dataDir)
	if err != nil {
		return err
	}
	if lease.ReservationID != reservation.ID {
		return errors.New("confirmed capacity lease does not match the active model reservation")
	}
	if err := lease.Validate(time.Now()); err != nil {
		return err
	}
	claim, err := activeRAMClaim(context.Background())
	if err != nil {
		return err
	}
	if claim.ClaimID != lease.ClaimID || claim.AmountBytes < lease.RequestedBytes {
		return errors.New("capacity ledger no longer proves the confirmed model claim")
	}
	pin, observed, err := observeManagedProcess(getEnv, model)
	if err != nil {
		return err
	}
	readiness, err := modelruntime.VerifyReadiness(context.Background(), nil, model, pin, lease, observed, time.Now())
	if err != nil {
		return err
	}
	identity := RuntimeIdentity{
		RuntimeID: resourceName, RuntimeVersion: pin.Version, RuntimeCommit: pin.SourceCommit,
		RuntimeSHA256: pin.ExecutableSHA256, Model: model.ServedID, ArtifactSHA256: model.SHA256,
		ProcessIncarnation: observed.Process.Incarnation, Endpoint: observed.Endpoint, Placement: observed.Placement,
		Slots: 1, ContextTokens: 4096, Ready: true,
	}
	identity.ModelImportReceiptRef, identity.ModelImportReceiptSHA256, err = activeImportReceiptIdentity(dataDir)
	if err != nil {
		return fmt.Errorf("verify active managed-model import receipt: %w", err)
	}
	for name, path := range map[string]string{
		"build":   filepath.Join(dataDir, "runtime", "active-build.json"),
		"process": filepath.Join(dataDir, "runtime", "server-process.json"),
		"model":   filepath.Join(dataDir, "runtime", "active-model.json"),
	} {
		digest, err := sha256File(path)
		if err != nil {
			return fmt.Errorf("hash %s lineage receipt: %w", name, err)
		}
		switch name {
		case "build":
			identity.BuildReceiptRef, identity.BuildReceiptSHA256 = path, digest
		case "process":
			identity.ProcessReceiptRef, identity.ProcessReceiptSHA256 = path, digest
		case "model":
			identity.ModelReceiptRef, identity.ModelReceiptSHA256 = path, digest
		}
	}
	readinessPath, err := operationalReceiptPath(dataDir, readinessDir, lease.ReservationID)
	if err != nil {
		return err
	}
	readiness, err = preserveReadinessReceipt(readinessPath, readiness)
	if err != nil {
		return err
	}
	if err := bindOperationalReceipts(&identity, dataDir, readinessPath, lease); err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(map[string]any{"runtime_identity": identity, "readiness": readiness, "lease": lease})
}

func bindOperationalReceipts(identity *RuntimeIdentity, dataDir, readinessPath string, lease modelruntime.Lease) error {
	if identity == nil {
		return errors.New("runtime identity is required")
	}
	if err := lease.Validate(time.Now().UTC()); err != nil {
		return fmt.Errorf("verify current capacity lease: %w", err)
	}
	leasePath, err := operationalReceiptPath(dataDir, leaseReceiptsDir, lease.ReservationID)
	if err != nil {
		return err
	}
	leaseRef, leaseBody, leaseDigest, err := readExactReceipt(leasePath)
	if err != nil {
		return fmt.Errorf("verify confirmed model capacity lease receipt: %w", err)
	}
	var persistedLease modelruntime.Lease
	if err := json.Unmarshal(leaseBody, &persistedLease); err != nil || persistedLease.ReservationID != lease.ReservationID || persistedLease.ClaimID != lease.ClaimID || persistedLease.RequestedBytes != lease.RequestedBytes || persistedLease.AdmittedBytes != lease.AdmittedBytes || !persistedLease.ExpiresAt.Equal(lease.ExpiresAt) {
		return errors.New("persisted capacity lease receipt differs from the lease used for readiness")
	}
	readinessRef, readinessBody, readinessDigest, err := readExactReceipt(readinessPath)
	if err != nil {
		return fmt.Errorf("verify runtime readiness receipt: %w", err)
	}
	var persistedReadiness modelruntime.ReadinessReceipt
	if err := json.Unmarshal(readinessBody, &persistedReadiness); err != nil {
		return fmt.Errorf("decode runtime readiness receipt: %w", err)
	}
	if persistedReadiness.ModelName != identity.Model || persistedReadiness.ServedID != identity.Model || persistedReadiness.ModelSHA256 != identity.ArtifactSHA256 || persistedReadiness.RuntimeVersion != identity.RuntimeVersion || persistedReadiness.RuntimeCommit != identity.RuntimeCommit || persistedReadiness.ExecutableSHA256 != identity.RuntimeSHA256 || persistedReadiness.Incarnation != identity.ProcessIncarnation || persistedReadiness.Endpoint != identity.Endpoint || persistedReadiness.Placement != identity.Placement || persistedReadiness.ReservationID != lease.ReservationID || persistedReadiness.CapacityClaimID != lease.ClaimID {
		return errors.New("persisted readiness receipt differs from the current runtime, artifact, process, or capacity identity")
	}
	identity.CapacityClaimID = lease.ClaimID
	identity.CapacityLeaseReceiptRef, identity.CapacityLeaseReceiptSHA256 = leaseRef, leaseDigest
	identity.ReadinessReceiptRef, identity.ReadinessReceiptSHA256 = readinessRef, readinessDigest
	return nil
}

func operationalReceiptPath(dataDir, kindDir, reservationID string) (string, error) {
	decoded, err := hex.DecodeString(reservationID)
	if err != nil || len(decoded) != 16 {
		return "", errors.New("operational receipt requires the exact owner-generated reservation ID")
	}
	root, err := filepath.Abs(filepath.Join(dataDir, kindDir))
	if err != nil {
		return "", err
	}
	return filepath.Join(root, reservationID+".json"), nil
}

func preserveReadinessReceipt(path string, readiness modelruntime.ReadinessReceipt) (modelruntime.ReadinessReceipt, error) {
	if err := writeImmutableJSON(path, readiness); err == nil {
		return readiness, nil
	} else if !errors.Is(err, os.ErrExist) {
		return modelruntime.ReadinessReceipt{}, err
	}
	_, body, _, err := readExactReceipt(path)
	if err != nil {
		return modelruntime.ReadinessReceipt{}, err
	}
	var previous modelruntime.ReadinessReceipt
	if err := json.Unmarshal(body, &previous); err != nil {
		return modelruntime.ReadinessReceipt{}, err
	}
	if previous.ModelName != readiness.ModelName || previous.ServedID != readiness.ServedID || previous.ModelSHA256 != readiness.ModelSHA256 || previous.RuntimeVersion != readiness.RuntimeVersion || previous.RuntimeCommit != readiness.RuntimeCommit || previous.ExecutableSHA256 != readiness.ExecutableSHA256 || previous.ProcessID != readiness.ProcessID || previous.Incarnation != readiness.Incarnation || previous.Endpoint != readiness.Endpoint || previous.Placement != readiness.Placement || previous.ReservationID != readiness.ReservationID || previous.CapacityClaimID != readiness.CapacityClaimID {
		return modelruntime.ReadinessReceipt{}, errors.New("reservation already has an immutable readiness receipt for a different runtime identity")
	}
	return previous, nil
}

func writeImmutableJSON(path string, value any) error {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	created := true
	defer func() {
		_ = f.Close()
		if created {
			_ = os.Remove(path)
		}
	}()
	if _, err := f.Write(body); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	created = false
	return nil
}

func exactReceiptIdentity(path string) (string, string, error) {
	path, _, digest, err := readExactReceipt(path)
	return path, digest, err
}

func readExactReceipt(path string) (string, []byte, string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", nil, "", err
	}
	if filepath.Clean(path) != path {
		return "", nil, "", errors.New("runtime receipt path is not canonical")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", nil, "", err
	}
	if !info.Mode().IsRegular() {
		return "", nil, "", errors.New("runtime receipt must be a regular non-symlink file")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", nil, "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return "", nil, "", errors.New("runtime receipt changed while it was opened")
	}
	body, err := io.ReadAll(f)
	if err != nil {
		return "", nil, "", err
	}
	digest := sha256.Sum256(body)
	return path, body, hex.EncodeToString(digest[:]), nil
}

func runHealth(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("runtime doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOutput := fs.Bool("json", false, "Write the health receipt as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("positional arguments are not accepted")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	model, err := readModel(dataDir)
	if err != nil {
		return err
	}
	pin, observed, err := observeManagedProcess(getEnv, model)
	if err != nil {
		return err
	}
	claim, err := activeRAMClaim(context.Background())
	if err != nil {
		return err
	}
	if claim.AmountBytes < requestedRAM {
		return errors.New("active RAM claim is below the declared model requirement")
	}
	readiness, err := modelruntime.VerifyServing(context.Background(), nil, model, pin, observed, time.Now())
	if err != nil {
		return err
	}
	readiness.CapacityClaimID = claim.ClaimID
	if *jsonOutput {
		return json.NewEncoder(stdout).Encode(map[string]any{"pass": true, "readiness": readiness})
	}
	_, err = fmt.Fprintf(stdout, "ready: %s (%s)\n", model.ServedID, model.SHA256)
	return err
}

func observeManagedProcess(getEnv func(string) string, model modelruntime.ModelRecord) (modelruntime.RuntimePin, modelruntime.Observation, error) {
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	var buildReceipt llamabuild.Receipt
	body, err := os.ReadFile(filepath.Join(dataDir, "runtime", "active-build.json"))
	if err != nil {
		return modelruntime.RuntimePin{}, modelruntime.Observation{}, fmt.Errorf("read active runtime build identity: %w", err)
	}
	if err := json.Unmarshal(body, &buildReceipt); err != nil {
		return modelruntime.RuntimePin{}, modelruntime.Observation{}, err
	}
	if buildReceipt.Status != "ready" || buildReceipt.SourceCommit != llamabuild.SourceCommit {
		return modelruntime.RuntimePin{}, modelruntime.Observation{}, errors.New("active runtime build is not the pinned architecture-support source")
	}
	path, err := filepath.Abs(buildReceipt.BinaryPath)
	if err != nil {
		return modelruntime.RuntimePin{}, modelruntime.Observation{}, err
	}
	digest, err := sha256File(path)
	if err != nil {
		return modelruntime.RuntimePin{}, modelruntime.Observation{}, err
	}
	pin := modelruntime.RuntimePin{SourceCommit: buildReceipt.SourceCommit, Version: buildReceipt.RuntimeVersion, ExecutablePath: path, ExecutableSHA256: digest}
	if digest != buildReceipt.BinarySHA256 {
		return pin, modelruntime.Observation{}, errors.New("active llama-server binary digest differs from its build receipt")
	}
	version, err := exec.Command(path, "--version").CombinedOutput()
	if err != nil {
		return pin, modelruntime.Observation{}, fmt.Errorf("read pinned llama-server version: %w", err)
	}
	if firstLine(string(version)) != buildReceipt.RuntimeVersion {
		return pin, modelruntime.Observation{}, errors.New("llama-server version output does not match exact build receipt")
	}
	records, err := managedresources.ReadManagedServiceRecords()
	if err != nil {
		return pin, modelruntime.Observation{}, err
	}
	var state *managedresources.ManagedServiceState
	for i := range records {
		if records[i].Resource == resourceName {
			state = &records[i].State
			break
		}
	}
	if state == nil || state.PID <= 0 || state.StoppedAt != nil {
		return pin, modelruntime.Observation{}, errors.New("managed-service owner record is absent or stopped")
	}
	incarnation, err := process.Incarnation(state.PID)
	if err != nil || incarnation != state.Incarnation {
		return pin, modelruntime.Observation{}, errors.New("managed-service process incarnation is stale")
	}
	procExe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", state.PID))
	if err != nil {
		return pin, modelruntime.Observation{}, fmt.Errorf("observe managed server executable: %w", err)
	}
	procExe = strings.TrimSuffix(procExe, " (deleted)")
	procExe, err = filepath.EvalSymlinks(procExe)
	if err != nil {
		return pin, modelruntime.Observation{}, err
	}
	procExe, err = filepath.Abs(procExe)
	if err != nil {
		return pin, modelruntime.Observation{}, err
	}
	if state.ArtifactSHA256 == "" || procExe == "" {
		return pin, modelruntime.Observation{}, errors.New("managed-service owner record does not identify its runtime supervisor")
	}
	supervisorHash, err := sha256File(procExe)
	if err != nil || supervisorHash != state.ArtifactSHA256 {
		return pin, modelruntime.Observation{}, errors.New("managed-service supervisor executable differs from its owner record")
	}
	supervisorCmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", state.PID))
	if err != nil {
		return pin, modelruntime.Observation{}, err
	}
	if argv := splitNUL(supervisorCmdline); len(argv) < 3 || argv[len(argv)-2] != "runtime" || argv[len(argv)-1] != "serve" {
		return pin, modelruntime.Observation{}, errors.New("managed-service process is not the resource runtime serve supervisor")
	}
	var child serverProcessReceipt
	childBody, err := os.ReadFile(filepath.Join(dataDir, "runtime", "server-process.json"))
	if err != nil {
		return pin, modelruntime.Observation{}, fmt.Errorf("read managed server child receipt: %w", err)
	}
	if err := json.Unmarshal(childBody, &child); err != nil {
		return pin, modelruntime.Observation{}, err
	}
	if child.Schema != "llama-cpp-server.process/v1" || child.ParentPID != state.PID || child.ParentIncarnation != state.Incarnation || child.ExecutablePath != pin.ExecutablePath || child.ExecutableSHA256 != pin.ExecutableSHA256 || child.ModelPath != model.Path || child.ModelSHA256 != model.SHA256 || child.ServedID != model.ServedID {
		return pin, modelruntime.Observation{}, errors.New("managed server child receipt does not bind active build, model, and supervisor incarnation")
	}
	if child.Endpoint != "http://127.0.0.1:"+strings.TrimSpace(getEnv("RESOURCE_PORT_HTTP")) && strings.TrimSpace(getEnv("RESOURCE_PORT_HTTP")) != "" {
		return pin, modelruntime.Observation{}, errors.New("server child receipt endpoint differs from the managed local port")
	}
	childIncarnation, err := process.Incarnation(child.ChildPID)
	if err != nil || childIncarnation != child.ChildIncarnation {
		return pin, modelruntime.Observation{}, errors.New("managed llama-server child process incarnation is stale")
	}
	childExe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", child.ChildPID))
	if err != nil {
		return pin, modelruntime.Observation{}, err
	}
	childExe = strings.TrimSuffix(childExe, " (deleted)")
	childExe, err = filepath.EvalSymlinks(childExe)
	if err != nil {
		return pin, modelruntime.Observation{}, err
	}
	childExe, err = filepath.Abs(childExe)
	if err != nil || childExe != pin.ExecutablePath {
		return pin, modelruntime.Observation{}, errors.New("managed child executable path differs from pinned runtime")
	}
	childCmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", child.ChildPID))
	if err != nil {
		return pin, modelruntime.Observation{}, err
	}
	argv := splitNUL(childCmdline)
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", child.ChildPID))
	if err != nil {
		return pin, modelruntime.Observation{}, err
	}
	if !procStatusHasParent(status, state.PID) {
		return pin, modelruntime.Observation{}, errors.New("managed llama-server child is no longer owned by its service supervisor")
	}
	if !flagValue(argv, "--model", model.Path) || !flagValue(argv, "--alias", model.ServedID) || !flagValue(argv, "--host", "127.0.0.1") || !flagValue(argv, "--n-gpu-layers", "0") || !flagValue(argv, "--ctx-size", "4096") || !flagValue(argv, "--parallel", "1") {
		return pin, modelruntime.Observation{}, errors.New("managed server child command line differs from pinned CPU, model, slot, or context contract")
	}
	port := strings.TrimSpace(getEnv("RESOURCE_PORT_HTTP"))
	if port == "" {
		port = "11435"
	}
	return pin, modelruntime.Observation{
		Process:  modelruntime.ProcessIdentity{PID: child.ChildPID, Incarnation: childIncarnation, ExecutablePath: childExe, ExecutableSHA256: pin.ExecutableSHA256, Running: true},
		Endpoint: "http://127.0.0.1:" + port, Version: buildReceipt.RuntimeVersion, SourceCommit: buildReceipt.SourceCommit, Placement: "cpu",
	}, nil
}

func procStatusHasParent(status []byte, pid int) bool {
	for _, line := range strings.Split(string(status), "\n") {
		if strings.HasPrefix(line, "PPid:") {
			got, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "PPid:")))
			return err == nil && got == pid
		}
	}
	return false
}

func readModel(dataDir string) (modelruntime.ModelRecord, error) {
	var receipt struct {
		Status           string                   `json:"status"`
		ActiveForRuntime bool                     `json:"active_for_runtime"`
		Model            modelruntime.ModelRecord `json:"model"`
	}
	body, err := os.ReadFile(filepath.Join(dataDir, "runtime", "active-model.json"))
	if err != nil {
		return modelruntime.ModelRecord{}, fmt.Errorf("read managed model identity: %w", err)
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		return modelruntime.ModelRecord{}, err
	}
	if receipt.Status != "ready" || !receipt.ActiveForRuntime || receipt.Model.Name != models.ModelID || receipt.Model.SHA256 != models.ModelSHA256 || receipt.Model.SizeBytes != models.ModelBytes {
		return modelruntime.ModelRecord{}, errors.New("active model record differs from the pinned SenseNova artifact")
	}
	if _, _, err := activeImportReceiptIdentity(dataDir); err != nil {
		return modelruntime.ModelRecord{}, err
	}
	return receipt.Model, nil
}

func activeImportReceiptIdentity(dataDir string) (string, string, error) {
	var active struct {
		ImportReceiptRef    string                   `json:"import_receipt_ref"`
		ImportReceiptSHA256 string                   `json:"import_receipt_sha256"`
		Model               modelruntime.ModelRecord `json:"model"`
	}
	activePath := filepath.Join(dataDir, "runtime", "active-model.json")
	body, err := os.ReadFile(activePath)
	if err != nil {
		return "", "", err
	}
	if err := json.Unmarshal(body, &active); err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(active.ImportReceiptRef) || filepath.Clean(active.ImportReceiptRef) != active.ImportReceiptRef || len(active.ImportReceiptSHA256) != 64 {
		return "", "", errors.New("active model lacks an exact import receipt reference and SHA-256")
	}
	root, err := filepath.Abs(filepath.Join(dataDir, "runtime", "imports"))
	if err != nil {
		return "", "", err
	}
	rel, err := filepath.Rel(root, active.ImportReceiptRef)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", errors.New("active import receipt escapes the managed runtime import directory")
	}
	info, err := os.Lstat(active.ImportReceiptRef)
	if err != nil {
		return "", "", err
	}
	if !info.Mode().IsRegular() {
		return "", "", errors.New("active import receipt must be a regular non-symlink file")
	}
	got, err := sha256File(active.ImportReceiptRef)
	if err != nil {
		return "", "", err
	}
	if got != active.ImportReceiptSHA256 {
		return "", "", errors.New("active model import receipt SHA-256 mismatch")
	}
	var imported struct {
		Status           string                   `json:"status"`
		ActiveForRuntime bool                     `json:"active_for_runtime"`
		Model            modelruntime.ModelRecord `json:"model"`
	}
	importedBody, err := os.ReadFile(active.ImportReceiptRef)
	if err != nil {
		return "", "", err
	}
	if err := json.Unmarshal(importedBody, &imported); err != nil {
		return "", "", err
	}
	if imported.Status != "ready" || !imported.ActiveForRuntime || imported.Model.Name != active.Model.Name || imported.Model.SHA256 != active.Model.SHA256 || imported.Model.SizeBytes != active.Model.SizeBytes || imported.Model.Path != active.Model.Path {
		return "", "", errors.New("active model pointer does not match the immutable import receipt")
	}
	return active.ImportReceiptRef, active.ImportReceiptSHA256, nil
}

func reserve(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("capacity reserve-model", flag.ContinueOnError)
	fs.SetOutput(stderr)
	role := fs.String("role", "", "policy role to reserve")
	ttlSeconds := fs.Int("ttl-seconds", int(reservationTTL.Seconds()), "reservation expiry")
	jsonOutput := fs.Bool("json", false, "write JSON receipt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *role != "code.local" || !*jsonOutput || *ttlSeconds <= 0 || *ttlSeconds > int((24*time.Hour).Seconds()) {
		return errors.New("--role code.local, --json, and --ttl-seconds in [1, 86400] are required")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	if dataDir == "" {
		return errors.New("RESOURCE_DATA_DIR is required")
	}
	model, err := readModel(dataDir)
	if err != nil {
		return err
	}
	reservation, err := newReservation(*role, model.Name, requestedRAM, time.Now().UTC().Add(time.Duration(*ttlSeconds)*time.Second))
	if err != nil {
		return err
	}
	path := filepath.Join(dataDir, reservationStore)
	unlock, err := platform.AcquireFileLockContext(context.Background(), path+".lock")
	if err != nil {
		return fmt.Errorf("lock model reservation: %w", err)
	}
	defer unlock()
	if existing, err := readReservationFile(path); err == nil && existing.ExpiresAt.After(time.Now()) {
		return errors.New("an unexpired model capacity reservation already exists")
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read existing model reservation: %w", err)
	}
	if err := writeJSON(path, reservation); err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(reservation)
}

func confirm(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("capacity confirm-model-reservation", flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.String("id", "", "reservation ID")
	jsonOutput := fs.Bool("json", false, "write JSON receipt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" || !*jsonOutput {
		return errors.New("--id and --json are required")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	path := filepath.Join(dataDir, reservationStore)
	unlock, err := platform.AcquireFileLockContext(context.Background(), path+".lock")
	if err != nil {
		return fmt.Errorf("lock model reservation confirmation: %w", err)
	}
	defer unlock()
	reservation, err := readReservationFile(path)
	if err != nil {
		return err
	}
	if reservation.ID != *id || !reservation.ExpiresAt.After(time.Now()) {
		return errors.New("model reservation is missing, mismatched, or expired")
	}
	claim, err := activeRAMClaim(context.Background())
	if err != nil {
		return err
	}
	lease, err := confirmedLease(reservation, claim, time.Now())
	if err != nil {
		return err
	}
	leasePath, err := operationalReceiptPath(dataDir, leaseReceiptsDir, lease.ReservationID)
	if err != nil {
		return err
	}
	if err := writeImmutableJSON(leasePath, lease); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("persist immutable capacity lease receipt: %w", err)
	} else if errors.Is(err, os.ErrExist) {
		_, body, _, readErr := readExactReceipt(leasePath)
		var existing modelruntime.Lease
		if readErr != nil || json.Unmarshal(body, &existing) != nil || existing.ReservationID != lease.ReservationID || existing.ClaimID != lease.ClaimID || existing.RequestedBytes != lease.RequestedBytes || existing.AdmittedBytes != lease.AdmittedBytes || !existing.ExpiresAt.Equal(lease.ExpiresAt) {
			return errors.New("reservation already has an immutable receipt for a different capacity lease")
		}
	}
	if err := writeJSON(filepath.Join(dataDir, leaseStore), lease); err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(lease)
}

func confirmedLease(reservation Reservation, active claim, now time.Time) (modelruntime.Lease, error) {
	if reservation.ID == "" || reservation.Role != "code.local" || reservation.Model != models.ModelID || !reservation.ExpiresAt.After(now) {
		return modelruntime.Lease{}, errors.New("model reservation is incomplete or expired")
	}
	if active.OwnerKind != "resource" || active.OwnerID != resourceName || active.ResourceKind != "ram" || active.Status != "granted" || active.ClaimID == "" || active.AmountBytes < reservation.Requested {
		return modelruntime.Lease{}, errors.New("shared capacity claim does not admit this exact llama.cpp model reservation")
	}
	lease := modelruntime.Lease{ReservationID: reservation.ID, ClaimID: active.ClaimID, RequestedBytes: reservation.Requested, AdmittedBytes: active.AmountBytes, ExpiresAt: reservation.ExpiresAt}
	if err := lease.Validate(now); err != nil {
		return modelruntime.Lease{}, err
	}
	return lease, nil
}

func release(args []string, getEnv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("capacity release-model-reservation", flag.ContinueOnError)
	fs.SetOutput(stderr)
	id := fs.String("id", "", "reservation ID")
	jsonOutput := fs.Bool("json", false, "write JSON receipt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" || !*jsonOutput {
		return errors.New("--id and --json are required")
	}
	dataDir := strings.TrimSpace(getEnv("RESOURCE_DATA_DIR"))
	path := filepath.Join(dataDir, reservationStore)
	unlock, err := platform.AcquireFileLockContext(context.Background(), path+".lock")
	if err != nil {
		return fmt.Errorf("lock model reservation release: %w", err)
	}
	defer unlock()
	reservation, err := readReservationFile(path)
	if err != nil {
		return err
	}
	if reservation.ID != *id {
		return errors.New("reservation ID does not match current owner reservation")
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return json.NewEncoder(stdout).Encode(map[string]any{"released": true, "reservation_id": *id})
}

func readReservation(dataDir string) (Reservation, error) {
	return readReservationFile(filepath.Join(dataDir, reservationStore))
}
func readLease(dataDir string) (modelruntime.Lease, error) {
	var lease modelruntime.Lease
	body, err := os.ReadFile(filepath.Join(dataDir, leaseStore))
	if err != nil {
		return lease, fmt.Errorf("read confirmed capacity lease: %w", err)
	}
	if err := json.Unmarshal(body, &lease); err != nil {
		return lease, err
	}
	return lease, nil
}
func readReservationFile(path string) (Reservation, error) {
	var r Reservation
	body, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return r, err
	}
	if r.ID == "" || r.Model != models.ModelID || r.Requested != requestedRAM || r.ExpiresAt.IsZero() {
		return r, errors.New("reservation record is incomplete")
	}
	return r, nil
}
func newReservation(role, model string, bytes int64, expires time.Time) (Reservation, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return Reservation{}, err
	}
	return Reservation{ID: hex.EncodeToString(raw[:]), Role: role, Model: model, Requested: bytes, ExpiresAt: expires.UTC()}, nil
}

func activeRAMClaim(ctx context.Context) (claim, error) {
	cmd := exec.CommandContext(ctx, "vrooli", "capacity", "list", "--owner", resourceName, "--active", "--json")
	body, err := cmd.Output()
	if err != nil {
		return claim{}, fmt.Errorf("read shared capacity claim: %w", err)
	}
	var list claimList
	if err := json.Unmarshal(body, &list); err != nil {
		return claim{}, fmt.Errorf("decode shared capacity claims: %w", err)
	}
	var found *claim
	for i := range list.Claims {
		item := list.Claims[i]
		if item.OwnerKind != "resource" || item.OwnerID != resourceName || item.ResourceKind != "ram" || item.Status != "granted" {
			continue
		}
		if found != nil {
			return claim{}, errors.New("multiple active llama.cpp RAM claims make model admission ambiguous")
		}
		found = &item
	}
	if found == nil {
		return claim{}, errors.New("shared capacity owner has not admitted a llama.cpp RAM claim")
	}
	return *found, nil
}

func writeJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".llama-state-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(body, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
func splitNUL(body []byte) []string {
	var out []string
	for _, value := range strings.Split(string(body), "\x00") {
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}
func flagValue(args []string, name, want string) bool {
	for i := range args {
		if args[i] == name && i+1 < len(args) && args[i+1] == want {
			return true
		}
		if args[i] == name+"="+want {
			return true
		}
	}
	return false
}
