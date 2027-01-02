package preview

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	esbuild "github.com/evanw/esbuild/pkg/api"

	previewassets "react-component-library/handlers/preview/assets"
	"react-component-library/internal/components"
	"react-component-library/internal/pkgexports"
)

// BundleOption adjusts one build.
type BundleOption func(*bundleSettings)

type bundleSettings struct {
	markSubject bool
}

// MarkSubject builds the sources beside the entry (its version directory and
// below, except story.tsx and tests) so every host element they create carries
// data-rcl-owned. The fixture checks find the component by that mark: the
// subject is whatever the asset's own source rendered, wherever a story put it
// and with no test id for the story to forge. The entry itself is marked unless
// it is the story, so the component bundle and the story bundle of one version
// mark the same elements.
func MarkSubject() BundleOption {
	return func(settings *bundleSettings) { settings.markSubject = true }
}

const (
	ownedNamespace  = "rcl-owned"
	ownedJSXPragma  = "/** @jsxImportSource rcl-owned */ "
	storySourceFile = "story.tsx"
)

// ownedSource reports whether path is source the subject asset owns: a
// TypeScript or JavaScript file under dir that is neither the story nor a test.
func ownedSource(dir, path string) bool {
	relative, err := filepath.Rel(dir, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		return false
	}
	base := filepath.Base(path)
	if base == storySourceFile || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return false
	}
	switch filepath.Ext(base) {
	case ".tsx", ".ts", ".jsx", ".js":
		return true
	}
	return false
}

// Esbuilder is the production Bundler. It uses esbuild's Build API so
// relative imports are followed and folded into the component module.
// Bare package imports stay external; the harness import map is the
// per-preview isolation boundary for React and declared dependencies.
type Esbuilder struct {
	root string
}

// NewEsbuilder constructs the production Bundler.
func NewEsbuilder() *Esbuilder { return &Esbuilder{} }

// NewEsbuilderWithRoot constructs a Bundler pinned to a component
// source root. Tests use this to exercise relative import resolution
// without depending on the repository layout.
func NewEsbuilderWithRoot(root string) *Esbuilder {
	return &Esbuilder{root: root}
}

// BuildBundle bundles TSX → ES module text in memory. sourcePath is used only
// as the stdin Sourcefile and to derive ResolveDir, so diagnostics reference
// the component file and relative imports resolve beside it. Write stays false:
// a generated-looking sourcePath never materializes source or bundle files.
func (b Esbuilder) BuildBundle(_ context.Context, tsx string, sourcePath string, options ...BundleOption) (string, []string, error) {
	var settings bundleSettings
	for _, option := range options {
		option(&settings)
	}
	resolveDir, err := b.resolveDir(sourcePath)
	if err != nil {
		return "", nil, ErrBundle{SourcePath: sourcePath, Messages: []string{err.Error()}}
	}
	entry := filepath.Join(resolveDir, filepath.Base(sourcePath))
	owned := func(path string) bool { return settings.markSubject && ownedSource(resolveDir, path) }
	if owned(entry) && filepath.Ext(entry) == ".tsx" {
		tsx = ownedJSXPragma + tsx
	}
	result := esbuild.Build(esbuild.BuildOptions{
		Stdin: &esbuild.StdinOptions{
			Contents:   tsx,
			Sourcefile: entry,
			ResolveDir: resolveDir,
			Loader:     esbuild.LoaderTSX,
		},
		Bundle:   true,
		Format:   esbuild.FormatESModule,
		Target:   esbuild.ES2020,
		JSX:      esbuild.JSXAutomatic,
		Platform: esbuild.PlatformBrowser,
		Loader: map[string]esbuild.Loader{
			".js":  esbuild.LoaderJS,
			".jsx": esbuild.LoaderJSX,
			".ts":  esbuild.LoaderTS,
			".tsx": esbuild.LoaderTSX,
		},
		Define: map[string]string{
			"process.env.NODE_ENV": `"development"`,
		},
		Write:    false,
		LogLevel: esbuild.LogLevelSilent,
		Plugins: []esbuild.Plugin{{
			Name: "preview-bare-imports",
			Setup: func(build esbuild.PluginBuild) {
				build.OnLoad(esbuild.OnLoadOptions{Filter: `\.css$`}, func(args esbuild.OnLoadArgs) (esbuild.OnLoadResult, error) {
					css, err := os.ReadFile(args.Path)
					if err != nil {
						return esbuild.OnLoadResult{}, err
					}
					key := fmt.Sprintf("rcl-asset-style-%x", sha256.Sum256([]byte(filepath.Clean(args.Path))))
					module := fmt.Sprintf(`const css = %s;
const key = %q;
if (typeof document !== "undefined" && !document.querySelector("style[data-rcl-asset-style=\"" + key + "\"]")) {
  const style = document.createElement("style");
  style.setAttribute("data-rcl-asset-style", key);
  style.textContent = css;
  document.head.appendChild(style);
}
export default css;
`, stringQuote(string(css)), key)
					return esbuild.OnLoadResult{Contents: &module, Loader: esbuild.LoaderJS}, nil
				})
				build.OnLoad(esbuild.OnLoadOptions{Filter: `\.(?:ts|tsx)$`}, func(args esbuild.OnLoadArgs) (esbuild.OnLoadResult, error) {
					source, err := os.ReadFile(args.Path)
					if err != nil {
						return esbuild.OnLoadResult{}, err
					}
					content := string(source)
					loader := esbuild.LoaderTSX
					if strings.HasSuffix(args.Path, ".ts") {
						loader = esbuild.LoaderTS
					} else if owned(args.Path) {
						content = ownedJSXPragma + content
					}
					return esbuild.OnLoadResult{Contents: &content, Loader: loader}, nil
				})
				// The subject's source sees React and the JSX runtime through the
				// marking modules; everything else sees the real ones.
				build.OnResolve(esbuild.OnResolveOptions{Filter: `^(?:react|rcl-owned/jsx-(?:dev-)?runtime)$`}, func(args esbuild.OnResolveArgs) (esbuild.OnResolveResult, error) {
					switch {
					case args.Path == "react" && args.Namespace == "file" && owned(args.Importer):
						return esbuild.OnResolveResult{Path: "react", Namespace: ownedNamespace}, nil
					case strings.HasPrefix(args.Path, ownedNamespace+"/"):
						return esbuild.OnResolveResult{Path: "jsx-runtime", Namespace: ownedNamespace}, nil
					}
					return esbuild.OnResolveResult{}, nil
				})
				build.OnLoad(esbuild.OnLoadOptions{Filter: `.*`, Namespace: ownedNamespace}, func(args esbuild.OnLoadArgs) (esbuild.OnLoadResult, error) {
					module := previewassets.Must("owned-jsx-runtime.js")
					if args.Path == "react" {
						module = previewassets.Must("owned-react.js")
					}
					return esbuild.OnLoadResult{Contents: &module, Loader: esbuild.LoaderJS}, nil
				})
				build.OnResolve(esbuild.OnResolveOptions{Filter: ".*"}, func(args esbuild.OnResolveArgs) (esbuild.OnResolveResult, error) {
					importPath, err := pinCatalogImport(args.Path, args.Importer)
					if err != nil {
						return esbuild.OnResolveResult{}, err
					}
					if localPath, ok := resolveLocalVrooliPackage(importPath, resolveDir); ok {
						return esbuild.OnResolveResult{Path: localPath}, nil
					}
					if strings.HasPrefix(importPath, "@vrooli/react-component-library/") {
						return esbuild.OnResolveResult{}, fmt.Errorf("catalog source unavailable for %s", importPath)
					}
					if isBareImport(args.Path) {
						return esbuild.OnResolveResult{Path: args.Path, External: true}, nil
					}
					return esbuild.OnResolveResult{}, nil
				})
			},
		}},
	})
	if len(result.Errors) > 0 {
		msgs := make([]string, 0, len(result.Errors))
		for _, m := range result.Errors {
			msgs = append(msgs, m.Text)
		}
		return "", nil, ErrBundle{SourcePath: sourcePath, Messages: msgs}
	}
	warns := make([]string, 0, len(result.Warnings))
	for _, m := range result.Warnings {
		warns = append(warns, m.Text)
	}
	jsOutputs := make([]esbuild.OutputFile, 0, len(result.OutputFiles))
	for _, output := range result.OutputFiles {
		if output.Path == "<stdout>" || strings.HasSuffix(strings.ToLower(output.Path), ".js") {
			jsOutputs = append(jsOutputs, output)
		}
	}
	if len(jsOutputs) != 1 {
		return "", warns, ErrBundle{SourcePath: sourcePath, Messages: []string{fmt.Sprintf("bundle produced %d JavaScript outputs", len(jsOutputs))}}
	}
	return string(jsOutputs[0].Contents), warns, nil
}

func stringQuote(value string) string {
	quoted := fmt.Sprintf("%q", value)
	return quoted
}

// resolveLocalVrooliPackage keeps preview artifacts self-contained for
// governed repo packages such as @vrooli/audio-capture-browser. These are
// source packages, not third-party runtime-store entries: bundling their
// source preserves the same preview contract as a relative companion import
// while leaving their React peer external for the harness import map.
func resolveLocalVrooliPackage(importPath, startDir string) (string, bool) {
	const componentLibraryPrefix = "@vrooli/react-component-library/"
	if strings.HasPrefix(importPath, componentLibraryPrefix) {
		parts := strings.Split(strings.TrimPrefix(importPath, componentLibraryPrefix), "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" || parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
			return "", false
		}
		// Preview evidence follows authored catalog bytes. An unrelated package
		// build may be stale even when the selected version ledger is current.

		libraryRoot := ""
		for dir := startDir; dir != ""; dir = filepath.Dir(dir) {
			canonical := filepath.Join(dir, "scenarios", "react-component-library", "library")
			if info, err := os.Stat(canonical); err == nil && info.IsDir() {
				libraryRoot = canonical
				break
			}
			if filepath.Base(dir) == "library" {
				libraryRoot = dir
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
		}
		if libraryRoot == "" {
			return "", false
		}
		if candidate, ok := versionedAssetFile(libraryRoot, parts[0], parts[1], []string{"components", "foundations", "hooks", "primitives", "services"}, []string{".tsx", ".ts", ".jsx", ".js"}); ok {
			return candidate, true
		}
		return "", false
	}

	const prefix = "@vrooli/"
	if !strings.HasPrefix(importPath, prefix) {
		return "", false
	}
	packageName, subpath, ok := splitRepoPackageImport(strings.TrimPrefix(importPath, prefix))
	if !ok {
		return "", false
	}
	for dir := startDir; dir != ""; dir = filepath.Dir(dir) {
		packageDir := filepath.Join(dir, "packages", packageName)
		if candidate, found := repoPackageSource(packageDir, subpath); found {
			return candidate, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	return "", false
}

// splitRepoPackageImport reads `name` or `name/sub/path` (an import of
// `@vrooli/` + that) as the package directory name and its export subpath
// (`.` for the root, `./sub/path` otherwise).
func splitRepoPackageImport(rest string) (packageName, subpath string, ok bool) {
	packageName, tail, hasTail := strings.Cut(rest, "/")
	if packageName == "" || strings.Contains(rest, "..") {
		return "", "", false
	}
	if !hasTail {
		return packageName, ".", true
	}
	if tail == "" {
		return "", "", false
	}
	return packageName, "./" + tail, true
}

// repoPackageSource finds the source file a repository package's export means.
// The package root has always been its src/index.ts. A subpath is whatever the
// package's `exports` names (a built file such as ./dist/client/x.js), taken
// from the matching file under src/ so the preview bundles the package's source
// as it does for the root, never its build output. A subpath the package does
// not export does not resolve, and nothing is guessed.
func repoPackageSource(packageDir, subpath string) (string, bool) {
	if subpath == "." {
		candidate := filepath.Join(packageDir, "src", "index.ts")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, true
		}
		return "", false
	}
	raw, err := os.ReadFile(filepath.Join(packageDir, "package.json"))
	if err != nil {
		return "", false
	}
	var manifest struct {
		Exports json.RawMessage `json:"exports"`
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return "", false
	}
	exported, ok := pkgexports.Resolve(manifest.Exports, subpath)
	if !ok {
		return "", false
	}
	built, ok := pkgexports.Clean(exported)
	if !ok {
		return "", false
	}
	stem := strings.TrimSuffix(strings.TrimPrefix(built, "dist/"), filepath.Ext(built))
	if !strings.HasPrefix(built, "dist/") {
		return "", false // not a build of src/: there is no source to bundle
	}
	for _, extension := range []string{".ts", ".tsx", ".js"} {
		candidate := filepath.Join(packageDir, "src", filepath.FromSlash(stem)+extension)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	return "", false
}

func versionedAssetFile(root, name, version string, kinds, extensions []string) (string, bool) {
	for _, kind := range kinds {
		assetRoot := filepath.Join(root, kind, name, "versions", version)
		if candidate, ok := assetFile(assetRoot, name, extensions); ok {
			return candidate, true
		}
	}
	return "", false
}

func assetFile(root, name string, extensions []string) (string, bool) {
	for _, extension := range extensions {
		candidate := filepath.Join(root, name+extension)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	return "", false
}

func (b Esbuilder) resolveDir(sourcePath string) (string, error) {
	if filepath.IsAbs(sourcePath) {
		return filepath.Dir(sourcePath), nil
	}
	root := strings.TrimSpace(b.root)
	if root == "" {
		root = discoverComponentSourceRoot(sourcePath)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve component source root: %w", err)
	}
	return filepath.Join(absRoot, filepath.Dir(filepath.Clean(sourcePath))), nil
}

func discoverComponentSourceRoot(sourcePath string) string {
	candidates := []string{
		".",
		"library",
		"../library",
		"../../library",
		"scenarios/react-component-library/library",
	}
	for _, candidate := range candidates {
		full := filepath.Join(candidate, filepath.Clean(sourcePath))
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return "."
}

func isBareImport(path string) bool {
	return path != "" && !strings.HasPrefix(path, ".") && !strings.HasPrefix(path, "/")
}

// pinCatalogImport resolves a published major import using the importing version's
// ledger. Companions inherit the ledger of their enclosing version directory.
func pinCatalogImport(specifier, importer string) (string, error) {
	const prefix = "@vrooli/react-component-library/"
	if !strings.HasPrefix(specifier, prefix) {
		return specifier, nil
	}
	parts := strings.Split(strings.TrimPrefix(specifier, prefix), "/")
	if len(parts) != 2 {
		return specifier, nil
	}
	major, err := strconv.Atoi(parts[1])
	if err != nil {
		return specifier, nil
	}
	for dir := filepath.Dir(importer); dir != "." && dir != ""; dir = filepath.Dir(dir) {
		if filepath.Base(filepath.Dir(dir)) == "versions" {
			// A draft's import means the release that is active now, so its lock
			// (derived from that same rule, and stale the moment a dependency
			// publishes) is not consulted. A released version is frozen on its
			// ledger, below.
			if !components.IsReleasedVersion(filepath.Base(dir)) {
				libraryRoot := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(dir))))
				if assetDirs, globErr := filepath.Glob(filepath.Join(libraryRoot, "*", parts[0])); globErr == nil {
					for _, assetDir := range assetDirs {
						if version, ok := components.ActiveReleaseOnMajorAt(assetDir, major); ok {
							return prefix + parts[0] + "/" + version, nil
						}
					}
				}
			}
			raw, err := os.ReadFile(filepath.Join(dir, "dependencies.json"))
			if os.IsNotExist(err) {
				return "", fmt.Errorf("dependency ledger missing for %s", importer)
			}
			if err != nil {
				return "", err
			}
			var ledger struct {
				Dependencies []struct {
					LibraryID string `json:"libraryId"`
					Major     int    `json:"major"`
					Observed  string `json:"observed"`
				} `json:"dependencies"`
			}
			if err := json.Unmarshal(raw, &ledger); err != nil {
				return "", fmt.Errorf("read catalog dependency ledger: %w", err)
			}
			for _, entry := range ledger.Dependencies {
				if entry.LibraryID == "react-component-library:"+parts[0] && entry.Major == major {
					if !strings.HasPrefix(entry.Observed, strconv.Itoa(major)+".") || !compositionVersion.MatchString(entry.Observed) {
						return "", fmt.Errorf("invalid recorded version for %s", specifier)
					}
					return prefix + parts[0] + "/" + entry.Observed, nil
				}
			}
			return "", fmt.Errorf("dependency ledger for %s does not record %s", importer, specifier)
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return specifier, nil
}
