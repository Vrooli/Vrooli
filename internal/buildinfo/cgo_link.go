package buildinfo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func resolveNativeLinkInputs(ctx context.Context, root, goos, goarch string, compiler []string, libraryRoots, includeRoots []string, packages []goListPackage, settings map[string]string, authorities map[string]GoCompilerInputAuthority, environment []string, exact bool) ([]GoCompilerInputFile, error) {
	var result []GoCompilerInputFile
	var flags []string
	globalFlags, err := splitGoFlagWords(settings["CGO_LDFLAGS"])
	if err != nil {
		return nil, fmt.Errorf("parse cgo linker flags: %w", err)
	}
	var explicitFiles []GoCompilerInputFile
	globalExpanded, files, err := resolveLinkFileOperands(globalFlags, root, goos, goarch, 0, map[string]bool{})
	if err != nil {
		return nil, fmt.Errorf("resolve global cgo linker operands: %w", err)
	}
	flags = append(flags, globalExpanded...)
	explicitFiles = append(explicitFiles, files...)
	for _, pkg := range packages {
		expanded, files, err := resolveLinkFileOperands(pkg.CgoLDFLAGS, pkg.Dir, goos, goarch, 0, map[string]bool{})
		if err != nil {
			return nil, fmt.Errorf("resolve explicit linker operands for %s: %w", pkg.ImportPath, err)
		}
		flags = append(flags, expanded...)
		explicitFiles = append(explicitFiles, files...)
	}
	var search []string
	var frameworkSearch []string
	for _, root := range includeRoots {
		if strings.HasSuffix(filepath.ToSlash(root), "/Frameworks") {
			frameworkSearch = append(frameworkSearch, root)
		}
	}
	var libraries, frameworks, weakLibraries []string
	for index := 0; index < len(flags); index++ {
		flag := flags[index]
		switch {
		case flag == "-L" || flag == "-F" || flag == "-framework" || flag == "-weak_framework" || flag == "-weak_library":
			if index+1 >= len(flags) {
				return nil, fmt.Errorf("incomplete cgo link flag %q", flag)
			}
			index++
			if flag == "-L" {
				search = append(search, flags[index])
			} else if flag == "-F" {
				frameworkSearch = append(frameworkSearch, flags[index])
			} else if flag == "-framework" || flag == "-weak_framework" {
				frameworks = append(frameworks, flags[index])
			} else {
				weakLibraries = append(weakLibraries, flags[index])
			}
		case strings.HasPrefix(flag, "-L") && len(flag) > 2:
			search = append(search, strings.TrimPrefix(flag, "-L"))
		case strings.HasPrefix(flag, "-F") && len(flag) > 2:
			frameworkSearch = append(frameworkSearch, strings.TrimPrefix(flag, "-F"))
		case strings.HasPrefix(flag, "-l") && len(flag) > 2:
			libraries = append(libraries, strings.TrimPrefix(flag, "-l"))
		case strings.HasPrefix(flag, "-Wl,"):
			parts := strings.Split(strings.TrimPrefix(flag, "-Wl,"), ",")
			for part := 0; part < len(parts); part++ {
				switch {
				case (parts[part] == "-framework" || parts[part] == "-weak_framework") && part+1 < len(parts):
					part++
					frameworks = append(frameworks, parts[part])
				case strings.HasPrefix(parts[part], "-weak-l") && len(parts[part]) > len("-weak-l"):
					libraries = append(libraries, strings.TrimPrefix(parts[part], "-weak-l"))
				case parts[part] == "-weak_library" && part+1 < len(parts):
					part++
					weakLibraries = append(weakLibraries, parts[part])
				case strings.HasPrefix(parts[part], "-l") && len(parts[part]) > 2:
					libraries = append(libraries, strings.TrimPrefix(parts[part], "-l"))
				case strings.HasPrefix(parts[part], "-L") && len(parts[part]) > 2:
					search = append(search, strings.TrimPrefix(parts[part], "-L"))
				}
			}
		}
	}
	result = append(result, explicitFiles...)
	for _, dir := range search {
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("relative cgo library search directory %q cannot be resolved safely", dir)
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("cgo library search directory is unavailable: %s", dir)
		}
	}
	search = mergeOrderedPaths(search, libraryRoots)
	if goos == "linux" {
		for _, input := range []string{"crt1.o", "crti.o", "crtn.o", "libc.so", "libgcc.a", "libgcc_s.so"} {
			path, err := compilerPrintedFile(ctx, compiler, input, environment, exact)
			if err != nil {
				return nil, fmt.Errorf("resolve default cgo link input %s: %w", input, err)
			}
			file, err := nativeLinkFile(path, goos, goarch, "toolchain-"+input)
			if err != nil {
				return nil, err
			}
			result = append(result, file)
		}
	}
	if goos == "darwin" {
		path, err := findNativeLibrary(ctx, compiler, search, "System", environment, exact)
		if err != nil {
			return nil, fmt.Errorf("resolve default Darwin system link input: %w", err)
		}
		file, err := nativeLinkFile(path, goos, goarch, "toolchain-System")
		if err != nil {
			return nil, err
		}
		result = append(result, file)
	}
	for _, name := range libraries {
		path, err := findNativeLibrary(ctx, compiler, search, name, environment, exact)
		if err != nil {
			return nil, err
		}
		file, err := nativeLinkFile(path, goos, goarch, fmt.Sprintf("library-%s", name))
		if err != nil {
			return nil, err
		}
		result = append(result, file)
	}
	for _, path := range weakLibraries {
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("relative weak-library input %q cannot be resolved safely", path)
		}
		file, err := nativeLinkFile(path, goos, goarch, "weak-library")
		if err != nil {
			return nil, err
		}
		result = append(result, file)
	}
	if goos == "darwin" {
		for _, framework := range frameworkSearch {
			if !filepath.IsAbs(framework) {
				return nil, fmt.Errorf("relative cgo framework search directory %q cannot be resolved safely", framework)
			}
		}
		for _, framework := range frameworks {
			path, err := findDarwinFramework(frameworkSearch, framework)
			if err != nil {
				return nil, err
			}
			file, err := nativeLinkFile(path, goos, goarch, "framework-"+framework)
			if err != nil {
				return nil, err
			}
			result = append(result, file)
		}
	} else if len(frameworks) > 0 || len(frameworkSearch) > 0 {
		return nil, errors.New("framework linker inputs appeared outside Darwin")
	}
	flagsDigest := digestStrings(flags...)
	addNativeAuthority(authorities, GoCompilerInputAuthority{Module: "cgo-link", Kind: "link-flags", Digest: flagsDigest})
	return result, nil
}

func resolveLinkFileOperands(flags []string, baseDir, goos, goarch string, depth int, seen map[string]bool) ([]string, []GoCompilerInputFile, error) {
	if depth > 8 {
		return nil, nil, errors.New("linker response-file nesting exceeds eight levels")
	}
	var expanded []string
	var inputs []GoCompilerInputFile
	known := make(map[string]bool)
	addPath := func(value, kind string, required bool) error {
		if value == "" {
			return nil
		}
		path := value
		if !filepath.IsAbs(path) {
			return fmt.Errorf("relative linker file operand %q from %s has ambiguous compiler working-directory semantics", value, baseDir)
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		info, err := os.Stat(absolute)
		if err != nil {
			if required || !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("selected linker input is unavailable: %s: %w", absolute, err)
			}
			return nil
		}
		if info.IsDir() {
			if required {
				return fmt.Errorf("selected linker file input is a directory: %s", absolute)
			}
			return nil
		}
		clean := filepath.Clean(absolute)
		if known[clean] {
			return nil
		}
		known[clean] = true
		file, err := nativeLinkFile(clean, goos, goarch, kind+"-"+digestStrings(clean)[:16])
		if err != nil {
			return err
		}
		inputs = append(inputs, file)
		return nil
	}
	appendResponse := func(response string) error {
		path := response
		if !filepath.IsAbs(path) {
			path = filepath.Join(baseDir, path)
		}
		path, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		path = filepath.Clean(path)
		if seen[path] {
			return fmt.Errorf("cyclic linker response file %s", path)
		}
		seen[path] = true
		if err := addPath(path, "response", true); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read linker response file %s: %w", path, err)
		}
		arguments, err := splitPkgConfigWords(bytes.TrimSpace(data))
		if err != nil {
			return fmt.Errorf("parse linker response file %s: %w", path, err)
		}
		nested, nestedInputs, err := resolveLinkFileOperands(arguments, baseDir, goos, goarch, depth+1, seen)
		if err != nil {
			return err
		}
		expanded = append(expanded, nested...)
		inputs = append(inputs, nestedInputs...)
		delete(seen, path)
		return nil
	}
	addPossiblePath := func(value string) error {
		if value == "" || strings.HasPrefix(value, "-") {
			return nil
		}
		looksLikeFile := filepath.IsAbs(value) || strings.ContainsAny(value, `/\\`) || hasLinkerFileSuffix(value)
		if !looksLikeFile {
			return nil
		}
		return addPath(value, "explicit", true)
	}
	for index := 0; index < len(flags); index++ {
		flag := flags[index]
		if strings.HasPrefix(flag, "@") {
			if err := appendResponse(strings.TrimPrefix(flag, "@")); err != nil {
				return nil, nil, err
			}
			continue
		}
		if flag == "-Xlinker" {
			if index+1 >= len(flags) {
				return nil, nil, errors.New("-Xlinker flag has no argument")
			}
			index++
			value := flags[index]
			if strings.HasPrefix(value, "@") {
				if err := appendResponse(strings.TrimPrefix(value, "@")); err != nil {
					return nil, nil, err
				}
			} else {
				expanded = append(expanded, "-Xlinker", value)
				if err := addPossiblePath(value); err != nil {
					return nil, nil, err
				}
			}
			continue
		}
		if flag == "-T" || flag == "--version-script" || flag == "--dynamic-list" || flag == "-Map" || flag == "-weak_library" {
			if index+1 >= len(flags) {
				return nil, nil, fmt.Errorf("linker input flag %s has no file path", flag)
			}
			index++
			value := flags[index]
			expanded = append(expanded, flag, value)
			if err := addPath(value, "explicit", true); err != nil {
				return nil, nil, err
			}
			continue
		}
		if strings.HasPrefix(flag, "-Wl,") {
			parts := strings.Split(strings.TrimPrefix(flag, "-Wl,"), ",")
			for part := 0; part < len(parts); part++ {
				if strings.HasPrefix(parts[part], "@") {
					if err := appendResponse(strings.TrimPrefix(parts[part], "@")); err != nil {
						return nil, nil, err
					}
					continue
				}
				if parts[part] == "-T" || parts[part] == "--version-script" || parts[part] == "--dynamic-list" || parts[part] == "-Map" || parts[part] == "-weak_library" {
					if part+1 >= len(parts) {
						return nil, nil, fmt.Errorf("linker input flag %s has no file path", parts[part])
					}
					part++
					if err := addPath(parts[part], "explicit", true); err != nil {
						return nil, nil, err
					}
					continue
				}
				pathValue := ""
				switch {
				case strings.HasPrefix(parts[part], "-T") && len(parts[part]) > 2:
					pathValue = strings.TrimPrefix(parts[part], "-T")
				case strings.HasPrefix(parts[part], "--version-script="):
					pathValue = strings.TrimPrefix(parts[part], "--version-script=")
				case strings.HasPrefix(parts[part], "--dynamic-list="):
					pathValue = strings.TrimPrefix(parts[part], "--dynamic-list=")
				case strings.HasPrefix(parts[part], "-Map="):
					pathValue = strings.TrimPrefix(parts[part], "-Map=")
				}
				if pathValue != "" {
					if err := addPath(pathValue, "explicit", true); err != nil {
						return nil, nil, err
					}
					continue
				}
				if err := addPossiblePath(parts[part]); err != nil {
					return nil, nil, err
				}
			}
			expanded = append(expanded, flag)
			continue
		}
		if strings.HasPrefix(flag, "-T") || strings.HasPrefix(flag, "--version-script=") || strings.HasPrefix(flag, "--dynamic-list=") || strings.HasPrefix(flag, "-Map=") {
			value := flag
			switch {
			case strings.HasPrefix(flag, "-T"):
				value = strings.TrimPrefix(flag, "-T")
			case strings.HasPrefix(flag, "--version-script="):
				value = strings.TrimPrefix(flag, "--version-script=")
			case strings.HasPrefix(flag, "--dynamic-list="):
				value = strings.TrimPrefix(flag, "--dynamic-list=")
			case strings.HasPrefix(flag, "-Map="):
				value = strings.TrimPrefix(flag, "-Map=")
			}
			if err := addPath(value, "explicit", true); err != nil {
				return nil, nil, err
			}
		}
		expanded = append(expanded, flag)
		if err := addPossiblePath(flag); err != nil {
			return nil, nil, err
		}
	}
	return expanded, inputs, nil
}

func hasLinkerFileSuffix(value string) bool {
	lower := strings.ToLower(value)
	for _, extension := range []string{".a", ".o", ".obj", ".so", ".dylib", ".tbd", ".lib", ".dll", ".lo", ".la", ".ld", ".lds", ".map"} {
		if strings.HasSuffix(lower, extension) {
			return true
		}
	}
	return false
}

func compilerPrintedFile(ctx context.Context, compiler []string, name string, environment []string, exact bool) (string, error) {
	output, err := runNativeCommand(ctx, compiler, []string{"-print-file-name=" + name}, nil, "", environment, exact)
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(string(output))
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("compiler returned unresolved path %q", path)
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return "", fmt.Errorf("compiler-selected path is missing or not a file: %s", path)
	}
	return path, nil
}

func findNativeLibrary(ctx context.Context, compiler []string, search []string, name string, environment []string, exact bool) (string, error) {
	if strings.HasPrefix(name, ":") {
		name = strings.TrimPrefix(name, ":")
		for _, dir := range search {
			candidate := filepath.Join(dir, name)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, nil
			}
		}
		return "", fmt.Errorf("cgo linker input %s was not found in selected library roots", name)
	}
	for _, ext := range []string{".so", ".dylib", ".tbd", ".a"} {
		fileName := "lib" + name + ext
		for _, dir := range search {
			candidate := filepath.Join(dir, fileName)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, nil
			}
		}
		output, err := runNativeCommand(ctx, compiler, []string{"-print-file-name=" + fileName}, nil, "", environment, exact)
		if err == nil {
			candidate := strings.TrimSpace(string(output))
			if filepath.IsAbs(candidate) {
				if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
					return candidate, nil
				}
			}
		}
	}
	return "", fmt.Errorf("cgo linker library %q was not resolved by the selected compiler", name)
}

func findDarwinFramework(search []string, name string) (string, error) {
	for _, dir := range search {
		frameworkDir := filepath.Join(dir, name+".framework")
		for _, candidate := range []string{
			filepath.Join(frameworkDir, name+".tbd"),
			filepath.Join(frameworkDir, "Versions", "Current", name+".tbd"),
			filepath.Join(frameworkDir, name),
			filepath.Join(frameworkDir, "Versions", "Current", name),
		} {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf("Darwin framework %q was not resolved in selected framework search roots", name)
}

func nativeLinkFile(path, goos, goarch, kind string) (GoCompilerInputFile, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return GoCompilerInputFile{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return GoCompilerInputFile{}, fmt.Errorf("read selected cgo link input %s: %w", path, err)
	}
	sum := sha256.Sum256(data)
	resolved := resolveExistingSymlinkPath(path)
	logical := filepath.ToSlash(filepath.Join("cgo", goos+"_"+goarch, "link", kind+"-"+digestStrings(resolved)[:16], filepath.Base(path)))
	return GoCompilerInputFile{LogicalName: logical, SourcePath: path, ResolvedPath: resolved, Digest: hex.EncodeToString(sum[:])}, nil
}
