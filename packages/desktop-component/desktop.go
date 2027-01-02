package desktopcomponent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/vrooli/api-core/parentlifetime"
	"github.com/vrooli/binaryfetch"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
)

// DesktopLaunch describes an app whose API runs privately and whose built
// screens are served by the desktop supervisor. All paths are package-relative.
// No arguments, environment, URL or path can be supplied by a launch caller.
type DesktopLaunch struct {
	SchemaVersion int    `json:"schema_version"`
	Binary        string `json:"binary"`
	UI            string `json:"ui"`
	Health        string `json:"health"`
}

func (d DesktopLaunch) Validate(system string) error {
	if d.SchemaVersion != 1 || !packagePath(d.Binary) || !packagePath(d.UI) || strings.HasPrefix(d.Binary, d.UI+"/") ||
		(system == "windows") != strings.HasSuffix(strings.ToLower(d.Binary), ".exe") ||
		!strings.HasPrefix(d.Health, "/") || !packagePath(strings.TrimPrefix(d.Health, "/")) || path.Clean(d.Health) != d.Health {
		return errors.New("invalid private desktop launch")
	}
	return nil
}

func packagePath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\x00\\:#?%\r\n") && filepath.IsLocal(filepath.FromSlash(name))
}

func (d DesktopLaunch) checkFiles(tree, system string) error {
	if err := d.Validate(system); err != nil {
		return err
	}
	for _, name := range []string{d.Binary, d.UI + "/index.html"} {
		info, err := os.Lstat(filepath.Join(tree, filepath.FromSlash(name)))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("missing desktop app file %s", name)
		}
	}
	return nil
}

// DesktopApp is an installed and verified launch. The caller must authorize
// this release for the selected app before starting it.
type DesktopApp struct {
	Path, Binary, UI, Health, DataDir, Version, ArchiveSHA256 string
	Proven                                                    bool
}

// ResolveDesktopApp authenticates the exact tree again before each launch.
// contract and publicKey come from the verified desktop layout. The
// installer can try a staged release by path before current.json is switched.
// A normal open supplies no path and can only use the current release.
func ResolveDesktopApp(ctx context.Context, contract *repocontract.Contract, home, app, requested string, publicKey []byte) (DesktopApp, error) {
	if !repocontract.IsScenarioSlug(app) || !filepath.IsAbs(home) || contract == nil {
		return DesktopApp{}, errors.New("invalid desktop app or installation")
	}
	root, err := contract.AppsRoot(home)
	if err != nil {
		return DesktopApp{}, err
	}
	dir := filepath.Join(root, app)
	trial := requested != ""
	if requested == "" {
		pointer, err := repocontract.ReadAppPointer(dir, app)
		if err != nil {
			return DesktopApp{}, err
		}
		requested = filepath.Join(dir, pointer.Current)
	}
	release := filepath.Base(requested)
	if !repocontract.IsAppRelease(release) || requested != filepath.Join(dir, release) {
		return DesktopApp{}, errors.New("desktop release is outside its application folder")
	}
	for p := requested; p != filepath.Clean(home); p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() || filepath.Dir(p) == p {
			return DesktopApp{}, errors.New("desktop installation path is missing or redirected")
		}
	}
	entryPath := requested + ".entry.json"
	info, err := os.Lstat(entryPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 3<<20 {
		return DesktopApp{}, errors.New("desktop app entry is missing or invalid")
	}
	raw, err := os.ReadFile(entryPath)
	if err != nil {
		return DesktopApp{}, err
	}
	var signed SignedEntry
	if err := json.Unmarshal(raw, &signed); err != nil {
		return DesktopApp{}, err
	}
	if err := signed.Verify(string(publicKey)); err != nil {
		return DesktopApp{}, fmt.Errorf("verify desktop app signature: %w", err)
	}
	e := signed.Entry
	if e.Kind != KindApp || e.ID != app || e.Release() != release || e.Desktop == nil || !e.Compatible("", runtime.GOOS, runtime.GOARCH) {
		return DesktopApp{}, errors.New("wrong desktop application, release or platform")
	}
	got, err := binaryfetch.TreeDigestContext(ctx, requested)
	if err != nil {
		return DesktopApp{}, err
	}
	if got != e.TreeSHA256 {
		return DesktopApp{}, errors.New("installed app files differ from the signed package")
	}
	if err := e.VerifyAppTree(requested); err != nil {
		return DesktopApp{}, err
	}
	store := appdata.OpenDesktop(home, root, app, publicKey)
	if err := store.MayStartDesktop(requested, e.Publisher, trial); err != nil {
		return DesktopApp{}, err
	}
	data, err := store.DesktopDataDir()
	if err != nil {
		return DesktopApp{}, err
	}
	return DesktopApp{Path: requested, Binary: filepath.Join(requested, filepath.FromSlash(e.Desktop.Binary)),
		UI: filepath.Join(requested, filepath.FromSlash(e.Desktop.UI)), Health: e.Desktop.Health,
		DataDir: data, Version: e.Version, ArchiveSHA256: e.SHA256, Proven: e.HasDesktopProof()}, nil
}

// Environment is the complete app-specific launch environment. Add private
// OS temporary paths as needed, never the parent environment or its bearer.
func (a DesktopApp) Environment(app, home, proof string, port int) []string {
	env := []string{
		"HOME=" + home, "USERPROFILE=" + home, "LANG=C.UTF-8",
		"API_PORT=" + strconv.Itoa(port), "API_BIND_ADDRESS=127.0.0.1",
		"VROOLI_LIFECYCLE_MANAGED=true", "VROOLI_API_SKIP_STALE_CHECK=true",
		"VROOLI_DESKTOP_MODE=true", "VROOLI_DESKTOP_APP_TOKEN_FILE=" + proof,
		"SCENARIO_PATH=" + a.Path, "VROOLI_RUNTIME_RELEASE_ID=" + a.ArchiveSHA256,
		"VROOLI_SCENARIO_DIR=" + a.Path, "SCENARIO_DATA_DIR=" + a.DataDir, "SCENARIO_NAME=" + app, "VROOLI_SCENARIO=" + app,
	}

	if runtime.GOOS == "windows" {
		// A packaged desktop has no shared console for CTRL_BREAK_EVENT.
		env = append(env, parentlifetime.Env+"="+parentlifetime.Pipe)
	}
	return env
}
