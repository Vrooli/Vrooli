package filepreview

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveMarksEditableTextTargets(t *testing.T) {
	root := t.TempDir()
	write := filepath.Join(root, "plan.md")
	if err := os.WriteFile(write, []byte("# Plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	readOnly := filepath.Join(root, "locked.txt")
	if err := os.WriteFile(readOnly, []byte("locked\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	svg := filepath.Join(root, "drawing.svg")
	if err := os.WriteFile(svg, []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	large := filepath.Join(root, "large.patch")
	if err := os.WriteFile(large, []byte("--- a\n+++ b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &Resolver{ProjectRoot: root, MaxTextBytes: 8}
	cases := []struct {
		path    string
		canEdit bool
	}{
		{write, true},
		{readOnly, false},
		{svg, false},
		{large, false},
		{root, false},
	}
	for _, tc := range cases {
		target, err := r.Resolve("", nil, tc.path)
		if err != nil {
			t.Fatalf("resolve %s: %v", tc.path, err)
		}
		if target.CanEdit != tc.canEdit {
			t.Errorf("%s CanEdit = %v, want %v", filepath.Base(tc.path), target.CanEdit, tc.canEdit)
		}
	}
}

func TestWriteTextSavesPatchSource(t *testing.T) {
	r := &Resolver{ProjectRoot: t.TempDir()}
	const before = "--- a/file\n+++ b/file\n@@ -1 +1 @@\n-old\n+new\n"
	const after = "--- a/file\n+++ b/file\n@@ -1 +1 @@\n-old\n+edited\n"
	for _, name := range []string{"change.diff", "change.patch"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(r.ProjectRoot, name)
			if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
				t.Fatal(err)
			}
			target, err := r.Resolve("", nil, path)
			if err != nil {
				t.Fatal(err)
			}
			content, truncated, err := r.ReadText(target)
			if err != nil || truncated || content != before {
				t.Fatalf("ReadText = %q, %v, %v", content, truncated, err)
			}
			result, err := r.WriteText(target, ContentRevision(content), after)
			if err != nil {
				t.Fatal(err)
			}
			if result.Kind != KindDiff || !result.CanEdit || result.Revision != ContentRevision(after) {
				t.Fatalf("saved patch = %+v", result)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != after {
				t.Fatalf("patch on disk = %q, %v", got, err)
			}
		})
	}
}

func TestWriteTextSavesWithRevisionAndPreservesMode(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(path, []byte("before\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	r := &Resolver{ProjectRoot: root}
	target, err := r.Resolve("", nil, path)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	revision := ContentRevision(string(content))
	result, err := r.WriteText(target, revision, "after\n")
	if err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "after\n" {
		t.Fatalf("content = %q", got)
	}
	if result.Revision != ContentRevision("after\n") || result.SizeBytes != 6 || !result.CanEdit {
		t.Fatalf("result = %+v", result)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v, want 0640", info.Mode().Perm())
	}
	updated := &Target{
		SourceInfo: result.Info, ResolvedPath: path, Kind: KindText,
		SizeBytes: result.SizeBytes, ModTimeUnixNano: result.ModTimeUnixNano,
		TextContentAvailable: true, CanEdit: result.CanEdit,
	}
	text, truncated, err := r.ReadText(updated)
	if err != nil || truncated || text != "after\n" {
		t.Fatalf("ReadText after write = %q, %v, %v", text, truncated, err)
	}
}

func TestWriteTextRejectsStaleRevisionWithoutChangingFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "plan.md")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &Resolver{ProjectRoot: root}
	target, err := r.Resolve("", nil, path)
	if err != nil {
		t.Fatal(err)
	}
	stale := ContentRevision("old\n")
	if err := os.WriteFile(path, []byte("new!\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = r.WriteText(target, stale, "mine\n")
	var fe *Error
	if !errors.As(err, &fe) || fe.Code != CodeStale {
		t.Fatalf("WriteText stale = %v, want CodeStale", err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "new!\n" {
		t.Fatalf("file changed on conflict: %q", got)
	}
}

func TestWriteTextRejectsInvalidContentReadOnlyAndOversize(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(path, []byte("text\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	r := &Resolver{ProjectRoot: root, MaxTextBytes: 8}
	target := &Target{ResolvedPath: path, Kind: KindText, SizeBytes: 5, TextContentAvailable: true, CanEdit: true}
	revision := ContentRevision("text\n")
	for name, content := range map[string]string{
		"too large": "123456789",
		"nul":       "a\x00b",
		"invalid":   "a\xffb",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := r.WriteText(target, revision, content)
			var fe *Error
			if !errors.As(err, &fe) || fe.Code != CodeInvalid && fe.Code != CodeNotPreviewable && fe.Code != CodeTooLarge {
				t.Fatalf("WriteText(%s) = %v", name, err)
			}
		})
	}
	_, err := r.WriteText(target, "", "ok")
	if err == nil {
		t.Fatal("empty revision accepted")
	}
	readOnlyResolver := &Resolver{ProjectRoot: root}
	resolved, err := readOnlyResolver.Resolve("", nil, path)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.CanEdit {
		t.Fatal("read-only file resolved editable")
	}
	if _, err := readOnlyResolver.WriteText(resolved, revision, "ok"); err == nil {
		t.Fatal("read-only file written")
	}
}

func TestWriteTextThroughSymlinkUpdatesTargetAndKeepsLink(t *testing.T) {
	root := t.TempDir()
	targetPath := filepath.Join(root, "real.txt")
	if err := os.WriteFile(targetPath, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(root, "link.txt")
	if err := os.Symlink(targetPath, linkPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	r := &Resolver{ProjectRoot: root}
	target, err := r.Resolve("", nil, linkPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.WriteText(target, ContentRevision("one\n"), "two\n"); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	if info, err := os.Lstat(linkPath); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink replaced: %v %v", info, err)
	}
	got, err := os.ReadFile(targetPath)
	if err != nil || string(got) != "two\n" {
		t.Fatalf("target content = %q, %v", got, err)
	}
}

func TestStoreReplaceAfterWriteKeepsSamePreviewIdFresh(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "plan.md")
	if err := os.WriteFile(path, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	store := NewStore(0)
	id, _, err := store.Issue("s", &Target{ResolvedPath: path, Basename: "plan.md", Kind: KindMarkdown, SourceInfo: info, SizeBytes: info.Size(), ModTimeUnixNano: info.ModTime().UnixNano(), TextContentAvailable: true, CanEdit: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("longer content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(path)
	if err := store.ReplaceAfterWrite("s", id, true, after); err != nil {
		t.Fatal(err)
	}
	entry, err := store.Lookup("s", id)
	if err != nil {
		t.Fatal(err)
	}
	if entry.SizeBytes != after.Size() || entry.ModTimeUnixNano != after.ModTime().UnixNano() || !entry.CanEdit {
		t.Fatalf("entry not refreshed: %+v", entry)
	}
	if err := store.Fresh(entry); err != nil {
		t.Fatalf("Fresh after write: %v", err)
	}
}
