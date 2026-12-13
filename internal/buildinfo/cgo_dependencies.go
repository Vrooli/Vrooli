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
	"runtime"
	"strings"
)

func collectCompilerDependencies(ctx context.Context, compiler, flags, sources []string, dir, objdir, root, goos, goarch string, selectedIncludeRoots, closureIncludeRoots []string, files map[string]GoCompilerInputFile, knownPaths map[string]bool, environment []string, exact bool) error {
	for _, source := range sources {
		args := append([]string(nil), compiler[1:]...)
		args = append(args, "-M", "-MT", "vrooli-cgo-dependencies", "-I", objdir)
		args = append(args, flags...)
		args = append(args, source)
		output, err := runNativeCommand(ctx, compiler[:1], args, nil, dir, environment, exact)
		if err != nil {
			return fmt.Errorf("compiler dependency scan %s: %w", source, err)
		}
		dependencies, err := parseMakeDependencies(output)
		if err != nil {
			return fmt.Errorf("parse compiler dependencies for %s: %w", source, err)
		}
		for _, dependency := range dependencies {
			if !filepath.IsAbs(dependency) {
				dependency = filepath.Join(dir, dependency)
			}
			dependency, err = filepath.Abs(dependency)
			if err != nil {
				return err
			}
			resolvedDependency := resolveExistingSymlinkPath(dependency)
			if dependency == source || isPathWithin(objdir, dependency) || knownPaths[filepath.Clean(dependency)] || knownPaths[filepath.Clean(resolvedDependency)] {
				continue
			}
			logical, err := nativeDependencyLogicalPath(dependency, root, goos, goarch, selectedIncludeRoots, closureIncludeRoots)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(dependency)
			if err != nil {
				return fmt.Errorf("read transitive cgo header %s: %w", dependency, err)
			}
			sum := sha256.Sum256(data)
			files[logical] = GoCompilerInputFile{LogicalName: logical, SourcePath: dependency, ResolvedPath: resolvedDependency, Digest: hex.EncodeToString(sum[:])}
		}
	}
	return nil
}

func parseMakeDependencies(data []byte) ([]string, error) {
	joined := bytes.ReplaceAll(data, []byte("\\\r\n"), nil)
	joined = bytes.ReplaceAll(joined, []byte("\\\n"), nil)
	colon := -1
	for index, char := range joined {
		if char == ':' && (index == 0 || joined[index-1] != '\\') {
			colon = index
			break
		}
	}
	if colon < 0 {
		return nil, errors.New("dependency output has no target separator")
	}
	var result []string
	var current strings.Builder
	escaped := false
	for _, char := range string(joined[colon+1:]) {
		if escaped {
			current.WriteRune(char)
			escaped = false
			continue
		}
		if char == '\\' {
			escaped = true
			continue
		}
		if char == ' ' || char == '\t' || char == '\r' || char == '\n' {
			if current.Len() > 0 {
				result = append(result, current.String())
				current.Reset()
			}
			continue
		}
		current.WriteRune(char)
	}
	if escaped {
		return nil, errors.New("dependency output ends in an escape")
	}
	if current.Len() > 0 {
		result = append(result, current.String())
	}
	if len(result) == 0 {
		return nil, errors.New("dependency output contains no inputs")
	}
	return result, nil
}

func nativeDependencyLogicalPath(path, root, goos, goarch string, selectedIncludeRoots, closureIncludeRoots []string) (string, error) {
	resolved := resolveExistingSymlinkPath(path)
	for _, selectedRoot := range selectedIncludeRoots {
		if isPathWithin(selectedRoot, resolved) {
			relative, err := filepath.Rel(selectedRoot, resolved)
			if err != nil {
				return "", err
			}
			index := -1
			for closureIndex, closureRoot := range closureIncludeRoots {
				if filepath.Clean(closureRoot) == filepath.Clean(selectedRoot) {
					index = closureIndex
					break
				}
			}
			if index < 0 {
				return "", fmt.Errorf("selected compiler include root is absent from the closure roots")
			}
			return filepath.ToSlash(filepath.Join("cgo", goos+"_"+goarch, fmt.Sprintf("include-%03d", index), relative)), nil
		}
	}
	if isPathWithin(root, resolved) {
		relative, err := filepath.Rel(root, resolved)
		if err != nil {
			return "", err
		}
		return filepath.ToSlash(filepath.Join("cgo", goos+"_"+goarch, "repository", relative)), nil
	}
	if isPathWithin(runtime.GOROOT(), resolved) {
		relative, err := filepath.Rel(runtime.GOROOT(), resolved)
		if err != nil {
			return "", err
		}
		return filepath.ToSlash(filepath.Join("cgo", goos+"_"+goarch, "goroot", relative)), nil
	}
	return "", fmt.Errorf("transitive cgo header %s is outside the selected compiler include roots", resolved)
}
