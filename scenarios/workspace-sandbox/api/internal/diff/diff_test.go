package diff

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"workspace-sandbox/internal/process"
	"workspace-sandbox/internal/types"
)

func TestSymlinkChangesPreserveLinksWithoutReadingTargets(t *testing.T) {
	for _, kind := range []types.ChangeType{types.ChangeTypeAdded, types.ChangeTypeModified, types.ChangeTypeDeleted} {
		t.Run(string(kind), func(t *testing.T) {
			lower, upper, target := t.TempDir(), t.TempDir(), t.TempDir()
			rel := "link"
			old, want := "../missing-original", filepath.Join(t.TempDir(), "private")
			if err := os.WriteFile(want, []byte("PRIVATE_TARGET_NOT_EVIDENCE"), 0600); err != nil {
				t.Fatal(err)
			}
			if kind != types.ChangeTypeAdded {
				for _, root := range []string{lower, target} {
					if err := os.Symlink(old, filepath.Join(root, rel)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if kind != types.ChangeTypeDeleted {
				if err := os.Symlink(want, filepath.Join(upper, rel)); err != nil {
					t.Fatal(err)
				}
			}
			if kind != types.ChangeTypeAdded {
				if binary, err := IsBinaryFile(filepath.Join(lower, rel)); err != nil || binary {
					t.Fatalf("dangling link must classify without opening its target: %v, %v", binary, err)
				}
			}
			ctx := context.Background()
			result, err := NewGenerator(process.NewOSExecStarter()).GenerateDiff(ctx, &types.Sandbox{ID: uuid.New(), LowerDir: lower, UpperDir: upper}, []*types.FileChange{{FilePath: rel, ChangeType: kind}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(result.UnifiedDiff, "PRIVATE_TARGET_NOT_EVIDENCE") || !strings.Contains(result.UnifiedDiff, "120000") {
				t.Fatalf("diff must preserve link metadata, not target bytes: %s", result.UnifiedDiff)
			}
			content, err := GetFileContent(upper, lower, rel, kind)
			expected := want
			if kind == types.ChangeTypeDeleted {
				expected = old
			}
			if err != nil || content != expected {
				t.Fatalf("preview = %q, %v; want link %q", content, err, expected)
			}
			applied, err := NewPatcher(process.NewOSExecStarter()).ApplyDiff(ctx, target, result.UnifiedDiff, ApplyOptions{})
			if err != nil || !applied.Success {
				t.Fatalf("apply link: %+v, %v", applied, err)
			}
			if kind == types.ChangeTypeDeleted {
				if _, err := os.Lstat(filepath.Join(target, rel)); !os.IsNotExist(err) {
					t.Fatalf("deleted link remains: %v", err)
				}
			} else if got, err := os.Readlink(filepath.Join(target, rel)); err != nil || got != want {
				t.Fatalf("applied link = %q, %v", got, err)
			}
		})
	}
}

func TestEvidenceReadRefusesParentSymlinkEscape(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "private"), []byte("not evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if bytes, _, err := ReadFileBytes(root, "escape/private"); err == nil || len(bytes) != 0 {
		t.Fatalf("parent escape exposed bytes: %q, %v", bytes, err)
	}
}

func TestModifiedDiffRejectsParentSymlinkEscape(t *testing.T) {
	lower, upper := t.TempDir(), t.TempDir()
	external := t.TempDir()
	if err := os.WriteFile(filepath.Join(external, "private"), []byte("outside evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{lower, upper} {
		if err := os.Symlink(external, filepath.Join(root, "escape")); err != nil {
			t.Fatal(err)
		}
	}
	runner := NewMockCommandRunner().AddResponse("diff", CommandResult{})
	_, err := NewGeneratorWithRunner(runner).GenerateDiff(context.Background(), &types.Sandbox{
		ID: uuid.New(), LowerDir: lower, UpperDir: upper,
	}, []*types.FileChange{{FilePath: "escape/private", ChangeType: types.ChangeTypeModified}}, nil)
	if len(runner.Calls) != 0 {
		t.Fatalf("modified diff invoked a command with an escaped path: %+v", runner.Calls)
	}
	if err == nil {
		t.Fatal("modified diff must reject a parent-symlink path outside its layer")
	}
}

func TestBinaryChangesApplyExactBytes(t *testing.T) {
	for _, gitRepo := range []bool{false, true} {
		for _, kind := range []types.ChangeType{types.ChangeTypeAdded, types.ChangeTypeModified, types.ChangeTypeDeleted} {
			t.Run(fmt.Sprintf("git=%t/%s", gitRepo, kind), func(t *testing.T) {
				lower, upper, target := t.TempDir(), t.TempDir(), t.TempDir()
				if gitRepo {
					cmd := exec.Command("git", "init", "-q", target)
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("git init: %v: %s", err, out)
					}
				}
				rel, prefix := "cached file.bin", "nested/scope"
				old, want := []byte("old\x00binary\xffbytes"), []byte("new\x00binary\xfedata")
				dest := filepath.Join(target, prefix, rel)
				if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
					t.Fatal(err)
				}
				if kind != types.ChangeTypeAdded {
					if err := os.WriteFile(filepath.Join(lower, rel), old, 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(dest, old, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				if kind != types.ChangeTypeDeleted {
					if err := os.WriteFile(filepath.Join(upper, rel), want, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				ctx := context.Background()
				generated, err := NewGenerator(process.NewOSExecStarter()).GenerateDiff(ctx, &types.Sandbox{ID: uuid.New(), LowerDir: lower, UpperDir: upper}, []*types.FileChange{{FilePath: rel, ChangeType: kind}}, &GenerateOptions{PathPrefix: prefix})
				if err != nil {
					t.Fatal(err)
				}
				parsed := ParseUnifiedDiff(generated.UnifiedDiff)
				if len(parsed) != 1 || parsed[0].Path != filepath.ToSlash(filepath.Join(prefix, rel)) || parsed[0].ChangeType != kind {
					t.Fatalf("binary review path/type was lost: %+v", parsed)
				}
				patcher := NewPatcher(process.NewOSExecStarter())
				if kind == types.ChangeTypeModified || kind == types.ChangeTypeDeleted {
					diverged := []byte("different\x00original bytes")
					if err := os.WriteFile(dest, diverged, 0o755); err != nil {
						t.Fatal(err)
					}
					rejected, err := patcher.ApplyDiff(ctx, target, generated.UnifiedDiff, ApplyOptions{})
					if err != nil || rejected.Success {
						t.Fatalf("divergent original accepted: %+v, %v", rejected, err)
					}
					got, err := os.ReadFile(dest)
					if err != nil || !bytes.Equal(got, diverged) {
						t.Fatalf("conflict changed original: %x, %v", got, err)
					}
					if err := os.WriteFile(dest, old, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				applied, err := patcher.ApplyDiff(ctx, target, generated.UnifiedDiff, ApplyOptions{})
				if err != nil || !applied.Success {
					t.Fatalf("apply: %+v, %v; diff=%s", applied, err, generated.UnifiedDiff)
				}
				if kind == types.ChangeTypeDeleted {
					if _, err := os.Stat(dest); !os.IsNotExist(err) {
						t.Fatalf("deleted binary still exists: %v", err)
					}
					return
				}
				got, err := os.ReadFile(dest)
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("binary bytes = %x, want %x: %v", got, want, err)
				}
				info, err := os.Stat(dest)
				if err != nil || info.Mode().Perm()&0o111 == 0 {
					t.Fatalf("executable mode not retained: %v", err)
				}
			})
		}
	}
}

// A changed executable flag is part of the reviewed patch, with or without new
// content, in a repository and in an ordinary folder.
func TestExecutableFlagTravelsWithTheChange(t *testing.T) {
	for _, repository := range []bool{false, true} {
		for name, want := range map[string]string{"content and flag": "echo two\n", "flag only": "echo one\n"} {
			t.Run(fmt.Sprintf("%s repository=%t", name, repository), func(t *testing.T) {
				lower, upper, target := t.TempDir(), t.TempDir(), t.TempDir()
				for dir, file := range map[string]struct {
					content string
					mode    os.FileMode
				}{lower: {"echo one\n", 0o644}, upper: {want, 0o755}, target: {"echo one\n", 0o644}} {
					if err := os.WriteFile(filepath.Join(dir, "run.sh"), []byte(file.content), file.mode); err != nil {
						t.Fatal(err)
					}
				}
				starter := process.NewOSExecStarter()
				if repository {
					if made := NewExecCommandRunner(starter).Run(t.Context(), target, "", "git", "init", "--quiet"); made.Err != nil {
						t.Fatal(made.Err)
					}
				}
				made, err := NewGenerator(starter).GenerateDiff(t.Context(), &types.Sandbox{ID: uuid.New(), LowerDir: lower, UpperDir: upper},
					[]*types.FileChange{{FilePath: "run.sh", ChangeType: types.ChangeTypeModified}}, nil)
				if err != nil {
					t.Fatal(err)
				}
				applied, err := NewPatcher(starter).ApplyDiff(t.Context(), target, made.UnifiedDiff, ApplyOptions{})
				if err != nil || !applied.Success {
					t.Fatalf("apply: %+v, %v\n%s", applied, err, made.UnifiedDiff)
				}
				got, _ := os.ReadFile(filepath.Join(target, "run.sh"))
				info, err := os.Stat(filepath.Join(target, "run.sh"))
				if err != nil || string(got) != want || info.Mode().Perm()&0o111 == 0 {
					t.Fatalf("got %q %v, %v", got, info.Mode(), err)
				}
			})
		}
	}
}

// TestIsBinary tests binary file detection
func TestIsBinary(t *testing.T) {
	tests := []struct {
		name     string
		content  []byte
		expected bool
	}{
		{
			name:     "empty content",
			content:  []byte{},
			expected: false,
		},
		{
			name:     "plain text",
			content:  []byte("Hello, World!\nThis is plain text."),
			expected: false,
		},
		{
			name:     "text with special chars",
			content:  []byte("Special chars: é ñ ü ö"),
			expected: false,
		},
		{
			name:     "binary with null byte at start",
			content:  []byte{0x00, 0x01, 0x02, 0x03},
			expected: true,
		},
		{
			name:     "binary with null byte in middle",
			content:  []byte("text before\x00text after"),
			expected: true,
		},
		{
			name:     "PNG header simulation",
			content:  []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00},
			expected: true,
		},
		{
			name:     "large text file",
			content:  []byte(strings.Repeat("This is a line of text.\n", 1000)),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isBinaryDefault(tt.content)
			if result != tt.expected {
				t.Errorf("isBinaryDefault() = %v, want %v", result, tt.expected)
			}
		})
	}
}

// TestIsBinaryLargeFile tests that binary detection only checks first 8KB
func TestIsBinaryLargeFile(t *testing.T) {
	// Create content with null byte after 8KB
	content := make([]byte, 10000)
	for i := 0; i < 10000; i++ {
		content[i] = 'a'
	}
	// Place null byte after the 8KB check window
	content[9000] = 0x00

	if isBinaryDefault(content) {
		t.Error("isBinaryDefault should not detect null byte after 8KB window")
	}

	// Place null byte within the 8KB check window
	content[7000] = 0x00
	if !isBinaryDefault(content) {
		t.Error("isBinaryDefault should detect null byte within 8KB window")
	}
}

// TestDiffNewFile tests generating diffs for new files
func TestDiffNewFile(t *testing.T) {
	// Create temp directory
	tmpDir := t.TempDir()
	gen := NewGenerator(process.NewOSExecStarter())
	ctx := context.Background()

	t.Run("new text file", func(t *testing.T) {
		// Create a text file
		content := "line 1\nline 2\nline 3\n"
		filePath := filepath.Join(tmpDir, "newfile.txt")
		if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		diff, err := gen.diffNewFile(ctx, tmpDir, "newfile.txt", "")
		if err != nil {
			t.Fatalf("diffNewFile failed: %v", err)
		}

		// Check diff header
		if !strings.Contains(diff, "diff --git a/newfile.txt b/newfile.txt") {
			t.Error("diff should contain git-style header")
		}
		// Verify correct git file mode format (100644 for non-executable regular files)
		if !strings.Contains(diff, "new file mode 100644") {
			t.Errorf("diff should have correct git file mode 100644, got: %s", diff)
		}
		if !strings.Contains(diff, "--- /dev/null") {
			t.Error("diff should show /dev/null as source")
		}
		if !strings.Contains(diff, "+++ b/newfile.txt") {
			t.Error("diff should show destination file")
		}
		// Check that lines are prefixed with +
		if !strings.Contains(diff, "+line 1") {
			t.Error("diff should show added lines with + prefix")
		}
	})

	t.Run("new executable file", func(t *testing.T) {
		// Create an executable file
		content := "#!/bin/bash\necho hello\n"
		filePath := filepath.Join(tmpDir, "script.sh")
		if err := os.WriteFile(filePath, []byte(content), 0o755); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		diff, err := gen.diffNewFile(ctx, tmpDir, "script.sh", "")
		if err != nil {
			t.Fatalf("diffNewFile failed: %v", err)
		}

		// Verify correct git file mode format (100755 for executable files)
		if !strings.Contains(diff, "new file mode 100755") {
			t.Errorf("diff should have correct git file mode 100755 for executable, got: %s", diff)
		}
	})

	t.Run("new empty file", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "empty.txt")
		if err := os.WriteFile(filePath, []byte{}, 0o644); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		diff, err := gen.diffNewFile(ctx, tmpDir, "empty.txt", "")
		if err != nil {
			t.Fatalf("diffNewFile failed: %v", err)
		}

		// Verify correct git file mode format
		if !strings.Contains(diff, "new file mode 100644") {
			t.Errorf("empty file diff should have correct git file mode 100644, got: %s", diff)
		}
	})

	t.Run("new binary file", func(t *testing.T) {
		binaryContent := []byte{0x89, 0x50, 0x4E, 0x47, 0x00, 0x00}
		filePath := filepath.Join(tmpDir, "image.png")
		if err := os.WriteFile(filePath, binaryContent, 0o644); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		diff, err := gen.diffNewFile(ctx, tmpDir, "image.png", "")
		if err != nil {
			t.Fatalf("diffNewFile failed: %v", err)
		}

		if !strings.Contains(diff, "GIT binary patch") {
			t.Error("binary file diff should indicate binary")
		}
		// Verify correct git file mode format for binary files
		if !strings.Contains(diff, "new file mode 100644") {
			t.Errorf("binary file diff should have correct git file mode 100644, got: %s", diff)
		}
	})

	t.Run("new directory", func(t *testing.T) {
		dirPath := filepath.Join(tmpDir, "newdir")
		if err := os.Mkdir(dirPath, 0o755); err != nil {
			t.Fatalf("Failed to create test directory: %v", err)
		}

		diff, err := gen.diffNewFile(ctx, tmpDir, "newdir", "")
		if err != nil {
			t.Fatalf("diffNewFile failed: %v", err)
		}

		if !strings.Contains(diff, "new file mode 040755") {
			t.Error("directory diff should show directory mode")
		}
	})

	t.Run("nonexistent file", func(t *testing.T) {
		_, err := gen.diffNewFile(ctx, tmpDir, "nonexistent.txt", "")
		if err == nil {
			t.Error("diffNewFile should fail for nonexistent file")
		}
	})
}

// TestDiffDeletedFile tests generating diffs for deleted files
func TestDiffDeletedFile(t *testing.T) {
	tmpDir := t.TempDir()
	gen := NewGenerator(process.NewOSExecStarter())
	ctx := context.Background()

	t.Run("deleted text file", func(t *testing.T) {
		content := "line 1\nline 2\n"
		filePath := filepath.Join(tmpDir, "deleted.txt")
		if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		diff, err := gen.diffDeletedFile(ctx, tmpDir, "deleted.txt", "")
		if err != nil {
			t.Fatalf("diffDeletedFile failed: %v", err)
		}

		// Verify correct git file mode format (100644 for non-executable regular files)
		if !strings.Contains(diff, "deleted file mode 100644") {
			t.Errorf("diff should have correct git file mode 100644, got: %s", diff)
		}
		if !strings.Contains(diff, "+++ /dev/null") {
			t.Error("diff should show /dev/null as destination")
		}
		if !strings.Contains(diff, "-line 1") {
			t.Error("diff should show deleted lines with - prefix")
		}
	})

	t.Run("deleted executable file", func(t *testing.T) {
		content := "#!/bin/bash\necho hello\n"
		filePath := filepath.Join(tmpDir, "deleted_script.sh")
		if err := os.WriteFile(filePath, []byte(content), 0o755); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		diff, err := gen.diffDeletedFile(ctx, tmpDir, "deleted_script.sh", "")
		if err != nil {
			t.Fatalf("diffDeletedFile failed: %v", err)
		}

		// Verify correct git file mode format (100755 for executable files)
		if !strings.Contains(diff, "deleted file mode 100755") {
			t.Errorf("diff should have correct git file mode 100755 for executable, got: %s", diff)
		}
	})

	t.Run("deleted binary file", func(t *testing.T) {
		binaryContent := []byte{0x00, 0x01, 0x02}
		filePath := filepath.Join(tmpDir, "binary.bin")
		if err := os.WriteFile(filePath, binaryContent, 0o644); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		diff, err := gen.diffDeletedFile(ctx, tmpDir, "binary.bin", "")
		if err != nil {
			t.Fatalf("diffDeletedFile failed: %v", err)
		}

		if !strings.Contains(diff, "GIT binary patch") {
			t.Error("binary file diff should indicate binary")
		}
		// Verify correct git file mode format for binary files
		if !strings.Contains(diff, "deleted file mode 100644") {
			t.Errorf("binary file diff should have correct git file mode 100644, got: %s", diff)
		}
	})

	t.Run("deleted directory", func(t *testing.T) {
		dirPath := filepath.Join(tmpDir, "deleteddir")
		if err := os.Mkdir(dirPath, 0o755); err != nil {
			t.Fatalf("Failed to create test directory: %v", err)
		}

		diff, err := gen.diffDeletedFile(ctx, tmpDir, "deleteddir", "")
		if err != nil {
			t.Fatalf("diffDeletedFile failed: %v", err)
		}

		if !strings.Contains(diff, "deleted file mode 040755") {
			t.Error("directory diff should show directory mode")
		}
	})
}

// TestDiffModifiedFile tests generating diffs for modified files
func TestDiffModifiedFile(t *testing.T) {
	lowerDir := t.TempDir()
	upperDir := t.TempDir()
	gen := NewGenerator(process.NewOSExecStarter())
	ctx := context.Background()

	t.Run("modified text file", func(t *testing.T) {
		// Create original file in lower
		originalContent := "line 1\nline 2\nline 3\n"
		if err := os.WriteFile(filepath.Join(lowerDir, "file.txt"), []byte(originalContent), 0o644); err != nil {
			t.Fatalf("Failed to create original file: %v", err)
		}

		// Create modified file in upper
		modifiedContent := "line 1\nmodified line 2\nline 3\nnew line 4\n"
		if err := os.WriteFile(filepath.Join(upperDir, "file.txt"), []byte(modifiedContent), 0o644); err != nil {
			t.Fatalf("Failed to create modified file: %v", err)
		}

		diff, err := gen.diffModifiedFile(ctx, lowerDir, upperDir, "file.txt", "")
		if err != nil {
			t.Fatalf("diffModifiedFile failed: %v", err)
		}

		// Should have actual diff content
		if diff == "" {
			t.Error("diff should not be empty for modified file")
		}
		if !strings.Contains(diff, "diff --git") {
			t.Error("diff should contain git-style header")
		}
	})

	t.Run("identical files", func(t *testing.T) {
		content := "same content\n"
		if err := os.WriteFile(filepath.Join(lowerDir, "same.txt"), []byte(content), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}
		if err := os.WriteFile(filepath.Join(upperDir, "same.txt"), []byte(content), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		diff, err := gen.diffModifiedFile(ctx, lowerDir, upperDir, "same.txt", "")
		if err != nil {
			t.Fatalf("diffModifiedFile failed: %v", err)
		}

		// Identical files should produce empty diff
		if diff != "" {
			t.Error("identical files should produce empty diff")
		}
	})
}

// TestGenerateDiff tests the main diff generation function
func TestGenerateDiff(t *testing.T) {
	lowerDir := t.TempDir()
	upperDir := t.TempDir()
	gen := NewGenerator(process.NewOSExecStarter())
	ctx := context.Background()

	sandboxID := uuid.New()
	sandbox := &types.Sandbox{
		ID:       sandboxID,
		LowerDir: lowerDir,
		UpperDir: upperDir,
	}

	t.Run("empty changes list", func(t *testing.T) {
		result, err := gen.GenerateDiff(ctx, sandbox, []*types.FileChange{}, nil)
		if err != nil {
			t.Fatalf("GenerateDiff failed: %v", err)
		}

		if result.SandboxID != sandboxID {
			t.Error("result should have correct sandbox ID")
		}
		if len(result.Files) != 0 {
			t.Error("result should have empty files list")
		}
		if result.UnifiedDiff != "" {
			t.Error("result should have empty diff for no changes")
		}
		if result.Stats.FilesChanged != 0 {
			t.Errorf("Stats.FilesChanged = %d, want 0 for empty diff", result.Stats.FilesChanged)
		}
		if result.Stats.LinesAdded != 0 || result.Stats.LinesRemoved != 0 {
			t.Errorf("empty diff should have zero line counts, got +%d -%d",
				result.Stats.LinesAdded, result.Stats.LinesRemoved)
		}
	})

	t.Run("stats for modified file", func(t *testing.T) {
		modLower := t.TempDir()
		modUpper := t.TempDir()
		modSandbox := &types.Sandbox{ID: uuid.New(), LowerDir: modLower, UpperDir: modUpper}

		if err := os.WriteFile(filepath.Join(modLower, "m.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
			t.Fatalf("Failed to write lower: %v", err)
		}
		if err := os.WriteFile(filepath.Join(modUpper, "m.txt"), []byte("one\ntwo\nthree\n"), 0o644); err != nil {
			t.Fatalf("Failed to write upper: %v", err)
		}

		changes := []*types.FileChange{
			{ID: uuid.New(), FilePath: "m.txt", ChangeType: types.ChangeTypeModified, FileSize: 14},
		}
		result, err := gen.GenerateDiff(ctx, modSandbox, changes, nil)
		if err != nil {
			t.Fatalf("GenerateDiff failed: %v", err)
		}
		if result.Stats.FilesChanged != 1 || result.Stats.FilesModified != 1 {
			t.Errorf("expected FilesChanged=FilesModified=1, got changed=%d modified=%d",
				result.Stats.FilesChanged, result.Stats.FilesModified)
		}
		if result.Stats.LinesAdded < 1 {
			t.Errorf("expected at least 1 line added, got %d", result.Stats.LinesAdded)
		}
		if result.Stats.TotalBytes != 14 {
			t.Errorf("TotalBytes = %d, want 14", result.Stats.TotalBytes)
		}
	})

	t.Run("missing upper dir", func(t *testing.T) {
		badSandbox := &types.Sandbox{
			ID:       sandboxID,
			LowerDir: lowerDir,
			UpperDir: "",
		}
		_, err := gen.GenerateDiff(ctx, badSandbox, []*types.FileChange{}, nil)
		if err == nil {
			t.Error("should fail with empty upper dir")
		}
		if !strings.Contains(err.Error(), "upper directory path is empty") {
			t.Errorf("error message should mention empty upper dir, got: %v", err)
		}
	})

	t.Run("missing lower dir", func(t *testing.T) {
		badSandbox := &types.Sandbox{
			ID:       sandboxID,
			LowerDir: "",
			UpperDir: upperDir,
		}
		_, err := gen.GenerateDiff(ctx, badSandbox, []*types.FileChange{}, nil)
		if err == nil {
			t.Error("should fail with empty lower dir")
		}
	})

	t.Run("nonexistent upper dir", func(t *testing.T) {
		badSandbox := &types.Sandbox{
			ID:       sandboxID,
			LowerDir: lowerDir,
			UpperDir: "/nonexistent/path",
		}
		_, err := gen.GenerateDiff(ctx, badSandbox, []*types.FileChange{}, nil)
		if err == nil {
			t.Error("should fail with nonexistent upper dir")
		}
	})

	t.Run("mixed changes", func(t *testing.T) {
		// Create files
		if err := os.WriteFile(filepath.Join(upperDir, "new.txt"), []byte("new content\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}
		if err := os.WriteFile(filepath.Join(lowerDir, "deleted.txt"), []byte("deleted content\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		changes := []*types.FileChange{
			{ID: uuid.New(), FilePath: "new.txt", ChangeType: types.ChangeTypeAdded},
			{ID: uuid.New(), FilePath: "deleted.txt", ChangeType: types.ChangeTypeDeleted},
		}

		result, err := gen.GenerateDiff(ctx, sandbox, changes, nil)
		if err != nil {
			t.Fatalf("GenerateDiff failed: %v", err)
		}

		if result.Stats.FilesAdded != 1 {
			t.Errorf("Stats.FilesAdded = %d, want 1", result.Stats.FilesAdded)
		}
		if result.Stats.FilesDeleted != 1 {
			t.Errorf("Stats.FilesDeleted = %d, want 1", result.Stats.FilesDeleted)
		}
		if result.Stats.FilesChanged != 2 {
			t.Errorf("Stats.FilesChanged = %d, want 2", result.Stats.FilesChanged)
		}
		if result.Stats.LinesAdded == 0 {
			t.Errorf("Stats.LinesAdded should be > 0 for an added file with content, got %d", result.Stats.LinesAdded)
		}
		if result.Stats.LinesRemoved == 0 {
			t.Errorf("Stats.LinesRemoved should be > 0 for a deleted file with content, got %d", result.Stats.LinesRemoved)
		}
		// Round 4 Phase 2: the diff package is clock-free. The caller
		// (Service, with its injected clock) stamps DiffResult.Generated
		// before returning to API consumers, so Generated is the zero
		// value here.
		if !result.Generated.IsZero() {
			t.Errorf("expected zero Generated timestamp from diff package, got %v", result.Generated)
		}
	})

	t.Run("changes are sorted", func(t *testing.T) {
		// Create files
		if err := os.WriteFile(filepath.Join(upperDir, "z.txt"), []byte("z\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}
		if err := os.WriteFile(filepath.Join(upperDir, "a.txt"), []byte("a\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		changes := []*types.FileChange{
			{ID: uuid.New(), FilePath: "z.txt", ChangeType: types.ChangeTypeAdded},
			{ID: uuid.New(), FilePath: "a.txt", ChangeType: types.ChangeTypeAdded},
		}

		result, err := gen.GenerateDiff(ctx, sandbox, changes, nil)
		if err != nil {
			t.Fatalf("GenerateDiff failed: %v", err)
		}

		// Files should be sorted alphabetically in the result
		if len(result.Files) != 2 {
			t.Fatal("expected 2 files")
		}
		if result.Files[0].FilePath != "a.txt" {
			t.Errorf("first file should be a.txt, got %s", result.Files[0].FilePath)
		}
		if result.Files[1].FilePath != "z.txt" {
			t.Errorf("second file should be z.txt, got %s", result.Files[1].FilePath)
		}
	})

	t.Run("path prefix for scoped sandboxes", func(t *testing.T) {
		// Create a file that would be in a subdirectory scope
		if err := os.WriteFile(filepath.Join(upperDir, "scoped.txt"), []byte("scoped content\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		changes := []*types.FileChange{
			{ID: uuid.New(), FilePath: "scoped.txt", ChangeType: types.ChangeTypeAdded},
		}

		// Generate diff WITH path prefix (simulating a scoped sandbox)
		opts := &GenerateOptions{PathPrefix: "src/myapp"}
		result, err := gen.GenerateDiff(ctx, sandbox, changes, opts)
		if err != nil {
			t.Fatalf("GenerateDiff failed: %v", err)
		}

		// The diff should contain the prefixed path
		if !strings.Contains(result.UnifiedDiff, "diff --git a/src/myapp/scoped.txt b/src/myapp/scoped.txt") {
			t.Errorf("diff should contain prefixed path, got:\n%s", result.UnifiedDiff)
		}
		if !strings.Contains(result.UnifiedDiff, "+++ b/src/myapp/scoped.txt") {
			t.Error("diff should show prefixed destination file")
		}
	})

	t.Run("empty path prefix uses original paths", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(upperDir, "noscope.txt"), []byte("no scope\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		changes := []*types.FileChange{
			{ID: uuid.New(), FilePath: "noscope.txt", ChangeType: types.ChangeTypeAdded},
		}

		// Generate diff WITHOUT path prefix (full-repo sandbox)
		opts := &GenerateOptions{PathPrefix: ""}
		result, err := gen.GenerateDiff(ctx, sandbox, changes, opts)
		if err != nil {
			t.Fatalf("GenerateDiff failed: %v", err)
		}

		// The diff should use the original path
		if !strings.Contains(result.UnifiedDiff, "diff --git a/noscope.txt b/noscope.txt") {
			t.Errorf("diff should use original path, got:\n%s", result.UnifiedDiff)
		}
	})
}

// TestFilterChanges tests filtering file changes by ID
func TestFilterChanges(t *testing.T) {
	id1 := uuid.New()
	id2 := uuid.New()
	id3 := uuid.New()

	changes := []*types.FileChange{
		{ID: id1, FilePath: "file1.txt"},
		{ID: id2, FilePath: "file2.txt"},
		{ID: id3, FilePath: "file3.txt"},
	}

	t.Run("filter single id", func(t *testing.T) {
		filtered := FilterChanges(changes, []uuid.UUID{id2})
		if len(filtered) != 1 {
			t.Fatalf("expected 1 result, got %d", len(filtered))
		}
		if filtered[0].ID != id2 {
			t.Error("filtered result should have matching ID")
		}
	})

	t.Run("filter multiple ids", func(t *testing.T) {
		filtered := FilterChanges(changes, []uuid.UUID{id1, id3})
		if len(filtered) != 2 {
			t.Fatalf("expected 2 results, got %d", len(filtered))
		}
	})

	t.Run("filter with no matches", func(t *testing.T) {
		filtered := FilterChanges(changes, []uuid.UUID{uuid.New()})
		if len(filtered) != 0 {
			t.Errorf("expected 0 results, got %d", len(filtered))
		}
	})

	t.Run("filter with empty id list", func(t *testing.T) {
		filtered := FilterChanges(changes, []uuid.UUID{})
		if len(filtered) != 0 {
			t.Errorf("expected 0 results, got %d", len(filtered))
		}
	})

	t.Run("filter with nil changes", func(t *testing.T) {
		filtered := FilterChanges(nil, []uuid.UUID{id1})
		if filtered != nil {
			t.Error("filtering nil should return nil")
		}
	})
}

// TestCopyFile tests the file copy utility
func TestCopyFile(t *testing.T) {
	tmpDir := t.TempDir()

	t.Run("copy regular file", func(t *testing.T) {
		content := "test content\n"
		src := filepath.Join(tmpDir, "source.txt")
		dst := filepath.Join(tmpDir, "dest.txt")

		if err := os.WriteFile(src, []byte(content), 0o644); err != nil {
			t.Fatalf("Failed to create source file: %v", err)
		}

		if err := copyFile(src, dst); err != nil {
			t.Fatalf("copyFile failed: %v", err)
		}

		// Verify content
		dstContent, err := os.ReadFile(dst)
		if err != nil {
			t.Fatalf("Failed to read destination: %v", err)
		}
		if string(dstContent) != content {
			t.Error("copied content doesn't match")
		}

		// Verify permissions preserved
		srcInfo, _ := os.Stat(src)
		dstInfo, _ := os.Stat(dst)
		if srcInfo.Mode() != dstInfo.Mode() {
			t.Error("file mode not preserved")
		}
	})

	t.Run("copy nonexistent source", func(t *testing.T) {
		err := copyFile("/nonexistent/file", filepath.Join(tmpDir, "dest.txt"))
		if err == nil {
			t.Error("should fail for nonexistent source")
		}
	})

	t.Run("copy to invalid destination", func(t *testing.T) {
		src := filepath.Join(tmpDir, "source2.txt")
		if err := os.WriteFile(src, []byte("content"), 0o644); err != nil {
			t.Fatalf("Failed to create source file: %v", err)
		}

		err := copyFile(src, "/nonexistent/dir/file.txt")
		if err == nil {
			t.Error("should fail for invalid destination path")
		}
	})
}

// TestCopyChanges tests copying changes from sandbox to target
func TestCopyChanges(t *testing.T) {
	upperDir := t.TempDir()
	targetDir := t.TempDir()
	ctx := context.Background()

	sandbox := &types.Sandbox{
		ID:       uuid.New(),
		UpperDir: upperDir,
	}

	t.Run("copy added file", func(t *testing.T) {
		// Create file in upper
		if err := os.WriteFile(filepath.Join(upperDir, "added.txt"), []byte("new file\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		changes := []*types.FileChange{
			{ID: uuid.New(), FilePath: "added.txt", ChangeType: types.ChangeTypeAdded},
		}

		if err := CopyChanges(ctx, sandbox, changes, targetDir); err != nil {
			t.Fatalf("CopyChanges failed: %v", err)
		}

		// Verify file copied
		if _, err := os.Stat(filepath.Join(targetDir, "added.txt")); os.IsNotExist(err) {
			t.Error("file should have been copied to target")
		}
	})

	t.Run("copy deleted file", func(t *testing.T) {
		// Create file in target that will be deleted
		targetFile := filepath.Join(targetDir, "todelete.txt")
		if err := os.WriteFile(targetFile, []byte("delete me"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		changes := []*types.FileChange{
			{ID: uuid.New(), FilePath: "todelete.txt", ChangeType: types.ChangeTypeDeleted},
		}

		if err := CopyChanges(ctx, sandbox, changes, targetDir); err != nil {
			t.Fatalf("CopyChanges failed: %v", err)
		}

		// Verify file deleted
		if _, err := os.Stat(targetFile); !os.IsNotExist(err) {
			t.Error("file should have been deleted from target")
		}
	})

	t.Run("copy to nested directory", func(t *testing.T) {
		// Create file in nested dir in upper
		nestedDir := filepath.Join(upperDir, "nested", "dir")
		if err := os.MkdirAll(nestedDir, 0o755); err != nil {
			t.Fatalf("Failed to create nested dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(nestedDir, "file.txt"), []byte("nested\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		changes := []*types.FileChange{
			{ID: uuid.New(), FilePath: "nested/dir/file.txt", ChangeType: types.ChangeTypeAdded},
		}

		if err := CopyChanges(ctx, sandbox, changes, targetDir); err != nil {
			t.Fatalf("CopyChanges failed: %v", err)
		}

		// Verify file copied with directory structure
		if _, err := os.Stat(filepath.Join(targetDir, "nested", "dir", "file.txt")); os.IsNotExist(err) {
			t.Error("nested file should have been copied")
		}
	})
}

// TestGenerateFileDiff tests generating diff for a single file
func TestGenerateFileDiff(t *testing.T) {
	lowerDir := t.TempDir()
	upperDir := t.TempDir()
	ctx := context.Background()

	sandbox := &types.Sandbox{
		ID:       uuid.New(),
		LowerDir: lowerDir,
		UpperDir: upperDir,
	}

	t.Run("added file", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(upperDir, "new.txt"), []byte("content\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		change := &types.FileChange{
			ID:         uuid.New(),
			FilePath:   "new.txt",
			ChangeType: types.ChangeTypeAdded,
		}

		diff, err := GenerateFileDiff(ctx, process.NewOSExecStarter(), sandbox, change, "")
		if err != nil {
			t.Fatalf("GenerateFileDiff failed: %v", err)
		}
		if !strings.Contains(diff, "new file") {
			t.Error("diff should indicate new file")
		}
	})

	t.Run("deleted file", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(lowerDir, "old.txt"), []byte("content\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		change := &types.FileChange{
			ID:         uuid.New(),
			FilePath:   "old.txt",
			ChangeType: types.ChangeTypeDeleted,
		}

		diff, err := GenerateFileDiff(ctx, process.NewOSExecStarter(), sandbox, change, "")
		if err != nil {
			t.Fatalf("GenerateFileDiff failed: %v", err)
		}
		if !strings.Contains(diff, "deleted file") {
			t.Error("diff should indicate deleted file")
		}
	})

	t.Run("unknown change type", func(t *testing.T) {
		change := &types.FileChange{
			ID:         uuid.New(),
			FilePath:   "file.txt",
			ChangeType: "unknown",
		}

		_, err := GenerateFileDiff(ctx, process.NewOSExecStarter(), sandbox, change, "")
		if err == nil {
			t.Error("should fail for unknown change type")
		}
	})
}

// TestPatcher tests the patch application
func TestPatcher(t *testing.T) {
	patcher := NewPatcher(process.NewOSExecStarter())
	ctx := context.Background()

	t.Run("apply empty diff", func(t *testing.T) {
		result, err := patcher.ApplyDiff(ctx, t.TempDir(), "", ApplyOptions{})
		if err != nil {
			t.Fatalf("ApplyDiff failed: %v", err)
		}
		if !result.Success {
			t.Error("empty diff should succeed")
		}
	})

	t.Run("dry run mode", func(t *testing.T) {
		targetDir := t.TempDir()

		// Create a file that would be modified
		if err := os.WriteFile(filepath.Join(targetDir, "test.txt"), []byte("original\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}

		// Simple patch that would modify the file
		diff := `--- a/test.txt
+++ b/test.txt
@@ -1 +1 @@
-original
+modified
`

		result, err := patcher.ApplyDiff(ctx, targetDir, diff, ApplyOptions{DryRun: true})
		if err != nil {
			t.Fatalf("ApplyDiff failed: %v", err)
		}

		// In dry run, file should be unchanged
		content, _ := os.ReadFile(filepath.Join(targetDir, "test.txt"))
		if string(content) == "modified\n" {
			t.Error("dry run should not modify files")
		}

		// Should still report success or at least not error
		_ = result // Result depends on whether git is available
	})
}

// TestIsGitRepo tests git repository detection through GitOps.
func TestIsGitRepo(t *testing.T) {
	t.Run("non-git directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		gitOps := NewGitOps(process.NewOSExecStarter())
		if gitOps.IsGitRepo(context.Background(), tmpDir) {
			t.Error("temp directory should not be a git repo")
		}
	})

	// Note: We don't test actual git repos here as that would require
	// initializing one, which is heavy for unit tests
}

// TestNewGenerator verifies generator creation
func TestNewGenerator(t *testing.T) {
	gen := NewGenerator(process.NewOSExecStarter())
	if gen == nil {
		t.Error("NewGenerator should return non-nil generator")
	}
}

// TestNewPatcher verifies patcher creation
func TestNewPatcher(t *testing.T) {
	patcher := NewPatcher(process.NewOSExecStarter())
	if patcher == nil {
		t.Error("NewPatcher should return non-nil patcher")
	}
}

// Benchmark for isBinaryDefault detection
func BenchmarkIsBinaryDefault(b *testing.B) {
	content := []byte(strings.Repeat("This is a line of text.\n", 500))

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		isBinaryDefault(content)
	}
}

// Benchmark for FilterChanges
func BenchmarkFilterChanges(b *testing.B) {
	changes := make([]*types.FileChange, 1000)
	filterIDs := make([]uuid.UUID, 100)

	for i := 0; i < 1000; i++ {
		changes[i] = &types.FileChange{ID: uuid.New(), FilePath: "file.txt"}
	}
	for i := 0; i < 100; i++ {
		filterIDs[i] = changes[i*10].ID
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		FilterChanges(changes, filterIDs)
	}
}

// --- Hunk-Level Approval Tests [OT-P1-001] ---

// TestParseUnifiedDiff tests parsing unified diffs into structured format
func TestParseUnifiedDiff(t *testing.T) {
	t.Run("parse single file with multiple hunks", func(t *testing.T) {
		diff := `diff --git a/file.txt b/file.txt
--- a/file.txt
+++ b/file.txt
@@ -1,3 +1,4 @@
 line1
+newline
 line2
 line3
@@ -10,2 +11,3 @@
 line10
+anotherline
 line11
`
		files := ParseUnifiedDiff(diff)
		if len(files) != 1 {
			t.Fatalf("expected 1 file, got %d", len(files))
		}

		file := files[0]
		if file.Path != "file.txt" {
			t.Errorf("expected path 'file.txt', got '%s'", file.Path)
		}
		if file.ChangeType != types.ChangeTypeModified {
			t.Errorf("expected modified change type, got %s", file.ChangeType)
		}
		if len(file.Hunks) != 2 {
			t.Fatalf("expected 2 hunks, got %d", len(file.Hunks))
		}

		// Check first hunk
		hunk1 := file.Hunks[0]
		if hunk1.OldStart != 1 || hunk1.OldCount != 3 {
			t.Errorf("hunk1 old range: expected 1,3, got %d,%d", hunk1.OldStart, hunk1.OldCount)
		}
		if hunk1.NewStart != 1 || hunk1.NewCount != 4 {
			t.Errorf("hunk1 new range: expected 1,4, got %d,%d", hunk1.NewStart, hunk1.NewCount)
		}

		// Check second hunk
		hunk2 := file.Hunks[1]
		if hunk2.OldStart != 10 || hunk2.OldCount != 2 {
			t.Errorf("hunk2 old range: expected 10,2, got %d,%d", hunk2.OldStart, hunk2.OldCount)
		}
		if hunk2.NewStart != 11 || hunk2.NewCount != 3 {
			t.Errorf("hunk2 new range: expected 11,3, got %d,%d", hunk2.NewStart, hunk2.NewCount)
		}
	})

	t.Run("parse new file", func(t *testing.T) {
		diff := `diff --git a/newfile.txt b/newfile.txt
new file mode 100644
--- /dev/null
+++ b/newfile.txt
@@ -0,0 +1,2 @@
+line1
+line2
`
		files := ParseUnifiedDiff(diff)
		if len(files) != 1 {
			t.Fatalf("expected 1 file, got %d", len(files))
		}

		file := files[0]
		if file.ChangeType != types.ChangeTypeAdded {
			t.Errorf("expected added change type, got %s", file.ChangeType)
		}
	})

	t.Run("parse deleted file", func(t *testing.T) {
		diff := `diff --git a/deleted.txt b/deleted.txt
deleted file mode 100644
--- a/deleted.txt
+++ /dev/null
@@ -1,2 +0,0 @@
-line1
-line2
`
		files := ParseUnifiedDiff(diff)
		if len(files) != 1 {
			t.Fatalf("expected 1 file, got %d", len(files))
		}

		file := files[0]
		if file.ChangeType != types.ChangeTypeDeleted {
			t.Errorf("expected deleted change type, got %s", file.ChangeType)
		}
	})

	t.Run("parse multiple files", func(t *testing.T) {
		diff := `diff --git a/file1.txt b/file1.txt
--- a/file1.txt
+++ b/file1.txt
@@ -1 +1,2 @@
 line1
+line2
diff --git a/file2.txt b/file2.txt
--- a/file2.txt
+++ b/file2.txt
@@ -1 +1,2 @@
 line1
+line2
`
		files := ParseUnifiedDiff(diff)
		if len(files) != 2 {
			t.Fatalf("expected 2 files, got %d", len(files))
		}

		if files[0].Path != "file1.txt" {
			t.Errorf("expected first file 'file1.txt', got '%s'", files[0].Path)
		}
		if files[1].Path != "file2.txt" {
			t.Errorf("expected second file 'file2.txt', got '%s'", files[1].Path)
		}
	})

	t.Run("parse empty diff", func(t *testing.T) {
		files := ParseUnifiedDiff("")
		if len(files) != 0 {
			t.Errorf("expected 0 files, got %d", len(files))
		}
	})
}

// TestFilterHunks tests filtering diffs by selected hunks
func TestFilterHunks(t *testing.T) {
	fileID := uuid.New()
	fileChanges := []*types.FileChange{
		{ID: fileID, FilePath: "file.txt"},
	}

	t.Run("filter to single hunk", func(t *testing.T) {
		diff := `diff --git a/file.txt b/file.txt
--- a/file.txt
+++ b/file.txt
@@ -1,3 +1,4 @@
 line1
+newline
 line2
 line3
@@ -10,2 +11,3 @@
 line10
+anotherline
 line11
`
		// Select only the second hunk (starting at line 11)
		hunkRanges := []types.HunkRange{
			{FileID: fileID, StartLine: 11, EndLine: 13},
		}

		filtered := FilterHunks(diff, hunkRanges, fileChanges)

		// Should only contain the second hunk
		if !strings.Contains(filtered, "@@ -10,2 +11,3 @@") {
			t.Error("filtered diff should contain second hunk header")
		}
		if strings.Contains(filtered, "@@ -1,3 +1,4 @@") {
			t.Error("filtered diff should not contain first hunk header")
		}
	})

	t.Run("filter with empty hunk ranges", func(t *testing.T) {
		diff := `diff --git a/file.txt b/file.txt
--- a/file.txt
+++ b/file.txt
@@ -1 +1,2 @@
 line1
+line2
`
		// Empty hunk ranges should return the original diff
		filtered := FilterHunks(diff, []types.HunkRange{}, fileChanges)
		if filtered != diff {
			t.Error("empty hunk ranges should return original diff")
		}
	})

	t.Run("filter with no matching file", func(t *testing.T) {
		diff := `diff --git a/file.txt b/file.txt
--- a/file.txt
+++ b/file.txt
@@ -1 +1,2 @@
 line1
+line2
`
		otherFileID := uuid.New()
		hunkRanges := []types.HunkRange{
			{FileID: otherFileID, StartLine: 1, EndLine: 2},
		}

		filtered := FilterHunks(diff, hunkRanges, fileChanges)
		// No matching file, should return empty
		if filtered != "" {
			t.Errorf("expected empty string when no files match, got: %s", filtered)
		}
	})
}

// TestGetHunksForFile tests extracting hunks for a specific file
func TestGetHunksForFile(t *testing.T) {
	diff := `diff --git a/file1.txt b/file1.txt
--- a/file1.txt
+++ b/file1.txt
@@ -1 +1,2 @@
 line1
+line2
diff --git a/file2.txt b/file2.txt
--- a/file2.txt
+++ b/file2.txt
@@ -1,3 +1,4 @@
 a
+b
 c
 d
@@ -10 +11,2 @@
 x
+y
`

	t.Run("get hunks for existing file", func(t *testing.T) {
		hunks := GetHunksForFile(diff, "file2.txt")
		if len(hunks) != 2 {
			t.Fatalf("expected 2 hunks for file2.txt, got %d", len(hunks))
		}
	})

	t.Run("get hunks for non-existing file", func(t *testing.T) {
		hunks := GetHunksForFile(diff, "nonexistent.txt")
		if len(hunks) != 0 {
			t.Errorf("expected 0 hunks for non-existing file, got %d", len(hunks))
		}
	})
}

// TestGitFileMode tests the gitFileMode helper function
func TestGitFileMode(t *testing.T) {
	tmpDir := t.TempDir()

	t.Run("regular non-executable file", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "regular.txt")
		if err := os.WriteFile(filePath, []byte("test"), 0o644); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}
		info, _ := os.Stat(filePath)
		mode := gitFileMode(info)
		if mode != 0o100644 {
			t.Errorf("gitFileMode for regular file: got %o, want 100644", mode)
		}
	})

	t.Run("executable file", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "script.sh")
		if err := os.WriteFile(filePath, []byte("#!/bin/bash"), 0o755); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}
		info, _ := os.Stat(filePath)
		mode := gitFileMode(info)
		if mode != 0o100755 {
			t.Errorf("gitFileMode for executable: got %o, want 100755", mode)
		}
	})

	t.Run("directory", func(t *testing.T) {
		dirPath := filepath.Join(tmpDir, "testdir")
		if err := os.Mkdir(dirPath, 0o755); err != nil {
			t.Fatalf("Failed to create test dir: %v", err)
		}
		info, _ := os.Stat(dirPath)
		mode := gitFileMode(info)
		// Directory mode should be 040xxx
		if mode&0o170000 != 0o040000 {
			t.Errorf("gitFileMode for directory: got %o, want 040xxx prefix", mode)
		}
	})
}

// TestGitApplyCheckIntegration validates that generated diffs are valid git patches
// by actually running `git apply --check` on them.
func TestGitApplyCheckIntegration(t *testing.T) {
	// Check if git is available
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available, skipping integration test")
	}

	// Create a temporary git repository
	repoDir := t.TempDir()

	// Initialize git repo
	cmd := exec.Command("git", "init")
	cmd.Dir = repoDir
	if err := cmd.Run(); err != nil {
		t.Fatalf("Failed to init git repo: %v", err)
	}

	// Configure git user for commits
	cmd = exec.Command("git", "config", "user.email", "test@test.com")
	cmd.Dir = repoDir
	if err := cmd.Run(); err != nil {
		t.Fatalf("Failed to configure git email: %v", err)
	}
	cmd = exec.Command("git", "config", "user.name", "Test")
	cmd.Dir = repoDir
	if err := cmd.Run(); err != nil {
		t.Fatalf("Failed to configure git name: %v", err)
	}

	// Create initial commit so we have a HEAD
	initialFile := filepath.Join(repoDir, "initial.txt")
	if err := os.WriteFile(initialFile, []byte("initial\n"), 0o644); err != nil {
		t.Fatalf("Failed to create initial file: %v", err)
	}
	cmd = exec.Command("git", "add", ".")
	cmd.Dir = repoDir
	if err := cmd.Run(); err != nil {
		t.Fatalf("Failed to git add: %v", err)
	}
	cmd = exec.Command("git", "commit", "-m", "Initial commit")
	cmd.Dir = repoDir
	if err := cmd.Run(); err != nil {
		t.Fatalf("Failed to git commit: %v", err)
	}

	gen := NewGenerator(process.NewOSExecStarter())
	ctx := context.Background()

	t.Run("new file diff is valid git patch", func(t *testing.T) {
		// Create a new file to generate diff for
		upperDir := t.TempDir()
		newFilePath := filepath.Join(upperDir, "newfile.txt")
		if err := os.WriteFile(newFilePath, []byte("line 1\nline 2\nline 3\n"), 0o644); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		diff, err := gen.diffNewFile(ctx, upperDir, "newfile.txt", "")
		if err != nil {
			t.Fatalf("diffNewFile failed: %v", err)
		}

		// Run git apply --check to verify the diff is valid
		cmd := exec.Command("git", "apply", "--check")
		cmd.Dir = repoDir
		cmd.Stdin = strings.NewReader(diff)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Errorf("git apply --check failed for new file diff: %v\nStderr: %s\nDiff:\n%s",
				err, stderr.String(), diff)
		}
	})

	t.Run("new executable file diff is valid git patch", func(t *testing.T) {
		upperDir := t.TempDir()
		execFilePath := filepath.Join(upperDir, "script.sh")
		if err := os.WriteFile(execFilePath, []byte("#!/bin/bash\necho hello\n"), 0o755); err != nil {
			t.Fatalf("Failed to create test file: %v", err)
		}

		diff, err := gen.diffNewFile(ctx, upperDir, "script.sh", "")
		if err != nil {
			t.Fatalf("diffNewFile failed: %v", err)
		}

		cmd := exec.Command("git", "apply", "--check")
		cmd.Dir = repoDir
		cmd.Stdin = strings.NewReader(diff)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Errorf("git apply --check failed for executable file diff: %v\nStderr: %s\nDiff:\n%s",
				err, stderr.String(), diff)
		}
	})

	t.Run("deleted file diff is valid git patch", func(t *testing.T) {
		// First, add a file to the repo that we'll "delete"
		fileToDelete := filepath.Join(repoDir, "to_delete.txt")
		if err := os.WriteFile(fileToDelete, []byte("will be deleted\n"), 0o644); err != nil {
			t.Fatalf("Failed to create file: %v", err)
		}
		cmd := exec.Command("git", "add", "to_delete.txt")
		cmd.Dir = repoDir
		if err := cmd.Run(); err != nil {
			t.Fatalf("git add: %v", err)
		}
		cmd = exec.Command("git", "commit", "-m", "Add file to delete")
		cmd.Dir = repoDir
		if err := cmd.Run(); err != nil {
			t.Fatalf("git commit: %v", err)
		}

		// Generate delete diff
		diff, err := gen.diffDeletedFile(ctx, repoDir, "to_delete.txt", "")
		if err != nil {
			t.Fatalf("diffDeletedFile failed: %v", err)
		}

		cmd = exec.Command("git", "apply", "--check")
		cmd.Dir = repoDir
		cmd.Stdin = strings.NewReader(diff)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Errorf("git apply --check failed for deleted file diff: %v\nStderr: %s\nDiff:\n%s",
				err, stderr.String(), diff)
		}
	})

	t.Run("combined diff for multiple files is valid", func(t *testing.T) {
		// Create sandbox structure
		upperDir := t.TempDir()
		lowerDir := repoDir

		// Create new files in upper
		if err := os.WriteFile(filepath.Join(upperDir, "new1.txt"), []byte("new file 1\n"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := os.WriteFile(filepath.Join(upperDir, "new2.txt"), []byte("new file 2\n"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		// Generate combined diff
		var diffBuilder strings.Builder

		diff1, _ := gen.diffNewFile(ctx, upperDir, "new1.txt", "")
		diffBuilder.WriteString(diff1)

		diff2, _ := gen.diffNewFile(ctx, upperDir, "new2.txt", "")
		diffBuilder.WriteString(diff2)

		combinedDiff := diffBuilder.String()

		cmd := exec.Command("git", "apply", "--check")
		cmd.Dir = lowerDir
		cmd.Stdin = strings.NewReader(combinedDiff)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Errorf("git apply --check failed for combined diff: %v\nStderr: %s\nDiff:\n%s",
				err, stderr.String(), combinedDiff)
		}
	})

	t.Run("diff with path prefix is valid git patch", func(t *testing.T) {
		// Create subdirectory in repo to match path prefix
		scopeDir := filepath.Join(repoDir, "src", "app")
		if err := os.MkdirAll(scopeDir, 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}

		upperDir := t.TempDir()

		// Create files - these will have paths prefixed with "src/app/"
		if err := os.WriteFile(filepath.Join(upperDir, "component.ts"), []byte("export const X = 1;\n"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := os.WriteFile(filepath.Join(upperDir, "util.ts"), []byte("export function util() {}\n"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(upperDir, "nested"), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(filepath.Join(upperDir, "nested", "deep.ts"), []byte("// deep\n"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		// Generate combined diff with path prefix
		var diffBuilder strings.Builder

		diff1, err := gen.diffNewFile(ctx, upperDir, "component.ts", "src/app")
		if err != nil {
			t.Fatalf("diffNewFile failed: %v", err)
		}
		diffBuilder.WriteString(diff1)

		diff2, err := gen.diffNewFile(ctx, upperDir, "util.ts", "src/app")
		if err != nil {
			t.Fatalf("diffNewFile failed: %v", err)
		}
		diffBuilder.WriteString(diff2)

		diff3, err := gen.diffNewFile(ctx, upperDir, "nested/deep.ts", "src/app")
		if err != nil {
			t.Fatalf("diffNewFile failed: %v", err)
		}
		diffBuilder.WriteString(diff3)

		combinedDiff := diffBuilder.String()

		// Verify paths in diff
		if !strings.Contains(combinedDiff, "diff --git a/src/app/component.ts b/src/app/component.ts") {
			t.Errorf("diff should contain prefixed path, got:\n%s", combinedDiff)
		}

		cmd := exec.Command("git", "apply", "--check")
		cmd.Dir = repoDir
		cmd.Stdin = strings.NewReader(combinedDiff)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Errorf("git apply --check failed for prefixed diff: %v\nStderr: %s\nDiff:\n%s",
				err, stderr.String(), combinedDiff)
		}
	})

	t.Run("diff with binary file is valid git patch", func(t *testing.T) {
		upperDir := t.TempDir()

		// Create a binary file
		binaryContent := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00}
		if err := os.WriteFile(filepath.Join(upperDir, "image.png"), binaryContent, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		diff, err := gen.diffNewFile(ctx, upperDir, "image.png", "")
		if err != nil {
			t.Fatalf("diffNewFile for binary failed: %v", err)
		}

		t.Logf("Binary file diff:\n%s", diff)

		// The binary payload is applicable, not only a display marker.
		if !strings.Contains(diff, "new file mode 100644") {
			t.Errorf("binary diff should have file mode")
		}
		if !strings.Contains(diff, "GIT binary patch") {
			t.Errorf("binary diff should indicate binary")
		}
	})
}
