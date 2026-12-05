// Package diff provides diff generation and patch application for sandboxes.
//
// # External Command Dependencies
//
// This package relies on external commands for diff generation and patch application:
//
//   - diff: Used for generating unified diffs of modified files (GNU diffutils).
//     Invoked via process.Starter.
//     Required for modified file comparisons.
//
//   - git: Used for binary diff generation and patch application.
//     Invoked via process.Starter.
//     Binary patches also use git apply outside a git repository.
//
//   - patch: Fallback for patch application in non-git directories.
//     Invoked via process.Starter.
//     Used when target is not a git repository.
//
// # Error Handling
//
// When external commands fail, errors include:
//   - The command that was run
//   - The exit code
//   - Stderr output for debugging
//
// # Binary File Handling
//
// Binary files are detected by checking for null bytes in the first 8KB.
// Regular binary files carry Git binary patches, including original and new
// blob identities, so review, application and retained archives use exact bytes.
//
// # Assumptions
//
//   - These commands are available in the system PATH
//   - The 'diff' command follows GNU diff behavior (exit code 1 = files differ)
//   - File paths do not contain newlines or special characters that would
//     break the diff format
package diff

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/types"
)

// GeneratorConfig holds configuration for diff generation.
type GeneratorConfig struct {
	// BinaryDetectionThreshold is the number of bytes to scan for binary detection.
	// Default: 8000
	BinaryDetectionThreshold int
}

// GenerateOptions controls diff generation behavior.
type GenerateOptions struct {
	// PathPrefix is prepended to all file paths in the diff output.
	// This is used when the sandbox scope is a subdirectory of the project root,
	// ensuring paths in the diff are project-relative for correct git apply.
	// Example: if scope is "/project/src/app" and project root is "/project",
	// PathPrefix should be "src/app" so "file.go" becomes "src/app/file.go".
	PathPrefix string
	// MaxPatchBytes bounds aggregate retained output. Zero preserves the normal
	// unbounded diff interface; retained review capture supplies a hard limit.
	MaxPatchBytes int64
}

// DefaultGeneratorConfig returns sensible defaults.
func DefaultGeneratorConfig() GeneratorConfig {
	return GeneratorConfig{
		BinaryDetectionThreshold: 8000,
	}
}

// Generator creates unified diffs from sandbox changes.
type Generator struct {
	config GeneratorConfig
	runner CommandRunner
}

// NewGenerator creates a new diff generator with default config and a
// CommandRunner backed by the supplied process.Starter.
func NewGenerator(starter process.Starter) *Generator {
	return &Generator{
		config: DefaultGeneratorConfig(),
		runner: NewExecCommandRunner(starter),
	}
}

// NewGeneratorWithConfig creates a new diff generator with custom config
// and a CommandRunner backed by the supplied process.Starter.
func NewGeneratorWithConfig(cfg GeneratorConfig, starter process.Starter) *Generator {
	if cfg.BinaryDetectionThreshold <= 0 {
		cfg.BinaryDetectionThreshold = 8000
	}
	return &Generator{
		config: cfg,
		runner: NewExecCommandRunner(starter),
	}
}

// NewGeneratorWithRunner creates a diff generator with a custom command runner.
// This is the primary seam for test isolation - inject a MockCommandRunner
// to test diff generation without executing real commands.
func NewGeneratorWithRunner(runner CommandRunner) *Generator {
	return &Generator{
		config: DefaultGeneratorConfig(),
		runner: runner,
	}
}

// NewGeneratorWithConfigAndRunner creates a diff generator with custom config and runner.
func NewGeneratorWithConfigAndRunner(cfg GeneratorConfig, runner CommandRunner) *Generator {
	if cfg.BinaryDetectionThreshold <= 0 {
		cfg.BinaryDetectionThreshold = 8000
	}
	return &Generator{
		config: cfg,
		runner: runner,
	}
}

// GenerateDiff creates a unified diff for all changes in a sandbox.
//
// # Preconditions
//
//   - s.UpperDir and s.LowerDir must be set (non-empty)
//   - UpperDir must exist (contains the changes)
//   - LowerDir must exist (contains the originals for comparison)
//
// # Options
//
// The opts parameter controls diff generation behavior. Pass nil for defaults.
// Use opts.PathPrefix when the sandbox scope is a subdirectory of the project root,
// to ensure diff paths are project-relative for correct git apply.
//
// # Assumptions Guarded
//
// This function validates its preconditions and returns clear errors if they
// are not met, rather than failing with confusing filesystem errors.
func (g *Generator) GenerateDiff(ctx context.Context, s *types.Sandbox, changes []*types.FileChange, opts *GenerateOptions) (*types.DiffResult, error) {
	// ASSUMPTION: Paths are initialized
	// GUARD: Check for empty strings with clear message
	if s.UpperDir == "" {
		return nil, fmt.Errorf("sandbox upper directory path is empty (sandbox not properly initialized)")
	}
	if s.LowerDir == "" {
		return nil, fmt.Errorf("sandbox lower directory path is empty (sandbox not properly initialized)")
	}

	// ASSUMPTION: Directories actually exist
	// GUARD: Check filesystem to catch cleanup races or configuration errors
	if _, err := os.Stat(s.UpperDir); os.IsNotExist(err) {
		return nil, fmt.Errorf("sandbox upper directory does not exist: %s (sandbox may have been cleaned up)", s.UpperDir)
	}
	if _, err := os.Stat(s.LowerDir); os.IsNotExist(err) {
		return nil, fmt.Errorf("sandbox lower directory does not exist: %s (project root may have moved)", s.LowerDir)
	}

	// Extract path prefix (empty string if opts is nil)
	pathPrefix := ""
	if opts != nil {
		pathPrefix = opts.PathPrefix
	}

	// Sort changes for stable output
	sortedChanges := make([]*types.FileChange, len(changes))
	copy(sortedChanges, changes)
	sort.Slice(sortedChanges, func(i, j int) bool {
		return sortedChanges[i].FilePath < sortedChanges[j].FilePath
	})

	var diffBuilder strings.Builder
	var added, deleted, modified int
	var totalBytes int64

	for _, change := range sortedChanges {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		totalBytes += change.FileSize
		var fileDiff string
		var err error
		switch change.ChangeType {
		case types.ChangeTypeAdded:
			added++
			fileDiff, err = g.diffNewFile(ctx, s.UpperDir, change.FilePath, pathPrefix)
			if err != nil {
				return nil, fmt.Errorf("failed to diff new file %s: %w", change.FilePath, err)
			}

		case types.ChangeTypeDeleted:
			deleted++
			fileDiff, err = g.diffDeletedFile(ctx, s.LowerDir, change.FilePath, pathPrefix)
			if err != nil {
				return nil, fmt.Errorf("failed to diff deleted file %s: %w", change.FilePath, err)
			}

		case types.ChangeTypeModified:
			modified++
			fileDiff, err = g.diffModifiedFile(ctx, s.LowerDir, s.UpperDir, change.FilePath, pathPrefix)
			if err != nil {
				return nil, fmt.Errorf("failed to diff modified file %s: %w", change.FilePath, err)
			}
		}
		if opts != nil && opts.MaxPatchBytes > 0 && int64(diffBuilder.Len())+int64(len(fileDiff)) > opts.MaxPatchBytes {
			return nil, fmt.Errorf("diff exceeds %d-byte limit", opts.MaxPatchBytes)
		}
		diffBuilder.WriteString(fileDiff)
	}

	unified := diffBuilder.String()
	linesAdded, linesRemoved := countUnifiedDiffLines(unified)

	// Generated is left as the zero value here. The caller (Service,
	// using its injected clock) stamps it before returning the result
	// to API consumers. Keeping the diff package clock-free keeps it a
	// pure data-shaping module that tests can exercise without a clock.
	return &types.DiffResult{
		SandboxID:   s.ID,
		Files:       sortedChanges,
		UnifiedDiff: unified,
		PatchSHA256: HashPatch(unified),
		Stats: types.DiffStats{
			FilesChanged:  added + modified + deleted,
			FilesAdded:    added,
			FilesModified: modified,
			FilesDeleted:  deleted,
			LinesAdded:    linesAdded,
			LinesRemoved:  linesRemoved,
			TotalBytes:    totalBytes,
		},
	}, nil
}

// HashPatch identifies exactly the bytes reviewed/applied, including an empty patch.
// It does not identify unchanged source files or certify a frozen workspace.
func HashPatch(patch string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(patch)))
}

// countUnifiedDiffLines counts added/removed content lines in a unified diff,
// excluding the `+++`/`---` file headers.
func countUnifiedDiffLines(unified string) (added, removed int) {
	for _, line := range strings.Split(unified, "\n") {
		if len(line) == 0 {
			continue
		}
		switch line[0] {
		case '+':
			if strings.HasPrefix(line, "+++") {
				continue
			}
			added++
		case '-':
			if strings.HasPrefix(line, "---") {
				continue
			}
			removed++
		}
	}
	return added, removed
}

// diffNewFile generates a diff for a newly added file.
// relPath is the scope-relative path (used for file operations).
// pathPrefix is prepended to create project-relative paths (used in diff headers).
func (g *Generator) diffNewFile(ctx context.Context, upperDir, relPath, pathPrefix string) (string, error) {
	// Compute the project-relative path for diff headers
	diffPath := relPath
	if pathPrefix != "" {
		diffPath = filepath.ToSlash(filepath.Join(pathPrefix, relPath))
	}

	// Check if it's a directory
	content, info, err := ReadFileBytes(upperDir, relPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", err
		}
		return "", err
	}

	if info.IsDir() {
		return fmt.Sprintf("diff --git a/%s b/%s\nnew file mode %06o\n--- /dev/null\n+++ b/%s\n",
			diffPath, diffPath, gitFileMode(info), diffPath), nil
	}

	if isSpecialFile(info) {
		return fmt.Sprintf("diff --git a/%s b/%s\nnew file mode %06o\nBinary file %s\n",
			diffPath, diffPath, gitFileMode(info), diffPath), nil
	}

	// Check if binary
	if g.isBinary(content) {
		stagedPath, cleanup, err := stageDiffContent(content, info.Mode())
		if err != nil {
			return "", err
		}
		defer cleanup()
		return g.diffBinaryFile(ctx, os.DevNull, stagedPath, diffPath)
	}

	// Create unified diff header
	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("diff --git a/%s b/%s\n", diffPath, diffPath))
	builder.WriteString(fmt.Sprintf("new file mode %06o\n", gitFileMode(info)))
	builder.WriteString("--- /dev/null\n")
	builder.WriteString(fmt.Sprintf("+++ b/%s\n", diffPath))

	// Add lines - handle trailing newline correctly
	// A file ending with \n should not produce an extra empty line in the diff
	contentStr := string(content)
	hasTrailingNewline := len(contentStr) > 0 && contentStr[len(contentStr)-1] == '\n'
	if hasTrailingNewline {
		contentStr = contentStr[:len(contentStr)-1]
	}

	if contentStr == "" {
		// Empty file (or file with only a newline)
		if hasTrailingNewline {
			// File contains just a newline - represent as one empty line
			builder.WriteString("@@ -0,0 +1 @@\n")
			builder.WriteString("+\n")
		}
		// Truly empty file - no hunk needed
	} else {
		lines := strings.Split(contentStr, "\n")
		builder.WriteString(fmt.Sprintf("@@ -0,0 +1,%d @@\n", len(lines)))
		for _, line := range lines {
			builder.WriteString("+" + line + "\n")
		}
		if !hasTrailingNewline {
			builder.WriteString("\\ No newline at end of file\n")
		}
	}

	return builder.String(), nil
}

// diffDeletedFile generates a diff for a deleted file.
// relPath is the scope-relative path (used for file operations).
// pathPrefix is prepended to create project-relative paths (used in diff headers).
func (g *Generator) diffDeletedFile(ctx context.Context, lowerDir, relPath, pathPrefix string) (string, error) {
	// Compute the project-relative path for diff headers
	diffPath := relPath
	if pathPrefix != "" {
		diffPath = filepath.ToSlash(filepath.Join(pathPrefix, relPath))
	}

	content, info, err := ReadFileBytes(lowerDir, relPath)
	if err != nil {
		return "", err
	}

	if info.IsDir() {
		return fmt.Sprintf("diff --git a/%s b/%s\ndeleted file mode %06o\n",
			diffPath, diffPath, gitFileMode(info)), nil
	}

	if isSpecialFile(info) {
		return fmt.Sprintf("diff --git a/%s b/%s\ndeleted file mode %06o\nBinary file %s\n",
			diffPath, diffPath, gitFileMode(info), diffPath), nil
	}

	if g.isBinary(content) {
		stagedPath, cleanup, err := stageDiffContent(content, info.Mode())
		if err != nil {
			return "", err
		}
		defer cleanup()
		return g.diffBinaryFile(ctx, stagedPath, os.DevNull, diffPath)
	}

	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("diff --git a/%s b/%s\n", diffPath, diffPath))
	builder.WriteString(fmt.Sprintf("deleted file mode %06o\n", gitFileMode(info)))
	builder.WriteString(fmt.Sprintf("--- a/%s\n", diffPath))
	builder.WriteString("+++ /dev/null\n")

	// Handle trailing newline correctly
	contentStr := string(content)
	hasTrailingNewline := len(contentStr) > 0 && contentStr[len(contentStr)-1] == '\n'
	if hasTrailingNewline {
		contentStr = contentStr[:len(contentStr)-1]
	}

	if contentStr == "" {
		// Empty file (or file with only a newline)
		if hasTrailingNewline {
			builder.WriteString("@@ -1 +0,0 @@\n")
			builder.WriteString("-\n")
		}
		// Truly empty file - no hunk needed
	} else {
		lines := strings.Split(contentStr, "\n")
		builder.WriteString(fmt.Sprintf("@@ -1,%d +0,0 @@\n", len(lines)))
		for _, line := range lines {
			builder.WriteString("-" + line + "\n")
		}
		if !hasTrailingNewline {
			builder.WriteString("\\ No newline at end of file\n")
		}
	}

	return builder.String(), nil
}

// diffModifiedFile generates a diff for a modified file.
// Uses the CommandRunner seam for external command execution, enabling test isolation.
// relPath is the scope-relative path (used for file operations).
// pathPrefix is prepended to create project-relative paths (used in diff headers).
func (g *Generator) diffModifiedFile(ctx context.Context, lowerDir, upperDir, relPath, pathPrefix string) (string, error) {
	stageDir, err := os.MkdirTemp("", "workspace-sandbox-diff-*")
	if err != nil {
		return "", fmt.Errorf("create diff snapshot directory: %w", err)
	}
	defer os.RemoveAll(stageDir)

	oldPath, oldInfo, err := stageDiffLayerFile(lowerDir, relPath, stageDir)
	if err != nil {
		return "", fmt.Errorf("snapshot original %q: %w", relPath, err)
	}
	newPath, newInfo, err := stageDiffLayerFile(upperDir, relPath, stageDir)
	if err != nil {
		return "", fmt.Errorf("snapshot changed %q: %w", relPath, err)
	}
	if !oldInfo.Mode().IsRegular() || !newInfo.Mode().IsRegular() {
		// Git applies a delete/add pair for link replacement and file-type
		// changes. The layer readers preserve link bytes without dereferencing
		// links, and reject parent paths that escape the layer root.
		removed, err := g.diffDeletedFile(ctx, lowerDir, relPath, pathPrefix)
		if err != nil {
			return "", err
		}
		added, err := g.diffNewFile(ctx, upperDir, relPath, pathPrefix)
		return removed + added, err
	}

	// Compute the project-relative path for diff headers
	diffPath := relPath
	if pathPrefix != "" {
		diffPath = filepath.ToSlash(filepath.Join(pathPrefix, relPath))
	}

	for _, path := range []string{oldPath, newPath} {
		binary, err := IsBinaryFile(path)
		if err != nil {
			return "", err
		}
		if binary {
			return g.diffBinaryFile(ctx, oldPath, newPath, diffPath)
		}
	}

	// Use the command runner for external diff command
	// Note: We use diffPath for labels so the diff output has correct project-relative paths
	result := g.runner.Run(ctx, "", "", "diff", "-u", "--label", "a/"+diffPath, "--label", "b/"+diffPath, oldPath, newPath)

	// diff returns exit code 1 when files differ, which is expected
	if result.Err != nil {
		if result.ExitCode == 1 {
			// Files differ, output is in stdout
			return "diff --git a/" + diffPath + " b/" + diffPath + "\n" + result.Stdout, nil
		}
		// Actual error or files are the same (exit code 0)
		if result.ExitCode == 0 {
			return "", nil // No difference
		}
		return "", fmt.Errorf("diff command failed: %v: %s", result.Err, result.Stderr)
	}

	// No difference (exit code 0, no error)
	return "", nil
}

// stageDiffLayerFile snapshots a regular file through an os.Root before it is
// passed to an external diff command. The command never receives a path that
// can resolve through a mutable or escaping workspace parent symlink.
func stageDiffLayerFile(rootPath, relPath, stageDir string) (string, os.FileInfo, error) {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return "", nil, err
	}
	defer root.Close()

	info, err := root.Lstat(relPath)
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", info, nil
	}

	source, err := root.Open(relPath)
	if err != nil {
		return "", nil, err
	}
	defer source.Close()
	openedInfo, err := source.Stat()
	if err != nil {
		return "", nil, err
	}
	if !os.SameFile(info, openedInfo) || !openedInfo.Mode().IsRegular() {
		return "", nil, fmt.Errorf("file changed while opening snapshot")
	}

	targetPath, err := writeDiffSnapshot(stageDir, source, info.Mode())
	if err != nil {
		return "", nil, err
	}
	return targetPath, info, nil
}

func stageDiffContent(content []byte, mode os.FileMode) (string, func(), error) {
	dir, err := os.MkdirTemp("", "workspace-sandbox-diff-*")
	if err != nil {
		return "", nil, err
	}
	path, err := writeDiffSnapshot(dir, bytes.NewReader(content), mode)
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	return path, cleanup, nil
}

func writeDiffSnapshot(dir string, source io.Reader, mode os.FileMode) (string, error) {
	target, err := os.CreateTemp(dir, "workspace-sandbox-diff-*")
	if err != nil {
		return "", err
	}
	path := target.Name()
	success := false
	defer func() {
		if !success {
			_ = target.Close()
			_ = os.Remove(path)
		}
	}()
	if _, err := io.Copy(target, source); err != nil {
		return "", err
	}
	if err := target.Chmod(mode.Perm()); err != nil {
		return "", err
	}
	if err := target.Close(); err != nil {
		return "", err
	}
	success = true
	return path, nil
}

// diffBinaryFile retains Git's binary payload and blob identities, replacing
// only its external filesystem header with the accepted project-relative path.
func (g *Generator) diffBinaryFile(ctx context.Context, oldPath, newPath, diffPath string) (string, error) {
	result := g.runner.Run(ctx, "", "", "git", "diff", "--no-index", "--binary", "--full-index", "--no-ext-diff", "--no-textconv", "--", oldPath, newPath)
	if result.ExitCode == 0 && result.Err == nil {
		return "", nil
	}
	if result.ExitCode != 1 {
		return "", fmt.Errorf("binary diff failed: %v: %s", result.Err, result.Stderr)
	}
	header, payload, ok := strings.Cut(result.Stdout, "\n")
	if !ok || !strings.HasPrefix(header, "diff --git ") || !strings.Contains(payload, "\nGIT binary patch\n") {
		return "", fmt.Errorf("binary diff did not return an applicable binary patch")
	}
	return fmt.Sprintf("diff --git %s %s\n%s", strconv.Quote("a/"+diffPath), strconv.Quote("b/"+diffPath), payload), nil
}

// isBinary checks if content appears to be binary.
func (g *Generator) isBinary(content []byte) bool {
	// Check for null bytes in first N bytes (configurable threshold)
	threshold := g.config.BinaryDetectionThreshold
	checkLen := len(content)
	if checkLen > threshold {
		checkLen = threshold
	}
	return bytes.Contains(content[:checkLen], []byte{0})
}

func isSpecialFile(info os.FileInfo) bool {
	mode := info.Mode()
	if mode&os.ModeCharDevice != 0 || mode&os.ModeDevice != 0 {
		return true
	}
	if mode&os.ModeSocket != 0 || mode&os.ModeNamedPipe != 0 {
		return true
	}
	return false
}

// gitFileMode returns the git-compatible file mode for a file.
// Git uses a specific format where the first digits encode the file type:
//   - 100xxx = regular file (100644 non-executable, 100755 executable)
//   - 120000 = symbolic link
//   - 040xxx = directory
//   - 160000 = gitlink (submodule)
//
// This function converts Go's os.FileMode to git's expected format.
func gitFileMode(info os.FileInfo) int {
	mode := info.Mode()

	// Symbolic link
	if mode&os.ModeSymlink != 0 {
		return 0o120000
	}

	// Directory
	if mode.IsDir() {
		// Directories in git are typically 040000, but we include execute bits
		return 0o040000 | int(mode.Perm()&0o755)
	}

	// Regular file - check if executable
	if mode.Perm()&0o111 != 0 {
		return 0o100755
	}
	return 0o100644
}

// isBinaryDefault is a package-level helper for code that doesn't have a Generator.
func isBinaryDefault(content []byte) bool {
	// Check for null bytes in first 8000 bytes (default threshold)
	checkLen := len(content)
	if checkLen > 8000 {
		checkLen = 8000
	}
	return bytes.Contains(content[:checkLen], []byte{0})
}

// IsBinaryContent exposes default binary detection for callers outside this package.
func IsBinaryContent(content []byte) bool {
	return isBinaryDefault(content)
}

// IsBinaryFile checks if a file appears to be binary.
func IsBinaryFile(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	// Links contain their target path, not the target's bytes. Never open
	// devices/FIFOs during acceptance classification either.
	if !info.Mode().IsRegular() {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	threshold := DefaultGeneratorConfig().BinaryDetectionThreshold
	if threshold <= 0 {
		threshold = 8000
	}
	buf := make([]byte, threshold)
	n, err := f.Read(buf)
	if err != nil && err != io.EOF {
		return false, err
	}
	return isBinaryDefault(buf[:n]), nil
}

// ReadFileBytes reads evidence without following a leaf symlink. Symlink bytes
// are the link target, as in Git; directories and special files have no bytes.
// Root-scoped resolution also refuses parent paths escaping the selected layer.
func ReadFileBytes(rootPath, filePath string) ([]byte, os.FileInfo, error) {
	return ReadFileBytesLimit(rootPath, filePath, 0)
}

// ReadFileBytesLimit has the same rooted, no-leaf-follow semantics. A positive
// limit rejects oversized bodies, including files that grow after Lstat.
func ReadFileBytesLimit(rootPath, filePath string, limit int64) ([]byte, os.FileInfo, error) {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	info, err := root.Lstat(filePath)
	if err != nil {
		return nil, nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := root.Readlink(filePath)
		if limit > 0 && int64(len(target)) > limit {
			return nil, info, fmt.Errorf("file %q exceeds %d-byte limit", filePath, limit)
		}
		return []byte(target), info, err
	}
	if !info.Mode().IsRegular() {
		return nil, info, nil
	}
	if limit > 0 && info.Size() > limit {
		return nil, info, fmt.Errorf("file %q exceeds %d-byte limit", filePath, limit)
	}
	file, err := root.Open(filePath)
	if err != nil {
		return nil, info, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, info, err
	}
	if !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
		return nil, info, fmt.Errorf("file %q changed during capture", filePath)
	}
	var reader io.Reader = file
	if limit > 0 {
		reader = io.LimitReader(file, limit+1)
	}
	content, err := io.ReadAll(reader)
	if limit > 0 && int64(len(content)) > limit {
		return nil, info, fmt.Errorf("file %q exceeds %d-byte limit", filePath, limit)
	}
	return content, info, err
}

// GetFileContent reads file content from the appropriate layer of the sandbox.
// For added/modified files, reads from upperDir. For deleted files, reads from lowerDir.
// Returns empty string for binary files or if file cannot be read.
func GetFileContent(upperDir, lowerDir, filePath string, changeType types.ChangeType) (string, error) {
	var rootPath string
	switch changeType {
	case types.ChangeTypeDeleted:
		// Deleted files - read from lower (original) directory
		rootPath = lowerDir
	default:
		// Added/Modified files - read from upper (changed) directory
		rootPath = upperDir
	}

	content, _, err := ReadFileBytes(rootPath, filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}

	// Skip binary files
	if isBinaryDefault(content) {
		return "", nil
	}

	return string(content), nil
}

// BuildAnnotatedLines creates annotated lines from file content and unified diff.
// It merges the current file content with deleted lines from the diff to show
// a complete view of the file with change annotations.
func BuildAnnotatedLines(content, unifiedDiff, filePath string) []types.AnnotatedLine {
	// Parse the unified diff to find hunks for this file
	parsedFiles := ParseUnifiedDiff(unifiedDiff)
	var fileHunks []*ParsedHunk
	for _, f := range parsedFiles {
		if f.Path == filePath {
			fileHunks = f.Hunks
			break
		}
	}

	// If no hunks, the file is entirely new - mark all lines as added
	if len(fileHunks) == 0 {
		return buildSimpleAnnotatedLines(content, types.LineChangeAdded)
	}

	// Build a map of new line number -> change type and deleted lines to insert
	type lineInfo struct {
		change       types.LineChange
		deletedLines []string // Deleted lines to insert before this line
	}
	lineChanges := make(map[int]*lineInfo)
	deletedAtEnd := []string{} // Deleted lines at end of file

	for _, hunk := range fileHunks {
		newLineNum := hunk.NewStart
		oldLineNum := hunk.OldStart

		for _, line := range hunk.Lines {
			if len(line) == 0 {
				continue
			}

			prefix := line[0]
			lineContent := ""
			if len(line) > 1 {
				lineContent = line[1:]
			}

			switch prefix {
			case '+':
				// Added line
				if lineChanges[newLineNum] == nil {
					lineChanges[newLineNum] = &lineInfo{}
				}
				lineChanges[newLineNum].change = types.LineChangeAdded
				newLineNum++
			case '-':
				// Deleted line - store for insertion
				// Insert before the next new line
				if lineChanges[newLineNum] == nil {
					lineChanges[newLineNum] = &lineInfo{}
				}
				lineChanges[newLineNum].deletedLines = append(lineChanges[newLineNum].deletedLines, lineContent)
				oldLineNum++
			case ' ':
				// Context line - advance both counters
				newLineNum++
				oldLineNum++
			case '\\':
				// "No newline at end of file" marker - skip
			}
		}

		// Check if there are trailing deleted lines (deleted lines after all new lines)
		if info := lineChanges[newLineNum]; info != nil && len(info.deletedLines) > 0 {
			deletedAtEnd = append(deletedAtEnd, info.deletedLines...)
			info.deletedLines = nil
		}
	}

	// Build annotated lines from content
	var result []types.AnnotatedLine
	lines := strings.Split(content, "\n")

	// Remove trailing empty line if content ends with newline
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	oldLineCounter := 1
	for i, lineContent := range lines {
		lineNum := i + 1

		// Insert any deleted lines before this line
		if info := lineChanges[lineNum]; info != nil {
			for _, deletedContent := range info.deletedLines {
				result = append(result, types.AnnotatedLine{
					Number:    0, // 0 indicates deleted line
					Content:   deletedContent,
					Change:    types.LineChangeDeleted,
					OldNumber: oldLineCounter,
				})
				oldLineCounter++
			}
		}

		// Add the current line
		change := types.LineChangeNone
		if info := lineChanges[lineNum]; info != nil && info.change != "" {
			change = info.change
		}

		result = append(result, types.AnnotatedLine{
			Number:  lineNum,
			Content: lineContent,
			Change:  change,
		})

		// Advance old line counter for non-added lines
		if change != types.LineChangeAdded {
			oldLineCounter++
		}
	}

	// Add any trailing deleted lines
	for _, deletedContent := range deletedAtEnd {
		result = append(result, types.AnnotatedLine{
			Number:    0,
			Content:   deletedContent,
			Change:    types.LineChangeDeleted,
			OldNumber: oldLineCounter,
		})
		oldLineCounter++
	}

	return result
}

// buildSimpleAnnotatedLines creates annotated lines for a file with a single change type.
// Used for entirely new or entirely deleted files.
func buildSimpleAnnotatedLines(content string, change types.LineChange) []types.AnnotatedLine {
	if content == "" {
		return nil
	}

	lines := strings.Split(content, "\n")
	// Remove trailing empty line if content ends with newline
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	result := make([]types.AnnotatedLine, len(lines))
	for i, lineContent := range lines {
		result[i] = types.AnnotatedLine{
			Number:  i + 1,
			Content: lineContent,
			Change:  change,
		}
	}
	return result
}

// Patcher applies diffs to the canonical repo.
type Patcher struct {
	runner CommandRunner
}

// NewPatcher creates a new patcher with a CommandRunner backed by the
// supplied process.Starter (Round 4 Phase 7).
func NewPatcher(starter process.Starter) *Patcher {
	return &Patcher{runner: NewExecCommandRunner(starter)}
}

// NewPatcherWithRunner creates a patcher with a custom command runner.
// This is the primary seam for test isolation - inject a MockCommandRunner
// to test patch application without executing real git/patch commands.
func NewPatcherWithRunner(runner CommandRunner) *Patcher {
	return &Patcher{runner: runner}
}

// ApplyOptions controls patch application behavior.
type ApplyOptions struct {
	DryRun     bool
	CommitMsg  string
	Author     string
	AllowEmpty bool

	// CreateCommit controls whether to create a git commit after applying changes.
	// If false (default), changes are applied to the working tree only.
	// If true and CommitMsg is set, a commit is created.
	CreateCommit bool

	// FilePaths contains the list of file paths to stage when creating a commit.
	// This prevents the `git add -A` behavior that stages all repository changes.
	// Only used when CreateCommit is true.
	FilePaths []string
}

// ApplyResult contains the outcome of a patch application.
type ApplyResult struct {
	Success      bool
	FilesApplied int
	CommitHash   string
	Errors       []string
}

// ApplyDiff applies a unified diff to the target directory.
// Uses the CommandRunner seam for external command execution, enabling test isolation.
func (p *Patcher) ApplyDiff(ctx context.Context, targetDir, diff string, opts ApplyOptions) (*ApplyResult, error) {
	result := &ApplyResult{}

	if diff == "" {
		result.Success = true
		return result, nil
	}

	// Git binary patches require git apply, which also supports non-repo roots.
	if strings.Contains(diff, "\nGIT binary patch\n") || p.isGitRepo(ctx, targetDir) {
		return p.applyWithGit(ctx, targetDir, diff, opts)
	}

	// Fall back to patch command
	return p.applyWithPatch(ctx, targetDir, diff, opts)
}

// applyWithGit uses git apply for patch application.
// Uses the CommandRunner seam for external command execution.
func (p *Patcher) applyWithGit(ctx context.Context, targetDir, diff string, opts ApplyOptions) (*ApplyResult, error) {
	result := &ApplyResult{}

	// First check with --stat --summary (and --check for dry run)
	args := []string{"git", "apply", "--stat", "--summary"}
	if opts.DryRun {
		args = append(args, "--check")
	}

	checkResult := p.runner.Run(ctx, targetDir, diff, args...)
	if checkResult.Err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("git apply failed: %v: %s", checkResult.Err, checkResult.Stderr))
		return result, nil
	}

	if opts.DryRun {
		result.Success = true
		return result, nil
	}

	// Actually apply the patch
	applyResult := p.runner.Run(ctx, targetDir, diff, "git", "apply")
	if applyResult.Err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("git apply failed: %v: %s", applyResult.Err, applyResult.Stderr))
		return result, nil
	}

	result.Success = true

	// Create commit only if explicitly requested AND message provided
	if opts.CreateCommit && opts.CommitMsg != "" {
		commitHash, err := p.createCommit(ctx, targetDir, opts)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("commit failed: %v", err))
		} else {
			result.CommitHash = commitHash
		}
	}

	return result, nil
}

// applyWithPatch uses the patch command for non-git directories.
// Uses the CommandRunner seam for external command execution.
func (p *Patcher) applyWithPatch(ctx context.Context, targetDir, diff string, opts ApplyOptions) (*ApplyResult, error) {
	result := &ApplyResult{}

	args := []string{"patch", "-p1", "-d", targetDir}
	if opts.DryRun {
		args = append(args, "--dry-run")
	}

	patchResult := p.runner.Run(ctx, "", diff, args...)
	if patchResult.Err != nil {
		result.Errors = append(result.Errors, fmt.Sprintf("patch failed: %v: %s", patchResult.Err, patchResult.Stderr))
		return result, nil
	}

	result.Success = true
	return result, nil
}

// createCommit creates a git commit with the applied changes.
// It stages only the specific files listed in opts.FilePaths to avoid
// accidentally committing unrelated changes in the repository.
// Uses the CommandRunner seam for external command execution.
func (p *Patcher) createCommit(ctx context.Context, targetDir string, opts ApplyOptions) (string, error) {
	// Stage only the specific files that were modified
	if len(opts.FilePaths) == 0 {
		return "", fmt.Errorf("no files specified for commit (FilePaths is empty)")
	}

	for _, filePath := range opts.FilePaths {
		absPath := filepath.Join(targetDir, filePath)

		// Check if file exists to determine if we're adding or removing
		if _, err := os.Stat(absPath); os.IsNotExist(err) {
			// File was deleted - use git rm to stage the deletion
			// Ignore errors for files that weren't tracked
			p.runner.Run(ctx, targetDir, "", "git", "rm", "--cached", "--ignore-unmatch", filePath)
		} else {
			// File exists - stage it
			result := p.runner.Run(ctx, targetDir, "", "git", "add", filePath)
			if result.Err != nil {
				return "", fmt.Errorf("git add %s failed: %w", filePath, result.Err)
			}
		}
	}

	// Create commit
	args := []string{"git", "commit", "-m", opts.CommitMsg}
	if opts.Author != "" {
		args = append(args, "--author", opts.Author)
	}
	if opts.AllowEmpty {
		args = append(args, "--allow-empty")
	}

	commitResult := p.runner.Run(ctx, targetDir, "", args...)
	if commitResult.Err != nil {
		return "", fmt.Errorf("git commit failed: %w: %s", commitResult.Err, commitResult.Stderr)
	}

	// Get commit hash
	hashResult := p.runner.Run(ctx, targetDir, "", "git", "rev-parse", "HEAD")
	if hashResult.Err != nil {
		return "", fmt.Errorf("failed to get commit hash: %w", hashResult.Err)
	}

	return strings.TrimSpace(hashResult.Stdout), nil
}

// CreateCommitFromFiles creates a git commit for a specific set of files.
// This is used for batch committing pending changes from multiple sandboxes.
func (p *Patcher) CreateCommitFromFiles(ctx context.Context, targetDir string, opts ApplyOptions) (string, error) {
	return p.createCommit(ctx, targetDir, opts)
}

// isGitRepo checks if a directory is a git repository.
// This is a method to use the CommandRunner seam for test isolation.
func (p *Patcher) isGitRepo(ctx context.Context, dir string) bool {
	result := p.runner.Run(ctx, "", "", "git", "-C", dir, "rev-parse", "--git-dir")
	return result.Err == nil
}

// CopyChanges copies changes from the sandbox upper layer to the target directory.
func CopyChanges(ctx context.Context, s *types.Sandbox, changes []*types.FileChange, targetDir string) error {
	for _, change := range changes {
		srcPath := filepath.Join(s.UpperDir, change.FilePath)
		dstPath := filepath.Join(targetDir, change.FilePath)

		switch change.ChangeType {
		case types.ChangeTypeAdded, types.ChangeTypeModified:
			// Ensure parent directory exists
			if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
				return fmt.Errorf("failed to create directory for %s: %w", change.FilePath, err)
			}

			// Copy file
			if err := copyFile(srcPath, dstPath); err != nil {
				return fmt.Errorf("failed to copy %s: %w", change.FilePath, err)
			}

		case types.ChangeTypeDeleted:
			// Remove file
			if err := os.Remove(dstPath); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("failed to delete %s: %w", change.FilePath, err)
			}
		}
	}

	return nil
}

// copyFile copies a file from src to dst.
func copyFile(src, dst string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	srcInfo, err := srcFile.Stat()
	if err != nil {
		return err
	}

	dstFile, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, srcInfo.Mode())
	if err != nil {
		return err
	}
	defer dstFile.Close()

	_, err = io.Copy(dstFile, srcFile)
	return err
}

// GenerateFileDiff creates a diff for a single file given its ID.
// pathPrefix is optional; if non-empty, it is prepended to file paths in diff headers.
// starter routes diff/git/patch invocations through the canonical exec
// seam (Round 4 Phase 7).
func GenerateFileDiff(ctx context.Context, starter process.Starter, s *types.Sandbox, change *types.FileChange, pathPrefix string) (string, error) {
	gen := NewGenerator(starter)

	switch change.ChangeType {
	case types.ChangeTypeAdded:
		return gen.diffNewFile(ctx, s.UpperDir, change.FilePath, pathPrefix)
	case types.ChangeTypeDeleted:
		return gen.diffDeletedFile(ctx, s.LowerDir, change.FilePath, pathPrefix)
	case types.ChangeTypeModified:
		return gen.diffModifiedFile(ctx, s.LowerDir, s.UpperDir, change.FilePath, pathPrefix)
	default:
		return "", fmt.Errorf("unknown change type: %s", change.ChangeType)
	}
}

// FilterChanges returns only the changes with matching IDs.
func FilterChanges(changes []*types.FileChange, ids []uuid.UUID) []*types.FileChange {
	idSet := make(map[uuid.UUID]bool)
	for _, id := range ids {
		idSet[id] = true
	}

	var filtered []*types.FileChange
	for _, c := range changes {
		if idSet[c.ID] {
			filtered = append(filtered, c)
		}
	}
	return filtered
}

// ParsedHunk represents a parsed diff hunk with metadata.
type ParsedHunk struct {
	Header    string   // Full header line including context
	OldStart  int      // Starting line number in original file
	OldCount  int      // Number of lines from original file
	NewStart  int      // Starting line number in new file
	NewCount  int      // Number of lines in new file
	Lines     []string // The actual diff lines (including +/-/space prefixes)
	FileID    uuid.UUID
	HunkIndex int
}

// ParsedFileDiff represents a parsed file diff with its hunks.
type ParsedFileDiff struct {
	Path       string
	ChangeType types.ChangeType
	Header     string // Full git diff header
	Hunks      []*ParsedHunk
}

// ParseUnifiedDiff parses a unified diff string into structured format.
// This enables hunk-level selection and filtering.
func ParseUnifiedDiff(diff string) []*ParsedFileDiff {
	var files []*ParsedFileDiff
	lines := strings.Split(diff, "\n")
	var currentFile *ParsedFileDiff
	var currentHunk *ParsedHunk
	hunkIdx := 0

	for _, line := range lines {
		// File header: diff --git a/path b/path
		if strings.HasPrefix(line, "diff --git") {
			if currentFile != nil {
				if currentHunk != nil {
					currentFile.Hunks = append(currentFile.Hunks, currentHunk)
				}
				files = append(files, currentFile)
			}
			currentFile = &ParsedFileDiff{
				Header:     line,
				ChangeType: types.ChangeTypeModified,
				Hunks:      []*ParsedHunk{},
			}
			currentHunk = nil
			hunkIdx = 0

			// Extract path from header
			if idx := strings.Index(line, " \"b/"); idx > 0 {
				if path, err := strconv.Unquote(line[idx+1:]); err == nil {
					currentFile.Path = strings.TrimPrefix(path, "b/")
				}
			} else if idx := strings.Index(line, " b/"); idx > 0 {
				currentFile.Path = line[idx+3:]
			}
			continue
		}

		if currentFile == nil {
			continue
		}

		// Append header lines
		if strings.HasPrefix(line, "new file mode") {
			currentFile.ChangeType = types.ChangeTypeAdded
			currentFile.Header += "\n" + line
			continue
		}
		if strings.HasPrefix(line, "deleted file mode") {
			currentFile.ChangeType = types.ChangeTypeDeleted
			currentFile.Header += "\n" + line
			continue
		}
		if strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++") ||
			strings.HasPrefix(line, "index ") {
			currentFile.Header += "\n" + line
			continue
		}

		// Hunk header: @@ -old,count +new,count @@
		if strings.HasPrefix(line, "@@") {
			if currentHunk != nil {
				currentFile.Hunks = append(currentFile.Hunks, currentHunk)
			}
			currentHunk = parseHunkHeader(line, hunkIdx)
			hunkIdx++
			continue
		}

		// Content lines
		if currentHunk != nil {
			currentHunk.Lines = append(currentHunk.Lines, line)
		}
	}

	// Push final file and hunk
	if currentFile != nil {
		if currentHunk != nil {
			currentFile.Hunks = append(currentFile.Hunks, currentHunk)
		}
		files = append(files, currentFile)
	}

	return files
}

// parseHunkHeader parses a hunk header like "@@ -1,5 +1,7 @@ context"
func parseHunkHeader(line string, idx int) *ParsedHunk {
	hunk := &ParsedHunk{
		Header:    line,
		HunkIndex: idx,
		OldStart:  1,
		OldCount:  1,
		NewStart:  1,
		NewCount:  1,
	}

	// Parse @@ -old,count +new,count @@
	// Format: @@ -startLine,count +startLine,count @@ optional context
	parts := strings.SplitN(line, "@@", 3)
	if len(parts) < 2 {
		return hunk
	}

	rangeStr := strings.TrimSpace(parts[1])
	// rangeStr looks like: "-1,5 +1,7"
	fields := strings.Fields(rangeStr)
	for _, f := range fields {
		if strings.HasPrefix(f, "-") {
			parseRange(f[1:], &hunk.OldStart, &hunk.OldCount)
		} else if strings.HasPrefix(f, "+") {
			parseRange(f[1:], &hunk.NewStart, &hunk.NewCount)
		}
	}

	return hunk
}

// parseRange parses "start,count" or "start" into line numbers
func parseRange(s string, start, count *int) {
	parts := strings.Split(s, ",")
	if len(parts) >= 1 {
		if _, err := fmt.Sscanf(parts[0], "%d", start); err != nil {
			return
		}
	}
	if len(parts) >= 2 {
		if _, err := fmt.Sscanf(parts[1], "%d", count); err != nil {
			return
		}
	}
}

// FilterHunks filters a unified diff to only include selected hunks.
// hunkRanges specifies which hunks to include for each file.
func FilterHunks(diff string, hunkRanges []types.HunkRange, fileChanges []*types.FileChange) string {
	if len(hunkRanges) == 0 {
		return diff
	}

	// Build a map of file ID -> file path for lookup
	filePathMap := make(map[uuid.UUID]string)
	for _, fc := range fileChanges {
		filePathMap[fc.ID] = fc.FilePath
	}

	// Build a map of file path -> set of hunk line ranges to include
	type hunkKey struct {
		filePath  string
		startLine int
		endLine   int
	}
	selectedHunks := make(map[string][]hunkKey)
	for _, hr := range hunkRanges {
		filePath, ok := filePathMap[hr.FileID]
		if !ok {
			continue
		}
		selectedHunks[filePath] = append(selectedHunks[filePath], hunkKey{
			filePath:  filePath,
			startLine: hr.StartLine,
			endLine:   hr.EndLine,
		})
	}

	// Parse the diff and filter
	parsedFiles := ParseUnifiedDiff(diff)
	var result strings.Builder

	for _, file := range parsedFiles {
		selectedForFile, hasFile := selectedHunks[file.Path]
		if !hasFile {
			continue
		}

		// Check which hunks in this file are selected
		var selectedFileHunks []*ParsedHunk
		for _, hunk := range file.Hunks {
			for _, sel := range selectedForFile {
				// Match by hunk line range (newStart is in the range)
				if hunk.NewStart >= sel.startLine && hunk.NewStart <= sel.endLine {
					selectedFileHunks = append(selectedFileHunks, hunk)
					break
				}
			}
		}

		if len(selectedFileHunks) == 0 {
			continue
		}

		// Reconstruct the diff for this file with only selected hunks
		result.WriteString(file.Header)
		result.WriteString("\n")

		for _, hunk := range selectedFileHunks {
			result.WriteString(hunk.Header)
			result.WriteString("\n")
			for _, line := range hunk.Lines {
				result.WriteString(line)
				result.WriteString("\n")
			}
		}
	}

	return result.String()
}

// GetHunksForFile extracts all hunks from a diff for a specific file path.
func GetHunksForFile(diff string, filePath string) []*ParsedHunk {
	parsedFiles := ParseUnifiedDiff(diff)
	for _, file := range parsedFiles {
		if file.Path == filePath {
			return file.Hunks
		}
	}
	return nil
}

// --- Conflict Detection (OT-P2-002) ---

// FindConflictingFiles identifies files that have been modified both in the sandbox
// and in the canonical repo since sandbox creation. Pure function — no exec.
func FindConflictingFiles(sandboxChanges []*types.FileChange, repoChangedFiles []string) []string {
	sandboxFilePaths := make(map[string]bool)
	for _, change := range sandboxChanges {
		sandboxFilePaths[change.FilePath] = true
	}

	var conflicts []string
	for _, repoFile := range repoChangedFiles {
		if sandboxFilePaths[repoFile] {
			conflicts = append(conflicts, repoFile)
		}
	}

	return conflicts
}

// ConflictCheckResult contains the result of a conflict detection check.
type ConflictCheckResult struct {
	HasChanged       bool     // True if repo has changed since sandbox creation
	BaseCommitHash   string   // Original commit hash at sandbox creation
	CurrentHash      string   // Current commit hash in canonical repo
	RepoChangedFiles []string // Files changed in repo since sandbox creation
	ConflictingFiles []string // Files changed in both sandbox and repo
}

// --- Git Status Reconciliation ---
//
// The package-level git invocation helpers (GetGitCommitHash,
// CheckRepoChanged, GetChangedFilesSinceCommit, CheckForConflicts,
// GetUncommittedFiles, GetUncommittedFilePaths, ReconcilePendingWithGit)
// were removed in Round 4 Phase 7. The corresponding methods on
// *GitOps cover the same surface and route through CommandRunner /
// process.Starter, which is the canonical seam.

// GitFileStatus represents the status of a file in git's working tree.
type GitFileStatus struct {
	Path       string // Relative path from repo root
	IndexState string // State in index (staged): M, A, D, R, C, U, or ?
	WorkTree   string // State in working tree: M, D, U, or ?
	IsStaged   bool   // True if file has staged changes
	IsDirty    bool   // True if file has unstaged changes
}

// ReconcileResult contains the result of reconciling pending changes with git status.
type ReconcileResult struct {
	// StillPending are files in DB that are still uncommitted in git
	StillPending []string

	// AlreadyCommitted are files in DB marked pending but already committed externally
	AlreadyCommitted []string

	// NotFound are files in DB that don't exist in git status at all
	// (either committed or never existed)
	NotFound []string
}
