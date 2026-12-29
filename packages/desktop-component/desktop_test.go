package desktopcomponent_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/appdata"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

func checkDesktop(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func desktopPackage(t *testing.T, system string) (component.Entry, string) {
	t.Helper()
	tree := appTree(t)
	checkDesktop(t, os.Mkdir(filepath.Join(tree, "ui"), 0o755))
	checkDesktop(t, os.WriteFile(filepath.Join(tree, "ui", "index.html"), []byte("start"), 0o644))
	facts := appFacts()
	facts.OS, facts.Arch = system, runtime.GOARCH
	program := "api/alpha-api"
	if system == "windows" {
		name := filepath.Join(tree, filepath.FromSlash(program))
		checkDesktop(t, os.Rename(name, name+".exe"))
		program += ".exe"
	}
	facts.Desktop = &component.DesktopLaunch{SchemaVersion: 1, Binary: program, UI: "ui", Health: "/health"}
	archive := filepath.Join(t.TempDir(), "app.tar.gz")
	entry, err := component.PackApp(tree, archive, facts)
	checkDesktop(t, err)
	entry.ArtifactURL = "https://example.com/app"
	return entry, archive
}

func TestDesktopRequiresExactIsolatedTargetProof(t *testing.T) {
	entry, archive := desktopPackage(t, "linux")
	stage := filepath.Dir(archive)
	check := component.StartCheck{SchemaVersion: 2, SHA256: entry.SHA256, Started: true, CheckedAt: time.Now().UTC(), OS: entry.OS, Arch: entry.Arch, TreeSHA256: entry.TreeSHA256, Isolation: "linux-bwrap-v1"}
	try := func(c component.StartCheck) error {
		raw, err := json.Marshal(c)
		checkDesktop(t, err)
		checkDesktop(t, os.WriteFile(filepath.Join(stage, component.StartCheckFile), raw, 0o600))
		return component.RequireStarted(stage, entry)
	}
	checkDesktop(t, try(check))
	for name, mutate := range map[string]func(*component.StartCheck){
		"generic":       func(c *component.StartCheck) { c.SchemaVersion = 1 },
		"wrong target":  func(c *component.StartCheck) { c.OS = "windows" },
		"wrong tree":    func(c *component.StartCheck) { c.TreeSHA256 = strings.Repeat("0", 64) },
		"wrong archive": func(c *component.StartCheck) { c.SHA256 = strings.Repeat("1", 64) },
		"emulated":      func(c *component.StartCheck) { c.Isolation = "wine" },
		"missing time":  func(c *component.StartCheck) { c.CheckedAt = time.Time{} },
		"contradictory": func(c *component.StartCheck) { c.Reason = "failed" },
		"negative":      func(c *component.StartCheck) { c.Started = false },
	} {
		c := check
		mutate(&c)
		if err := try(c); err == nil {
			t.Fatal(name)
		}
	}
}

func TestDesktopUnpackEnforcesMeasuredCostAndLaunchFiles(t *testing.T) {
	entry, archive := desktopPackage(t, runtime.GOOS)
	if entry.ExpandedBytes <= 0 || entry.Entries < 5 {
		t.Fatal("unsigned footprint")
	}
	for name, mutate := range map[string]func(*component.Entry){
		"undercharged": func(e *component.Entry) { e.ExpandedBytes-- },
		"entries":      func(e *component.Entry) { e.Entries++ },
		"changed marker": func(e *component.Entry) {
			e.Desktop = &component.DesktopLaunch{SchemaVersion: 1, Binary: "other", UI: "screens", Health: "/health"}
		},
		"downgrade": func(e *component.Entry) { e.Desktop = nil },
	} {
		e := entry
		mutate(&e)
		if err := e.Unpack(t.Context(), archive, filepath.Join(t.TempDir(), "out")); err == nil {
			t.Fatal(name)
		}
	}
}

func TestDesktopOpenVerifiesActiveTreeAndIsolatedDataPath(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	contract, err := repocontract.LoadDefault(root)
	checkDesktop(t, err)
	apps, err := contract.AppsRoot(home)
	checkDesktop(t, err)
	key := releasetest.NewKey(t)
	entry, archive := desktopPackage(t, runtime.GOOS)
	s := appdata.OpenDesktop(home, apps, entry.ID, key.PublicPEM)
	checkDesktop(t, s.ClaimDesktop(entry.Publisher))
	dir := filepath.Join(apps, entry.ID)
	tree := filepath.Join(dir, entry.Release())
	checkDesktop(t, entry.Unpack(t.Context(), archive, tree))
	write := func(path string, value any) {
		raw, err := json.Marshal(value)
		checkDesktop(t, err)
		checkDesktop(t, os.WriteFile(path, raw, 0o600))
	}
	write(tree+".entry.json", key.Entry(t, entry))
	open := func(path string) (component.DesktopApp, error) {
		return component.ResolveDesktopApp(t.Context(), contract, home, entry.ID, path, key.PublicPEM)
	}
	if _, err := open(tree); err == nil {
		t.Fatal("unapproved release started")
	}
	write(filepath.Join(dir, repocontract.AppPointerFile), repocontract.NewAppPointer(entry.ID, entry.Release(), ""))
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", "never inherited")
	a, err := open("")
	checkDesktop(t, err)
	if a.Path != tree || a.ArchiveSHA256 != entry.SHA256 || a.DataDir != filepath.Join(home, ".vrooli", "data", "vrooli", entry.ID) {
		t.Fatal(a)
	}
	if a.Binary != filepath.Join(tree, filepath.FromSlash(entry.Desktop.Binary)) {
		t.Fatalf("resolved a different executable: %s", a.Binary)
	}
	for _, kv := range a.Environment(entry.ID, home, "child-proof", 11771) {
		if strings.Contains(kv, "never inherited") || strings.HasPrefix(kv, "VROOLI_AUTH_") {
			t.Fatal("supervisor identity leaked")
		}
	}
	if _, err := open(filepath.Join(t.TempDir(), entry.Release())); err == nil {
		t.Fatal("foreign tree started")
	}
	checkDesktop(t, os.WriteFile(a.Binary, []byte("a pr0gram"), 0o755))
	if _, err := open(""); err == nil {
		t.Fatal("tampered child started")
	}
}
