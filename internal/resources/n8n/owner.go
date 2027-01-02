// Package n8n owns the task-scoped n8n container and its private, egress-denied
// network. Callers identify a sandbox and a companion runtime; they never
// select Docker objects, images, commands, paths, or networks.
package n8n

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/internal/capacity"
)

const (
	ImageRef                       = "n8nio/n8n@sha256:416c29f75a0f9ac65b4339761a372af48f4a7e948de9df0d837b080d2b9d47a8"
	ImageVersion                   = "2.48.0"
	SyntheticPostgresImage         = "postgres:16.4-alpine@sha256:5660c2cbfea50c7a9127d17dc4e48543eedd3d7a41a595a2dfa572471e37e64c"
	SyntheticPostgresVersion       = "16.4"
	SyntheticPostgresName          = "pg"
	SyntheticPostgresDB            = "workflow"
	ImagePeakBytes           int64 = 3 * 1024 * 1024 * 1024
	imageOwnerID                   = "resource:n8n:image:2.48.0"
	readinessTimeout               = 90 * time.Second
	n8nReadinessPath               = "/healthz/readiness"
	containerStopWait              = 10
	// MaxSyntheticWorkflowBytes is also enforced by the control-plane stdin boundary.
	MaxSyntheticWorkflowBytes      = 10 << 20
	maxSyntheticWorkflowJSON       = MaxSyntheticWorkflowBytes
	maxWorkflowExecutionOut        = 16 << 20
	maxCredentialImportOutput      = 256 << 10
	maxSyntheticOwnerIdentityBytes = 512
	syntheticOwnerIdentityPath     = "/tmp/.vrooli-owner-identity.json"
	syntheticWorkflowRunTTL        = 5 * time.Minute
	maxSyntheticCredentialJSON     = 1 << 20
	stageWorkflowFileProgram       = `const fs=require("fs");const p=process.argv[1];const flags=fs.constants.O_WRONLY|fs.constants.O_CREAT|fs.constants.O_TRUNC|fs.constants.O_NOFOLLOW;const fd=fs.openSync(p,flags,0o600);process.stdin.on("data",b=>{for(let o=0;o<b.length;)o+=fs.writeSync(fd,b,o,b.length-o)});process.stdin.on("error",()=>{try{fs.closeSync(fd)}catch{};process.exitCode=1});process.stdin.on("end",()=>fs.closeSync(fd));`
	n8nHealthProbeProgram          = `const http=require("node:http");const request=http.get("http://127.0.0.1:5678` + n8nReadinessPath + `",response=>{response.resume();if(response.statusCode!==200){console.error("n8n readiness probe returned "+response.statusCode);process.exitCode=1}});request.setTimeout(3000,()=>request.destroy(new Error("n8n readiness probe timed out")));request.on("error",error=>{console.error(error.message);process.exitCode=1})`
)

const (
	labelResource          = "com.vrooli.resource"
	labelSandboxID         = "com.vrooli.sandbox-id"
	labelRuntimeID         = "com.vrooli.runtime-id"
	labelObjectKind        = "com.vrooli.object-kind"
	labelSandboxOwner      = "com.vrooli.workspace-sandbox.sandbox-id"
	labelSandboxRunID      = "com.vrooli.workspace-sandbox.runtime-id"
	labelSandboxDecl       = "com.vrooli.workspace-sandbox.companion-declared"
	labelTaskCAFingerprint = "com.vrooli.task-trust-ca-sha256"
	labelCompanionResource = "com.vrooli.resource-companion"
	privateNetworkName     = "bridge"
)

var companionRuntimePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

var (
	ErrDockerUnavailable = errors.New("n8n runtime: Docker daemon unavailable")
	ErrImageMissing      = errors.New("n8n runtime: pinned image is not installed")
	ErrForeignObject     = errors.New("n8n runtime: refusing to modify an object without matching ownership labels")
	ErrCompanionDenied   = errors.New("n8n runtime: companion is not declared for this sandbox")
)

// CommandRunner is the only Docker seam. Production supplies the Docker CLI;
// focused owner tests use a fake and never contact a daemon.
type CommandRunner interface {
	Run(context.Context, ...string) ([]byte, error)
}

type quietCommandRunner interface {
	RunQuiet(context.Context, ...string) ([]byte, error)
	RunInputQuiet(context.Context, []byte, ...string) ([]byte, error)
	RunStdoutLimitQuiet(context.Context, int, ...string) ([]byte, bool, error)
}

type quietDiagnosticCommandRunner interface {
	RunStdoutStderrLimitQuiet(context.Context, int, int, ...string) ([]byte, []byte, bool, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return output, fmt.Errorf("docker %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

func (execRunner) RunQuiet(ctx context.Context, args ...string) ([]byte, error) {
	return runDocker(ctx, nil, args...)
}

func (execRunner) RunInputQuiet(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	return runDocker(ctx, bytes.NewReader(input), args...)
}

func (execRunner) RunStdoutLimitQuiet(ctx context.Context, limit int, args ...string) ([]byte, bool, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	stdout := &limitedCapture{limit: limit}
	cmd.Stdout = stdout
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return nil, stdout.exceeded, fmt.Errorf("docker %s failed: %w", strings.Join(args, " "), err)
	}
	return stdout.buffer.Bytes(), stdout.exceeded, nil
}

func (execRunner) RunStdoutStderrLimitQuiet(ctx context.Context, stdoutLimit, stderrLimit int, args ...string) ([]byte, []byte, bool, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	stdout, stderr := &limitedCapture{limit: stdoutLimit}, &limitedCapture{limit: stderrLimit}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		// stderr stays inside the owner boundary. The caller receives only a
		// bounded classification, never workflow output or engine diagnostics.
		return stdout.buffer.Bytes(), stderr.buffer.Bytes(), stdout.exceeded || stderr.exceeded, fmt.Errorf("docker %s failed: %w", strings.Join(args, " "), err)
	}
	return stdout.buffer.Bytes(), nil, stdout.exceeded || stderr.exceeded, nil
}

type limitedCapture struct {
	limit    int
	buffer   bytes.Buffer
	exceeded bool
}

func (w *limitedCapture) Write(data []byte) (int, error) {
	remaining := w.limit - w.buffer.Len()
	if remaining > len(data) {
		remaining = len(data)
	}
	if remaining > 0 {
		_, _ = w.buffer.Write(data[:remaining])
	}
	if remaining < len(data) {
		w.exceeded = true
	}
	// Keep draining stdout while retaining no more than the configured limit.
	return len(data), nil
}

func runDocker(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	if input != nil {
		cmd.Stdin = input
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("docker %s failed: %w", strings.Join(args, " "), err)
	}
	return output, nil
}

// DiskLease keeps the host admission owner's reservation alive throughout a
// complete OCI acquisition and makes the release part of the terminal path.
type DiskLease interface {
	Heartbeat(context.Context) error
	Release(context.Context) error
}

type DiskReservationDetails struct {
	ID                 string
	Path               string
	PeakBytes          int64
	FreeBytes          int64
	OtherReservedBytes int64
	OtherReservations  []DiskReservationSummary
}

type DiskReservationSummary struct {
	OwnerID    string `json:"ownerId"`
	Path       string `json:"path"`
	PeakBytes  int64  `json:"peakBytes"`
	FloorBytes int64  `json:"floorBytes"`
	Status     string `json:"status"`
}

type leaseDetails interface {
	Details(context.Context) (DiskReservationDetails, error)
}

// DiskAdmission reserves one disk job on Docker's data root, held to the host
// disk floor.
type DiskAdmission interface {
	Reserve(ctx context.Context, ownerID, dockerRoot string, peak int64) (DiskLease, error)
}

type capacityAdmission struct{ home string }

func (a capacityAdmission) Reserve(ctx context.Context, ownerID, dockerRoot string, peak int64) (DiskLease, error) {
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{HomeDir: a.home})
	if err != nil {
		return nil, fmt.Errorf("open host capacity admission owner: %w", err)
	}
	job := fmt.Sprintf("image-%d", time.Now().UTC().UnixNano())
	receipt, capability, err := store.ReserveDiskJob(ctx, capacity.DiskJobRequest{OwnerID: ownerID, JobID: job, Paths: []capacity.DiskJobPath{{Path: dockerRoot, Role: "pinned n8n image", PeakBytes: peak, DockerRootDir: true}}})
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	return &capacityLease{store: store, receipt: receipt, capability: capability}, nil
}

type capacityLease struct {
	store      *capacity.SQLiteStore
	receipt    capacity.DiskJobReceipt
	capability string
}

func (l *capacityLease) Heartbeat(ctx context.Context) error {
	return l.store.HeartbeatDiskJob(ctx, l.receipt.ID, l.capability, l.receipt.ProcessID, l.receipt.ProcessStart)
}

// Details reports the admission-time free space on the leased filesystem and
// every other active disk job path on it.
func (l *capacityLease) Details(ctx context.Context) (DiskReservationDetails, error) {
	details := DiskReservationDetails{ID: l.receipt.ID}
	if len(l.receipt.Paths) == 0 || len(l.receipt.Filesystems) == 0 {
		return details, errors.New("disk job receipt names no path")
	}
	fs := l.receipt.Filesystems[0]
	details.Path, details.PeakBytes, details.FreeBytes, details.OtherReservedBytes = l.receipt.Paths[0].Path, fs.PeakBytes, fs.AvailableBytes, fs.OtherReservedBytes
	jobs, err := l.store.ListDiskJobs(ctx, true)
	if err != nil {
		return details, err
	}
	for _, job := range jobs {
		if job.ID == l.receipt.ID || len(job.Filesystems) == 0 {
			continue
		}
		for _, p := range job.Paths {
			if p.FilesystemID == fs.FilesystemID {
				details.OtherReservations = append(details.OtherReservations, DiskReservationSummary{OwnerID: job.OwnerID, Path: p.Path, PeakBytes: p.PeakBytes, FloorBytes: job.Filesystems[0].FloorBytes, Status: job.Status})
			}
		}
	}
	return details, nil
}

func (l *capacityLease) Release(ctx context.Context) error {
	_, err := l.store.CompleteDiskJob(ctx, l.receipt.ID, l.capability, l.receipt.ProcessID, l.receipt.ProcessStart)
	return errors.Join(err, l.store.Close())
}

// Owner owns only containers and networks whose labels match the F7 resource
// contract. The caller should use NewOwner so the pinned manifest image and
// capacity admission owner are authoritative.
type Owner struct {
	Image      string
	Home       string
	Runner     CommandRunner
	Admission  DiskAdmission
	HTTPClient *http.Client
	PollEvery  time.Duration
	ImagePeak  int64
	// WebhookPublishWait bounds testable publication-service reconciliation.
	WebhookPublishWait time.Duration
}

func NewOwner(home string) *Owner {
	return &Owner{
		Image:      ImageRef,
		Home:       home,
		Runner:     execRunner{},
		Admission:  capacityAdmission{home: home},
		HTTPClient: &http.Client{Timeout: 2 * time.Second},
		PollEvery:  2 * time.Second,
		ImagePeak:  ImagePeakBytes,
	}
}

type ImageReceipt struct {
	Image              string                   `json:"image"`
	Version            string                   `json:"version"`
	Acquired           bool                     `json:"acquired"`
	AlreadyPresent     bool                     `json:"alreadyPresent"`
	DiskPath           string                   `json:"diskPath,omitempty"`
	PeakBytesReserved  int64                    `json:"peakBytesReserved,omitempty"`
	FreeBytesAtStart   int64                    `json:"freeBytesAtStart,omitempty"`
	DiskReservationID  string                   `json:"diskReservationId,omitempty"`
	ImageSizeBytes     int64                    `json:"imageSizeBytes,omitempty"`
	ReusePolicy        string                   `json:"reusePolicy,omitempty"`
	EvictionRule       string                   `json:"evictionRule,omitempty"`
	OtherReservedBytes int64                    `json:"otherReservedBytes,omitempty"`
	ActiveReservations []DiskReservationSummary `json:"activeReservations,omitempty"`
}

type Runtime struct {
	SandboxID   string `json:"sandboxId"`
	RuntimeID   string `json:"runtimeId"`
	Endpoint    string `json:"endpoint"`
	AccessMode  string `json:"accessMode"`
	Alias       string `json:"networkAlias"`
	Status      string `json:"status"`
	HealthError string `json:"healthError,omitempty"`
}

type CompanionLink struct {
	SandboxID          string `json:"sandboxId"`
	RuntimeID          string `json:"runtimeId"`
	CompanionRuntimeID string `json:"companionRuntimeId"`
	NetworkAlias       string `json:"networkAlias"`
	Status             string `json:"status"`
}

type StopResult struct {
	SandboxID string   `json:"sandboxId"`
	RuntimeID string   `json:"runtimeId"`
	Status    string   `json:"status"`
	Retained  []string `json:"retained,omitempty"`
}

// SyntheticWorkflowImport is one workflow and its owner idempotency key.
// Credential references are accepted only for credential types with an
// explicit synthetic profile below; exported credential data is never accepted.
type SyntheticWorkflowImport struct {
	OperationID                uuid.UUID
	JSON                       []byte
	PostgresCompanionRuntimeID string
}

type WorkflowImportReceipt struct {
	SandboxID               string `json:"sandboxId"`
	RuntimeID               string `json:"runtimeId"`
	OperationID             string `json:"operationId"`
	WorkflowID              string `json:"workflowId"`
	Status                  string `json:"status"`
	FailureClass            string `json:"failureClass,omitempty"`
	FailureDiagnosticSHA256 string `json:"failureDiagnosticSha256,omitempty"`
	FailureDiagnosticBytes  int    `json:"failureDiagnosticBytes,omitempty"`
	CredentialCount         int    `json:"credentialCount,omitempty"`
	InputRetained           bool   `json:"inputRetained,omitempty"`
}

type WorkflowExecutionReceipt struct {
	SandboxID               string                    `json:"sandboxId"`
	RuntimeID               string                    `json:"runtimeId"`
	OperationID             string                    `json:"operationId"`
	WorkflowID              string                    `json:"workflowId"`
	Status                  string                    `json:"status"`
	FailureClass            string                    `json:"failureClass,omitempty"`
	FailureDiagnosticSHA256 string                    `json:"failureDiagnosticSha256,omitempty"`
	FailureDiagnosticBytes  int                       `json:"failureDiagnosticBytes,omitempty"`
	FailureResultShape      string                    `json:"failureResultShape,omitempty"`
	Evidence                WorkflowExecutionEvidence `json:"evidence"`
}

// WorkflowExecutionEvidence contains only content-free execution measurements.
// n8n output values and node names never cross the owner boundary.
type WorkflowExecutionEvidence struct {
	OutputSHA256             string `json:"outputSha256"`
	OutputBytes              int    `json:"outputBytes"`
	NodeCount                int    `json:"nodeCount"`
	ExecutionCount           int    `json:"executionCount"`
	FailedNodeExecutionCount int    `json:"failedNodeExecutionCount"`
	ItemCount                int    `json:"itemCount"`
	NodeOutputItemCounts     []int  `json:"nodeOutputItemCounts,omitempty"`
}

func (o *Owner) runner() CommandRunner {
	if o.Runner != nil {
		return o.Runner
	}
	return execRunner{}
}

func (o *Owner) client() *http.Client {
	if o.HTTPClient != nil {
		return o.HTTPClient
	}
	return &http.Client{Timeout: 2 * time.Second}
}

// AcquireImage is the sole pull path. It reserves a peak on the daemon's
// actual DockerRootDir filesystem, held to the host disk floor, heartbeats
// for the full pull, and never broadens to a floating tag.
func (o *Owner) AcquireImage(ctx context.Context) (ImageReceipt, error) {
	receipt := ImageReceipt{Image: o.image(), Version: ImageVersion}
	root, err := o.dockerRoot(ctx)
	if err != nil {
		return receipt, err
	}
	if ok, err := o.imagePresent(ctx); err != nil {
		return receipt, err
	} else if ok {
		receipt.AlreadyPresent = true
		receipt.ReusePolicy, receipt.EvictionRule = retainedImagePolicy()
		metadata, inspectErr := o.runner().Run(ctx, "image", "inspect", "--format", "{{.Size}}", o.image())
		if inspectErr != nil {
			return receipt, fmt.Errorf("inspect retained pinned n8n image size: %w", inspectErr)
		}
		receipt.ImageSizeBytes, err = strconv.ParseInt(strings.TrimSpace(string(metadata)), 10, 64)
		if err != nil || receipt.ImageSizeBytes <= 0 {
			return receipt, fmt.Errorf("Docker returned an invalid retained n8n image size %q", strings.TrimSpace(string(metadata)))
		}
		return receipt, nil
	}
	if o.Admission == nil {
		return receipt, fmt.Errorf("disk admission owner is unavailable; refusing image acquisition")
	}
	peak := o.ImagePeak
	if peak <= 0 {
		peak = ImagePeakBytes
	}
	lease, err := o.Admission.Reserve(ctx, imageOwnerID, root, peak)
	if err != nil {
		return receipt, fmt.Errorf("admit n8n image acquisition on %s: %w", root, err)
	}
	leaseReleased := false
	defer func() {
		if !leaseReleased {
			_ = lease.Release(context.Background())
		}
	}()
	receipt.DiskPath, receipt.PeakBytesReserved = root, peak
	provider, ok := lease.(leaseDetails)
	if !ok {
		return receipt, fmt.Errorf("disk admission owner cannot list the active reservations; refusing image acquisition")
	}
	admission, err := provider.Details(ctx)
	if err != nil {
		return receipt, fmt.Errorf("reconcile active disk reservations on %s: %w", root, err)
	}
	receipt.DiskReservationID = admission.ID
	receipt.FreeBytesAtStart = admission.FreeBytes
	receipt.OtherReservedBytes = admission.OtherReservedBytes
	receipt.ActiveReservations = admission.OtherReservations
	if metadata, err := o.runner().Run(ctx, "image", "inspect", "--format", "{{.Size}}", o.image()); err == nil {
		receipt.AlreadyPresent = true
		receipt.ImageSizeBytes, err = strconv.ParseInt(strings.TrimSpace(string(metadata)), 10, 64)
		if err != nil || receipt.ImageSizeBytes <= 0 {
			return receipt, fmt.Errorf("Docker returned an invalid retained n8n image size %q", strings.TrimSpace(string(metadata)))
		}
		receipt.ReusePolicy, receipt.EvictionRule = retainedImagePolicy()
		if releaseErr := lease.Release(ctx); releaseErr != nil {
			return receipt, fmt.Errorf("release n8n image admission after concurrent image acquisition: %w", releaseErr)
		}
		leaseReleased = true
		return receipt, nil
	}
	if err := o.pullWithLease(ctx, lease); err != nil {
		return receipt, err
	}
	metadata, err := o.runner().Run(ctx, "image", "inspect", "--format", "{{.Size}}", o.image())
	if err != nil {
		return receipt, fmt.Errorf("pinned n8n image pull completed but verification failed: %w", err)
	}
	receipt.ImageSizeBytes, err = strconv.ParseInt(strings.TrimSpace(string(metadata)), 10, 64)
	if err != nil || receipt.ImageSizeBytes <= 0 {
		return receipt, fmt.Errorf("Docker returned an invalid acquired n8n image size %q", strings.TrimSpace(string(metadata)))
	}
	receipt.ReusePolicy, receipt.EvictionRule = retainedImagePolicy()
	receipt.Acquired = true
	if releaseErr := lease.Release(ctx); releaseErr != nil {
		return receipt, fmt.Errorf("release n8n image disk admission: %w", releaseErr)
	}
	leaseReleased = true
	return receipt, nil
}
