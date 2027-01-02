// Package modelstore is audio-tools' local model-artifact store. Disk lifecycle
// stays with shared owners: capacity.UseGate coordinates readers and exclusive
// install/remove, and packages/capacity/modelretention owns the per-model
// request fence, usage clock and durable reacquisition receipts.
//
// The store adds no scheduler and no second eviction policy. It simply ensures
// a route artifact exists (fetching on demand), tracks request activity, and
// removes idle artifacts after the shared TTL so a later request re-fetches it
// without changing the route catalog or losing a ready capability.
package modelstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/modelretention"
)

// ErrBusy is a retryable refusal: the artifact is being read or requested.
var ErrBusy = errors.New("model store artifact is in use")

// Source describes how one artifact is acquired on demand.
type Source struct {
	URL       string
	Path      string // local source file on this host
	SHA256    string
	Reacquire []string
}

// Fetcher acquires Source bytes into w. Production uses HTTP or local copy.
type Fetcher interface {
	Fetch(ctx context.Context, src Source, w io.Writer) error
}

// Store is one local model cache root.
type Store struct {
	Root    string
	Paths   modelretention.Paths
	TTL     time.Duration
	Fetcher Fetcher
	Now     func() time.Time

	recorder *modelretention.Recorder
	mu       sync.Mutex
}

// New opens a model store rooted at root. Paths are the shared retention paths
// for the resource identity (usage, receipts, fence).
func New(root string, paths modelretention.Paths, ttl time.Duration, fetcher Fetcher) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("model store root is required")
	}
	if fetcher == nil {
		fetcher = LocalFetcher{}
	}
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("create model store root: %w", err)
	}
	s := &Store{Root: root, Paths: paths, TTL: ttl, Fetcher: fetcher, Now: time.Now}
	s.recorder = modelretention.NewRecorder("audio-tools", paths.UsageFile, s.now)
	return s, nil
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// ArtifactPath is the canonical local path for one route artifact.
func (s *Store) ArtifactPath(routeID string) string {
	return filepath.Join(s.Root, artifactName(routeID))
}

func artifactName(routeID string) string {
	sum := sha256.Sum256([]byte(modelretention.CanonicalName(routeID)))
	return hex.EncodeToString(sum[:12]) + ".artifact"
}

// Ensure returns the artifact path, fetching it on demand if absent, while
// holding the shared per-model request fence and read lease. The returned
// release must be called when the request finishes.
func (s *Store) Ensure(ctx context.Context, routeID string, src Source) (string, func(), error) {
	if strings.TrimSpace(routeID) == "" {
		return "", nil, errors.New("model store route id is required")
	}
	fence := modelretention.Fence{Dir: s.Paths.FenceDir}
	releaseFence, err := fence.EnterRequest(routeID)
	if err != nil {
		if errors.Is(err, modelretention.ErrModelFenced) {
			return "", nil, fmt.Errorf("%w: eviction in progress", ErrBusy)
		}
		return "", nil, err
	}
	gate := &sharedcapacity.UseGate{Root: s.Root}
	path := s.ArtifactPath(routeID)
	if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
		if err := s.ensureFile(ctx, routeID, path, src, gate); err != nil {
			releaseFence()
			return "", nil, err
		}
	}
	releaseRead, err := gate.Acquire(routeID)
	if err != nil {
		releaseFence()
		if errors.Is(err, sharedcapacity.ErrAssetInUse) {
			return "", nil, fmt.Errorf("%w: artifact is being evicted", ErrBusy)
		}
		return "", nil, err
	}
	s.recorder.Record(routeID)
	_ = s.recorder.Flush(context.WithoutCancel(ctx))
	release := func() {
		s.recorder.Touch(routeID)
		_ = s.recorder.Flush(context.Background())
		releaseRead()
		releaseFence()
	}
	return path, release, nil
}

func (s *Store) ensureFile(ctx context.Context, routeID, path string, src Source, gate *sharedcapacity.UseGate) error {
	var releaseWrite func()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stat model artifact: %w", err)
		}
		release, err := gate.AcquireExclusive(routeID)
		if err == nil {
			releaseWrite = release
			break
		}
		if !errors.Is(err, sharedcapacity.ErrAssetInUse) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: artifact is being installed", ErrBusy)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	defer releaseWrite()
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tmp, err := os.CreateTemp(s.Root, ".fetch-*")
	if err != nil {
		return fmt.Errorf("create artifact temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	hash := sha256.New()
	if err := s.Fetcher.Fetch(ctx, src, io.MultiWriter(tmp, hash)); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("fetch model artifact %s: %w", routeID, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if src.SHA256 != "" && !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), src.SHA256) {
		return fmt.Errorf("model artifact %s checksum mismatch", routeID)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("install model artifact: %w", err)
	}
	return nil
}

// PruneResult reports one idle artifact candidate.
type PruneResult struct {
	RouteID    string    `json:"route_id"`
	Evicted    bool      `json:"evicted"`
	Reason     string    `json:"reason,omitempty"`
	Retryable  bool      `json:"retryable,omitempty"`
	FreedBytes int64     `json:"freed_bytes,omitempty"`
	LastUsed   time.Time `json:"last_used"`
}

// Prune removes artifacts idle longer than the TTL using the shared fence and
// use gate. In-flight requests or readers cause a retryable refusal and never
// delete the artifact. Every attempt that removes an artifact writes the
// shared eviction receipt before and after deletion.
func (s *Store) Prune(ctx context.Context, pins map[string]bool) ([]PruneResult, error) {
	entries, err := os.ReadDir(s.Root)
	if err != nil {
		return nil, fmt.Errorf("read model store: %w", err)
	}
	usage, err := modelretention.ReadUsage(s.Paths.UsageFile)
	if err != nil {
		return nil, err
	}
	// Resolve artifact file names back to route ids via the same mapping that
	// Ensure used when it created the usage entry.
	names := map[string]string{}
	for id := range usage.Models {
		names[artifactName(id)] = id
	}
	results := []PruneResult{}
	gate := &sharedcapacity.UseGate{Root: s.Root}
	fence := modelretention.Fence{Dir: s.Paths.FenceDir}
	now := s.now().UTC()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".artifact") {
			continue
		}
		path := filepath.Join(s.Root, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		routeID := names[entry.Name()]
		if routeID == "" {
			continue
		}
		displayID := strings.TrimSuffix(routeID, ":latest")
		lastUsed := usage.LastActivity(routeID)
		if lastUsed.IsZero() {
			lastUsed = info.ModTime()
		}
		res := PruneResult{RouteID: displayID, LastUsed: lastUsed.UTC()}
		if pins[displayID] {
			res.Reason = "pinned"
			results = append(results, res)
			continue
		}
		if now.Sub(lastUsed) < s.TTL {
			res.Reason = "within_ttl"
			results = append(results, res)
			continue
		}
		releaseFence, err := fence.AcquireEviction(routeID)
		if err != nil {
			res.Reason = "request_in_flight"
			res.Retryable = true
			results = append(results, res)
			continue
		}
		releaseGate, err := gate.AcquireExclusive(routeID)
		if err != nil {
			releaseFence()
			res.Reason = "reader_active"
			res.Retryable = true
			results = append(results, res)
			continue
		}
		receipt := modelretention.Receipt{
			Resource: "audio-tools", Model: displayID, Bytes: info.Size(), UniqueBytes: info.Size(),
			Status: modelretention.ReceiptEvicted, At: now, LastRequestAt: lastUsed,
			Reacquire:      []string{"audio-tools", "route-ops", "store", "--route", displayID},
			ReacquireExact: false, Reason: "idle_ttl", RequestedBy: "audio-tools",
		}
		pre := receipt
		pre.Status = modelretention.ReceiptEvicting
		_ = modelretention.AppendReceipt(ctx, s.Paths.ReceiptsFile, pre)
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			receipt.Status = modelretention.ReceiptFailed
			receipt.Error = err.Error()
			_ = modelretention.AppendReceipt(ctx, s.Paths.ReceiptsFile, receipt)
			releaseGate()
			releaseFence()
			return results, fmt.Errorf("remove idle artifact %s: %w", routeID, err)
		}
		receipt.Status = modelretention.ReceiptEvicted
		_ = modelretention.AppendReceipt(ctx, s.Paths.ReceiptsFile, receipt)
		releaseGate()
		releaseFence()
		res.Evicted = true
		res.FreedBytes = info.Size()
		res.Reason = "evicted"
		results = append(results, res)
	}
	return results, nil
}

// LocalFetcher copies a declared local source file; tests and host proof use
// it when the resource artifact is already staged on disk.
type LocalFetcher struct{}

func (LocalFetcher) Fetch(ctx context.Context, src Source, w io.Writer) error {
	if strings.TrimSpace(src.Path) == "" {
		return errors.New("local fetch source path is required")
	}
	f, err := os.Open(src.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
		}
		if errors.Is(rerr, io.EOF) {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}
