// Package artifactsapp is the control plane's owner surface for the shared
// runtime artifact root (~/.vrooli/artifacts). It does not walk or delete that
// root generically. It plans and applies the retention decisions of the
// artifact stores that actually own the bytes:
//
//   - managed-service resource version stores, through the resource controller;
//   - the React Component Library content-addressed build cache, through its
//     owner script;
//   - the Proto content-addressed snapshot store, through protogen.Store.
//
// Storage Manager invokes this command through the owner-reclaim/v1 contract
// declared in .vrooli/repo-contract.json. The owner, not Storage Manager,
// decides which exact artifacts are safe to remove.
package artifactsapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	coreRetention "github.com/vrooli/api-core/retention"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/packages/proto/protogen"
)

const (
	// PlanSchema is the owner-reclaim/v1 plan document.
	PlanSchema = "vrooli.artifact-reclaim-plan/v1"
	// ReceiptSchema is the owner-reclaim/v1 reclaim document.
	ReceiptSchema = "vrooli.artifact-reclaim-receipt/v1"
	// StatusSchema is the human/CLI status document.
	StatusSchema = "vrooli.artifact-status/v1"

	// DefaultKeep is the number of recent content-addressed generations kept
	// beside the current and previous selections.
	DefaultKeep = 3
	// DefaultBudgetBytes is used only when the repository contract does not
	// declare a budget for the root.
	DefaultBudgetBytes = int64(80) << 30

	managedServiceOwner = "control-plane/managed-service"
	rclOwner            = "package/react-component-library"
	protoOwner          = "package/proto"

	managedServiceStorePrefix = "managed-service:"
	rclStoreID                = "react-component-library"
	protoStoreID              = "proto"
)

// Service resolves the runtime root, the repository contract budget, and the
// owner commands that retain each artifact family.
type Service struct {
	// Root is the repository root (for resource manifests and owner scripts).
	Root string
	// Home is the user home; empty means the current user's home.
	Home string
	// Now overrides the clock in tests.
	Now func() time.Time
	// Run executes an owner command; nil uses exec.CommandContext.
	Run CommandRunner
}

// CommandRunner runs one owner command and returns stdout.
type CommandRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

// StoreStatus is one artifact family's contribution to the status.
type StoreStatus struct {
	ID               string `json:"id"`
	Owner            string `json:"owner"`
	Root             string `json:"root"`
	StoreBytes       int64  `json:"store_bytes"`
	ReclaimableBytes int64  `json:"reclaimable_bytes"`
	Kept             int    `json:"kept"`
	Removable        int    `json:"removable"`
	BlockedReason    string `json:"blocked_reason,omitempty"`
	Detail           string `json:"detail,omitempty"`
}

// Status is the operator-facing view of the artifact root.
type Status struct {
	Schema           string        `json:"schema"`
	Root             string        `json:"root"`
	BudgetBytes      int64         `json:"budget_bytes"`
	StoreBytes       int64         `json:"store_bytes"`
	ReclaimableBytes int64         `json:"reclaimable_bytes"`
	Stores           []StoreStatus `json:"stores"`
}

// StorePlan is one store's contribution to a reclaim plan.
type StorePlan struct {
	ID               string `json:"id"`
	Owner            string `json:"owner"`
	Root             string `json:"root"`
	Resource         string `json:"resource,omitempty"`
	StoreBytes       int64  `json:"store_bytes"`
	ReclaimableBytes int64  `json:"reclaimable_bytes"`
	Kept             int    `json:"kept"`
	RemovedEntries   int    `json:"removed_entries"`
	BlockedReason    string `json:"blocked_reason,omitempty"`
	Detail           string `json:"detail,omitempty"`
}

// Plan is the owner-reclaim/v1 plan document.
type Plan struct {
	Schema           string      `json:"schema"`
	Cache            string      `json:"cache"`
	StoreID          string      `json:"store_id"`
	Token            string      `json:"token,omitempty"`
	StoreBytes       int64       `json:"store_bytes"`
	BudgetBytes      int64       `json:"budget_bytes"`
	ReclaimableBytes int64       `json:"reclaimable_bytes"`
	BlockedReason    string      `json:"blocked_reason,omitempty"`
	GeneratedAt      time.Time   `json:"generated_at"`
	Stores           []StorePlan `json:"stores"`
}

// StoreReceipt is one store's applied result.
type StoreReceipt struct {
	ID             string `json:"id"`
	Owner          string `json:"owner"`
	RemovedEntries int    `json:"removed_entries"`
	FreedBytes     int64  `json:"freed_bytes"`
	BlockedReason  string `json:"blocked_reason,omitempty"`
	Detail         string `json:"detail,omitempty"`
}

// Receipt is the owner-reclaim/v1 reclaim document.
type Receipt struct {
	Schema         string         `json:"schema"`
	Cache          string         `json:"cache"`
	StoreID        string         `json:"store_id"`
	FreedBytes     int64          `json:"freed_bytes"`
	RemovedEntries int            `json:"removed_entries"`
	StopReason     string         `json:"stop_reason"`
	PlanExhausted  bool           `json:"plan_exhausted"`
	BlockedReason  string         `json:"blocked_reason,omitempty"`
	Receipts       []StoreReceipt `json:"stores"`
	StartedAt      time.Time      `json:"started_at"`
	FinishedAt     time.Time      `json:"finished_at"`
	ReceiptFile    string         `json:"receipt_file,omitempty"`
}

// PlanOptions selects one plan.
type PlanOptions struct {
	Cache string
	Keep  int
}

// ReclaimOptions selects one reclaim.
type ReclaimOptions struct {
	Cache      string
	Keep       int
	Token      string
	MaxBytes   int64
	TimeBudget time.Duration
}

const (
	stopComplete   = "complete"
	stopMaxBytes   = "max_bytes"
	stopTimeBudget = "time_budget"
	stopBlocked    = "blocked"
)

func (s Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s Service) home() (string, error) {
	if strings.TrimSpace(s.Home) != "" {
		return s.Home, nil
	}
	return os.UserHomeDir()
}

func (s Service) repoRoot() string {
	if strings.TrimSpace(s.Root) != "" {
		return s.Root
	}
	root, _ := buildinfo.ResolveSourceRoot()
	return root
}

// RootPath resolves the artifact root. The owner-reclaim provider passes the
// host-resolved root; a direct operator invocation falls back to the runtime
// home's artifacts entry.
func (s Service) RootPath(cache string) (string, error) {
	if strings.TrimSpace(cache) != "" {
		return filepath.Clean(cache), nil
	}
	home, err := s.home()
	if err != nil {
		return "", err
	}
	runtimeHome, err := repocontract.VrooliUserRoot(home)
	if err != nil {
		return "", fmt.Errorf("resolve Vrooli runtime home: %w", err)
	}
	return filepath.Join(runtimeHome, "artifacts"), nil
}

func (s Service) keep(value int) int {
	if value > 0 {
		return value
	}
	return DefaultKeep
}

// Budget reads the declared byte budget for the runtime artifact root. A
// missing declaration falls back to the shipped default so the owner command
// remains usable before the contract change lands.
func (s Service) Budget() (int64, error) {
	data, err := os.ReadFile(filepath.Join(s.repoRoot(), ".vrooli", "repo-contract.json"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return DefaultBudgetBytes, nil
		}
		return 0, fmt.Errorf("read repository contract: %w", err)
	}
	var doc struct {
		Storage struct {
			Roots []struct {
				ID       string `json:"id"`
				MaxBytes string `json:"max_bytes"`
			} `json:"roots"`
		} `json:"storage"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return 0, fmt.Errorf("decode repository contract: %w", err)
	}
	for _, root := range doc.Storage.Roots {
		if root.ID != "runtime-home-artifacts" || strings.TrimSpace(root.MaxBytes) == "" {
			continue
		}
		budget, err := coreRetention.ParseBytes(root.MaxBytes)
		if err != nil || budget <= 0 {
			return 0, fmt.Errorf("runtime-home-artifacts max_bytes %q is not a positive size", root.MaxBytes)
		}
		return budget, nil
	}
	return DefaultBudgetBytes, nil
}

// Status plans without changing anything and renders the same stores.
func (s Service) Status(ctx context.Context, cache string, keep int) (Status, error) {
	plan, err := s.Plan(ctx, PlanOptions{Cache: cache, Keep: keep})
	if err != nil {
		return Status{}, err
	}
	out := Status{
		Schema: StatusSchema, Root: plan.Cache, BudgetBytes: plan.BudgetBytes,
		StoreBytes: plan.StoreBytes, ReclaimableBytes: plan.ReclaimableBytes,
		Stores: make([]StoreStatus, 0, len(plan.Stores)),
	}
	for _, store := range plan.Stores {
		out.Stores = append(out.Stores, StoreStatus{
			ID: store.ID, Owner: store.Owner, Root: store.Root,
			StoreBytes: store.StoreBytes, ReclaimableBytes: store.ReclaimableBytes,
			Kept: store.Kept, Removable: store.RemovedEntries,
			BlockedReason: store.BlockedReason, Detail: store.Detail,
		})
	}
	return out, nil
}

// Plan builds the owner-reclaim/v1 plan. It never deletes.
func (s Service) Plan(ctx context.Context, opts PlanOptions) (Plan, error) {
	root, err := s.RootPath(opts.Cache)
	if err != nil {
		return Plan{}, err
	}
	keep := s.keep(opts.Keep)
	budget, err := s.Budget()
	if err != nil {
		return Plan{}, err
	}
	now := s.now()
	plan := Plan{
		Schema: PlanSchema, Cache: root, StoreID: storeID(root),
		BudgetBytes: budget, GeneratedAt: now,
	}
	if info, statErr := os.Stat(root); statErr != nil || !info.IsDir() {
		plan.BlockedReason = "artifact root is absent"
		return plan, nil
	}

	managed, err := s.planManagedService(ctx, root, keep)
	if err != nil {
		plan.Stores = append(plan.Stores, StorePlan{
			ID: managedServiceStorePrefix + "*", Owner: managedServiceOwner,
			Root: root, BlockedReason: err.Error(),
		})
	} else {
		plan.Stores = append(plan.Stores, managed...)
	}

	rcl, err := s.planRCL(ctx, root, keep)
	if err != nil {
		plan.Stores = append(plan.Stores, StorePlan{
			ID: rclStoreID, Owner: rclOwner, Root: filepath.Join(root, "react-component-library"),
			BlockedReason: err.Error(),
		})
	} else {
		plan.Stores = append(plan.Stores, rcl)
	}

	proto, err := s.planProto(ctx, root, now)
	if err != nil {
		plan.Stores = append(plan.Stores, StorePlan{
			ID: protoStoreID, Owner: protoOwner, Root: filepath.Join(root, "proto"),
			BlockedReason: err.Error(),
		})
	} else {
		plan.Stores = append(plan.Stores, proto)
	}

	for _, store := range plan.Stores {
		plan.StoreBytes += store.StoreBytes
		plan.ReclaimableBytes += store.ReclaimableBytes
	}
	if plan.StoreBytes > plan.BudgetBytes && plan.ReclaimableBytes == 0 {
		plan.BlockedReason = "active artifacts exceed the declared budget and no superseded artifact is safe to remove; uninstall an unused resource to reclaim its active runtime"
	}
	if plan.ReclaimableBytes > 0 {
		plan.Token = planToken(plan)
	}
	return plan, nil
}

// Reclaim applies a plan. An empty token plans afresh; a non-empty token must
// match the current plan exactly, so a stale preview cannot delete a new
// generation.
func (s Service) Reclaim(ctx context.Context, opts ReclaimOptions) (Receipt, error) {
	plan, err := s.Plan(ctx, PlanOptions{Cache: opts.Cache, Keep: opts.Keep})
	if err != nil {
		return Receipt{}, err
	}
	if strings.TrimSpace(opts.Token) != "" && opts.Token != plan.Token {
		return Receipt{}, errors.New("artifact reclaim plan changed; inspect a fresh plan")
	}
	started := s.now()
	receipt := Receipt{
		Schema: ReceiptSchema, Cache: plan.Cache, StoreID: plan.StoreID,
		StartedAt: started, ReceiptFile: receiptPath(plan.Cache),
	}
	if plan.BlockedReason != "" && plan.ReclaimableBytes == 0 {
		receipt.StopReason, receipt.BlockedReason, receipt.PlanExhausted = stopBlocked, plan.BlockedReason, true
		receipt.FinishedAt = s.now()
		return receipt, s.appendReceipt(receipt)
	}
	if plan.ReclaimableBytes == 0 {
		receipt.StopReason, receipt.PlanExhausted = stopComplete, true
		receipt.FinishedAt = s.now()
		return receipt, s.appendReceipt(receipt)
	}

	deadline := time.Time{}
	if opts.TimeBudget > 0 {
		deadline = started.Add(opts.TimeBudget)
	}
	for _, store := range plan.Stores {
		if store.ReclaimableBytes <= 0 || store.BlockedReason != "" {
			continue
		}
		if opts.MaxBytes > 0 && receipt.FreedBytes >= opts.MaxBytes {
			receipt.StopReason = stopMaxBytes
			break
		}
		if !deadline.IsZero() && s.now().After(deadline) {
			receipt.StopReason = stopTimeBudget
			break
		}
		result, err := s.reclaimStore(ctx, plan.Cache, store, opts.Keep)
		if err != nil {
			result.BlockedReason = err.Error()
		}
		receipt.Receipts = append(receipt.Receipts, result)
		receipt.FreedBytes += result.FreedBytes
		receipt.RemovedEntries += result.RemovedEntries
		if result.BlockedReason != "" && receipt.BlockedReason == "" {
			receipt.BlockedReason = result.BlockedReason
		}
	}
	if receipt.StopReason == "" {
		receipt.StopReason = stopComplete
	}
	receipt.PlanExhausted = receipt.FreedBytes >= plan.ReclaimableBytes
	receipt.FinishedAt = s.now()
	return receipt, s.appendReceipt(receipt)
}

func (s Service) reclaimStore(ctx context.Context, root string, store StorePlan, keep int) (StoreReceipt, error) {
	switch {
	case strings.HasPrefix(store.ID, managedServiceStorePrefix):
		controller := resources.NewController(s.repoRoot(), s.mustHome())
		plan, err := controller.PruneManagedServiceArtifacts(store.Resource, resources.ArtifactRetentionOptions{
			KeepPrevious: s.keep(keep), Apply: true,
		})
		if err != nil {
			return StoreReceipt{ID: store.ID, Owner: store.Owner, BlockedReason: err.Error()}, nil
		}
		removed := 0
		for _, version := range plan.Versions {
			if version.Removed {
				removed++
			}
		}
		return StoreReceipt{ID: store.ID, Owner: store.Owner, RemovedEntries: removed, FreedBytes: plan.RemovedBytes, Detail: store.Detail}, nil
	case store.ID == rclStoreID:
		result, err := s.runRCL(ctx, keep, false)
		if err != nil {
			return StoreReceipt{ID: store.ID, Owner: store.Owner, BlockedReason: err.Error()}, nil
		}
		return StoreReceipt{ID: store.ID, Owner: store.Owner, RemovedEntries: result.Removed, FreedBytes: result.RemovedBytes, Detail: store.Detail}, nil
	case store.ID == protoStoreID:
		before, err := directorySize(filepath.Join(root, "proto", "snapshots"))
		if err != nil {
			return StoreReceipt{ID: store.ID, Owner: store.Owner, BlockedReason: err.Error()}, nil
		}
		protoStore, err := protogen.NewArtifactStore(filepath.Join(root, "proto"))
		if err != nil {
			return StoreReceipt{ID: store.ID, Owner: store.Owner, BlockedReason: err.Error()}, nil
		}
		removed, err := protoStore.Collect(ctx, s.now())
		if err != nil {
			return StoreReceipt{ID: store.ID, Owner: store.Owner, BlockedReason: err.Error()}, nil
		}
		after, _ := directorySize(filepath.Join(root, "proto", "snapshots"))
		freed := before - after
		if freed < 0 {
			freed = 0
		}
		return StoreReceipt{ID: store.ID, Owner: store.Owner, RemovedEntries: removed, FreedBytes: freed, Detail: store.Detail}, nil
	default:
		return StoreReceipt{ID: store.ID, Owner: store.Owner, BlockedReason: "unknown artifact owner"}, nil
	}
}

func (s Service) planManagedService(ctx context.Context, root string, keep int) ([]StorePlan, error) {
	controller := resources.NewController(s.repoRoot(), s.mustHome())
	items, err := controller.Discover()
	if err != nil {
		return nil, err
	}
	var out []StorePlan
	for _, item := range items {
		manifest, err := controller.LoadManifest(filepath.Join(s.repoRoot(), "resources", item.Name, "resource.json"))
		if err != nil {
			continue
		}
		if manifest.ManagedService == nil || manifest.ManagedService.Acquisition == nil {
			continue
		}
		plan, err := controller.PruneManagedServiceArtifacts(item.Name, resources.ArtifactRetentionOptions{KeepPrevious: s.keep(keep)})
		if err != nil {
			out = append(out, StorePlan{
				ID: managedServiceStorePrefix + item.Name, Owner: managedServiceOwner,
				Root: filepath.Join(root, item.Name), Resource: item.Name, BlockedReason: err.Error(),
			})
			continue
		}
		if len(plan.Versions) == 0 {
			continue
		}
		var storeBytes, reclaimable int64
		removed, kept := 0, 0
		for _, version := range plan.Versions {
			storeBytes += version.Bytes
			if version.Keep {
				kept++
			} else {
				removed++
			}
		}
		reclaimable = plan.ReclaimableBytes
		out = append(out, StorePlan{
			ID: managedServiceStorePrefix + item.Name, Owner: managedServiceOwner,
			Root: filepath.Join(root, item.Name), Resource: item.Name,
			StoreBytes: storeBytes, ReclaimableBytes: reclaimable, Kept: kept, RemovedEntries: removed,
			Detail: fmt.Sprintf("%d version(s), %d kept, %d removable", len(plan.Versions), kept, removed),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

type rclResult struct {
	Root             string   `json:"root"`
	Keep             int      `json:"keep"`
	DryRun           bool     `json:"dry_run"`
	Kept             int      `json:"kept"`
	Removed          int      `json:"removed"`
	RemovedIDs       []string `json:"removed_ids"`
	StoreBytes       int64    `json:"store_bytes"`
	ReclaimableBytes int64    `json:"reclaimable_bytes"`
	RemovedBytes     int64    `json:"removed_bytes"`
}

func (s Service) planRCL(ctx context.Context, root string, keep int) (StorePlan, error) {
	result, err := s.runRCL(ctx, s.keep(keep), true)
	if err != nil {
		return StorePlan{}, err
	}
	return StorePlan{
		ID: rclStoreID, Owner: rclOwner, Root: filepath.Join(root, "react-component-library"),
		StoreBytes: result.StoreBytes, ReclaimableBytes: result.ReclaimableBytes,
		Kept: result.Kept, RemovedEntries: result.Removed,
		Detail: fmt.Sprintf("%d artifact(s), %d kept, %d removable", result.Kept+result.Removed, result.Kept, result.Removed),
	}, nil
}

func (s Service) runRCL(ctx context.Context, keep int, dryRun bool) (rclResult, error) {
	script := filepath.Join(s.repoRoot(), "packages", "react-component-library", "tooling", "prune-artifacts.mjs")
	if info, err := os.Stat(script); err != nil || info.IsDir() {
		return rclResult{}, fmt.Errorf("React Component Library artifact owner is unavailable at %s", script)
	}
	args := []string{script, "--keep", strconv.Itoa(keep)}
	if dryRun {
		args = append(args, "--dry-run")
	}
	out, err := s.run(ctx, "node", args...)
	if err != nil {
		return rclResult{}, fmt.Errorf("run React Component Library artifact owner: %w", err)
	}
	var result rclResult
	if err := json.Unmarshal(out, &result); err != nil {
		return rclResult{}, fmt.Errorf("decode React Component Library artifact owner: %w", err)
	}
	return result, nil
}

func (s Service) planProto(ctx context.Context, root string, now time.Time) (StorePlan, error) {
	protoRoot := filepath.Join(root, "proto")
	store, err := protogen.NewArtifactStore(protoRoot)
	if err != nil {
		return StorePlan{}, err
	}
	status, err := store.Status(ctx)
	if err != nil {
		return StorePlan{}, err
	}
	protected := map[string]bool{}
	if status.Active.Artifact != "" {
		protected[status.Active.Artifact] = true
	}
	if status.LastKnownGood.Artifact != "" {
		protected[status.LastKnownGood.Artifact] = true
	}
	for _, lease := range status.Leases {
		if lease.ExpiresAt.After(now) {
			protected[lease.ArtifactID] = true
		}
	}
	snapshots := filepath.Join(protoRoot, "snapshots")
	type candidate struct {
		name    string
		modTime time.Time
		bytes   int64
	}
	var candidates []candidate
	var storeBytes int64
	for _, name := range status.Snapshots {
		path := filepath.Join(snapshots, name)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		bytes, _ := directorySize(path)
		storeBytes += bytes
		if protected[name] {
			continue
		}
		candidates = append(candidates, candidate{name: name, modTime: info.ModTime(), bytes: bytes})
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].modTime.After(candidates[j].modTime) })
	maxSnapshots := store.MaxSnapshots
	if maxSnapshots <= 0 {
		maxSnapshots = 8
	}
	retention := store.Retention
	if retention <= 0 {
		retention = 24 * time.Hour
	}
	var reclaimable int64
	removed := 0
	for index, entry := range candidates {
		if index < maxSnapshots && now.Sub(entry.modTime) < retention {
			continue
		}
		reclaimable += entry.bytes
		removed++
	}
	return StorePlan{
		ID: protoStoreID, Owner: protoOwner, Root: protoRoot,
		StoreBytes: storeBytes, ReclaimableBytes: reclaimable, Kept: len(status.Snapshots) - removed, RemovedEntries: removed,
		Detail: fmt.Sprintf("%d snapshot(s), %d protected, %d removable", len(status.Snapshots), len(protected), removed),
	}, nil
}

func (s Service) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if s.Run != nil {
		return s.Run(ctx, name, args...)
	}
	cmd := shell.Command(shell.Spec{Context: ctx, Name: name, Args: args, Dir: filepath.Join(s.repoRoot(), "packages", "react-component-library")})
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return out, errors.New(message)
	}
	return out, nil
}

func (s Service) mustHome() string {
	home, err := s.home()
	if err != nil {
		return ""
	}
	return home
}

func storeID(root string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return hex.EncodeToString(sum[:8])
}

func planToken(plan Plan) string {
	type tokenStore struct {
		ID               string `json:"id"`
		Owner            string `json:"owner"`
		Root             string `json:"root"`
		Resource         string `json:"resource,omitempty"`
		StoreBytes       int64  `json:"store_bytes"`
		ReclaimableBytes int64  `json:"reclaimable_bytes"`
		RemovedEntries   int    `json:"removed_entries"`
	}
	stores := make([]tokenStore, 0, len(plan.Stores))
	for _, store := range plan.Stores {
		if store.ReclaimableBytes <= 0 || store.BlockedReason != "" {
			continue
		}
		stores = append(stores, tokenStore{
			ID: store.ID, Owner: store.Owner, Root: store.Root, Resource: store.Resource,
			StoreBytes: store.StoreBytes, ReclaimableBytes: store.ReclaimableBytes, RemovedEntries: store.RemovedEntries,
		})
	}
	raw, _ := json.Marshal(struct {
		Cache            string       `json:"cache"`
		StoreID          string       `json:"store_id"`
		BudgetBytes      int64        `json:"budget_bytes"`
		ReclaimableBytes int64        `json:"reclaimable_bytes"`
		Stores           []tokenStore `json:"stores"`
	}{Cache: plan.Cache, StoreID: plan.StoreID, BudgetBytes: plan.BudgetBytes, ReclaimableBytes: plan.ReclaimableBytes, Stores: stores})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func receiptPath(root string) string {
	return filepath.Join(filepath.Dir(root), "state", "artifacts", "reclaim-receipts.jsonl")
}

func (s Service) appendReceipt(receipt Receipt) error {
	path := receipt.ReceiptFile
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(append(data, '\n')); err != nil {
		return err
	}
	return nil
}

func directorySize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 || entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		total += info.Size()
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	return total, err
}

// WriteStatusJSON is a small helper for tests and callers that want the
// canonical status document.
func (s Status) WriteStatusJSON(w io.Writer) error {
	return json.NewEncoder(w).Encode(s)
}
