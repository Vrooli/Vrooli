package installgateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type localPackageProjection struct {
	name           string
	spec           string
	sourceRoot     string
	expectedDigest string
}

type packageManifest struct {
	Name    string          `json:"name"`
	Exports json.RawMessage `json:"exports"`
}

const maxExportVerificationBytes int64 = DiskJobPlanningCeilingBytes / 3

// changedLocalPackage finds a direct, same-spec repository package whose
// installed export contract no longer matches its source. A nil result means
// this request does not need special relinking.
func changedLocalPackage(r Resolution, manifest []byte) (*localPackageProjection, error) {
	if r.PackageManager != "pnpm" || r.ExternalWorkspace || r.PackageName == "" {
		return nil, nil
	}
	spec := requestedSpec(r)
	if !strings.HasPrefix(spec, "file:") || declaredSpec(manifest, r.PackageName) != spec {
		return nil, nil
	}
	sourceRoot, err := verifyLocalPnpmPackage(r.RepositoryRoot, r.SurfaceRoot, r.PackageName, spec)
	if err != nil {
		return nil, err
	}
	expected, err := packageProjectionDigest(sourceRoot, r.PackageName)
	if err != nil {
		return nil, fmt.Errorf("inspect local package %s source projection: %w", r.PackageName, err)
	}
	projection := &localPackageProjection{name: r.PackageName, spec: spec, sourceRoot: sourceRoot, expectedDigest: expected}
	installedRoot, err := installedPackageRoot(r.SurfaceRoot, r.PackageName)
	if err != nil {
		return nil, err
	}
	if installedRoot == "" {
		return projection, nil
	}
	current, err := packageProjectionDigest(installedRoot, r.PackageName)
	if err != nil || current != expected {
		return projection, nil
	}
	return nil, nil
}

func declaredSpec(manifest []byte, name string) string {
	var dependencies struct {
		Dependencies         map[string]string `json:"dependencies"`
		DevDependencies      map[string]string `json:"devDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
	}
	if json.Unmarshal(manifest, &dependencies) != nil {
		return ""
	}
	for _, group := range []map[string]string{dependencies.Dependencies, dependencies.DevDependencies, dependencies.OptionalDependencies} {
		if spec, ok := group[name]; ok {
			return spec
		}
	}
	return ""
}

func installedPackageRoot(surfaceRoot, name string) (string, error) {
	modulesRoot := filepath.Join(surfaceRoot, "node_modules")
	packagePath := filepath.Join(modulesRoot, filepath.FromSlash(name))
	root, err := filepath.EvalSymlinks(packagePath)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve installed package %s: %w", name, err)
	}
	modulesRoot, err = filepath.EvalSymlinks(modulesRoot)
	if err != nil {
		return "", fmt.Errorf("resolve scenario node_modules: %w", err)
	}
	rel, err := filepath.Rel(modulesRoot, root)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("installed package %s resolves outside scenario node_modules", name)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("installed package %s is not a directory", name)
	}
	return root, nil
}

func packageProjectionDigest(root, expectedName string) (string, error) {
	manifestBytes, err := readRegularBounded(filepath.Join(root, "package.json"), maxPnpmManifestBytes)
	if err != nil {
		return "", err
	}
	var manifest packageManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil || manifest.Name != expectedName {
		return "", fmt.Errorf("package manifest does not identify %s", expectedName)
	}
	files, err := exportedPackageFiles(root, manifest.Exports)
	if err != nil {
		return "", err
	}
	keys := make([]string, 0, len(files))
	for name := range files {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	h := sha256.New()
	manifestHash := sha256.Sum256(manifestBytes)
	_, _ = fmt.Fprintf(h, "%x\n", manifestHash)
	for _, name := range keys {
		_, _ = fmt.Fprintf(h, "%s\x00%x\n", name, files[name])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func exportedPackageFiles(root string, exports json.RawMessage) (map[string][32]byte, error) {
	files := make(map[string][32]byte)
	var total int64
	if len(exports) == 0 || string(exports) == "null" {
		return files, nil
	}
	add := func(target, file string) error {
		real, err := filepath.EvalSymlinks(file)
		if err != nil {
			return fmt.Errorf("resolve export target %q: %w", target, err)
		}
		rel, err := filepath.Rel(root, real)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("export target %q resolves outside its package", target)
		}
		key := filepath.ToSlash(rel)
		if _, seen := files[key]; seen {
			return nil
		}
		info, err := os.Stat(real)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
			return fmt.Errorf("export target %q is not a bounded regular file", target)
		}
		if info.Size() > maxExportVerificationBytes-total {
			return fmt.Errorf("package export files exceed the bounded verification size")
		}
		data, err := os.ReadFile(real)
		if err != nil {
			return fmt.Errorf("read export target %q: %w", target, err)
		}
		files[key] = sha256.Sum256(data)
		total += info.Size()
		return nil
	}
	var visit func(json.RawMessage) error
	visit = func(raw json.RawMessage) error {
		var target string
		if err := json.Unmarshal(raw, &target); err == nil {
			if target == "" || !strings.HasPrefix(target, "./") {
				return fmt.Errorf("export target %q is not a package-relative file", target)
			}
			relative := strings.TrimPrefix(target, "./")
			clean := path.Clean(relative)
			if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) || relative == ".." || strings.HasPrefix(relative, "../") || strings.Contains(relative, "/../") || strings.HasSuffix(relative, "/..") || strings.Contains(relative, "\\") {
				return fmt.Errorf("export target %q escapes its package", target)
			}
			matches, err := exportTargetFiles(root, clean)
			if err != nil {
				return fmt.Errorf("resolve export target %q: %w", target, err)
			}
			if len(matches) == 0 {
				return fmt.Errorf("export target %q does not resolve", target)
			}
			for _, file := range matches {
				if err := add(target, file); err != nil {
					return err
				}
			}
			return nil
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err == nil && object != nil {
			for _, value := range object {
				if err := visit(value); err != nil {
					return err
				}
			}
			return nil
		}
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err == nil && list != nil {
			for _, value := range list {
				if err := visit(value); err != nil {
					return err
				}
			}
			return nil
		}
		if string(raw) == "null" {
			return nil
		}
		return fmt.Errorf("unsupported package export declaration %s", raw)
	}
	if err := visit(exports); err != nil {
		return nil, err
	}
	// An entry file often only passes on what other files hold. A change in one
	// of those changes the package as much as a change in the entry.
	queue := make([]string, 0, len(files))
	for name := range files {
		queue = append(queue, name)
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		imported, err := relativeImports(root, name)
		if err != nil {
			return nil, err
		}
		for _, next := range imported {
			if _, seen := files[next]; seen {
				continue
			}
			if err := add(name, filepath.Join(root, filepath.FromSlash(next))); err != nil {
				return nil, err
			}
			queue = append(queue, next)
		}
	}
	return files, nil
}

// exportTargetFiles lists the files one export target names. In a package's
// exports `*` stands for any text, folder separators included, and no other
// character is special.
func exportTargetFiles(root, target string) ([]string, error) {
	prefix, suffix, wildcard := strings.Cut(target, "*")
	if !wildcard {
		return []string{filepath.Join(root, filepath.FromSlash(target))}, nil
	}
	if strings.Contains(suffix, "*") {
		return nil, fmt.Errorf("more than one * is not supported")
	}
	var matches []string
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if len(name) > len(prefix)+len(suffix) && strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			matches = append(matches, file)
		}
		return nil
	})
	return matches, err
}

var relativeImport = regexp.MustCompile(`(?:\bfrom|\bimport|\brequire)\s*\(?\s*["'](\.{1,2}/[^"'\n]+)["']`)

// relativeImports lists the package files that one of its scripts loads by a
// relative path. A path that names no file as written is left out: a comment
// can look like an import, and only a bundler can say what it would become.
func relativeImports(root, name string) ([]string, error) {
	switch path.Ext(name) {
	case ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts", ".tsx", ".jsx":
	default:
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return nil, fmt.Errorf("read package file %s: %w", name, err)
	}
	var found []string
	for _, match := range relativeImport.FindAllSubmatch(data, -1) {
		next := path.Join(path.Dir(name), string(match[1]))
		if next == ".." || strings.HasPrefix(next, "../") {
			continue
		}
		candidates := []string{next}
		// A declaration names the script it describes.
		if stem, isDeclaration := strings.CutSuffix(next, ".js"); isDeclaration && strings.HasSuffix(name, ".d.ts") {
			candidates = append(candidates, stem+".d.ts")
		}
		for _, candidate := range candidates {
			info, err := os.Stat(filepath.Join(root, filepath.FromSlash(candidate)))
			if err == nil && info.Mode().IsRegular() {
				found = append(found, candidate)
			}
		}
	}
	return found, nil
}

func verifyLocalPackageProjection(projection *localPackageProjection, surfaceRoot string) error {
	if projection == nil {
		return nil
	}
	source, err := packageProjectionDigest(projection.sourceRoot, projection.name)
	if err != nil {
		return fmt.Errorf("local package %s source postcondition failed: %w", projection.name, err)
	}
	if source != projection.expectedDigest {
		return fmt.Errorf("local package %s source changed while the install was running", projection.name)
	}
	installedRoot, err := installedPackageRoot(surfaceRoot, projection.name)
	if err != nil {
		return err
	}
	if installedRoot == "" {
		return fmt.Errorf("local package %s projection is missing after pnpm relink", projection.name)
	}
	actual, err := packageProjectionDigest(installedRoot, projection.name)
	if err != nil {
		return fmt.Errorf("local package %s projection failed export verification: %w", projection.name, err)
	}
	if actual != projection.expectedDigest {
		return fmt.Errorf("local package %s projection does not match the requested file: source", projection.name)
	}
	return nil
}
