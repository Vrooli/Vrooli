package releaseinstall

import (
	"archive/tar"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractSourceArchiveLinksWithoutWindowsSymlinkPrivilege(t *testing.T) {
	original := createSymlink
	t.Cleanup(func() { createSymlink = original })
	createSymlink = func(link, target string) error {
		if filepath.IsAbs(link) || filepath.Base(target) == "external" {
			t.Fatalf("attempted to create an external link %s -> %s", target, link)
		}
		return os.ErrPermission
	}
	archive := filepath.Join(t.TempDir(), "source.tar.gz")
	writeSourceArchive(t, archive, []tarFixtureEntry{
		{name: "Vrooli/go.mod", body: "module example.org/trial\n"},
		// A release's aliases can sort before the files they reference.
		{name: "Vrooli/templates/strategies/desktop", typeflag: tar.TypeSymlink, linkname: "../vanilla"},
		{name: "Vrooli/early", typeflag: tar.TypeSymlink, linkname: "alias"},
		{name: "Vrooli/alias", typeflag: tar.TypeSymlink, linkname: "templates/vanilla/main.js"},
		{name: "Vrooli/instructions", typeflag: tar.TypeSymlink, linkname: "/build/Vrooli/AGENTS.md"},
		{name: "Vrooli/external", typeflag: tar.TypeSymlink, linkname: "/private/research"},
		// A generated CLI isn't in the release source selection.
		{name: "Vrooli/app/tool", typeflag: tar.TypeSymlink, linkname: "cli"},
		{name: "Vrooli/templates/vanilla/main.js", body: "entry"},
		{name: "Vrooli/AGENTS.md", body: "instructions"},
	})
	root, err := extractSourceArchive(archive, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"templates/strategies/desktop/main.js": "entry", "alias": "entry", "early": "entry", "instructions": "instructions",
	} {
		if data, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(data) != want {
			t.Fatalf("%s = %q, %v, want %q", name, data, err, want)
		}
	}
	for _, name := range []string{"external", "app/tool"} {
		if _, err := os.Lstat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected %s in extracted source: %v", name, err)
		}
	}
}

func TestExtractSourceArchiveLinkCannotReplaceAParent(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "source.tar.gz")
	writeSourceArchive(t, archive, []tarFixtureEntry{
		{name: "Vrooli/go.mod", body: "module example.org/trial\n"},
		{name: "Vrooli/folder", typeflag: tar.TypeSymlink, linkname: "."},
		{name: "Vrooli/folder/alias", typeflag: tar.TypeSymlink, linkname: "../go.mod"},
	})
	if _, err := extractSourceArchive(archive, t.TempDir()); err == nil || !strings.Contains(err.Error(), "refusing to replace") {
		t.Fatalf("link used as a parent directory: %v", err)
	}
}

func TestExtractSourceArchiveLinkCannotEscapePublishedDirectory(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "source.tar.gz")
	writeSourceArchive(t, archive, []tarFixtureEntry{
		{name: "Vrooli/go.mod", body: "module example.org/trial\n"},
		// Only Vrooli/ moves out of the private staging directory.
		{name: "Vrooli/link", typeflag: tar.TypeSymlink, linkname: "../neighbor"},
	})
	if _, err := extractSourceArchive(archive, t.TempDir()); err == nil || !strings.Contains(err.Error(), "escapes the extraction root") {
		t.Fatalf("unsafe link accepted: %v", err)
	}
}
