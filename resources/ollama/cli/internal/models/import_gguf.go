package models

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/resources/ollama/cli/internal/ensure"
)

const (
	ollamaImportDiskOwner = "resource-ollama:model-import"
	ollamaImportDiskRole  = "ollama-model-import-and-rollback"
	ollamaImportMaxPeak   = int64(25 << 30)
	ollamaImportMetadata  = int64(8 << 20)
)

var ollamaSimpleModelName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}:[a-z0-9][a-z0-9._-]{0,63}$`)

// GGUFImportReceipt binds the source artifact digest to the exact Ollama tag
// manifest and shared disk-job receipt. Import never changes role policy or
// OpenCode selection.
type GGUFImportReceipt struct {
	Status                   string                  `json:"status"`
	Stage                    string                  `json:"stage,omitempty"`
	Model                    string                  `json:"model"`
	ArtifactSHA256           string                  `json:"artifact_sha256"`
	ArtifactBytes            int64                   `json:"artifact_bytes"`
	License                  string                  `json:"license,omitempty"`
	RightsSource             string                  `json:"rights_source,omitempty"`
	ManifestDigest           string                  `json:"manifest_digest,omitempty"`
	LayerDigest              string                  `json:"layer_digest,omitempty"`
	SourceLayerRewritten     bool                    `json:"source_layer_rewritten,omitempty"`
	DiskJob                  capacity.DiskJobReceipt `json:"disk_job,omitempty"`
	Rollback                 string                  `json:"rollback,omitempty"`
	UnreferencedBlobPossible bool                    `json:"unreferenced_blob_possible,omitempty"`
	Error                    string                  `json:"error,omitempty"`
}

type GGUFImportDeps struct {
	PrepareMutation func(context.Context) (ensure.ManagedModelMutation, error)
	ReserveDiskJob  func(context.Context, capacity.DiskJobRequest) (capacity.DiskJobLease, error)
	StoreBytes      func(string) (int64, error)
}

func defaultGGUFImportDeps(ctx context.Context) (GGUFImportDeps, func(), error) {
	broker, err := capacity.NewBroker(ctx, "")
	if err != nil {
		return GGUFImportDeps{}, nil, fmt.Errorf("open shared capacity broker for Ollama model import: %w", err)
	}
	return GGUFImportDeps{
		PrepareMutation: ensure.PrepareManagedModelMutation,
		ReserveDiskJob:  broker.ReserveDiskJob,
		StoreBytes:      ensure.ModelRootBytes,
	}, func() { _ = broker.Close() }, nil
}

// ImportGGUF installs one local GGUF through the managed Ollama owner. It
// validates source and expected digest, admits peak storage with shared
// capacity, uploads by content digest, creates a fresh tag, verifies the exact
// model layer and manifest, and rolls back only a tag proven to reference this
// artifact. It preserves the source file and never edits role policy.
func ImportGGUF(ctx context.Context, sourcePath, model, expectedSHA256, license, rightsSource string, deps GGUFImportDeps) (receipt GGUFImportReceipt, returnErr error) {
	model = strings.TrimSpace(model)
	expectedSHA256 = strings.ToLower(strings.TrimSpace(expectedSHA256))
	receipt = GGUFImportReceipt{Status: "preparing", Model: model, ArtifactSHA256: expectedSHA256, License: strings.TrimSpace(license), RightsSource: strings.TrimSpace(rightsSource)}
	if ctx == nil {
		ctx = context.Background()
	}
	if model == "" || !ollamaSimpleModelName.MatchString(model) {
		return failGGUFImport(receipt, "validate", errors.New("model name must be a simple lowercase repo:tag without a namespace"))
	}
	if len(expectedSHA256) != 64 {
		return failGGUFImport(receipt, "validate", errors.New("--sha256 must be a 64-character lowercase artifact digest"))
	}
	path := strings.TrimSpace(sourcePath)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return failGGUFImport(receipt, "validate", errors.New("source must be an existing regular GGUF file, not a symlink"))
	}
	if info.Size() < 4 || info.Size() > (ollamaImportMaxPeak-ollamaImportMetadata)/2 {
		return failGGUFImport(receipt, "validate", errors.New("GGUF source size is outside the admitted import limit"))
	}
	f, err := os.Open(path)
	if err != nil {
		return failGGUFImport(receipt, "source-open", fmt.Errorf("open source GGUF: %w", err))
	}
	defer f.Close()
	openedInfo, err := f.Stat()
	pathInfo, pathErr := os.Lstat(path)
	if err != nil || pathErr != nil || !openedInfo.Mode().IsRegular() || openedInfo.Size() != info.Size() || pathInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(info, openedInfo) || !os.SameFile(openedInfo, pathInfo) {
		return failGGUFImport(receipt, "source-open", errors.New("source path changed while opening; refusing to upload an unverified file"))
	}
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != "GGUF" {
		return failGGUFImport(receipt, "validate", errors.New("source file does not have a GGUF header"))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return failGGUFImport(receipt, "source-open", err)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return failGGUFImport(receipt, "source-hash", fmt.Errorf("hash source GGUF: %w", err))
	}
	actualSHA := hex.EncodeToString(h.Sum(nil))
	if actualSHA != expectedSHA256 {
		return failGGUFImport(receipt, "source-hash", fmt.Errorf("source SHA-256 %s does not match requested digest", actualSHA))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return failGGUFImport(receipt, "source-open", err)
	}
	receipt.ArtifactBytes = info.Size()
	if deps.PrepareMutation == nil && deps.ReserveDiskJob == nil && deps.StoreBytes == nil {
		defaults, closeBroker, err := defaultGGUFImportDeps(ctx)
		if err != nil {
			return failGGUFImport(receipt, "capacity-owner", err)
		}
		defer closeBroker()
		deps = defaults
	} else if deps.PrepareMutation == nil || deps.ReserveDiskJob == nil || deps.StoreBytes == nil {
		return failGGUFImport(receipt, "validate", errors.New("GGUF import test/owner dependencies must be supplied as a complete set"))
	}

	mutation, err := deps.PrepareMutation(ctx)
	if err != nil {
		return failGGUFImport(receipt, "managed-owner", err)
	}
	if mutation.Release != nil {
		defer mutation.Release()
	}
	if mutation.Client == nil || mutation.Verify == nil || mutation.ModelRoot == "" {
		return failGGUFImport(receipt, "managed-owner", errors.New("managed Ollama mutation owner is incomplete"))
	}
	if err := mutation.Verify(ctx); err != nil {
		return failGGUFImport(receipt, "managed-owner", err)
	}
	inventory, err := mutation.Client.ListModelInventory(ctx)
	if err != nil {
		return failGGUFImport(receipt, "inventory", err)
	}
	for _, modelInfo := range inventory {
		if modelInfo.Name == model {
			return failGGUFImport(receipt, "name-collision", fmt.Errorf("model tag %q already exists; import refuses to overwrite it", model))
		}
	}
	baseline, err := deps.StoreBytes(mutation.ModelRoot)
	if err != nil {
		return failGGUFImport(receipt, "disk-baseline", err)
	}
	peak := info.Size()*2 + ollamaImportMetadata
	if peak <= 0 || peak > ollamaImportMaxPeak || baseline > math.MaxInt64-peak {
		return failGGUFImport(receipt, "disk-admission", errors.New("GGUF import peak exceeds the 25 GiB per-owner growth bound"))
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return failGGUFImport(receipt, "disk-admission", fmt.Errorf("create disk-job id: %w", err))
	}
	lease, err := deps.ReserveDiskJob(ctx, capacity.DiskJobRequest{
		OwnerID: ollamaImportDiskOwner,
		JobID:   hex.EncodeToString(nonce[:]),
		Paths:   []capacity.DiskJobPath{{Path: mutation.ModelRoot, Role: ollamaImportDiskRole, PeakBytes: peak}},
	})
	if err != nil {
		return failGGUFImport(receipt, "disk-admission", fmt.Errorf("reserve shared model-store capacity: %w", err))
	}
	if receipt.DiskJob, err = leaseReservation(lease); err != nil {
		if lease == nil {
			return failGGUFImport(receipt, "disk-admission", err)
		}
		return finishFailedImport(ctx, receipt, lease, "disk-admission", err, nil)
	}
	if _, err := lease.SamplePath(ctx, mutation.ModelRoot, baseline, 0); err != nil {
		return finishFailedImport(ctx, receipt, lease, "disk-baseline", fmt.Errorf("record admitted model-store baseline: %w", err), nil)
	}
	heartbeat := startGGUFImportHeartbeat(ctx, lease)
	if err := mutation.Verify(ctx); err != nil {
		return finishFailedImport(ctx, receipt, lease, "managed-owner", fmt.Errorf("managed Ollama changed after disk admission: %w", err), nil)
	}

	rollback := func() string {
		return rollbackGGUFTag(context.WithoutCancel(ctx), mutation, model, expectedSHA256, info.Size())
	}
	receipt.UnreferencedBlobPossible = true
	if err := mutation.Client.UploadGGUFBlob(ctx, expectedSHA256, f, info.Size()); err != nil {
		return finishFailedImport(ctx, receipt, lease, "blob-upload", err, rollback, heartbeat)
	}
	if err := mutation.Verify(ctx); err != nil {
		return finishFailedImport(ctx, receipt, lease, "managed-owner", fmt.Errorf("managed Ollama changed after blob upload: %w", err), rollback, heartbeat)
	}
	licenses := []string(nil)
	if receipt.License != "" {
		licenses = []string{receipt.License}
	}
	if err := mutation.Client.CreateGGUFModel(ctx, model, filepath.Base(path), expectedSHA256, licenses); err != nil {
		return finishFailedImport(ctx, receipt, lease, "model-create", err, rollback, heartbeat)
	}
	if err := mutation.Verify(ctx); err != nil {
		return finishFailedImport(ctx, receipt, lease, "managed-owner", fmt.Errorf("managed Ollama changed after model creation: %w", err), rollback, heartbeat)
	}
	manifestDigest, layerDigest, rewritten, err := verifyImportedGGUF(mutation.ModelRoot, mutation.Client, ctx, model, expectedSHA256, info.Size())
	if err != nil {
		return finishFailedImport(ctx, receipt, lease, "identity-verification", err, rollback, heartbeat)
	}
	receipt.ManifestDigest = manifestDigest
	receipt.LayerDigest = layerDigest
	receipt.SourceLayerRewritten = rewritten
	receipt.UnreferencedBlobPossible = false
	after, err := deps.StoreBytes(mutation.ModelRoot)
	if err != nil {
		return finishFailedImport(ctx, receipt, lease, "disk-measurement", err, rollback, heartbeat)
	}
	if _, err := lease.SamplePath(ctx, mutation.ModelRoot, after, 0); err != nil {
		return finishFailedImport(ctx, receipt, lease, "disk-measurement", err, rollback, heartbeat)
	}
	if heartbeatErr := heartbeat.Stop(); heartbeatErr != nil {
		return finishFailedImport(ctx, receipt, lease, "disk-heartbeat", heartbeatErr, rollback, heartbeat)
	}
	if receipt.DiskJob, err = lease.Complete(ctx); err != nil {
		return finishFailedImport(ctx, receipt, lease, "disk-settlement", err, rollback, heartbeat)
	}
	receipt.Status, receipt.Stage = "ready", "ready"
	return receipt, nil
}

func verifyImportedGGUF(root string, client *ensure.Client, ctx context.Context, model, expected string, bytes int64) (string, string, bool, error) {
	parts := strings.SplitN(model, ":", 2)
	manifestPath := filepath.Join(root, "manifests", ensure.RegistryHost, "library", parts[0], parts[1])
	info, err := os.Lstat(manifestPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 1<<20 {
		return "", "", false, errors.New("created model manifest is unavailable or not a regular bounded file")
	}
	contents, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", "", false, err
	}
	var manifest struct {
		Layers []struct {
			MediaType string `json:"mediaType"`
			Digest    string `json:"digest"`
			Size      int64  `json:"size"`
		} `json:"layers"`
	}
	if err := json.Unmarshal(contents, &manifest); err != nil {
		return "", "", false, fmt.Errorf("decode created model manifest: %w", err)
	}
	exact := ""
	modelLayer := ""
	for _, layer := range manifest.Layers {
		if layer.Digest == "sha256:"+expected && layer.Size == bytes {
			exact = layer.Digest
		}
		if layer.MediaType == "application/vnd.ollama.image.model" && layer.Size == bytes {
			if modelLayer != "" {
				return "", "", false, errors.New("created model manifest contains more than one model layer of the source size")
			}
			modelLayer = layer.Digest
		}
	}
	rewritten := false
	if exact == "" {
		if modelLayer == "" {
			return "", "", false, errors.New("created model manifest does not reference the source GGUF size or a single model layer")
		}
		// Ollama's create API re-encodes the GGUF layer under a new content
		// digest instead of referencing the uploaded blob. The source blob is
		// still retained, so bind both identities and require the created
		// layer to be a real GGUF of the exact source size.
		if err := verifyBlob(root, expected, bytes, true); err != nil {
			return "", "", false, fmt.Errorf("created model is not backed by the exact uploaded source blob: %w", err)
		}
		if err := verifyBlob(root, strings.TrimPrefix(modelLayer, "sha256:"), bytes, true); err != nil {
			return "", "", false, fmt.Errorf("created model layer is not a valid GGUF blob: %w", err)
		}
		rewritten = true
	}
	manifestHash := sha256.Sum256(contents)
	expectedManifestDigest := hex.EncodeToString(manifestHash[:])
	inventory, err := client.ListModelInventory(ctx)
	if err != nil {
		return "", "", false, err
	}
	found := false
	for _, item := range inventory {
		if item.Name == model {
			if strings.TrimPrefix(item.Digest, "sha256:") != expectedManifestDigest || item.Size < bytes {
				return "", "", false, errors.New("live Ollama tag digest or size does not match the created source-bound manifest")
			}
			if found {
				return "", "", false, errors.New("live Ollama inventory contains duplicate imported tag identity")
			}
			found = true
		}
	}
	if !found {
		return "", "", false, errors.New("created Ollama tag is absent from the live managed inventory")
	}
	if exact != "" {
		return "sha256:" + expectedManifestDigest, exact, false, nil
	}
	return "sha256:" + expectedManifestDigest, modelLayer, rewritten, nil
}

func verifyBlob(root, digest string, bytes int64, ggufRequired bool) error {
	if len(digest) != 64 {
		return errors.New("blob digest is not a 64-character SHA-256")
	}
	path := filepath.Join(root, "blobs", "sha256-"+digest)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() != bytes {
		return fmt.Errorf("blob %s is missing or not the admitted size", digest)
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if ggufRequired {
		var magic [4]byte
		if _, err := io.ReadFull(file, magic[:]); err != nil || string(magic[:]) != "GGUF" {
			return fmt.Errorf("blob %s is not a GGUF artifact", digest)
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != digest {
		return fmt.Errorf("blob %s content does not match its digest", digest)
	}
	return nil
}

func rollbackGGUFTag(ctx context.Context, mutation ensure.ManagedModelMutation, model, expected string, bytes int64) string {
	if mutation.Verify == nil || mutation.Verify(ctx) != nil {
		return "not deleted: managed Ollama process identity could not be reverified"
	}
	if !hasGGUFManifestLayer(mutation.ModelRoot, model, expected, bytes) {
		return "not deleted: no tag was proven to reference the imported digest or size"
	}
	if err := mutation.Client.DeleteModel(ctx, model); err != nil {
		return "failed: " + err.Error()
	}
	inventory, err := mutation.Client.ListModelInventory(ctx)
	if err != nil {
		return "delete requested but tag removal could not be verified: " + err.Error()
	}
	for _, item := range inventory {
		if item.Name == model {
			return "delete requested but tag remains in live inventory"
		}
	}
	return "deleted tag proven to reference source digest; content-addressed blob retained"
}

func hasGGUFManifestLayer(root, model, expected string, bytes int64) bool {
	parts := strings.SplitN(model, ":", 2)
	path := filepath.Join(root, "manifests", ensure.RegistryHost, "library", parts[0], parts[1])
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > 1<<20 {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var manifest struct {
		Layers []struct {
			Digest string `json:"digest"`
		} `json:"layers"`
	}
	if json.Unmarshal(data, &manifest) != nil {
		return false
	}
	for _, layer := range manifest.Layers {
		if layer.Digest == "sha256:"+expected {
			return true
		}
	}
	return false
}

func leaseReservation(lease capacity.DiskJobLease) (capacity.DiskJobReceipt, error) {
	if lease == nil {
		return capacity.DiskJobReceipt{}, errors.New("capacity owner returned an empty disk lease")
	}
	r := lease.Reservation()
	if r.ID == "" || r.OwnerID != ollamaImportDiskOwner || r.Status != "active" {
		return r, errors.New("capacity owner returned an invalid disk-job receipt")
	}
	return r, nil
}

type ggufImportHeartbeat struct {
	stop chan struct{}
	done chan struct{}
	mu   sync.Mutex
	err  error
}

func startGGUFImportHeartbeat(ctx context.Context, lease capacity.DiskJobLease) *ggufImportHeartbeat {
	h := &ggufImportHeartbeat{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(h.done)
		ticker := time.NewTicker(45 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-h.stop:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := lease.Heartbeat(ctx); err != nil {
					h.mu.Lock()
					h.err = err
					h.mu.Unlock()
					return
				}
			}
		}
	}()
	return h
}

func (h *ggufImportHeartbeat) Stop() error {
	if h == nil {
		return nil
	}
	select {
	case <-h.done:
	default:
		close(h.stop)
		<-h.done
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.err
}

func finishFailedImport(ctx context.Context, receipt GGUFImportReceipt, lease capacity.DiskJobLease, stage string, cause error, rollback func() string, heartbeats ...*ggufImportHeartbeat) (GGUFImportReceipt, error) {
	receipt.Status, receipt.Stage, receipt.Error = "failed", stage, cause.Error()
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	if len(heartbeats) > 0 && heartbeats[0] != nil {
		if err := heartbeats[0].Stop(); err != nil {
			cause = errors.Join(cause, fmt.Errorf("disk-job heartbeat: %w", err))
			receipt.Error = cause.Error()
		}
	}
	if rollback != nil {
		receipt.Rollback = rollback()
	}
	reservation := lease.Reservation()
	var settled capacity.DiskJobReceipt
	if len(reservation.Paths) == 0 {
		cause = errors.Join(cause, errors.New("disk-job lease has no owner path; lease retained for capacity-owner recovery"))
		receipt.DiskJob, receipt.Error = reservation, cause.Error()
		return receipt, errors.New(receipt.Error)
	}
	root := reservation.Paths[0].Path
	bytes, sampleErr := ensure.ModelRootBytes(root)
	if sampleErr == nil {
		_, sampleErr = lease.SamplePath(cleanupCtx, root, bytes, 0)
	}
	if sampleErr != nil {
		cause = errors.Join(cause, fmt.Errorf("record final managed model-store size; disk-job lease retained for capacity-owner recovery: %w", sampleErr))
		receipt.DiskJob, receipt.Error = lease.Reservation(), cause.Error()
		return receipt, errors.New(receipt.Error)
	}
	settled, err := lease.Complete(cleanupCtx)
	if err != nil {
		receipt.DiskJob = lease.Reservation()
		receipt.Error = errors.Join(cause, fmt.Errorf("settle disk-job lease %s: %w", receipt.DiskJob.ID, err)).Error()
	} else {
		receipt.DiskJob = settled
	}
	return receipt, errors.New(receipt.Error)
}

func failGGUFImport(receipt GGUFImportReceipt, stage string, err error) (GGUFImportReceipt, error) {
	receipt.Status, receipt.Stage, receipt.Error = "failed", stage, err.Error()
	return receipt, err
}
