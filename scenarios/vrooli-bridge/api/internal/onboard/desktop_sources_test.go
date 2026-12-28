package onboard

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

// Run against the checkout. A synthetic file list cannot catch a new local Go
// module, platform file, embed directive or required source-root marker.
func TestDesktopSourceBundle(t *testing.T) {
	if testing.Short() {
		t.Skip("invokes the Go toolchain for the paired platform")
	}
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".vrooli/repo-contract.json")); os.IsNotExist(err) {
		t.Skip("outside the Vrooli workspace")
	}
	snapshot, release, err := NewWorkingTreeSource(root, t.TempDir()).Snapshot(t.Context(), &NodePlatform{OS: "darwin", Arch: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	var buf bytes.Buffer
	if _, err := writeTarStream(&buf, snapshot.RepoDir, snapshot.Files); err != nil {
		t.Fatal(err)
	}
	entries := map[string]bool{}
	r := tar.NewReader(&buf)
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeReg || strings.HasSuffix(h.Name, ".key") || strings.Contains(h.Name, "node_modules/") || strings.HasPrefix(h.Name, "output/") {
			t.Fatalf("non-build input %s", h.Name)
		}
		entries[h.Name] = true
		if parent, _, ok := strings.Cut(h.Name, "/"); ok {
			entries[parent+"/"] = true
		}
	}
	required := []string{"cmd/vrooli/main.go", "cmd/vrooli-policy-runner/main.go", "scenarios/device-control/api/cmd/desktop-companion/main.go", "scenarios/vrooli-bridge/agent/main.go", ".vrooli/repo-contract.json"}
	contract, err := repocontract.LoadDefault(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range contract.RootMarkers().RequiredDirs {
		required = append(required, dir+"/")
	}
	for _, name := range required {
		if !entries[name] {
			t.Errorf("missing desktop source %s", name)
		}
	}
}
