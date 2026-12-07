package sourceexport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

type ChangeKind string

const (
	ChangeAdd       ChangeKind = "add"
	ChangeIdentical ChangeKind = "identical"
	ChangeConflict  ChangeKind = "conflict"
)

type PlannedFile struct {
	Path           string     `json:"path"`
	Kind           ChangeKind `json:"kind"`
	SHA256         string     `json:"sha256"`
	Mode           uint32     `json:"mode"`
	SizeBytes      int64      `json:"size_bytes"`
	PreimageSHA256 string     `json:"preimage_sha256,omitempty"`
	PreimageMode   uint32     `json:"preimage_mode,omitempty"`
}

type DestinationPlan struct {
	TargetIdentity string        `json:"target_identity"`
	Prefix         string        `json:"prefix"`
	Files          []PlannedFile `json:"files"`
	Digest         string        `json:"digest"`
	AddCount       int           `json:"add_count"`
	SameCount      int           `json:"same_count"`
	ConflictCount  int           `json:"conflict_count"`
}

// BuildDestinationPlan is read-only. It binds every source path to the exact
// destination preimage observed during planning and refuses symlink traversal.
func BuildDestinationPlan(targetIdentity, repoRoot, prefix, sourceRoot string, files []ExtractedFile) (DestinationPlan, error) {
	plan := DestinationPlan{TargetIdentity: strings.TrimSpace(targetIdentity), Prefix: filepath.ToSlash(filepath.Clean(prefix))}
	if plan.TargetIdentity == "" {
		return plan, fmt.Errorf("stable destination repository and worktree identity are required")
	}
	if prefix == "" {
		plan.Prefix = ""
	} else if err := validateTargetPath(prefix, true); err != nil {
		return plan, err
	}
	if strings.TrimSpace(repoRoot) == "" || strings.TrimSpace(sourceRoot) == "" {
		return plan, fmt.Errorf("target repository and verified source root are required")
	}
	rootInfo, err := os.Lstat(repoRoot)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return plan, fmt.Errorf("target repository root is unavailable or unsafe")
	}
	canonicalRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return plan, fmt.Errorf("resolve target repository root: %w", err)
	}
	casePaths := make(map[string]string, len(files))
	for _, file := range files {
		if err := validateTargetPath(file.Path, false); err != nil {
			return plan, err
		}
		folded := strings.ToLower(file.Path)
		if prior, exists := casePaths[folded]; exists && prior != file.Path {
			return plan, fmt.Errorf("case-colliding source paths %q and %q", prior, file.Path)
		}
		casePaths[folded] = file.Path
		if file.Mode&^uint32(0o777) != 0 || file.SizeBytes < 0 || strings.TrimSpace(file.SHA256) == "" {
			return plan, fmt.Errorf("verified source manifest contains invalid entry %q", file.Path)
		}
		sourcePath := filepath.Join(sourceRoot, filepath.FromSlash(file.Path))
		actualDigest, actualSize, actualMode, err := digestRegularFile(sourcePath, sourceRoot)
		if err != nil {
			return plan, fmt.Errorf("read verified source file %q: %w", file.Path, err)
		}
		if actualDigest != file.SHA256 || actualSize != file.SizeBytes || actualMode != file.Mode {
			return plan, fmt.Errorf("private source snapshot changed after verification: %q", file.Path)
		}
		relative := filepath.ToSlash(filepath.Join(filepath.FromSlash(plan.Prefix), filepath.FromSlash(file.Path)))
		targetPath := filepath.Join(canonicalRoot, filepath.FromSlash(relative))
		kind, preimageDigest, preimageMode, inspectErr := inspectTarget(canonicalRoot, targetPath, relative, file)
		if inspectErr != nil {
			return plan, inspectErr
		}
		planned := PlannedFile{Path: relative, Kind: kind, SHA256: file.SHA256, Mode: file.Mode, SizeBytes: file.SizeBytes, PreimageSHA256: preimageDigest, PreimageMode: preimageMode}
		plan.Files = append(plan.Files, planned)
		switch kind {
		case ChangeAdd:
			plan.AddCount++
		case ChangeIdentical:
			plan.SameCount++
		case ChangeConflict:
			plan.ConflictCount++
		}
	}
	sort.Slice(plan.Files, func(i, j int) bool { return plan.Files[i].Path < plan.Files[j].Path })
	identity, err := json.Marshal(struct {
		TargetIdentity string        `json:"target_identity"`
		Prefix         string        `json:"prefix"`
		Files          []PlannedFile `json:"files"`
	}{TargetIdentity: plan.TargetIdentity, Prefix: plan.Prefix, Files: plan.Files})
	if err != nil {
		return DestinationPlan{}, err
	}
	sum := sha256.Sum256(identity)
	plan.Digest = "sha256:" + hex.EncodeToString(sum[:])
	return plan, nil
}

func inspectTarget(root, target, relative string, expected ExtractedFile) (ChangeKind, string, uint32, error) {
	parts := strings.Split(relative, "/")
	current := root
	for i, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return ChangeAdd, "", 0, nil
		}
		if err != nil {
			return "", "", 0, fmt.Errorf("inspect target path %q: %w", relative, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", "", 0, fmt.Errorf("target path %q traverses a symbolic link", relative)
		}
		if i < len(parts)-1 && !info.IsDir() {
			return "", "", 0, fmt.Errorf("target parent for %q is not a directory", relative)
		}
		if i == len(parts)-1 {
			if !info.Mode().IsRegular() {
				return "", "", 0, fmt.Errorf("target path %q is not a regular file", relative)
			}
			digest, size, mode, err := digestRegularFile(target, root)
			if err != nil {
				return "", "", 0, fmt.Errorf("read target path %q: %w", relative, err)
			}
			if digest == expected.SHA256 && size == expected.SizeBytes && mode == expected.Mode {
				return ChangeIdentical, digest, mode, nil
			}
			return ChangeConflict, digest, mode, nil
		}
	}
	return ChangeAdd, "", 0, nil
}

func digestRegularFile(fullPath, allowedRoot string) (string, int64, uint32, error) {
	before, err := os.Lstat(fullPath)
	if err != nil || !before.Mode().IsRegular() || before.Mode()&os.ModeSymlink != 0 {
		return "", 0, 0, fmt.Errorf("path is not a regular file")
	}
	canonicalRoot, err := filepath.EvalSymlinks(allowedRoot)
	if err != nil {
		return "", 0, 0, err
	}
	canonicalPath, err := filepath.EvalSymlinks(fullPath)
	if err != nil {
		return "", 0, 0, err
	}
	rel, err := filepath.Rel(canonicalRoot, canonicalPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", 0, 0, fmt.Errorf("path escapes its allowed root")
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return "", 0, 0, err
	}
	opened, statErr := f.Stat()
	current, lstatErr := os.Lstat(fullPath)
	if statErr != nil || lstatErr != nil {
		_ = f.Close()
		return "", 0, 0, fmt.Errorf("file changed while being opened")
	}
	if !os.SameFile(before, opened) || !os.SameFile(current, opened) || !opened.Mode().IsRegular() {
		_ = f.Close()
		return "", 0, 0, fmt.Errorf("file changed while being opened")
	}
	h := sha256.New()
	limited := io.LimitReader(f, MaxUncompressedBytes+1)
	size, copyErr := io.Copy(h, limited)
	closeErr := f.Close()
	if copyErr != nil {
		return "", 0, 0, copyErr
	}
	if closeErr != nil {
		return "", 0, 0, closeErr
	}
	if size > MaxUncompressedBytes {
		return "", 0, 0, fmt.Errorf("file exceeds verification size limit")
	}
	return hex.EncodeToString(h.Sum(nil)), size, uint32(opened.Mode().Perm()), nil
}

func validateTargetPath(value string, allowEmpty bool) error {
	if value == "" && allowEmpty {
		return nil
	}
	if value == "" || strings.ContainsRune(value, '\\') || strings.ContainsRune(value, '\x00') || strings.Contains(value, ":") || path.IsAbs(value) || path.Clean(value) != value || value == "." || value == ".." || strings.HasPrefix(value, "../") {
		return fmt.Errorf("unsafe repository-relative target path %q", value)
	}
	return nil
}
