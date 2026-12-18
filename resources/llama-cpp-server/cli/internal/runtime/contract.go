// Package runtime contains the source-level contract for the managed llama.cpp
// coding runtime. It verifies admission and readiness evidence; it does not
// start processes, acquire artifacts, or perform model inference.
package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	modelNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:_-]*(/[A-Za-z0-9][A-Za-z0-9._:_-]*)*$`)
	digestPattern    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	commitPattern    = regexp.MustCompile(`^[a-fA-F0-9]{7,40}$`)
)

// RightsMetadata preserves source evidence for later usage-context decisions.
// License review status deliberately does not participate in readiness.
type RightsMetadata struct {
	License     string `json:"license,omitempty"`
	EvidenceURL string `json:"evidence_url,omitempty"`
	EvidenceRev string `json:"evidence_revision,omitempty"`
	ObservedAt  string `json:"observed_at,omitempty"`
	Notes       string `json:"notes,omitempty"`
}

// ModelRecord identifies one exact on-disk model artifact and its served ID.
type ModelRecord struct {
	Name      string         `json:"name"`
	ServedID  string         `json:"served_id"`
	Path      string         `json:"path"`
	SHA256    string         `json:"sha256"`
	SizeBytes int64          `json:"size_bytes"`
	Rights    RightsMetadata `json:"rights"`
}

// RuntimePin identifies the executable recipe output. SourceCommit and
// Version pin the source lineage while ExecutableSHA256 pins the actual binary.
type RuntimePin struct {
	SourceCommit     string `json:"source_commit"`
	Version          string `json:"version"`
	ExecutablePath   string `json:"executable_path"`
	ExecutableSHA256 string `json:"executable_sha256"`
}

// Lease is the capacity owner's fresh admission for this model load.
type Lease struct {
	ReservationID  string    `json:"reservation_id"`
	ClaimID        string    `json:"claim_id"`
	RequestedBytes int64     `json:"requested_bytes"`
	AdmittedBytes  int64     `json:"admitted_bytes"`
	ExpiresAt      time.Time `json:"expires_at"`
}

// ProcessIdentity binds readiness to the process incarnation that the
// managed-service owner started, rather than to a port or process name.
type ProcessIdentity struct {
	PID              int    `json:"pid"`
	Incarnation      string `json:"incarnation"`
	ExecutablePath   string `json:"executable_path"`
	ExecutableSHA256 string `json:"executable_sha256"`
	Running          bool   `json:"running"`
}

// Observation is the runtime owner's current process and placement evidence.
type Observation struct {
	Process      ProcessIdentity `json:"process"`
	Endpoint     string          `json:"endpoint"`
	Version      string          `json:"version"`
	SourceCommit string          `json:"source_commit"`
	Placement    string          `json:"placement"`
}

// ReadinessReceipt records the evidence bound by VerifyReadiness.
type ReadinessReceipt struct {
	ModelName        string    `json:"model_name"`
	ServedID         string    `json:"served_id"`
	ModelSHA256      string    `json:"model_sha256"`
	RuntimeVersion   string    `json:"runtime_version"`
	RuntimeCommit    string    `json:"runtime_commit"`
	ExecutableSHA256 string    `json:"executable_sha256"`
	ProcessID        int       `json:"process_id"`
	Incarnation      string    `json:"incarnation"`
	Endpoint         string    `json:"endpoint"`
	Placement        string    `json:"placement"`
	ReservationID    string    `json:"reservation_id"`
	CapacityClaimID  string    `json:"capacity_claim_id"`
	VerifiedAt       time.Time `json:"verified_at"`
}

// Validate checks the immutable model metadata without imposing a license
// eligibility or ranking policy.
func (m ModelRecord) Validate() error {
	if err := ValidateModelID(m.Name); err != nil {
		return err
	}
	if err := ValidateModelID(m.ServedID); err != nil {
		return fmt.Errorf("served model ID: %w", err)
	}
	if !filepath.IsAbs(m.Path) || filepath.Clean(m.Path) != m.Path {
		return errors.New("model path must be a clean absolute path")
	}
	if !digestPattern.MatchString(m.SHA256) {
		return errors.New("model SHA-256 must be lowercase hexadecimal")
	}
	if m.SizeBytes <= 0 {
		return errors.New("model size must be positive")
	}
	return nil
}

// ValidateModelID permits LM23's hierarchical model IDs while rejecting path
// traversal, absolute paths, empty components, and platform separators.
func ValidateModelID(modelID string) error {
	if strings.TrimSpace(modelID) != modelID || len(modelID) > 128 || !modelNamePattern.MatchString(modelID) {
		return errors.New("model ID must be a bounded slash-separated sequence of safe path components")
	}
	return nil
}

// Validate checks the source/build and executable pin.
func (p RuntimePin) Validate() error {
	if !commitPattern.MatchString(p.SourceCommit) {
		return errors.New("runtime source commit must be a full or abbreviated hexadecimal commit")
	}
	if strings.TrimSpace(p.Version) == "" {
		return errors.New("runtime version is required")
	}
	if !filepath.IsAbs(p.ExecutablePath) || filepath.Clean(p.ExecutablePath) != p.ExecutablePath {
		return errors.New("runtime executable path must be a clean absolute path")
	}
	if !digestPattern.MatchString(p.ExecutableSHA256) {
		return errors.New("runtime executable SHA-256 must be lowercase hexadecimal")
	}
	return nil
}

// Validate checks that the capacity owner admitted enough bytes under a fresh
// reservation and claim.
func (l Lease) Validate(now time.Time) error {
	if strings.TrimSpace(l.ReservationID) == "" || strings.TrimSpace(l.ClaimID) == "" || strings.TrimSpace(l.ReservationID) != l.ReservationID || strings.TrimSpace(l.ClaimID) != l.ClaimID {
		return errors.New("capacity reservation and claim IDs are required")
	}
	if l.RequestedBytes <= 0 || l.AdmittedBytes < l.RequestedBytes {
		return errors.New("admitted capacity must cover the positive requested bytes")
	}
	if l.ExpiresAt.IsZero() || !l.ExpiresAt.After(now) {
		return errors.New("capacity lease is absent or expired")
	}
	return nil
}

// VerifyArtifact rejects symlinks, non-regular files, size drift and digest
// drift before the runtime is treated as serving the pinned artifact.
func VerifyArtifact(model ModelRecord) error {
	if err := model.Validate(); err != nil {
		return err
	}
	info, err := os.Lstat(model.Path)
	if err != nil {
		return fmt.Errorf("inspect model artifact: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("model artifact must be a regular non-symlink file")
	}
	if info.Size() != model.SizeBytes {
		return fmt.Errorf("model artifact size mismatch: got %d, want %d", info.Size(), model.SizeBytes)
	}
	f, err := os.Open(model.Path)
	if err != nil {
		return fmt.Errorf("open model artifact: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("hash model artifact: %w", err)
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if actual != model.SHA256 {
		return fmt.Errorf("model artifact SHA-256 mismatch: got %s, want %s", actual, model.SHA256)
	}
	return nil
}

func verifyExecutable(pin RuntimePin) error {
	if err := pin.Validate(); err != nil {
		return err
	}
	info, err := os.Lstat(pin.ExecutablePath)
	if err != nil {
		return fmt.Errorf("inspect pinned runtime executable: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("pinned runtime executable must be a regular non-symlink file")
	}
	f, err := os.Open(pin.ExecutablePath)
	if err != nil {
		return fmt.Errorf("open pinned runtime executable: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("hash pinned runtime executable: %w", err)
	}
	if actual := hex.EncodeToString(h.Sum(nil)); actual != pin.ExecutableSHA256 {
		return fmt.Errorf("runtime executable SHA-256 mismatch: got %s, want %s", actual, pin.ExecutableSHA256)
	}
	return nil
}

// Validate checks that the observed incarnation, executable, endpoint and
// placement agree with the pinned runtime.
func (o Observation) Validate(pin RuntimePin) error {
	if err := pin.Validate(); err != nil {
		return err
	}
	if !o.Process.Running || o.Process.PID <= 0 || strings.TrimSpace(o.Process.Incarnation) == "" {
		return errors.New("managed runtime process identity is missing or not running")
	}
	if filepath.Clean(o.Process.ExecutablePath) != pin.ExecutablePath || o.Process.ExecutableSHA256 != pin.ExecutableSHA256 {
		return errors.New("managed process executable does not match the pinned runtime")
	}
	if o.Version != pin.Version || !strings.EqualFold(o.SourceCommit, pin.SourceCommit) {
		return errors.New("observed runtime version or source commit does not match the pin")
	}
	if strings.TrimSpace(o.Placement) == "" {
		return errors.New("observed runtime placement is required")
	}
	if _, err := loopbackEndpoint(o.Endpoint); err != nil {
		return err
	}
	return nil
}

// VerifyReadiness proves current process/build/artifact/lease identity and
// queries the loopback /health and /v1/models endpoints. A healthy server that
// reports a different model is rejected.
func VerifyReadiness(ctx context.Context, client *http.Client, model ModelRecord, pin RuntimePin, lease Lease, observed Observation, now time.Time) (ReadinessReceipt, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ReadinessReceipt{}, err
	}
	if err := lease.Validate(now); err != nil {
		return ReadinessReceipt{}, err
	}
	ready, err := VerifyServing(ctx, client, model, pin, observed, now)
	if err != nil {
		return ReadinessReceipt{}, err
	}
	if err := lease.Validate(time.Now().UTC()); err != nil {
		return ReadinessReceipt{}, fmt.Errorf("capacity lease expired during readiness: %w", err)
	}
	ready.ReservationID = lease.ReservationID
	ready.CapacityClaimID = lease.ClaimID
	return ready, nil
}

// VerifyServing rechecks the resident resource's process, artifact, endpoint,
// and claim-backed readiness after the short preparation reservation has been
// handed to the long-lived managed-service claim.
func VerifyServing(ctx context.Context, client *http.Client, model ModelRecord, pin RuntimePin, observed Observation, now time.Time) (ReadinessReceipt, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return ReadinessReceipt{}, err
	}
	if err := observed.Validate(pin); err != nil {
		return ReadinessReceipt{}, err
	}
	if err := verifyExecutable(pin); err != nil {
		return ReadinessReceipt{}, err
	}
	if err := VerifyArtifact(model); err != nil {
		return ReadinessReceipt{}, err
	}
	endpoint, _ := loopbackEndpoint(observed.Endpoint)
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	healthURL := strings.TrimRight(endpoint.String(), "/") + "/health"
	if err := getOK(ctx, client, healthURL); err != nil {
		return ReadinessReceipt{}, fmt.Errorf("llama.cpp health check: %w", err)
	}
	modelsURL := strings.TrimRight(endpoint.String(), "/") + "/v1/models"
	ids, err := getModelIDs(ctx, client, modelsURL)
	if err != nil {
		return ReadinessReceipt{}, fmt.Errorf("llama.cpp model identity check: %w", err)
	}
	if len(ids) != 1 || ids[0] != model.ServedID {
		return ReadinessReceipt{}, fmt.Errorf("served model identity mismatch: got %q, want exactly [%q]", ids, model.ServedID)
	}
	verifiedAt := now.UTC()
	if verifiedAt.IsZero() {
		verifiedAt = time.Now().UTC()
	}
	if err := VerifyArtifact(model); err != nil {
		return ReadinessReceipt{}, fmt.Errorf("model artifact changed during readiness: %w", err)
	}
	return ReadinessReceipt{
		ModelName: model.Name, ServedID: model.ServedID, ModelSHA256: model.SHA256,
		RuntimeVersion: pin.Version, RuntimeCommit: pin.SourceCommit,
		ExecutableSHA256: pin.ExecutableSHA256, ProcessID: observed.Process.PID,
		Incarnation: observed.Process.Incarnation, Endpoint: endpoint.String(),
		Placement: observed.Placement, VerifiedAt: verifiedAt,
	}, nil
}

func loopbackEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("runtime endpoint must be a plain HTTP loopback origin")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return nil, errors.New("runtime endpoint must bind to a numeric loopback address")
	}
	port := u.Port()
	if port == "" {
		return nil, errors.New("runtime endpoint must include an explicit port")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return nil, errors.New("runtime endpoint port must be between 1 and 65535")
	}
	return &url.URL{Scheme: "http", Host: net.JoinHostPort(host, port)}, nil
}

func getOK(ctx context.Context, client *http.Client, endpoint string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP status %d", resp.StatusCode)
	}
	return nil
}

func getModelIDs(ctx context.Context, client *http.Client, endpoint string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP status %d", resp.StatusCode)
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 64<<10))
	if err := decoder.Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode /v1/models response: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("decode /v1/models response: multiple JSON values")
		}
		return nil, fmt.Errorf("decode trailing /v1/models response: %w", err)
	}
	ids := make([]string, 0, len(payload.Data))
	for _, item := range payload.Data {
		ids = append(ids, item.ID)
	}
	return ids, nil
}

// SelectionStore commits a selected model atomically. Implementations must
// preserve the existing selection when CommitAtomically returns an error.
type SelectionStore interface {
	Current() (string, error)
	CommitAtomically(modelID string) error
}

type SelectionReceipt struct {
	Previous  string           `json:"previous"`
	Selected  string           `json:"selected"`
	Readiness ReadinessReceipt `json:"readiness"`
}

// CommitPreparedSelection commits only after complete readiness evidence. The
// store contract keeps the prior selection intact if its atomic write fails.
func CommitPreparedSelection(ctx context.Context, store SelectionStore, model ModelRecord, pin RuntimePin, lease Lease, observed Observation, client *http.Client, now time.Time) (SelectionReceipt, error) {
	if store == nil {
		return SelectionReceipt{}, errors.New("selection store is required")
	}
	ready, err := VerifyReadiness(ctx, client, model, pin, lease, observed, now)
	if err != nil {
		return SelectionReceipt{}, err
	}
	previous, err := store.Current()
	if err != nil {
		return SelectionReceipt{}, fmt.Errorf("read previous model selection: %w", err)
	}
	if err := store.CommitAtomically(model.ServedID); err != nil {
		return SelectionReceipt{}, fmt.Errorf("commit prepared model selection: %w", err)
	}
	return SelectionReceipt{Previous: previous, Selected: model.ServedID, Readiness: ready}, nil
}
