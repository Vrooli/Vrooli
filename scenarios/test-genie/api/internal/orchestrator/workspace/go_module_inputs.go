package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/envkit-go"
	"github.com/vrooli/freshness-go/treedigest"
)

type goListModule struct {
	Dir     string        `json:"Dir"`
	GoMod   string        `json:"GoMod"`
	Replace *goListModule `json:"Replace"`
}

type goListError struct {
	Err string `json:"Err"`
}

type goListPackage struct {
	Dir             string        `json:"Dir"`
	Module          *goListModule `json:"Module"`
	Incomplete      bool          `json:"Incomplete"`
	Error           *goListError  `json:"Error"`
	DepsErrors      []goListError `json:"DepsErrors"`
	GoFiles         []string      `json:"GoFiles"`
	CgoFiles        []string      `json:"CgoFiles"`
	CFiles          []string      `json:"CFiles"`
	CXXFiles        []string      `json:"CXXFiles"`
	MFiles          []string      `json:"MFiles"`
	HFiles          []string      `json:"HFiles"`
	FFiles          []string      `json:"FFiles"`
	SFiles          []string      `json:"SFiles"`
	SwigFiles       []string      `json:"SwigFiles"`
	SwigCXXFiles    []string      `json:"SwigCXXFiles"`
	SysoFiles       []string      `json:"SysoFiles"`
	EmbedFiles      []string      `json:"EmbedFiles"`
	TestGoFiles     []string      `json:"TestGoFiles"`
	XTestGoFiles    []string      `json:"XTestGoFiles"`
	TestEmbedFiles  []string      `json:"TestEmbedFiles"`
	XTestEmbedFiles []string      `json:"XTestEmbedFiles"`
}

type localModuleFiles struct {
	dir   string
	files map[string]struct{}
}

// goModuleInputRoots uses Go's package resolver to identify the exact local
// module source closure compiled by a test module. Remote modules remain
// identified by the module files and checksums already included in that
// closure; local replacements contribute their real source and embed files.
func GoModuleInputRoots(repoRoot, moduleDir, dependencyName string, tags []string) ([]treedigest.RootSpec, error) {
	if len(tags) > 0 {
		for _, tag := range tags {
			if strings.TrimSpace(tag) == "" || strings.ContainsAny(tag, " \t\r\n,;") {
				return nil, fmt.Errorf("invalid Go build tag %q", tag)
			}
		}
	}
	args := []string{"list", "-deps", "-test", "-json"}
	if len(tags) > 0 {
		args = append(args, "-tags="+strings.Join(tags, ","))
	}
	args = append(args, "./...")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = moduleDir
	cmd.Env = envkit.Toolchain(envkit.Env(replaceEnv(os.Environ(), "GOWORK", "off")), envkit.ToolchainOptions{})
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}

	modules := make(map[string]*localModuleFiles)
	decoder := json.NewDecoder(&stdout)
	for {
		var pkg goListPackage
		if err := decoder.Decode(&pkg); err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("decode go list package metadata: %w", err)
		}
		if pkg.Incomplete {
			message := "package metadata is incomplete"
			if pkg.Error != nil && pkg.Error.Err != "" {
				message = pkg.Error.Err
			}
			return nil, fmt.Errorf("go list could not resolve %q: %s", pkg.Dir, message)
		}
		for _, depErr := range pkg.DepsErrors {
			if depErr.Err != "" {
				return nil, fmt.Errorf("go list dependency error for %q: %s", pkg.Dir, depErr.Err)
			}
		}
		if pkg.Module == nil || strings.TrimSpace(pkg.Module.Dir) == "" {
			continue
		}
		modulePath, err := filepath.Abs(pkg.Module.Dir)
		if err != nil {
			return nil, fmt.Errorf("resolve Go module directory %q: %w", pkg.Module.Dir, err)
		}
		modulePath, err = filepath.EvalSymlinks(modulePath)
		if err != nil {
			return nil, fmt.Errorf("resolve Go module directory %q: %w", pkg.Module.Dir, err)
		}
		if !pathWithin(repoRoot, modulePath) {
			if pkg.Module.Replace != nil && strings.TrimSpace(pkg.Module.Replace.Dir) != "" {
				return nil, fmt.Errorf("local Go replacement %q resolves outside the repository", pkg.Module.Replace.Dir)
			}
			continue
		}
		moduleRoot := modulePath
		if pkg.Module.GoMod != "" {
			moduleRoot = filepath.Dir(pkg.Module.GoMod)
			moduleRoot, err = filepath.EvalSymlinks(moduleRoot)
			if err != nil {
				return nil, fmt.Errorf("resolve Go module file root %q: %w", pkg.Module.GoMod, err)
			}
		}
		if !pathWithin(repoRoot, moduleRoot) {
			return nil, fmt.Errorf("Go module root %q resolves outside the repository", moduleRoot)
		}
		root := modules[moduleRoot]
		if root == nil {
			root = &localModuleFiles{dir: moduleRoot, files: map[string]struct{}{}}
			modules[moduleRoot] = root
		}
		for _, name := range packageSourceFiles(pkg) {
			filePath := filepath.Join(pkg.Dir, name)
			rel, err := filepath.Rel(moduleRoot, filePath)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				return nil, fmt.Errorf("Go package file %q escapes module root %q", filePath, moduleRoot)
			}
			root.files[filepath.ToSlash(rel)] = struct{}{}
		}
		for _, name := range []string{"go.mod", "go.sum"} {
			filePath := filepath.Join(moduleRoot, name)
			if _, err := os.Stat(filePath); err == nil {
				root.files[name] = struct{}{}
			} else if !os.IsNotExist(err) {
				return nil, fmt.Errorf("stat local Go module file %q: %w", filePath, err)
			}
		}
	}

	moduleDirs := make([]string, 0, len(modules))
	for dir := range modules {
		moduleDirs = append(moduleDirs, dir)
	}
	sort.Strings(moduleDirs)
	roots := make([]treedigest.RootSpec, 0, len(moduleDirs))
	for _, dir := range moduleDirs {
		files := make([]string, 0, len(modules[dir].files))
		for file := range modules[dir].files {
			files = append(files, file)
		}
		sort.Strings(files)
		rel, err := filepath.Rel(repoRoot, dir)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return nil, fmt.Errorf("Go module root %q escapes repository", dir)
		}
		stablePath := filepath.ToSlash(rel)
		if stablePath == "." {
			stablePath = "repo-root"
		}
		roots = append(roots, treedigest.RootSpec{
			Name: "local-go-module:" + stablePath,
			Path: dir, Files: files,
		})
	}
	if len(roots) == 0 {
		return nil, fmt.Errorf("Go module %q resolved no repository-local module inputs", moduleDir)
	}
	return roots, nil
}

func packageSourceFiles(pkg goListPackage) []string {
	files := append([]string(nil), pkg.GoFiles...)
	files = append(files, pkg.CgoFiles...)
	files = append(files, pkg.CFiles...)
	files = append(files, pkg.CXXFiles...)
	files = append(files, pkg.MFiles...)
	files = append(files, pkg.HFiles...)
	files = append(files, pkg.FFiles...)
	files = append(files, pkg.SFiles...)
	files = append(files, pkg.SwigFiles...)
	files = append(files, pkg.SwigCXXFiles...)
	files = append(files, pkg.SysoFiles...)
	files = append(files, pkg.EmbedFiles...)
	files = append(files, pkg.TestGoFiles...)
	files = append(files, pkg.XTestGoFiles...)
	files = append(files, pkg.TestEmbedFiles...)
	files = append(files, pkg.XTestEmbedFiles...)
	sort.Strings(files)
	unique := files[:0]
	for _, file := range files {
		if len(unique) == 0 || unique[len(unique)-1] != file {
			unique = append(unique, file)
		}
	}
	return unique
}

func replaceEnv(env []string, key, value string) []string {
	prefix := key + "="
	result := make([]string, 0, len(env)+1)
	for _, item := range env {
		if !strings.HasPrefix(item, prefix) {
			result = append(result, item)
		}
	}
	return append(result, prefix+value)
}
