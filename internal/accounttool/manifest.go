package accounttool

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/vrooli/binaryfetch"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/tools"
	"github.com/vrooli/vrooli/packages/setup-contract"
)

// manifestInfo is the exact target and budget resolved from one embedded
// full-profile tool manifest for this build's OS and architecture.
type manifestInfo struct {
	name           string
	version        string
	command        string
	manifestSHA256 string
	targetSHA256   string
	os, arch       string
	layout         string // "file" or "dir"
	url            string
	sha256         string
	archive        string
	binPath        string
	mode           string
	runtimeEnv     map[string]string
	downloadBytes  uint64
	maxExpanded    int64
	maxEntries     int64
	installedBytes uint64
	requiredBytes  uint64
	root           string
	binDir         string
	optDir         string
	installPath    string // raw binary or directory target
	entryPath      string // directory entry binary
	launcherPath   string // directory launcher
	launcherBytes  []byte
	entries        []string // expected cliinstall entries for exact created paths
}

type toolManifest struct {
	Name        string                   `json:"name"`
	Version     string                   `json:"version"`
	Commands    []string                 `json:"commands"`
	Acquisition *binaryfetch.Acquisition `json:"acquisition"`
}

func supported(name string) bool { return defaultEngine().supported(name) }

func (e *engine) supported(name string) bool {
	_, ok := e.resolve(name)
	return ok
}

// resolve reads only embedded inputs. It never reads host files or uses the
// network, so Supported depends only on this build and its embedded manifests.
func (e *engine) resolve(name string) (manifestInfo, bool) {
	if !safeToolName(name) {
		return manifestInfo{}, false
	}
	eligible := false
	for _, candidate := range setupcontract.FullToolFloor() {
		if candidate == name {
			eligible = true
			break
		}
	}
	if !eligible {
		return manifestInfo{}, false
	}
	manifestFS := e.manifests
	if manifestFS == nil {
		manifestFS = tools.Manifests
	}
	raw, err := fs.ReadFile(manifestFS, name+"/tool.json")
	if err != nil || len(raw) == 0 {
		return manifestInfo{}, false
	}
	var manifest toolManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return manifestInfo{}, false
	}
	if manifest.Name != name || manifest.Acquisition == nil || len(manifest.Commands) == 0 {
		return manifestInfo{}, false
	}
	version := strings.TrimSpace(manifest.Version)
	if version == "" || version != manifest.Version || strings.ContainsAny(version, " \t\r\n") {
		return manifestInfo{}, false
	}
	command := ""
	for _, candidate := range manifest.Commands {
		if strings.TrimSpace(candidate) != "" {
			command = candidate
			break
		}
	}
	if !safeCommand(command) {
		return manifestInfo{}, false
	}
	acquisition := *manifest.Acquisition
	if err := acquisition.Validate(); err != nil {
		return manifestInfo{}, false
	}
	osName, arch := e.os, e.arch
	if osName == "" {
		osName = runtime.GOOS
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	target, err := acquisition.Resolve(binaryfetch.Facts{"os": osName, "arch": arch})
	if err != nil || strings.TrimSpace(target.Unsupported) != "" || acquisition.EffectiveKind(target) != "url" {
		return manifestInfo{}, false
	}
	parsed, err := url.Parse(strings.TrimSpace(target.URL))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return manifestInfo{}, false
	}
	pin := strings.ToLower(strings.TrimSpace(target.SHA256))
	if len(pin) != 64 {
		return manifestInfo{}, false
	}
	if _, err := hex.DecodeString(pin); err != nil {
		return manifestInfo{}, false
	}
	download := target.DownloadBytes
	if download <= 0 {
		return manifestInfo{}, false
	}
	layout := strings.ToLower(strings.TrimSpace(target.Layout))
	if layout == "" {
		layout = "file"
	}
	info := manifestInfo{
		name:           name,
		version:        version,
		command:        command,
		manifestSHA256: sha256Hex(raw),
		os:             osName,
		arch:           arch,
		layout:         layout,
		url:            target.URL,
		sha256:         pin,
		archive:        strings.ToLower(strings.TrimSpace(target.Archive)),
		binPath:        target.BinPath,
		mode:           strings.TrimSpace(target.Mode),
		runtimeEnv:     target.RuntimeEnv,
		downloadBytes:  uint64(download),
		maxExpanded:    target.MaxExpandedBytes,
		maxEntries:     target.MaxEntries,
	}
	if info.mode == "" {
		info.mode = "0755"
	}
	if _, err := parseMode(info.mode); err != nil {
		return manifestInfo{}, false
	}
	// The target identity binds every resolved acquisition field, including the
	// exact URL, archive and launcher environment.
	info.targetSHA256 = targetIdentitySHA256(info)
	switch layout {
	case "dir":
		if !target.IsDir() || info.archive == "" || info.archive == "none" || strings.EqualFold(info.archive, binaryfetch.SingleZstdFile) {
			return manifestInfo{}, false
		}
		switch info.archive {
		case "tar.gz", "tar.xz", "tar.bz2", "tar.zst", "zip":
		default:
			return manifestInfo{}, false
		}
		if info.maxExpanded <= 0 || info.maxEntries <= 0 {
			return manifestInfo{}, false
		}
		cleanBin := filepath.Clean(filepath.FromSlash(info.binPath))
		if info.binPath == "" || strings.ContainsRune(info.binPath, 0) || filepath.IsAbs(cleanBin) ||
			cleanBin == "." || cleanBin == ".." || strings.HasPrefix(cleanBin, ".."+string(filepath.Separator)) {
			return manifestInfo{}, false
		}
		// A directory layout must expose its entry binary inside a single
		// declared root folder.
		first := strings.Split(filepath.ToSlash(cleanBin), "/")[0]
		if first == "" || first == "." || first == ".." {
			return manifestInfo{}, false
		}
		info.binPath = filepath.ToSlash(cleanBin)
		installed, staging, err := binaryfetch.PlanArchivedManagedData(download, info.maxExpanded, info.maxEntries, false)
		if err != nil {
			return manifestInfo{}, false
		}
		installedU, ok := safeAddUint64(uint64(installed), binaryfetch.ManagedDataFileOverhead)
		if !ok {
			return manifestInfo{}, false
		}
		requiredU, ok := safeAddUint64(installedU, uint64(staging))
		if !ok {
			return manifestInfo{}, false
		}
		// The launcher and private records add a small bounded amount.
		installedU, ok = safeAddUint64(installedU, 4<<10)
		if !ok {
			return manifestInfo{}, false
		}
		requiredU, ok = safeAddUint64(requiredU, 4<<10)
		if !ok {
			return manifestInfo{}, false
		}
		info.installedBytes, info.requiredBytes = installedU, requiredU
	case "file":
		if info.archive != "" && info.archive != "none" {
			return manifestInfo{}, false
		}
		if strings.TrimSpace(info.binPath) != "" || len(info.runtimeEnv) != 0 {
			return manifestInfo{}, false
		}
		installed, err := binaryfetch.PlanRawManagedDataFile(download)
		if err != nil {
			return manifestInfo{}, false
		}
		installedU, ok := safeAddUint64(uint64(installed), binaryfetch.ManagedDataFileOverhead)
		if !ok {
			return manifestInfo{}, false
		}
		// A raw file is staged once and then linked into place. Include both
		// bounds conservatively for the temporary peak.
		requiredU, ok := safeAddUint64(installedU, uint64(download))
		if !ok {
			return manifestInfo{}, false
		}
		info.installedBytes, info.requiredBytes = installedU, requiredU
	default:
		return manifestInfo{}, false
	}
	return info, true
}

func (e *engine) withPaths(info manifestInfo, home string) (manifestInfo, error) {
	root, err := repocontract.VrooliUserRoot(home)
	if err != nil || !filepath.IsAbs(root) {
		if err == nil {
			err = errors.New("invalid runtime home")
		}
		return manifestInfo{}, err
	}
	root = filepath.Clean(root)
	if len(root) > 4096 || strings.ContainsRune(root, 0) {
		return manifestInfo{}, errors.New("invalid runtime home")
	}
	info.root = root
	info.binDir = filepath.Join(root, "bin")
	info.optDir = filepath.Join(root, "opt", info.name)
	if info.layout == "dir" {
		entry, err := hostreqkit.ManagedToolEntryPath(info.optDir, info.binPath)
		if err != nil {
			return manifestInfo{}, err
		}
		launcher, err := hostreqkit.NewToolLauncher(e.osName(), info.command, info.optDir, entry, info.runtimeEnv)
		if err != nil {
			return manifestInfo{}, err
		}
		info.entryPath = entry
		info.launcherPath = launcher.Path(info.binDir)
		info.launcherBytes = launcher.Render()
		info.installPath = info.optDir
	} else {
		path := filepath.Join(info.binDir, info.command)
		if e.osName() == "windows" && !strings.HasSuffix(strings.ToLower(info.command), ".exe") {
			path += ".exe"
		}
		info.installPath = path
	}
	for _, p := range []string{info.installPath} {
		if !withinRoot(root, p) {
			return manifestInfo{}, errors.New("install path escapes runtime home")
		}
	}
	if info.layout == "dir" {
		if !withinRoot(root, info.launcherPath) {
			return manifestInfo{}, errors.New("launcher path escapes runtime home")
		}
	}
	return info, nil
}

func (e *engine) osName() string {
	if e.os != "" {
		return e.os
	}
	return runtime.GOOS
}

func (e *engine) archName() string {
	if e.arch != "" {
		return e.arch
	}
	return runtime.GOARCH
}

func withinRoot(root, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func safeToolName(name string) bool {
	if name == "" || len(name) > 64 || name != strings.TrimSpace(name) {
		return false
	}
	for i, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || i > 0 && (r == '-' || r == '_')) {
			return false
		}
	}
	return true
}

func safeCommand(command string) bool {
	if command == "" || command == "." || command == ".." || len(command) > 128 ||
		filepath.Base(command) != command || strings.ContainsAny(command, `/\`) || strings.ContainsRune(command, 0) {
		return false
	}
	for _, r := range command {
		if !(r == '.' || r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

func safeAddUint64(a, b uint64) (uint64, bool) {
	if a > ^uint64(0)-b {
		return 0, false
	}
	return a + b, true
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func targetIdentitySHA256(info manifestInfo) string {
	keys := make([]string, 0, len(info.runtimeEnv))
	for key := range info.runtimeEnv {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	writeField := func(fields ...string) {
		for _, field := range fields {
			fmt.Fprintf(&b, "%d:%s\n", len(field), field)
		}
	}
	writeField("accounttool-target-v1", info.name, info.version, info.os, info.arch, info.layout, info.url, info.sha256,
		info.archive, info.binPath, info.mode, fmt.Sprint(info.downloadBytes), fmt.Sprint(info.maxExpanded), fmt.Sprint(info.maxEntries), info.command)
	for _, key := range keys {
		writeField(key, info.runtimeEnv[key])
	}
	return sha256Hex([]byte(b.String()))
}
