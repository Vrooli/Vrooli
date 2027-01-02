package buildinfo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
)

// nativeCompilerInputs resolves the external inputs selected by cgo. Go's
// package listing names cgo files and package-local headers, but does not
// report transitive system headers or the compiler/linker binaries. A cgo
// context is therefore incomplete unless this resolver proves those inputs.
func nativeCompilerInputs(ctx context.Context, root, goCommand string, environment []string, exact bool, settings map[string]string, buildFlags []string, packages []goListPackage, overlays map[string]GoOverlayEntry, knownPaths map[string]bool) (map[string]GoCompilerInputFile, map[string]GoCompilerInputAuthority, []string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	files := make(map[string]GoCompilerInputFile)
	authorities := make(map[string]GoCompilerInputAuthority)
	var cgoPackages []goListPackage
	for _, pkg := range packages {
		if len(pkg.CgoFiles)+len(pkg.CFiles)+len(pkg.CXXFiles)+len(pkg.MFiles)+len(pkg.FFiles)+len(pkg.SwigFiles)+len(pkg.SwigCXX) > 0 {
			cgoPackages = append(cgoPackages, pkg)
		}
	}
	if len(cgoPackages) == 0 {
		return files, authorities, nil, nil
	}
	goos, goarch := settings["GOOS"], settings["GOARCH"]
	if goos != runtime.GOOS || goarch != runtime.GOARCH {
		return nil, nil, nil, fmt.Errorf("cannot resolve cgo compiler closure for cross target %s/%s on %s/%s; refusing an incomplete build context", goos, goarch, runtime.GOOS, runtime.GOARCH)
	}
	for _, pkg := range cgoPackages {
		if len(pkg.MFiles)+len(pkg.FFiles)+len(pkg.SwigFiles)+len(pkg.SwigCXX) > 0 {
			return nil, nil, nil, fmt.Errorf("cgo package %s uses Objective-C, Fortran, or SWIG sources which this compiler closure cannot verify", pkg.ImportPath)
		}
	}
	cc, err := parseCompilerCommand(settings["CC"])
	if err != nil {
		return nil, nil, nil, fmt.Errorf("resolve cgo C compiler: %w", err)
	}
	cc[0], err = lookPathInEnvironment(cc[0], environment, exact)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("resolve cgo C compiler executable: %w", err)
	}
	ccAuthorities, includeRoots, libraryRoots, err := inspectNativeCompiler(ctx, "c", cc, goos, goarch, environment, exact)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, authority := range ccAuthorities {
		addNativeAuthority(authorities, authority)
	}

	var cxx []string
	if hasCXX(cgoPackages) {
		cxx, err = parseCompilerCommand(settings["CXX"])
		if err != nil {
			return nil, nil, nil, fmt.Errorf("resolve cgo C++ compiler: %w", err)
		}
		cxx[0], err = lookPathInEnvironment(cxx[0], environment, exact)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("resolve cgo C++ compiler executable: %w", err)
		}
		cxxAuthorities, cxxIncludes, cxxLibraries, inspectErr := inspectNativeCompiler(ctx, "cxx", cxx, goos, goarch, environment, exact)
		if inspectErr != nil {
			return nil, nil, nil, inspectErr
		}
		for _, authority := range cxxAuthorities {
			addNativeAuthority(authorities, authority)
		}
		includeRoots = mergeOrderedPaths(includeRoots, cxxIncludes)
		libraryRoots = mergeOrderedPaths(libraryRoots, cxxLibraries)
	}

	if goos == "darwin" {
		sdkAuthorities, sdkRoot, sdkErr := inspectDarwinSDK(ctx, environment, exact, settings, cgoPackages)
		if sdkErr != nil {
			return nil, nil, nil, sdkErr
		}
		for _, authority := range sdkAuthorities {
			addNativeAuthority(authorities, authority)
		}
		if err := inspectDarwinSDKLinkerTools(ctx, environment, exact, authorities); err != nil {
			return nil, nil, nil, err
		}
		includeRoots = mergeOrderedPaths([]string{sdkRoot}, includeRoots)
		includeRoots = mergeOrderedPaths([]string{filepath.Join(sdkRoot, "System", "Library", "Frameworks")}, includeRoots)
		libraryRoots = mergeOrderedPaths([]string{filepath.Join(sdkRoot, "usr", "lib")}, libraryRoots)
	}

	// Asked for only when a package uses it: a bare server doesn't have it.
	var pkgConfigCommand []string
	if slices.ContainsFunc(cgoPackages, func(pkg goListPackage) bool { return len(pkg.CgoPkgConfig) > 0 }) {
		pkgConfigCommand, err = selectedPkgConfigCommand(environment, exact, buildFlags)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	pkgConfigResults, err := resolvePkgConfigAuthorities(ctx, pkgConfigCommand, environment, exact, cgoPackages, authorities)
	if err != nil {
		return nil, nil, nil, err
	}
	for index := range cgoPackages {
		resolved := pkgConfigResults[cgoPackages[index].ImportPath]
		cgoPackages[index].CgoCFLAGS = append(cgoPackages[index].CgoCFLAGS, resolved.CFlags...)
		cgoPackages[index].CgoLDFLAGS = append(cgoPackages[index].CgoLDFLAGS, resolved.LDFlags...)
	}

	// Assign every captured include input an index from one closure-wide root
	// list. Package-specific roots still constrain which dependency paths are
	// accepted, but their local indices must not leak into logical names because
	// snapshot capture resolves those names against NativeIncludeRoots.
	type packageIncludeRoots struct {
		c   []string
		cxx []string
	}
	packageRoots := make([]packageIncludeRoots, len(cgoPackages))
	var closureIncludeRoots []string
	for index, pkg := range cgoPackages {
		cFlags, flagErr := cgoCompilerFlags(settings, &pkg, false)
		if flagErr != nil {
			return nil, nil, nil, flagErr
		}
		cFlags = append(cFlags, "-I", pkg.Dir)
		packageIncludes, includeErr := includeRootsFromFlags(cFlags, pkg.Dir)
		if includeErr != nil {
			return nil, nil, nil, includeErr
		}
		packageRoots[index].c = mergeOrderedPaths(packageIncludes, includeRoots)
		closureIncludeRoots = mergeOrderedPaths(closureIncludeRoots, packageRoots[index].c)

		if len(pkg.CXXFiles) > 0 {
			cxxFlags, flagErr := cgoCompilerFlags(settings, &pkg, true)
			if flagErr != nil {
				return nil, nil, nil, flagErr
			}
			cxxIncludes, includeErr := includeRootsFromFlags(cxxFlags, pkg.Dir)
			if includeErr != nil {
				return nil, nil, nil, includeErr
			}
			packageRoots[index].cxx = mergeOrderedPaths(cxxIncludes, includeRoots)
			closureIncludeRoots = mergeOrderedPaths(closureIncludeRoots, packageRoots[index].cxx)
		}
	}

	childEnv := compilerEnvironment(environment, exact)
	for packageIndex, pkg := range cgoPackages {
		objdir, err := os.MkdirTemp("", "vrooli-cgo-closure-")
		if err != nil {
			return nil, nil, nil, fmt.Errorf("create cgo dependency stage: %w", err)
		}
		func() {
			defer os.RemoveAll(objdir)
			if len(pkg.CgoFiles) > 0 {
				cgoFiles := make([]string, 0, len(pkg.CgoFiles))
				for _, name := range pkg.CgoFiles {
					actual, _, pathErr := compilerInputPath(root, pkg, name, overlays)
					if pathErr != nil {
						err = pathErr
						return
					}
					original, _, pathErr := compilerInputPath(root, pkg, name, nil)
					if pathErr != nil {
						err = pathErr
						return
					}
					if filepath.Clean(actual) != filepath.Clean(original) {
						err = fmt.Errorf("cgo source %s is replaced by an overlay that cgo cannot consume safely", name)
						return
					}
					cgoFiles = append(cgoFiles, filepath.ToSlash(name))
				}
				flags, flagErr := cgoCompilerFlags(settings, &pkg, false)
				if flagErr != nil {
					err = flagErr
					return
				}
				flags = append(flags, "-I", pkg.Dir)
				// cgo's early compiler probes concatenate "_cgo_N.o" before
				// normalizing objdir. Keep those files inside the deferred cleanup.
				args := []string{"tool", "cgo", "-objdir", objdir + string(filepath.Separator), "-importpath", pkg.ImportPath, "-srcdir", pkg.Dir, "--"}
				args = append(args, flags...)
				args = append(args, cgoFiles...)
				cmd := exec.CommandContext(ctx, goCommand, args...)
				cmd.Dir = root
				cmd.Env = childEnv
				if output, runErr := cmd.CombinedOutput(); runErr != nil {
					err = fmt.Errorf("resolve cgo-generated inputs for %s: %w: %s", pkg.ImportPath, runErr, boundedNativeDiagnostic(output))
					return
				}
			}

			var cSources []string
			for _, name := range pkg.CFiles {
				actual, _, pathErr := compilerInputPath(root, pkg, name, overlays)
				if pathErr != nil {
					err = pathErr
					return
				}
				cSources = append(cSources, actual)
			}
			generated, globErr := filepath.Glob(filepath.Join(objdir, "*.cgo2.c"))
			if globErr != nil {
				err = globErr
				return
			}
			cSources = append(cSources, generated...)
			if len(pkg.CgoFiles) > 0 && len(generated) == 0 {
				err = fmt.Errorf("cgo tool produced no generated C sources for %s", pkg.ImportPath)
				return
			}
			cFlags, flagErr := cgoCompilerFlags(settings, &pkg, false)
			if flagErr != nil {
				err = flagErr
				return
			}
			cFlags = append(cFlags, "-I", pkg.Dir)
			if depErr := collectCompilerDependencies(ctx, cc, cFlags, cSources, pkg.Dir, objdir, root, goos, goarch, packageRoots[packageIndex].c, closureIncludeRoots, files, knownPaths, environment, exact); depErr != nil {
				err = fmt.Errorf("resolve C dependencies for %s: %w", pkg.ImportPath, depErr)
				return
			}
			var cxxSources []string
			for _, name := range pkg.CXXFiles {
				actual, _, pathErr := compilerInputPath(root, pkg, name, overlays)
				if pathErr != nil {
					err = pathErr
					return
				}
				cxxSources = append(cxxSources, actual)
			}
			if len(cxxSources) > 0 {
				cxxFlags, flagErr := cgoCompilerFlags(settings, &pkg, true)
				if flagErr != nil {
					err = flagErr
					return
				}
				if depErr := collectCompilerDependencies(ctx, cxx, cxxFlags, cxxSources, pkg.Dir, objdir, root, goos, goarch, packageRoots[packageIndex].cxx, closureIncludeRoots, files, knownPaths, environment, exact); depErr != nil {
					err = fmt.Errorf("resolve C++ dependencies for %s: %w", pkg.ImportPath, depErr)
					return
				}
			}
		}()
		if err != nil {
			return nil, nil, nil, err
		}
	}

	linkInputs, err := resolveNativeLinkInputs(ctx, root, goos, goarch, cc, libraryRoots, includeRoots, cgoPackages, settings, authorities, environment, exact)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, file := range linkInputs {
		files[file.LogicalName] = file
	}
	return files, authorities, closureIncludeRoots, nil
}

func hasCXX(packages []goListPackage) bool {
	for _, pkg := range packages {
		if len(pkg.CXXFiles) > 0 {
			return true
		}
	}
	return false
}

func addNativeAuthority(authorities map[string]GoCompilerInputAuthority, authority GoCompilerInputAuthority) {
	key := authority.Module + "\x00" + authority.Kind
	authorities[key] = authority
}

func mergeOrderedPaths(groups ...[]string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, group := range groups {
		for _, value := range group {
			if value == "" || seen[value] {
				continue
			}
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

func isPathWithin(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func digestStrings(values ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(values, "\x00")))
	return hex.EncodeToString(sum[:])
}

func resolveNativeLinkInputsAndSort(result []GoCompilerInputFile) []GoCompilerInputFile {
	sort.Slice(result, func(i, j int) bool { return result[i].LogicalName < result[j].LogicalName })
	return result
}
