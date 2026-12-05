package variantjobs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	llamaCPPSourceRepo          = "https://github.com/ggml-org/llama.cpp"
	llamaCPPBuildOptions        = "GGML_CUDA=OFF;GGML_HIP=OFF;GGML_VULKAN=OFF;GGML_SYCL=OFF;LLAMA_BUILD_SERVER=ON;LLAMA_BUILD_TESTS=ON;CMAKE_BUILD_TYPE=Release"
	maxManagedBuildReceiptBytes = 8 << 20
)

type managedBuildReceipt struct {
	Schema       string                `json:"schema"`
	Status       string                `json:"status"`
	SourceRepo   string                `json:"source_repo"`
	SourceCommit string                `json:"source_commit"`
	SourceTree   string                `json:"source_tree"`
	SourceClean  bool                  `json:"source_clean"`
	BuildOptions string                `json:"build_options"`
	BinaryPath   string                `json:"binary_path"`
	DiskJob      managedDiskJobRef     `json:"disk_job"`
	Tools        []managedBuildToolRef `json:"tools"`
}

type managedDiskJobRef struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type managedBuildToolRef struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	SHA256       string `json:"sha256"`
	Bytes        int64  `json:"bytes"`
	SourceRepo   string `json:"source_repo"`
	SourceCommit string `json:"source_commit"`
	BuildOptions string `json:"build_options"`
}

// VerifyManagedToolPin verifies the specific llama.cpp transform tool against
// the resource-owned active build receipt and then rehashes the binary. It is
// read-only and never invokes the executable. Call it at plan admission and
// again immediately before any future transform execution.
func VerifyManagedToolPin(pin ToolPin, resourceDataDir string) error {
	if pin.Name != "llama-quantize" {
		return errors.New("managed llama.cpp tool receipt verifier only accepts llama-quantize")
	}
	if strings.TrimSpace(resourceDataDir) == "" {
		return errors.New("resource data directory is required to verify the managed quantizer")
	}
	root, err := filepath.Abs(resourceDataDir)
	if err != nil || filepath.Clean(root) != root {
		return errors.New("resource data directory must resolve to an absolute canonical path")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("resource data directory must be a real directory")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil || resolvedRoot != root {
		return errors.New("resource data directory cannot resolve through a symlink")
	}
	receiptPath := filepath.Join(root, "runtime", "active-build.json")
	resolvedReceipt, err := filepath.EvalSymlinks(receiptPath)
	if err != nil || resolvedReceipt != receiptPath {
		return errors.New("managed active-build receipt path cannot resolve through a symlink")
	}
	if pin.BuildReceiptRef != receiptPath || !canonicalAbsRef(pin.BuildReceiptRef) || !validDigest(pin.BuildReceiptSHA) {
		return errors.New("quantizer build receipt must be the digest-pinned resource runtime active-build.json")
	}
	receiptBytes, receiptSHA, err := readBoundedReceipt(receiptPath)
	if err != nil {
		return fmt.Errorf("read managed llama.cpp active-build receipt: %w", err)
	}
	if receiptSHA != pin.BuildReceiptSHA {
		return errors.New("managed llama.cpp active-build receipt digest changed since plan creation")
	}
	var receipt managedBuildReceipt
	if err := json.Unmarshal(receiptBytes, &receipt); err != nil {
		return fmt.Errorf("decode managed llama.cpp active-build receipt: %w", err)
	}
	if receipt.Schema != "llama-cpp-server.runtime-build/v1" || receipt.Status != "ready" || receipt.SourceRepo != pin.SourceRepo || receipt.SourceRepo != llamaCPPSourceRepo || receipt.SourceCommit != pin.Revision || !isImmutableRevision(receipt.SourceTree) || !receipt.SourceClean || receipt.BuildOptions != pin.BuildOptions || receipt.BuildOptions != llamaCPPBuildOptions || receipt.DiskJob.ID == "" || receipt.DiskJob.Status != "completed" {
		return errors.New("managed llama.cpp build receipt does not match the quantizer plan's source repository, revision, and build options")
	}
	var matches []managedBuildToolRef
	for _, tool := range receipt.Tools {
		if tool.Name == pin.Name {
			matches = append(matches, tool)
		}
	}
	if len(matches) != 1 {
		return fmt.Errorf("managed llama.cpp active-build receipt must contain exactly one %s tool entry", pin.Name)
	}
	tool := matches[0]
	if tool.Path != pin.BinaryPath || tool.SHA256 != pin.BinarySHA256 || tool.Bytes != pin.BinaryBytes || tool.SourceRepo != receipt.SourceRepo || tool.SourceCommit != receipt.SourceCommit || tool.BuildOptions != receipt.BuildOptions {
		return errors.New("managed quantizer entry does not match the pinned path, digest, size, source, and build options")
	}
	if !canonicalAbsRef(tool.Path) || filepath.Base(tool.Path) != "llama-quantize" || tool.Path == receipt.BinaryPath || !validDigest(tool.SHA256) || tool.Bytes <= 0 {
		return errors.New("managed quantizer entry has an invalid path, digest, or byte count")
	}
	buildsRoot := filepath.Join(root, "runtime", "builds")
	if !pathWithin(buildsRoot, tool.Path) {
		return errors.New("managed quantizer path is outside the resource-owned runtime build root")
	}
	resolvedBuildsRoot, err := filepath.EvalSymlinks(buildsRoot)
	if err != nil || resolvedBuildsRoot != buildsRoot {
		return errors.New("resource-owned runtime build root cannot resolve through a symlink")
	}
	resolvedTool, err := filepath.EvalSymlinks(tool.Path)
	if err != nil || resolvedTool != tool.Path {
		return errors.New("managed quantizer path cannot resolve through a symlink")
	}
	actualSHA, actualBytes, err := hashRegularFile(tool.Path)
	if err != nil {
		return fmt.Errorf("verify managed quantizer binary: %w", err)
	}
	if actualSHA != pin.BinarySHA256 || actualBytes != pin.BinaryBytes {
		return errors.New("managed quantizer binary digest or byte count changed since plan creation")
	}
	return nil
}

// VerifyPlanToolBuildReceipts verifies each transform tool whose owner contract
// is implemented here. Unknown engine owners remain pinned by their declared
// revision and binary digest but are not executable through this verifier.
func VerifyPlanToolBuildReceipts(plan Plan, resourceDataDir string) error {
	for _, step := range plan.Steps {
		if step.Operation != "quantize" {
			continue
		}
		if step.Tool.Name != "llama-quantize" {
			return fmt.Errorf("quantize step %q has no managed llama-quantize owner contract", step.ID)
		}
		if err := VerifyManagedToolPin(step.Tool, resourceDataDir); err != nil {
			return fmt.Errorf("verify quantize step %q tool identity: %w", step.ID, err)
		}
	}
	return nil
}

func readBoundedReceipt(path string) ([]byte, string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() > maxManagedBuildReceiptBytes {
		return nil, "", errors.New("build receipt must be a bounded regular non-symlink file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, "", errors.New("build receipt changed while opening")
	}
	body, err := io.ReadAll(io.LimitReader(f, maxManagedBuildReceiptBytes+1))
	if err != nil || len(body) > maxManagedBuildReceiptBytes {
		return nil, "", errors.New("build receipt read failed or exceeded the size limit")
	}
	named, err := os.Lstat(path)
	if err != nil || !os.SameFile(opened, named) || named.Mode()&os.ModeSymlink != 0 {
		return nil, "", errors.New("build receipt changed while reading")
	}
	digest := sha256.Sum256(body)
	return body, hex.EncodeToString(digest[:]), nil
}

func hashRegularFile(path string) (string, int64, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 {
		return "", 0, errors.New("managed executable must be a non-empty regular non-symlink file")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", 0, errors.New("managed executable changed while opening")
	}
	hash := sha256.New()
	bytes, err := io.Copy(hash, f)
	if err != nil {
		return "", 0, err
	}
	named, err := os.Lstat(path)
	if err != nil || !os.SameFile(opened, named) || named.Mode()&os.ModeSymlink != 0 {
		return "", 0, errors.New("managed executable changed while reading")
	}
	return hex.EncodeToString(hash.Sum(nil)), bytes, nil
}

func pathWithin(root, path string) bool {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	pathAbs, err := filepath.Abs(path)
	if err != nil || filepath.Clean(pathAbs) != pathAbs {
		return false
	}
	relative, err := filepath.Rel(rootAbs, pathAbs)
	return err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
