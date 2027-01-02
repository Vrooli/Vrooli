package releaseinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

const (
	RuntimeRemovalSchemaVersion = 1
	runtimeRemovalMarkerName    = "managed-runtime-removal.json"
)

// RuntimeRemovalItem is one line in a managed runtime removal review.
type RuntimeRemovalItem struct {
	Label    string `json:"label"`
	Detail   string `json:"detail"`
	Bytes    uint64 `json:"bytes,omitempty"`
	HasBytes bool   `json:"has_bytes,omitempty"`
}

// RuntimeRemovalPlan is a verified review of the current account's managed
// runtime. It names only exact, authenticated generation directories and the
// receipt that selected them. App data outside those paths is retained.
type RuntimeRemovalPlan struct {
	SchemaVersion  int                  `json:"schema_version"`
	Version        string               `json:"version"`
	Revision       string               `json:"revision"`
	ManifestSHA256 string               `json:"manifest_sha256"`
	PreviousSHA256 string               `json:"previous_sha256,omitempty"`
	BinaryPath     string               `json:"binary_path,omitempty"`
	InstallDir     string               `json:"install_dir"`
	PreviousDir    string               `json:"previous_dir,omitempty"`
	ReceiptPath    string               `json:"receipt_path"`
	Paths          []string             `json:"paths"`
	Goes           []RuntimeRemovalItem `json:"goes"`
	Retained       []RuntimeRemovalItem `json:"retained"`
	RemovedBytes   uint64               `json:"removed_bytes"`
	RetainedBytes  uint64               `json:"retained_bytes"`
	ReviewSHA256   string               `json:"review_sha256"`
	// InProgress is true when a previous attempt stopped partway and the same
	// reviewed plan can be retried.
	InProgress bool `json:"in_progress,omitempty"`
}

// RuntimeRemovalResult is the observed effect of one removal attempt.
type RuntimeRemovalResult struct {
	Plan      RuntimeRemovalPlan   `json:"plan"`
	Removed   []RuntimeRemovalItem `json:"removed"`
	Remaining []RuntimeRemovalItem `json:"remaining"`
	Complete  bool                 `json:"complete"`
	Message   string               `json:"message,omitempty"`
}

type runtimeRemovalMarker struct {
	SchemaVersion  int      `json:"schema_version"`
	Version        string   `json:"version"`
	Revision       string   `json:"revision"`
	ManifestSHA256 string   `json:"manifest_sha256"`
	PreviousSHA256 string   `json:"previous_sha256,omitempty"`
	BinaryPath     string   `json:"binary_path,omitempty"`
	InstallDir     string   `json:"install_dir"`
	PreviousDir    string   `json:"previous_dir,omitempty"`
	ReceiptPath    string   `json:"receipt_path"`
	Paths          []string `json:"paths"`
}

func currentTarget() publicbundle.Target {
	return publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
}

func runtimeRemovalMarkerPath(home string) string {
	return filepath.Join(filepath.Dir(ReceiptPath(home)), runtimeRemovalMarkerName)
}

func runtimeManagedRoot(home string) string {
	return filepath.Join(publicbundle.RuntimeBinDir(home), runtimeDirectory)
}

func runtimeRemovalReview(marker runtimeRemovalMarker) (string, error) {
	marker.SchemaVersion = RuntimeRemovalSchemaVersion
	raw, err := json.Marshal(marker)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func markerFromPlan(plan RuntimeRemovalPlan) runtimeRemovalMarker {
	return runtimeRemovalMarker{
		SchemaVersion: RuntimeRemovalSchemaVersion, Version: plan.Version, Revision: plan.Revision,
		ManifestSHA256: plan.ManifestSHA256, PreviousSHA256: plan.PreviousSHA256,
		BinaryPath: plan.BinaryPath, InstallDir: plan.InstallDir, PreviousDir: plan.PreviousDir,
		ReceiptPath: plan.ReceiptPath, Paths: append([]string(nil), plan.Paths...),
	}
}

func validateMarkerPaths(home string, marker runtimeRemovalMarker) error {
	if marker.SchemaVersion != RuntimeRemovalSchemaVersion {
		return errors.New("unsupported managed runtime removal record")
	}
	if !isHexSHA256(marker.ManifestSHA256) {
		return errors.New("the managed runtime removal record has no valid release identity")
	}
	if marker.ReceiptPath != ReceiptPath(home) || marker.InstallDir == "" || !filepath.IsAbs(marker.InstallDir) || filepath.Clean(marker.InstallDir) != marker.InstallDir {
		return errors.New("the managed runtime removal record does not name this account's installation")
	}
	root := filepath.Dir(marker.InstallDir)
	if !within(marker.InstallDir, home) || filepath.Base(root) != runtimeDirectory || filepath.Base(marker.InstallDir) != marker.ManifestSHA256 {
		return errors.New("the managed runtime removal record points outside the verified managed directory")
	}
	if marker.PreviousSHA256 != "" {
		if !isHexSHA256(marker.PreviousSHA256) || marker.PreviousDir != filepath.Join(root, marker.PreviousSHA256) {
			return errors.New("the managed runtime removal record has an invalid retained generation")
		}
	}
	expected := markerPaths(marker)
	if len(marker.Paths) != len(expected) {
		return errors.New("the managed runtime removal record has an unexpected path set")
	}
	for i := range expected {
		if marker.Paths[i] != expected[i] {
			return errors.New("the managed runtime removal record has an unexpected path set")
		}
	}
	return nil
}

func markerPaths(marker runtimeRemovalMarker) []string {
	paths := make([]string, 0, 3)
	if marker.PreviousDir != "" {
		paths = append(paths, marker.PreviousDir)
	}
	paths = append(paths, marker.InstallDir, marker.ReceiptPath)
	return paths
}

func within(path, root string) bool {
	path, root = filepath.Clean(path), filepath.Clean(root)
	if path == root {
		return true
	}
	return strings.HasPrefix(path, root+string(filepath.Separator))
}

func readRuntimeRemovalMarker(home string) (runtimeRemovalMarker, string, bool, error) {
	path := runtimeRemovalMarkerPath(home)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return runtimeRemovalMarker{}, "", false, nil
	}
	if err != nil {
		return runtimeRemovalMarker{}, "", false, err
	}
	if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
		return runtimeRemovalMarker{}, "", true, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return runtimeRemovalMarker{}, "", true, err
	}
	var marker runtimeRemovalMarker
	if err := json.Unmarshal(raw, &marker); err != nil {
		return runtimeRemovalMarker{}, "", true, fmt.Errorf("decode managed runtime removal record: %w", err)
	}
	digest, err := runtimeRemovalReview(marker)
	if err != nil {
		return runtimeRemovalMarker{}, "", true, err
	}
	return marker, digest, true, nil
}

func planFromMarker(home string, marker runtimeRemovalMarker, review string, inProgress bool) (RuntimeRemovalPlan, error) {
	if err := validateMarkerPaths(home, marker); err != nil {
		return RuntimeRemovalPlan{}, err
	}
	goes := make([]RuntimeRemovalItem, 0, len(marker.Paths))
	var removedBytes uint64
	for _, path := range marker.Paths {
		size := pathSize(path)
		removedBytes += size
		label := "Managed runtime file"
		switch {
		case path == marker.ReceiptPath:
			label = "Installation receipt"
		case path == marker.InstallDir:
			label = "Managed runtime " + marker.Version
		case path == marker.PreviousDir:
			label = "Retained earlier runtime " + filepath.Base(filepath.Dir(path))
		}
		goes = append(goes, RuntimeRemovalItem{Label: label, Detail: path, Bytes: size, HasBytes: size > 0})
	}
	retained := retainedRuntimeData(home, marker.Paths)
	var retainedBytes uint64
	for _, item := range retained {
		retainedBytes += item.Bytes
	}
	return RuntimeRemovalPlan{
		SchemaVersion: RuntimeRemovalSchemaVersion, Version: marker.Version, Revision: marker.Revision,
		ManifestSHA256: marker.ManifestSHA256, PreviousSHA256: marker.PreviousSHA256, BinaryPath: marker.BinaryPath,
		InstallDir: marker.InstallDir, PreviousDir: marker.PreviousDir, ReceiptPath: marker.ReceiptPath,
		Paths: append([]string(nil), marker.Paths...), Goes: goes, Retained: retained,
		RemovedBytes: removedBytes, RetainedBytes: retainedBytes, ReviewSHA256: review,
		InProgress: inProgress,
	}, nil
}

// ReviewRuntimeRemoval verifies the exact managed runtime selected by this
// account, its retained predecessor and that no service/task still uses it.
// It returns a stable review digest and removes nothing.
func ReviewRuntimeRemoval(ctx context.Context, home string) (RuntimeRemovalPlan, error) {
	return reviewRuntimeRemoval(ctx, home, currentTarget(), installtrust.ReleasePublicKey())
}

func reviewRuntimeRemoval(ctx context.Context, home string, target publicbundle.Target, anchor []byte) (RuntimeRemovalPlan, error) {
	if !publicbundle.RuntimeTarget(target) {
		return RuntimeRemovalPlan{}, errors.New("managed runtime removal is only supported for a verified managed target")
	}
	if marker, review, found, err := readRuntimeRemovalMarker(home); err != nil {
		return RuntimeRemovalPlan{}, err
	} else if found {
		if err := validateMarkerPaths(home, marker); err != nil {
			return RuntimeRemovalPlan{}, err
		}
		receipt, managed, err := ReadReceipt(home)
		if err != nil {
			return RuntimeRemovalPlan{}, err
		}
		if managed {
			if receipt.Runtime == nil || receipt.Runtime.ManifestSHA256 != marker.ManifestSHA256 || receipt.Runtime.PreviousSHA256 != marker.PreviousSHA256 {
				return RuntimeRemovalPlan{}, errors.New("the managed runtime changed after removal started. Review it again")
			}
			if err := validateRuntimeRecord(home, receipt, target, anchor); err != nil {
				return RuntimeRemovalPlan{}, err
			}
		}
		return planFromMarker(home, marker, review, true)
	}
	if _, err := os.Lstat(repocontract.SourceRootPointerPath(home)); err == nil {
		return RuntimeRemovalPlan{}, errors.New("this account has a source installation separate from the managed runtime; keep it separate and do not remove it here")
	} else if !errors.Is(err, os.ErrNotExist) {
		return RuntimeRemovalPlan{}, err
	}
	receipt, found, err := runtimeRecord(home, target, anchor)
	if err != nil {
		return RuntimeRemovalPlan{}, err
	}
	if !found {
		return RuntimeRemovalPlan{}, errors.New("this account has no managed runtime selection")
	}
	if executable, err := os.Executable(); err == nil && within(executable, receipt.InstallDir) {
		return RuntimeRemovalPlan{}, errors.New("the managed runtime is running this program; close it before removing the runtime")
	}
	release, err := readGeneration(ctx, receipt.InstallDir, receipt.Runtime.ManifestSHA256, target, anchor)
	if err != nil {
		return RuntimeRemovalPlan{}, fmt.Errorf("the installed managed runtime is missing or changed; repair it before removal: %w", err)
	}
	if err := release.checkDetached(home); err != nil {
		return RuntimeRemovalPlan{}, fmt.Errorf("the managed runtime is still in use. Stop or disconnect its installed service or Bridge task through its owner first: %w", err)
	}
	previousDir := ""
	if receipt.Runtime.PreviousSHA256 != "" {
		base := filepath.Dir(filepath.Dir(receipt.InstallDir))
		previousDir = filepath.Join(base, runtimeDirectory, receipt.Runtime.PreviousSHA256)
		if _, err := readGeneration(ctx, previousDir, receipt.Runtime.PreviousSHA256, target, anchor); err != nil {
			return RuntimeRemovalPlan{}, fmt.Errorf("the retained earlier release is missing or changed; cannot safely remove the managed runtime: %w", err)
		}
	}
	marker := runtimeRemovalMarker{
		SchemaVersion: RuntimeRemovalSchemaVersion, Version: receipt.Version, Revision: receipt.Revision,
		ManifestSHA256: receipt.Runtime.ManifestSHA256, PreviousSHA256: receipt.Runtime.PreviousSHA256,
		BinaryPath: receipt.BinaryPath, InstallDir: receipt.InstallDir, PreviousDir: previousDir,
		ReceiptPath: ReceiptPath(home),
	}
	marker.Paths = markerPaths(marker)
	review, err := runtimeRemovalReview(marker)
	if err != nil {
		return RuntimeRemovalPlan{}, err
	}
	return planFromMarker(home, marker, review, true)
}

// ConfirmRuntimeRemoval removes only the reviewed generation directories and
// receipt after re-verifying the exact plan. A private marker lets a partial
// failure be retried with the same review digest.
func ConfirmRuntimeRemoval(ctx context.Context, home, review string) (RuntimeRemovalResult, error) {
	return confirmRuntimeRemoval(ctx, home, review, currentTarget(), installtrust.ReleasePublicKey(), nil)
}

func confirmRuntimeRemoval(ctx context.Context, home, review string, target publicbundle.Target, anchor []byte, remove func(string) error) (RuntimeRemovalResult, error) {
	review = strings.TrimSpace(review)
	if !isHexSHA256(review) {
		return RuntimeRemovalResult{}, errors.New("a valid reviewed removal digest is required")
	}
	unlock, err := runtimeLock(ctx, home)
	if err != nil {
		return RuntimeRemovalResult{}, err
	}
	defer unlock()
	plan, err := reviewRuntimeRemoval(ctx, home, target, anchor)
	if err != nil {
		return RuntimeRemovalResult{}, err
	}
	if plan.ReviewSHA256 != review {
		return RuntimeRemovalResult{}, errors.New("the managed runtime or its retained release changed. Review the removal again")
	}
	marker := markerFromPlan(plan)
	if err := writeRuntimeRemovalMarker(home, marker); err != nil {
		return RuntimeRemovalResult{}, err
	}
	if remove == nil {
		remove = os.RemoveAll
	}
	result := RuntimeRemovalResult{Plan: plan}
	for _, path := range plan.Paths {
		if err := ctx.Err(); err != nil {
			result.Message = "Removal stopped before every path was observed gone. Try the same review again."
			break
		}
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			continue
		} else if statErr != nil {
			result.Message = "Could not inspect " + path + ": " + statErr.Error()
			break
		}
		if err := remove(path); err != nil {
			result.Message = "Removal stopped partway at " + filepath.Base(path) + ". Close programs using it and retry the same review. " + err.Error()
			break
		}
	}
	observed, err := VerifyRuntimeRemoval(ctx, home, plan)
	if err != nil {
		return RuntimeRemovalResult{}, err
	}
	observed.Plan = plan
	if result.Message != "" && len(observed.Remaining) > 0 {
		observed.Message = result.Message
	}
	if len(observed.Remaining) == 0 {
		if err := cliinstall.ForgetInstallEntriesUnder(home, plan.Paths...); err != nil {
			observed.Complete = false
			observed.Remaining = append(observed.Remaining, RuntimeRemovalItem{Label: "Ownership record update", Detail: filepath.Dir(plan.ReceiptPath), Bytes: 0, HasBytes: false})
			observed.Message = "The runtime files are gone but the ownership record could not be updated. Retry the same review: " + err.Error()
			return observed, nil
		}
		markerPath := runtimeRemovalMarkerPath(home)
		if err := os.Remove(markerPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			observed.Complete = false
			observed.Remaining = append(observed.Remaining, RuntimeRemovalItem{Label: "Removal record", Detail: markerPath})
			observed.Message = "The runtime is gone but its temporary removal record could not be cleared. Retry the same review: " + err.Error()
			return observed, nil
		}
		observed.Complete = true
		if observed.Message == "" {
			observed.Message = "Removed the verified managed runtime and kept your apps' data."
		}
	} else if observed.Message == "" {
		observed.Message = "Removal stopped before every reviewed path was observed gone. Retry the same review after closing programs that use it."
	}
	return observed, nil
}

// VerifyRuntimeRemoval observes whether every reviewed path is absent. It
// removes nothing.
func VerifyRuntimeRemoval(_ context.Context, _ string, plan RuntimeRemovalPlan) (RuntimeRemovalResult, error) {
	if len(plan.Paths) == 0 {
		return RuntimeRemovalResult{}, errors.New("a reviewed managed runtime removal plan is required")
	}
	byPath := make(map[string]RuntimeRemovalItem, len(plan.Goes))
	for _, item := range plan.Goes {
		byPath[item.Detail] = item
	}
	result := RuntimeRemovalResult{Plan: plan}
	for _, path := range plan.Paths {
		item, ok := byPath[path]
		if !ok {
			item = RuntimeRemovalItem{Label: "Managed runtime path", Detail: path}
		}
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			result.Removed = append(result.Removed, item)
		} else {
			result.Remaining = append(result.Remaining, item)
		}
	}
	result.Complete = len(result.Remaining) == 0
	return result, nil
}

// RuntimeRemovalAvailable reports whether the managed runtime can be reviewed
// for removal. It is used to explain the available choice without mutating.
func RuntimeRemovalAvailable(ctx context.Context, home string) (bool, string, error) {
	plan, err := ReviewRuntimeRemoval(ctx, home)
	if err != nil {
		return false, err.Error(), nil
	}
	return len(plan.Paths) > 0, "", nil
}

func writeRuntimeRemovalMarker(home string, marker runtimeRemovalMarker) error {
	path := runtimeRemovalMarkerPath(home)
	if err := checkRuntimePath(filepath.Dir(path)); err != nil {
		return err
	}
	if err := config.EnsurePrivateDirectory(filepath.Dir(path), config.PrivatePathPolicy{}); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return err
	}
	return config.WritePrivateFileDurable(path, append(raw, '\n'), 0600, config.PrivatePathPolicy{})
}

func pathSize(path string) uint64 {
	info, err := os.Lstat(path)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		if info.Mode().IsRegular() {
			return uint64(info.Size())
		}
		return 0
	}
	var total uint64
	_ = filepath.WalkDir(path, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return nil
		}
		if info, err := os.Lstat(current); err == nil && info.Mode().IsRegular() {
			total += uint64(info.Size())
		}
		return nil
	})
	return total
}

func retainedRuntimeData(home string, removing []string) []RuntimeRemovalItem {
	keys := []string{
		repocontract.HomeKeyApps, repocontract.HomeKeyData, repocontract.HomeKeyBackups,
		repocontract.HomeKeyPlans, repocontract.HomeKeyPlanArtifacts, repocontract.HomeKeyPortfolio,
		repocontract.HomeKeyResearch, repocontract.HomeKeyEvidence, repocontract.HomeKeyConfig,
		repocontract.HomeKeySecrets, repocontract.HomeKeySecretsEnc, repocontract.HomeKeySecretsKey,
	}
	entries, err := repocontract.RuntimeHomeEntries(home)
	if err == nil {
		wanted := make(map[string]bool, len(keys))
		for _, key := range keys {
			wanted[key] = true
		}
		var items []RuntimeRemovalItem
		for _, entry := range entries {
			if !wanted[entry.Key] {
				continue
			}
			if overlapsRemoval(entry.AbsPath, removing) {
				continue
			}
			size := pathSize(entry.AbsPath)
			if size == 0 {
				if _, statErr := os.Lstat(entry.AbsPath); errors.Is(statErr, os.ErrNotExist) {
					continue
				}
			}
			items = append(items, RuntimeRemovalItem{Label: "Your work and keys", Detail: entry.AbsPath, Bytes: size, HasBytes: true})
		}
		return items
	}
	var items []RuntimeRemovalItem
	base := filepath.Dir(ReceiptPath(home))
	for _, key := range keys {
		path := filepath.Join(base, key)
		if overlapsRemoval(path, removing) {
			continue
		}
		if _, statErr := os.Lstat(path); statErr != nil {
			continue
		}
		size := pathSize(path)
		items = append(items, RuntimeRemovalItem{Label: "Your work and keys", Detail: path, Bytes: size, HasBytes: true})
	}
	return items
}

func overlapsRemoval(path string, removing []string) bool {
	for _, root := range removing {
		if within(path, root) || within(root, path) {
			return true
		}
	}
	return false
}
