package windowsprior

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

type fakeFile struct {
	data       []byte
	linked     bool
	hardlink   bool
	notRegular bool
}

type fakeHost struct {
	platformOS     string
	platformArch   string
	files          map[string]fakeFile
	dirs           map[string]bool
	treeLinked     map[string]bool
	treeHardlinked map[string]bool
	rootLinked     bool
	reg            []RegistryObservation
	regErr         error
	protected      []string
	forbidden      []string
}

func (h *fakeHost) Platform() (string, string) { return h.platformOS, h.platformArch }

func (h *fakeHost) ReadFile(filePath string, max int64) ([]byte, error) {
	file, ok := h.files[filePath]
	if !ok {
		return nil, os.ErrNotExist
	}
	if file.linked {
		return nil, ErrLinked
	}
	if file.hardlink {
		return nil, ErrHardlink
	}
	if file.notRegular {
		return nil, ErrNotRegular
	}
	if int64(len(file.data)) > max {
		return nil, ErrTooLarge
	}
	return append([]byte(nil), file.data...), nil
}

func (h *fakeHost) DigestFile(filePath string, max int64) (FileDigest, error) {
	raw, err := h.ReadFile(filePath, max)
	if err != nil {
		return FileDigest{}, err
	}
	return FileDigest{SHA256: hexSHA256(raw), SHA512: hexSHA512(raw), Bytes: int64(len(raw))}, nil
}

func (h *fakeHost) ScanTree(root string, maxFiles int, maxBytes int64) ([]TreeEntry, error) {
	if h.rootLinked {
		return nil, ErrLinked
	}
	if !h.dirs[root] {
		if _, ok := h.files[root]; ok {
			return nil, ErrNotDirectory
		}
		return nil, os.ErrNotExist
	}
	entries := make([]TreeEntry, 0)
	for dir := range h.dirs {
		if dir == root || !pathWithin(root, dir) {
			continue
		}
		rel := relativeWindows(root, dir)
		if h.treeLinked[strings.ToLower(rel)] {
			return nil, ErrLinked
		}
		entries = append(entries, TreeEntry{Path: rel, IsDir: true})
	}
	files := 0
	var total int64
	for filePath, file := range h.files {
		if !pathWithin(root, filePath) || filePath == root {
			continue
		}
		rel := relativeWindows(root, filePath)
		key := strings.ToLower(rel)
		if file.linked || h.treeLinked[key] {
			return nil, ErrLinked
		}
		if file.hardlink || h.treeHardlinked[key] {
			return nil, ErrHardlink
		}
		if file.notRegular {
			return nil, ErrNotRegular
		}
		files++
		if files > maxFiles {
			return nil, ErrTooMany
		}
		total += int64(len(file.data))
		if total > maxBytes {
			return nil, ErrTooLarge
		}
		entries = append(entries, TreeEntry{Path: rel, Bytes: int64(len(file.data)), SHA256: hexSHA256(file.data)})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	return entries, nil
}

func (h *fakeHost) Registration(scope, guid string) ([]RegistryObservation, error) {
	if h.regErr != nil {
		return nil, h.regErr
	}
	return append([]RegistryObservation(nil), h.reg...), nil
}

func (h *fakeHost) SafetyBoundaries() (protected, forbidden []string) {
	return append([]string(nil), h.protected...), append([]string(nil), h.forbidden...)
}

func relativeWindows(root, filePath string) string {
	rel := strings.TrimPrefix(filePath, root)
	rel = strings.TrimLeft(rel, `\`)
	return strings.ReplaceAll(rel, `\`, "/")
}

type fixture struct {
	inv           Inventory
	raw           []byte
	inventoryPath string
	installerPath string
	root          string
	appExe        string
	uninstaller   string
	host          *fakeHost
	request       Request
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := `C:\Program Files\Example App`
	inventoryPath := `C:\Transfer\Prior.json`
	installerPath := `C:\Transfer\Example App Setup 1.2.3-prior.4.exe`
	appExe := `Example App.exe`
	uninstallerName := `Uninstall Example App.exe`
	version := `1.2.3-prior.4`
	payloadData := map[string][]byte{
		appExe:                                    []byte("app-binary"),
		"resources/app.asar":                      []byte("asar-content"),
		"locales/en-US.pak":                       []byte("locale"),
		"resources/bundle/bin/api/win-x64/api.exe": []byte("api"),
	}
	uninstallerData := []byte("uninstaller-bytes")
	installerData := []byte("installer-bytes")
	payload := make(map[string]PayloadFile, len(payloadData))
	var payloadBytes int64
	for name, data := range payloadData {
		payload[name] = PayloadFile{Bytes: int64(len(data)), SHA256: hexSHA256(data)}
		payloadBytes += int64(len(data))
	}
	inv := Inventory{
		GUID: `abcdef12-3456-4789-8abc-def012345678`,
		Installer: Installer{
			Architecture: "x86", Bytes: int64(len(installerData)), CertificateTableSize: 0,
			Name: windowsBase(installerPath), SHA256: hexSHA256(installerData), SHA512: hexSHA512(installerData),
		},
		Payload: payload, PayloadBytes: payloadBytes, Scope: "machine",
		Uninstaller: Uninstaller{Bytes: int64(len(uninstallerData)), SHA256: hexSHA256(uninstallerData)},
		Version:     version,
	}
	raw, err := json.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	host := &fakeHost{
		platformOS: "windows", platformArch: "amd64",
		files: map[string]fakeFile{}, dirs: map[string]bool{},
		treeLinked: map[string]bool{}, treeHardlinked: map[string]bool{},
		protected: []string{`C:\Program Files`, `C:\Windows`, `C:\Users\Owner`},
		forbidden: []string{`C:\Windows`},
	}
	host.files[inventoryPath] = fakeFile{data: raw}
	host.files[installerPath] = fakeFile{data: installerData}
	host.dirs[root] = true
	for name, data := range payloadData {
		full := treePath(root, name)
		host.files[full] = fakeFile{data: data}
		addTreeDirs(host.dirs, root, name)
	}
	host.files[treePath(root, uninstallerName)] = fakeFile{data: uninstallerData}
	host.reg = []RegistryObservation{
		registration("HKLM", "64", root, appExe, version, "allusers"),
		{Hive: "HKLM", View: "32"},
		{Hive: "HKCU", View: "64"},
		{Hive: "HKCU", View: "32"},
	}
	f := &fixture{
		inv: inv, raw: raw, inventoryPath: inventoryPath, installerPath: installerPath,
		root: root, appExe: appExe, uninstaller: uninstallerName, host: host,
		request: Request{
			Inventory: inventoryPath, InventoryDigest: "sha256:" + hexSHA256(raw),
			Installer: installerPath, InstallerDigest: "sha256:" + inv.Installer.SHA256,
			Root: root,
		},
	}
	return f
}

func registration(hive, view, root, appExe, version, switchName string) RegistryObservation {
	return RegistryObservation{
		Hive: hive, View: view, InstallKeyPresent: true, UninstallKeyPresent: true,
		InstallLocation: root,
		UninstallString: `"` + root + `\Uninstall ` + appExe + `" /` + switchName,
		DisplayVersion:  version,
		UninstallInstallLocationPresent: true, UninstallInstallLocation: root,
	}
}

func treePath(root, name string) string {
	return root + `\` + strings.ReplaceAll(name, "/", `\`)
}

func addTreeDirs(dirs map[string]bool, root, name string) {
	for dir := path.Dir(name); dir != "." && dir != "/" && dir != ""; dir = path.Dir(dir) {
		dirs[treePath(root, dir)] = true
	}
}

func (f *fixture) run() Outcome {
	return Run(context.Background(), Runtime{Host: f.host, Now: func() time.Time {
		return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	}}, f.request)
}

func (f *fixture) setInventory(t *testing.T, inv Inventory) {
	t.Helper()
	raw, err := json.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	f.inv = inv
	f.raw = raw
	f.host.files[f.inventoryPath] = fakeFile{data: raw}
	f.request.InventoryDigest = "sha256:" + hexSHA256(raw)
}

func (f *fixture) setRawInventory(t *testing.T, raw []byte) {
	t.Helper()
	f.raw = raw
	f.host.files[f.inventoryPath] = fakeFile{data: raw}
	f.request.InventoryDigest = "sha256:" + hexSHA256(raw)
}

func (f *fixture) setTreeFile(rel string, data []byte) {
	f.host.files[treePath(f.root, rel)] = fakeFile{data: data}
}

func (f *fixture) removeTreeFile(rel string) {
	delete(f.host.files, treePath(f.root, rel))
}

func hasReason(out Outcome, want string) bool {
	for _, reason := range out.Reasons {
		if reason == want {
			return true
		}
	}
	return false
}

func requireReason(t *testing.T, out Outcome, want string) {
	t.Helper()
	if out.Status == "passed" || out.ExitCode == 0 {
		t.Fatalf("expected refusal with %q, got passed: %+v", want, out)
	}
	if !hasReason(out, want) {
		t.Fatalf("reasons %v do not contain %q", out.Reasons, want)
	}
}

func TestPreflightPassesExactFixture(t *testing.T) {
	f := newFixture(t)
	out := f.run()
	if out.Status != "passed" || out.ExitCode != 0 || len(out.Reasons) != 0 {
		t.Fatalf("preflight did not pass: %+v", out)
	}
	if out.SchemaVersion != ReportSchema || out.Authority != Authority ||
		out.ProofAuthority || out.CleanInstallProof || out.InPlaceUpdate || out.Mutation {
		t.Fatalf("report authority flags are wrong: %+v", out)
	}
	if out.GUID != f.inv.GUID || out.Scope != "machine" || out.Hive != "HKLM" || out.RegistryView != "64" ||
		out.Version != f.inv.Version || out.PayloadFiles != len(f.inv.Payload) ||
		out.TreeFiles != len(f.inv.Payload)+1 || out.TreeDirectories != 6 {
		t.Fatalf("report identity fields are wrong: %+v", out)
	}
	if out.InventoryDigest != f.request.InventoryDigest || out.InstallerSHA256 != "sha256:"+f.inv.Installer.SHA256 ||
		out.UninstallerSHA256 != "sha256:"+f.inv.Uninstaller.SHA256 || out.PayloadReceipt == "" || out.TreeReceipt == "" {
		t.Fatalf("report digest fields are wrong: %+v", out)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, secret := range []string{`C:\`, "Prior.json", "Transfer", "Program Files", "Example App"} {
		if strings.Contains(text, secret) {
			t.Fatalf("privacy-safe report leaked %q: %s", secret, text)
		}
	}
	again := f.run()
	if !reflect.DeepEqual(out, again) {
		t.Fatalf("preflight is not deterministic:\n%+v\n%+v", out, again)
	}
}

func TestPreflightRefusesInventoryDigestMismatch(t *testing.T) {
	f := newFixture(t)
	f.request.InventoryDigest = "sha256:" + strings.Repeat("0", 64)
	requireReason(t, f.run(), "inventory_digest_mismatch")
}

func TestPreflightRefusesFabricatedOrInvalidInventory(t *testing.T) {
	cases := map[string]func(*testing.T, *fixture){
		"unknown field": func(t *testing.T, f *fixture) {
			f.setRawInventory(t, []byte(strings.Replace(string(f.raw), `"version"`, `"extra":"permissive","version"`, 1)))
		},
		"duplicate field": func(t *testing.T, f *fixture) {
			f.setRawInventory(t, []byte(strings.Replace(string(f.raw), `"version"`, `"version":"1.2.3-prior.4","version"`, 1)))
		},
		"payload traversal": func(t *testing.T, f *fixture) {
			inv := f.inv
			inv.Payload = clonePayload(inv.Payload)
			inv.Payload["../escape"] = PayloadFile{Bytes: 1, SHA256: hexSHA256([]byte("x"))}
			inv.PayloadBytes++
			f.setInventory(t, inv)
		},
		"payload bytes mismatch": func(t *testing.T, f *fixture) {
			inv := f.inv
			inv.PayloadBytes++
			f.setInventory(t, inv)
		},
		"two root executables": func(t *testing.T, f *fixture) {
			inv := f.inv
			inv.Payload = clonePayload(inv.Payload)
			inv.Payload["Other.exe"] = PayloadFile{Bytes: 1, SHA256: hexSHA256([]byte("x"))}
			inv.PayloadBytes++
			f.setInventory(t, inv)
		},
		"uninstaller in payload": func(t *testing.T, f *fixture) {
			inv := f.inv
			inv.Payload = clonePayload(inv.Payload)
			inv.Payload[inv.UninstallerName()] = PayloadFile{Bytes: 1, SHA256: hexSHA256([]byte("x"))}
			inv.PayloadBytes++
			f.setInventory(t, inv)
		},
		"uppercase guid": func(t *testing.T, f *fixture) {
			inv := f.inv
			inv.GUID = strings.ToUpper(inv.GUID)
			f.setInventory(t, inv)
		},
		"bad scope": func(t *testing.T, f *fixture) {
			inv := f.inv
			inv.Scope = "all"
			f.setInventory(t, inv)
		},
		"bad payload hash": func(t *testing.T, f *fixture) {
			inv := f.inv
			inv.Payload = clonePayload(inv.Payload)
			inv.Payload[f.appExe] = PayloadFile{Bytes: int64(len("app-binary")), SHA256: "not-a-digest"}
			f.setInventory(t, inv)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			mutate(t, f)
			requireReason(t, f.run(), "inventory_invalid")
		})
	}
}

func clonePayload(in map[string]PayloadFile) map[string]PayloadFile {
	out := make(map[string]PayloadFile, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func TestPreflightRefusesTreeDifferences(t *testing.T) {
	cases := map[string]struct {
		mutate func(*fixture)
		reason string
	}{
		"unexpected file": {
			mutate: func(f *fixture) { f.host.files[treePath(f.root, "notes.txt")] = fakeFile{data: []byte("extra")} },
			reason: "unexpected_file_count:1",
		},
		"unexpected directory": {
			mutate: func(f *fixture) { f.host.dirs[treePath(f.root, "empty")] = true },
			reason: "unexpected_directory_count:1",
		},
		"changed file": {
			mutate: func(f *fixture) { f.setTreeFile("resources/app.asar", []byte("changed")) },
			reason: "changed_file:resources/app.asar",
		},
		"missing file": {
			mutate: func(f *fixture) { f.removeTreeFile("locales/en-US.pak") },
			reason: "missing_file:locales/en-US.pak",
		},
		"missing directory": {
			mutate: func(f *fixture) {
				f.removeTreeFile("locales/en-US.pak")
				delete(f.host.dirs, treePath(f.root, "locales"))
			},
			reason: "missing_directory_count:1",
		},
		"missing uninstaller": {
			mutate: func(f *fixture) { f.removeTreeFile(f.uninstaller) },
			reason: "missing_uninstaller",
		},
		"changed uninstaller": {
			mutate: func(f *fixture) { f.setTreeFile(f.uninstaller, []byte("other-uninstaller")) },
			reason: "uninstaller_digest_mismatch",
		},
		"wrong type": {
			mutate: func(f *fixture) {
				f.removeTreeFile("resources/app.asar")
				f.host.dirs[treePath(f.root, "resources/app.asar")] = true
			},
			reason: "wrong_type:resources/app.asar",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tc.mutate(f)
			requireReason(t, f.run(), tc.reason)
		})
	}
}

func TestPreflightReobservesInsteadOfReusingStaleEvidence(t *testing.T) {
	f := newFixture(t)
	if out := f.run(); out.Status != "passed" {
		t.Fatalf("initial preflight did not pass: %+v", out)
	}
	f.setTreeFile("resources/app.asar", []byte("changed-after-pass"))
	requireReason(t, f.run(), "changed_file:resources/app.asar")
}

func TestPreflightRefusesLinksAndHardlinks(t *testing.T) {
	cases := map[string]struct {
		mutate func(*fixture)
		reason string
	}{
		"inventory link": {
			mutate: func(f *fixture) {
				file := f.host.files[f.inventoryPath]
				file.linked = true
				f.host.files[f.inventoryPath] = file
			},
			reason: "inventory_link_or_reparse",
		},
		"inventory hardlink": {
			mutate: func(f *fixture) {
				file := f.host.files[f.inventoryPath]
				file.hardlink = true
				f.host.files[f.inventoryPath] = file
			},
			reason: "inventory_hardlink",
		},
		"installer link": {
			mutate: func(f *fixture) {
				file := f.host.files[f.installerPath]
				file.linked = true
				f.host.files[f.installerPath] = file
			},
			reason: "installer_link_or_reparse",
		},
		"installer hardlink": {
			mutate: func(f *fixture) {
				file := f.host.files[f.installerPath]
				file.hardlink = true
				f.host.files[f.installerPath] = file
			},
			reason: "installer_hardlink",
		},
		"tree link": {
			mutate: func(f *fixture) { f.host.treeLinked["resources/app.asar"] = true },
			reason: "tree_link_or_reparse",
		},
		"tree hardlink": {
			mutate: func(f *fixture) { f.host.treeHardlinked["resources/app.asar"] = true },
			reason: "tree_hardlink",
		},
		"root link": {
			mutate: func(f *fixture) { f.host.rootLinked = true },
			reason: "tree_link_or_reparse",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tc.mutate(f)
			requireReason(t, f.run(), tc.reason)
		})
	}
}

func TestPreflightRefusesInstallerProblems(t *testing.T) {
	cases := map[string]struct {
		mutate func(*fixture)
		reason string
	}{
		"missing": {
			mutate: func(f *fixture) { delete(f.host.files, f.installerPath) },
			reason: "installer_missing",
		},
		"size mismatch": {
			mutate: func(f *fixture) { f.host.files[f.installerPath] = fakeFile{data: []byte("short")} },
			reason: "installer_size_mismatch",
		},
		"sha256 mismatch": {
			mutate: func(f *fixture) {
				file := f.host.files[f.installerPath]
				file.data = append([]byte(nil), file.data...)
				file.data[0] ^= 0xff
				f.host.files[f.installerPath] = file
			},
			reason: "installer_sha256_mismatch",
		},
		"sha512 mismatch": {
			mutate: func(f *fixture) {
				inv := f.inv
				inv.Installer.SHA512 = strings.Repeat("0", 128)
				f.setInventory(t, inv)
			},
			reason: "installer_sha512_mismatch",
		},
		"name mismatch": {
			mutate: func(f *fixture) {
				f.request.Installer = `C:\Transfer\renamed.exe`
				f.host.files[f.request.Installer] = f.host.files[f.installerPath]
			},
			reason: "installer_name_mismatch",
		},
		"not approved digest": {
			mutate: func(f *fixture) { f.request.InstallerDigest = "sha256:" + strings.Repeat("1", 64) },
			reason: "installer_digest_not_approved",
		},
		"inside root": {
			mutate: func(f *fixture) {
				inside := treePath(f.root, "setup.exe")
				f.host.files[inside] = f.host.files[f.installerPath]
				f.request.Installer = inside
			},
			reason: "installer_inside_root",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tc.mutate(f)
			requireReason(t, f.run(), tc.reason)
		})
	}
}

func TestPreflightRefusesRegistrationProblems(t *testing.T) {
	cases := map[string]struct {
		mutate func(*fixture)
		reason string
	}{
		"missing": {
			mutate: func(f *fixture) { f.host.reg = []RegistryObservation{{Hive: "HKLM", View: "64"}} },
			reason: "registration_missing",
		},
		"incomplete": {
			mutate: func(f *fixture) {
				f.host.reg[0].UninstallKeyPresent = false
			},
			reason: "registration_incomplete",
		},
		"ambiguous views": {
			mutate: func(f *fixture) {
				f.host.reg[1] = registration("HKLM", "32", f.root, f.appExe, f.inv.Version, "allusers")
			},
			reason: "registration_ambiguous",
		},
		"conflict other hive": {
			mutate: func(f *fixture) {
				f.host.reg[2] = registration("HKCU", "64", f.root, f.appExe, f.inv.Version, "currentuser")
			},
			reason: "registration_conflict",
		},
		"root mismatch": {
			mutate: func(f *fixture) { f.host.reg[0].InstallLocation = `C:\Program Files\Other App` },
			reason: "registration_root_mismatch",
		},
		"uninstall mismatch": {
			mutate: func(f *fixture) { f.host.reg[0].UninstallString = `"C:\Program Files\Example App\Uninstall Example App.exe" /currentuser` },
			reason: "registration_uninstall_mismatch",
		},
		"version mismatch": {
			mutate: func(f *fixture) { f.host.reg[0].DisplayVersion = "9.9.9" },
			reason: "registration_version_mismatch",
		},
		"unexpected ownership marker": {
			mutate: func(f *fixture) {
				f.host.reg[0].DesktopFileListPresent = true
				f.host.reg[0].DesktopFileList = strings.Repeat("a", 64)
			},
			reason: "registration_unexpected_ownership_marker",
		},
		"uninstall root mismatch": {
			mutate: func(f *fixture) { f.host.reg[0].UninstallInstallLocation = `C:\Program Files\Other App` },
			reason: "registration_uninstall_root_mismatch",
		},
		"unreadable": {
			mutate: func(f *fixture) { f.host.regErr = errors.New("registry read failed") },
			reason: "registration_unreadable",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tc.mutate(f)
			requireReason(t, f.run(), tc.reason)
		})
	}
}

func TestPreflightSupportsCurrentUserHive(t *testing.T) {
	f := newFixture(t)
	inv := f.inv
	inv.Scope = "current_user"
	f.setInventory(t, inv)
	f.host.reg = []RegistryObservation{
		{Hive: "HKLM", View: "64"},
		{Hive: "HKLM", View: "32"},
		registration("HKCU", "64", f.root, f.appExe, inv.Version, "currentuser"),
		{Hive: "HKCU", View: "32"},
	}
	out := f.run()
	if out.Status != "passed" || out.ExitCode != 0 {
		t.Fatalf("current-user preflight did not pass: %+v", out)
	}
	if out.Scope != "current_user" || out.Hive != "HKCU" || out.RegistryView != "64" {
		t.Fatalf("current-user identity wrong: %+v", out)
	}
}

func TestPreflightRefusesUnsafeRoot(t *testing.T) {
	cases := map[string]struct {
		mutate func(*fixture)
		reason string
	}{
		"protected root": {
			mutate: func(f *fixture) { f.request.Root = `C:\Users\Owner` },
			reason: "root_unsafe",
		},
		"ancestor of protected": {
			mutate: func(f *fixture) { f.request.Root = `C:\Users` },
			reason: "root_unsafe",
		},
		"inside forbidden": {
			mutate: func(f *fixture) { f.request.Root = `C:\Windows\Example App` },
			reason: "root_unsafe",
		},
		"drive root": {
			mutate: func(f *fixture) { f.request.Root = `C:\` },
			reason: "invalid_argument:root",
		},
		"relative": {
			mutate: func(f *fixture) { f.request.Root = `Program Files\Example App` },
			reason: "invalid_argument:root",
		},
		"unc": {
			mutate: func(f *fixture) { f.request.Root = `\\server\share\Example App` },
			reason: "invalid_argument:root",
		},
		"traversal": {
			mutate: func(f *fixture) { f.request.Root = `C:\Program Files\..\Example App` },
			reason: "invalid_argument:root",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tc.mutate(f)
			requireReason(t, f.run(), tc.reason)
		})
	}
}

func TestPreflightRefusesInvalidArgumentsAndUnsupportedHost(t *testing.T) {
	t.Run("inventory digest format", func(t *testing.T) {
		f := newFixture(t)
		f.request.InventoryDigest = "not-a-digest"
		requireReason(t, f.run(), "invalid_argument:inventory-digest")
	})
	t.Run("installer digest format", func(t *testing.T) {
		f := newFixture(t)
		f.request.InstallerDigest = "sha256:ABC"
		requireReason(t, f.run(), "invalid_argument:installer-digest")
	})
	t.Run("relative inventory", func(t *testing.T) {
		f := newFixture(t)
		f.request.Inventory = `Prior.json`
		requireReason(t, f.run(), "invalid_argument:inventory")
	})
	t.Run("unsupported platform", func(t *testing.T) {
		f := newFixture(t)
		f.host.platformOS = "linux"
		requireReason(t, f.run(), "unsupported_host")
	})
	t.Run("nil host", func(t *testing.T) {
		out := Run(context.Background(), Runtime{}, Request{})
		requireReason(t, out, "unsupported_host")
	})
}

func TestPreflightRefusesInventoryInsideRoot(t *testing.T) {
	f := newFixture(t)
	inside := treePath(f.root, "Prior.json")
	f.host.files[inside] = f.host.files[f.inventoryPath]
	f.request.Inventory = inside
	requireReason(t, f.run(), "inventory_inside_root")
}

func hexSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hexSHA512(data []byte) string {
	sum := sha512.Sum512(data)
	return hex.EncodeToString(sum[:])
}
