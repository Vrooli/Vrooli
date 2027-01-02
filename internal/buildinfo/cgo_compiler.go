package buildinfo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func cgoCompilerFlags(settings map[string]string, pkg *goListPackage, cxx bool) ([]string, error) {
	var flags []string
	keys := []string{"GOGCCFLAGS", "CGO_CPPFLAGS"}
	if cxx {
		keys = append(keys, "CGO_CXXFLAGS")
	} else {
		keys = append(keys, "CGO_CFLAGS")
	}
	for _, key := range keys {
		parsed, err := splitGoFlagWords(settings[key])
		if err != nil {
			return nil, fmt.Errorf("parse %s for cgo dependency resolution: %w", key, err)
		}
		flags = append(flags, parsed...)
	}
	if pkg != nil {
		flags = append(flags, pkg.CgoCPPFLAGS...)
		if cxx {
			flags = append(flags, pkg.CgoCXXFLAGS...)
		} else {
			flags = append(flags, pkg.CgoCFLAGS...)
		}
	}
	return flags, nil
}

func includeRootsFromFlags(flags []string, packageDir string) ([]string, error) {
	var roots []string
	for index := 0; index < len(flags); index++ {
		flag := flags[index]
		value := ""
		switch {
		case flag == "-I" || flag == "-isystem" || flag == "-iquote" || flag == "-idirafter":
			if index+1 >= len(flags) {
				return nil, fmt.Errorf("compiler include flag %q has no path", flag)
			}
			index++
			value = flags[index]
		case strings.HasPrefix(flag, "-I") && len(flag) > 2:
			value = strings.TrimPrefix(flag, "-I")
		case strings.HasPrefix(flag, "-isystem") && len(flag) > len("-isystem"):
			value = strings.TrimPrefix(flag, "-isystem")
		case strings.HasPrefix(flag, "-iquote") && len(flag) > len("-iquote"):
			value = strings.TrimPrefix(flag, "-iquote")
		}
		if value == "" {
			continue
		}
		if !filepath.IsAbs(value) {
			value = filepath.Join(packageDir, value)
		}
		value, err := filepath.Abs(value)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(value)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("selected compiler include root is unavailable: %s", value)
		}
		roots = append(roots, value)
	}
	return roots, nil
}

func parseCompilerCommand(value string) ([]string, error) {
	words, err := splitGoFlagWords(strings.TrimSpace(value))
	if err != nil || len(words) == 0 {
		if err == nil {
			err = errors.New("compiler command is empty")
		}
		return nil, err
	}
	return words, nil
}

func lookPathInEnvironment(name string, environment []string, exact bool) (string, error) {
	if filepath.IsAbs(name) {
		resolved, err := filepath.EvalSymlinks(name)
		if err != nil {
			return "", err
		}
		return filepath.Abs(resolved)
	}
	pathValue := os.Getenv("PATH")
	for _, entry := range compilerEnvironment(environment, exact) {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == "PATH" {
			pathValue = value
		}
	}
	resolved, err := exec.LookPath(filepath.Join("", name))
	if err == nil && pathValue == os.Getenv("PATH") {
		return filepath.Abs(resolved)
	}
	for _, dir := range filepath.SplitList(pathValue) {
		candidate := filepath.Join(dir, name)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			resolved, err := filepath.EvalSymlinks(candidate)
			if err != nil {
				return "", err
			}
			return filepath.Abs(resolved)
		}
	}
	return "", fmt.Errorf("compiler executable %q is not on the selected PATH", name)
}

func inspectNativeCompiler(ctx context.Context, kind string, command []string, goos, goarch string, environment []string, exact bool) (map[string]GoCompilerInputAuthority, []string, []string, error) {
	compilerPath := command[0]
	compilerName := strings.ToLower(filepath.Base(compilerPath))
	knownCompiler := strings.Contains(compilerName, "clang") || strings.Contains(compilerName, "gcc")
	if kind == "cxx" {
		knownCompiler = knownCompiler || strings.Contains(compilerName, "g++")
	}
	if !knownCompiler {
		return nil, nil, nil, fmt.Errorf("selected %s compiler %s is an unrecognized wrapper; compiler identity cannot be proven safely", kind, compilerPath)
	}
	data, err := os.ReadFile(compilerPath)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read selected %s compiler %s: %w", kind, compilerPath, err)
	}
	sum := sha256.Sum256(data)
	authorities := map[string]GoCompilerInputAuthority{}
	addNativeAuthority(authorities, GoCompilerInputAuthority{Module: "cgo-toolchain", Kind: kind + ":compiler", Path: compilerPath, ResolvedPath: resolveExistingSymlinkPath(compilerPath), Digest: hex.EncodeToString(sum[:])})
	metadata := make([]string, 0, 6)
	for _, arg := range [][]string{{"--version"}, {"-dumpmachine"}, {"-print-sysroot"}, {"-print-search-dirs"}} {
		output, runErr := runNativeCommand(ctx, command, arg, nil, filepath.Dir(compilerPath), environment, exact)
		if runErr != nil {
			return nil, nil, nil, fmt.Errorf("inspect selected %s compiler %s: %w", kind, compilerPath, runErr)
		}
		metadata = append(metadata, strings.TrimSpace(string(output)))
	}
	includeOutput, err := runNativeCommand(ctx, command, []string{"-E", "-x", "c", "-", "-v"}, nil, filepath.Dir(compilerPath), environment, exact)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("resolve %s compiler include search: %w", kind, err)
	}
	includeRoots, err := parseCompilerIncludeRoots(includeOutput)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("resolve %s compiler include roots: %w", kind, err)
	}
	libraryRoots := parseCompilerLibraryRoots(metadata[3])
	toolNames := []string{"as", "ld"}
	base := filepath.Base(compilerPath)
	if !strings.Contains(strings.ToLower(base), "clang") {
		toolNames = append(toolNames, "cc1", "collect2")
		if kind == "cxx" {
			toolNames = append(toolNames, "cc1plus")
		}
	}
	toolPaths := make([]string, 0, len(toolNames))
	for _, toolName := range toolNames {
		output, toolErr := runNativeCommand(ctx, command, []string{"-print-prog-name=" + toolName}, nil, filepath.Dir(compilerPath), environment, exact)
		if toolErr != nil {
			return nil, nil, nil, fmt.Errorf("resolve %s compiler tool %s: %w", kind, toolName, toolErr)
		}
		candidate := strings.TrimSpace(string(output))
		if candidate == "" || candidate == toolName {
			candidate, toolErr = lookPathInEnvironment(toolName, environment, exact)
		} else if !filepath.IsAbs(candidate) {
			candidate, toolErr = lookPathInEnvironment(candidate, environment, exact)
		}
		if toolErr != nil {
			return nil, nil, nil, fmt.Errorf("resolve selected %s toolchain binary %s: %w", kind, toolName, toolErr)
		}
		toolPaths = append(toolPaths, candidate)
	}
	for index, toolPath := range toolPaths {
		toolData, readErr := os.ReadFile(toolPath)
		if readErr != nil {
			return nil, nil, nil, fmt.Errorf("read selected %s toolchain binary %s: %w", kind, toolPath, readErr)
		}
		toolSum := sha256.Sum256(toolData)
		addNativeAuthority(authorities, GoCompilerInputAuthority{Module: "cgo-toolchain", Kind: fmt.Sprintf("%s:tool:%s", kind, toolNames[index]), Path: toolPath, ResolvedPath: resolveExistingSymlinkPath(toolPath), Digest: hex.EncodeToString(toolSum[:])})
	}
	metadata = append(metadata, goos+"/"+goarch, strings.Join(toolPaths, "\n"), strings.Join(includeRoots, "\n"))
	metadataDigest := digestStrings(metadata...)
	addNativeAuthority(authorities, GoCompilerInputAuthority{Module: "cgo-toolchain", Kind: kind + ":driver-configuration", Path: compilerPath, ResolvedPath: resolveExistingSymlinkPath(compilerPath), Digest: metadataDigest})
	return authorities, includeRoots, libraryRoots, nil
}

func parseCompilerIncludeRoots(output []byte) ([]string, error) {
	text := string(output)
	start := strings.Index(text, "#include <...> search starts here:")
	if start < 0 {
		start = strings.Index(text, "#include \"...\" search starts here:")
	}
	if start < 0 {
		return nil, errors.New("compiler did not report include search roots")
	}
	text = text[start:]
	if newline := strings.IndexByte(text, '\n'); newline >= 0 {
		text = text[newline+1:]
	}
	end := strings.Index(text, "End of search list.")
	if end < 0 {
		return nil, errors.New("compiler include search output is incomplete")
	}
	var roots []string
	for _, line := range strings.Split(text[:end], "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimSuffix(line, " (framework directory)")
		if line == "" {
			continue
		}
		absolute, err := filepath.Abs(line)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(absolute)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("compiler include root is unavailable: %s", absolute)
		}
		roots = append(roots, filepath.Clean(absolute))
	}
	if len(roots) == 0 {
		return nil, errors.New("compiler reported no include roots")
	}
	return roots, nil
}

func parseCompilerLibraryRoots(output string) []string {
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, "libraries:") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "libraries:"))
		value = strings.TrimPrefix(value, "=")
		var roots []string
		for _, path := range filepath.SplitList(value) {
			if path != "" {
				roots = append(roots, filepath.Clean(path))
			}
		}
		return roots
	}
	return nil
}

func runNativeCommand(ctx context.Context, command, args []string, input []byte, dir string, environment []string, exact bool) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(command) == 0 {
		return nil, errors.New("native compiler command is empty")
	}
	allArgs := append(append([]string(nil), command[1:]...), args...)
	program := command[0]
	if !filepath.IsAbs(program) && environment != nil {
		resolved, err := lookPathInEnvironment(program, environment, exact)
		if err != nil {
			return nil, err
		}
		program = resolved
	}
	cmd := exec.CommandContext(ctx, program, allArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	if environment != nil {
		cmd.Env = compilerEnvironment(environment, exact)
	}
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, fmt.Errorf("%s %s: %w", command[0], strings.Join(allArgs, " "), contextErr)
		}
		return nil, fmt.Errorf("%s %s: %w: %s", command[0], strings.Join(allArgs, " "), err, boundedNativeDiagnostic(output))
	}
	return output, nil
}

func boundedNativeDiagnostic(output []byte) string {
	text := strings.Join(strings.Fields(string(output)), " ")
	if len(text) > 4096 {
		text = text[len(text)-4096:]
	}
	return text
}
