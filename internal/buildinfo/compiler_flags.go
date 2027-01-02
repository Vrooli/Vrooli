package buildinfo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func rejectUncapturableToolExec(environment, buildFlags []string) error {
	var goFlags string
	for _, entry := range environment {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == "GOFLAGS" {
			goFlags = value
		}
	}
	goFlagArgs, err := splitGoFlagWords(goFlags)
	if err != nil {
		return fmt.Errorf("parse effective GOFLAGS for -toolexec authority: %w", err)
	}
	for _, flags := range [][]string{goFlagArgs, buildFlags} {
		command, err := namedFlagPath(flags, "-toolexec")
		if err != nil {
			return err
		}
		if strings.TrimSpace(command) != "" {
			return UncapturableGoToolExecError{Command: command}
		}
	}
	return nil
}

func addGoCommandLauncherAuthority(path string, authorities map[string]GoCompilerInputAuthority, readFile func(string) ([]byte, error)) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve selected Go launcher authority: %w", err)
	}
	data, err := readFile(abs)
	if err != nil {
		return fmt.Errorf("read selected Go launcher authority %s: %w", abs, err)
	}
	sum := sha256.Sum256(data)
	authorities["go-toolchain\x00launcher"] = GoCompilerInputAuthority{
		Module: "go-toolchain", Kind: "launcher", Path: filepath.Clean(abs),
		ResolvedPath: resolveExistingSymlinkPath(abs), Digest: hex.EncodeToString(sum[:]),
	}
	return nil
}

func effectiveOverlayDescriptors(root string, environment, buildFlags []string) ([]string, error) {
	var goFlags string
	for _, entry := range environment {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == "GOFLAGS" {
			goFlags = value
		}
	}
	goFlagArgs, err := splitGoFlagWords(goFlags)
	if err != nil {
		return nil, fmt.Errorf("parse effective GOFLAGS for overlay descriptor: %w", err)
	}
	var paths []string
	for _, flags := range [][]string{goFlagArgs, buildFlags} {
		value, err := overlayFlagPath(flags)
		if err != nil {
			return nil, err
		}
		if value != "" {
			if !filepath.IsAbs(value) {
				value = filepath.Join(root, value)
			}
			absolute, err := filepath.Abs(value)
			if err != nil {
				return nil, err
			}
			paths = append(paths, filepath.Clean(absolute))
		}
	}
	return sortedUnique(paths), nil
}

func effectiveModFile(root string, environment, buildFlags []string) (string, error) {
	var goFlags string
	for _, entry := range environment {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == "GOFLAGS" {
			goFlags = value
		}
	}
	goFlagArgs, err := splitGoFlagWords(goFlags)
	if err != nil {
		return "", fmt.Errorf("parse effective GOFLAGS for module authority: %w", err)
	}
	var modFile string
	for _, flags := range [][]string{goFlagArgs, buildFlags} {
		resolved, err := namedFlagPath(flags, "-modfile")
		if err != nil {
			return "", err
		}
		if resolved != "" {
			modFile = resolved
		}
	}
	if modFile == "" {
		return "", nil
	}
	if !filepath.IsAbs(modFile) {
		modFile = filepath.Join(root, modFile)
	}
	return filepath.Abs(modFile)
}

func namedFlagPath(flags []string, name string) (string, error) {
	var found string
	for index := 0; index < len(flags); index++ {
		flag := flags[index]
		if flag == name {
			if index+1 >= len(flags) {
				return "", fmt.Errorf("%s flag has no file path", name)
			}
			index++
			found = flags[index]
		} else if strings.HasPrefix(flag, name+"=") {
			found = strings.TrimPrefix(flag, name+"=")
		}
	}
	return found, nil
}

func canonicalAuthorityPath(root, path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if relative, err := filepath.Rel(root, path); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(relative), nil
	}
	return "external/" + filepath.Base(path), nil
}

func effectiveCompilerOverlays(root string, environment, buildFlags []string, explicit []GoOverlayEntry) ([]GoOverlayEntry, error) {
	var goFlags string
	for _, entry := range environment {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == "GOFLAGS" {
			goFlags = value
		}
	}
	goFlagArgs, err := splitGoFlagWords(goFlags)
	if err != nil {
		return nil, fmt.Errorf("parse effective GOFLAGS for overlay resolution: %w", err)
	}
	var overlayPath string
	for _, flags := range [][]string{goFlagArgs, buildFlags} {
		resolved, err := overlayFlagPath(flags)
		if err != nil {
			return nil, err
		}
		if resolved != "" {
			overlayPath = resolved
		}
	}
	if len(explicit) > 0 {
		return canonicalOverlayEntries(root, explicit)
	}
	if overlayPath == "" {
		return nil, nil
	}
	if !filepath.IsAbs(overlayPath) {
		overlayPath = filepath.Join(root, overlayPath)
	}
	data, err := os.ReadFile(overlayPath)
	if err != nil {
		return nil, fmt.Errorf("read effective Go overlay %s: %w", overlayPath, err)
	}
	var payload struct {
		Replace map[string]*string `json:"Replace"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("decode effective Go overlay %s: %w", overlayPath, err)
	}
	entries := make([]GoOverlayEntry, 0, len(payload.Replace))
	for replaced, replacement := range payload.Replace {
		entry := GoOverlayEntry{ReplacedPath: replaced}
		if replacement == nil {
			entry.Deleted = true
		} else {
			entry.ReplacementPath = *replacement
		}
		entries = append(entries, entry)
	}
	return canonicalOverlayEntries(root, entries)
}

func overlayFlagPath(flags []string) (string, error) {
	var found string
	for index := 0; index < len(flags); index++ {
		flag := flags[index]
		if flag == "-overlay" {
			if index+1 >= len(flags) {
				return "", errors.New("Go overlay flag has no file path")
			}
			index++
			found = flags[index]
		} else if strings.HasPrefix(flag, "-overlay=") {
			found = strings.TrimPrefix(flag, "-overlay=")
		}
	}
	return found, nil
}

func splitGoFlagWords(value string) ([]string, error) {
	var fields []string
	for len(value) > 0 {
		value = strings.TrimLeft(value, " \t\n\r")
		if value == "" {
			break
		}
		if value[0] == '\'' || value[0] == '"' {
			quote := value[0]
			value = value[1:]
			end := strings.IndexByte(value, quote)
			if end < 0 {
				return nil, fmt.Errorf("unterminated %c string", quote)
			}
			fields = append(fields, value[:end])
			value = value[end+1:]
			continue
		}
		end := strings.IndexAny(value, " \t\n\r")
		if end < 0 {
			end = len(value)
		}
		fields = append(fields, value[:end])
		value = value[end:]
	}
	return fields, nil
}

func canonicalOverlayEntries(root string, entries []GoOverlayEntry) ([]GoOverlayEntry, error) {
	canonical, err := canonicalOverlayMap(root, entries)
	if err != nil {
		return nil, err
	}
	result := make([]GoOverlayEntry, 0, len(canonical))
	for _, entry := range canonical {
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ReplacedPath < result[j].ReplacedPath })
	return result, nil
}

func compilerInputPath(root string, pkg goListPackage, name string, overlays map[string]GoOverlayEntry) (string, string, error) {
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(pkg.Dir, filepath.FromSlash(path))
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	packageDir, err := filepath.Abs(pkg.Dir)
	if err != nil {
		return "", "", err
	}
	logicalPath, err := filepath.Rel(packageDir, path)
	if err != nil || logicalPath == ".." || strings.HasPrefix(logicalPath, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("selected compiler input %s escapes package directory %s", name, packageDir)
	}
	logical := pkg.ImportPath + "/" + filepath.ToSlash(logicalPath)
	if overlay, ok := overlays[filepath.Clean(path)]; ok {
		if overlay.Deleted {
			return "", "", fmt.Errorf("selected compiler input %s is removed by its overlay", logical)
		}
		replacement := overlay.ReplacementPath
		if !filepath.IsAbs(replacement) {
			replacement = filepath.Join(root, replacement)
		}
		return filepath.Clean(replacement), logical, nil
	}
	return path, logical, nil
}

func canonicalOverlayMap(root string, overlays []GoOverlayEntry) (map[string]GoOverlayEntry, error) {
	result := make(map[string]GoOverlayEntry, len(overlays))
	for _, entry := range overlays {
		replaced := entry.ReplacedPath
		if !filepath.IsAbs(replaced) {
			replaced = filepath.Join(root, replaced)
		}
		replaced, err := filepath.Abs(replaced)
		if err != nil {
			return nil, err
		}
		if previous, exists := result[filepath.Clean(replaced)]; exists && previous != entry {
			return nil, fmt.Errorf("conflicting compiler overlays for %s", replaced)
		}
		replacement := entry.ReplacementPath
		if replacement != "" && !filepath.IsAbs(replacement) {
			replacement = filepath.Join(root, replacement)
		}
		result[filepath.Clean(replaced)] = GoOverlayEntry{ReplacedPath: filepath.Clean(replaced), ReplacementPath: filepath.Clean(replacement), Deleted: entry.Deleted}
	}
	return result, nil
}

func collectModuleAuthorities(module *goListModule, authorities map[string]GoCompilerInputAuthority, readFile func(string) ([]byte, error)) error {
	if module == nil {
		return nil
	}
	if module.Path != "" {
		if module.GoMod != "" {
			if err := hashModuleAuthorityFile(module.Path, "go.mod", module.GoMod, authorities, readFile); err != nil {
				return err
			}
			sumFile := strings.TrimSuffix(module.GoMod, ".mod") + ".sum"
			if err := hashModuleAuthorityFile(module.Path, "effective-go.sum", sumFile, authorities, readFile); err != nil {
				return err
			}
		}
		if module.Dir != "" && module.GoMod == "" && (module.Version == "" || module.Replace != nil) {
			if err := hashModuleAuthorityFile(module.Path, "go.sum", filepath.Join(module.Dir, "go.sum"), authorities, readFile); err != nil {
				return err
			}
		}
	}
	if module.Replace != nil {
		return collectModuleAuthorities(module.Replace, authorities, readFile)
	}
	return nil
}

func hashModuleAuthorityFile(module, kind, path string, authorities map[string]GoCompilerInputAuthority, readFile func(string) ([]byte, error)) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve module authority path %s: %w", path, err)
	}
	resolved := resolveExistingSymlinkPath(absolute)
	data, err := readFile(path)
	if errors.Is(err, os.ErrNotExist) {
		authorities[module+"\x00"+kind] = GoCompilerInputAuthority{Module: module, Kind: kind, Path: filepath.Clean(absolute), ResolvedPath: resolved, Digest: "absent"}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read selected module authority %s (%s): %w", module, kind, err)
	}
	sum := sha256.Sum256(data)
	authorities[module+"\x00"+kind] = GoCompilerInputAuthority{Module: module, Kind: kind, Path: filepath.Clean(absolute), ResolvedPath: resolved, Digest: hex.EncodeToString(sum[:])}
	return nil
}

func writeCompilerOverlay(overlays []GoOverlayEntry) (string, func(), error) {
	if len(overlays) == 0 {
		return "", func() {}, nil
	}
	replacements := make(map[string]any, len(overlays))
	for _, overlay := range overlays {
		if strings.TrimSpace(overlay.ReplacedPath) == "" {
			return "", func() {}, errors.New("compiler overlay has an empty replaced path")
		}
		if overlay.Deleted {
			replacements[overlay.ReplacedPath] = nil
		} else {
			if strings.TrimSpace(overlay.ReplacementPath) == "" {
				return "", func() {}, errors.New("compiler overlay has an empty replacement path")
			}
			replacements[overlay.ReplacedPath] = overlay.ReplacementPath
		}
	}
	file, err := os.CreateTemp("", "vrooli-compiler-overlay-*.json")
	if err != nil {
		return "", func() {}, fmt.Errorf("create compiler overlay: %w", err)
	}
	cleanup := func() { _ = os.Remove(file.Name()) }
	if err := json.NewEncoder(file).Encode(struct {
		Replace map[string]any `json:"Replace"`
	}{Replace: replacements}); err != nil {
		_ = file.Close()
		cleanup()
		return "", func() {}, fmt.Errorf("write compiler overlay: %w", err)
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return file.Name(), cleanup, nil
}
