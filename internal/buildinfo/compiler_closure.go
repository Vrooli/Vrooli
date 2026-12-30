package buildinfo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/shell"
)

type goListPackage struct {
	ImportPath    string                 `json:"ImportPath"`
	Dir           string                 `json:"Dir"`
	Standard      bool                   `json:"Standard"`
	Incomplete    bool                   `json:"Incomplete"`
	GoFiles       []string               `json:"GoFiles"`
	CgoFiles      []string               `json:"CgoFiles"`
	CgoCFLAGS     []string               `json:"CgoCFLAGS"`
	CgoCPPFLAGS   []string               `json:"CgoCPPFLAGS"`
	CgoCXXFLAGS   []string               `json:"CgoCXXFLAGS"`
	CgoLDFLAGS    []string               `json:"CgoLDFLAGS"`
	CgoPkgConfig  []string               `json:"CgoPkgConfig"`
	CFiles        []string               `json:"CFiles"`
	CXXFiles      []string               `json:"CXXFiles"`
	MFiles        []string               `json:"MFiles"`
	HFiles        []string               `json:"HFiles"`
	FFiles        []string               `json:"FFiles"`
	SFiles        []string               `json:"SFiles"`
	SwigFiles     []string               `json:"SwigFiles"`
	SwigCXX       []string               `json:"SwigCXXFiles"`
	SysoFiles     []string               `json:"SysoFiles"`
	EmbedFiles    []string               `json:"EmbedFiles"`
	EmbedPatterns []string               `json:"EmbedPatterns"`
	Module        *goListModule          `json:"Module"`
	Error         *struct{ Err string }  `json:"Error"`
	DepsErrors    []struct{ Err string } `json:"DepsErrors"`
}

type goListModule struct {
	Path    string        `json:"Path"`
	Version string        `json:"Version"`
	Dir     string        `json:"Dir"`
	GoMod   string        `json:"GoMod"`
	Replace *goListModule `json:"Replace"`
}

type closureFile struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

type closureAuthority struct {
	Module string `json:"module"`
	Kind   string `json:"kind"`
	Digest string `json:"digest"`
}

type compilerClosureManifest struct {
	Target      string             `json:"target"`
	Packages    []string           `json:"packages"`
	Files       []closureFile      `json:"files"`
	Authorities []closureAuthority `json:"authorities"`
}

var compilerInputListCommand = exec.CommandContext

// ResolveGoCompilerInputClosure asks the selected Go toolchain to resolve the
// exact package graph, then hashes selected Go, standard-library, embed,
// toolchain, module and native compiler inputs. Failure to resolve or read any
// selected input is fatal; callers must not treat an incomplete graph as fresh.
func ResolveGoCompilerInputClosure(options GoCompilerInputOptions) (GoCompilerInputClosure, error) {
	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return GoCompilerInputClosure{}, err
	}
	root := strings.TrimSpace(options.Root)
	if root == "" {
		return GoCompilerInputClosure{}, errors.New("Go compiler input root is required")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return GoCompilerInputClosure{}, fmt.Errorf("resolve Go compiler input root: %w", err)
	}
	target := strings.TrimSpace(options.Target)
	if target == "" {
		return GoCompilerInputClosure{}, errors.New("Go compiler input target is required")
	}
	invocation, err := normalizeGoToolchainInvocation(options.GoCommand, options.Environment, options.ExactEnvironment, options.GoCommandAuthorityPath)
	if err != nil {
		return GoCompilerInputClosure{}, fmt.Errorf("resolve Go compiler launcher: %w", err)
	}
	command := invocation.Command
	options.GoCommand = command
	options.GoCommandAuthorityPath = invocation.AuthorityPath
	options.Environment = invocation.Environment
	options.ExactEnvironment = true
	args := []string{"list", "-deps", "-compiled", "-json"}
	args = append(args, options.BuildFlags...)
	// VCS metadata does not affect package selection. Disabling this probe keeps
	// closure resolution independent of repository checkout state while the
	// actual build invocation retains its own build-vcs policy.
	if !slices.Contains(options.BuildFlags, "-buildvcs=false") {
		args = append(args, "-buildvcs=false")
	}
	environment := compilerEnvironment(options.Environment, options.ExactEnvironment)
	if err := rejectUncapturableToolExec(environment, options.BuildFlags); err != nil {
		return GoCompilerInputClosure{}, err
	}
	effectiveOverlays, err := effectiveCompilerOverlays(root, environment, options.BuildFlags, options.Overlays)
	if err != nil {
		return GoCompilerInputClosure{}, err
	}
	overlayDescriptors, err := effectiveOverlayDescriptors(root, environment, options.BuildFlags)
	if err != nil {
		return GoCompilerInputClosure{}, err
	}
	modFile, err := effectiveModFile(root, environment, options.BuildFlags)
	if err != nil {
		return GoCompilerInputClosure{}, err
	}
	overlayFile, cleanup, err := writeCompilerOverlay(options.Overlays)
	if err != nil {
		return GoCompilerInputClosure{}, err
	}
	defer cleanup()
	if overlayFile != "" {
		args = append(args, "-overlay="+overlayFile)
	}
	args = append(args, target)
	cmd := compilerInputListCommand(ctx, command, args...)
	cmd.Dir = root
	cmd.Env = environment
	var output []byte
	if options.PackageListJSON != nil {
		output = options.PackageListJSON
	} else {
		output, err = shell.CommandOutput(cmd)
	}
	if err != nil {
		if contextErr := ctx.Err(); contextErr != nil {
			return GoCompilerInputClosure{}, fmt.Errorf("resolve Go compiler package closure: %w", contextErr)
		}
		var diagnostic string
		if exit, ok := err.(*exec.ExitError); ok {
			diagnostic = strings.TrimSpace(string(exit.Stderr))
		}
		if len(diagnostic) > 4096 {
			diagnostic = diagnostic[len(diagnostic)-4096:]
		}
		if diagnostic != "" {
			return GoCompilerInputClosure{}, fmt.Errorf("resolve Go compiler package closure: %w: %s", err, strings.ReplaceAll(diagnostic, "\n", " "))
		}
		return GoCompilerInputClosure{}, fmt.Errorf("resolve Go compiler package closure: %w", err)
	}
	readFile := options.ReadFile
	if readFile == nil {
		readFile = os.ReadFile
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	manifest := compilerClosureManifest{Target: target}
	packages := make(map[string]bool)
	files := make(map[string]string)
	fileDetails := make(map[string]GoCompilerInputFile)
	packagesDetails := make(map[string]GoCompilerInputPackage)
	authorities := make(map[string]GoCompilerInputAuthority)
	var selectedPackages []goListPackage
	var closureNativeIncludeRoots []string
	var closureNativeLinkRoots []string
	compilerSettings := options.EffectiveGoSettings
	if compilerSettings == nil {
		compilerSettings, err = effectiveGoSettings(ctx, root, command, options.Environment, options.ExactEnvironment)
		if err != nil {
			return GoCompilerInputClosure{}, err
		}
	}
	if err := addGoEnvironmentAuthority(root, compilerSettings["GOENV"], authorities, readFile); err != nil {
		return GoCompilerInputClosure{}, fmt.Errorf("resolve Go environment authority: %w", err)
	}
	overlays, err := canonicalOverlayMap(root, effectiveOverlays)
	if err != nil {
		return GoCompilerInputClosure{}, err
	}
	for {
		var pkg goListPackage
		if err := decoder.Decode(&pkg); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return GoCompilerInputClosure{}, fmt.Errorf("decode Go compiler package closure: %w", err)
		}
		if pkg.Error != nil {
			return GoCompilerInputClosure{}, fmt.Errorf("Go compiler package %s is unavailable: %s", pkg.ImportPath, pkg.Error.Err)
		}
		if len(pkg.DepsErrors) != 0 || pkg.Incomplete {
			message := "incomplete package metadata"
			if len(pkg.DepsErrors) != 0 && pkg.DepsErrors[0].Err != "" {
				message = pkg.DepsErrors[0].Err
			}
			return GoCompilerInputClosure{}, fmt.Errorf("Go compiler package %s is incomplete: %s", pkg.ImportPath, message)
		}
		if pkg.ImportPath == "" || pkg.Dir == "" {
			return GoCompilerInputClosure{}, errors.New("Go compiler package closure contains a package without an import path or directory")
		}
		selectedPackages = append(selectedPackages, pkg)
		packages[pkg.ImportPath] = true
		packageDir, err := filepath.Abs(pkg.Dir)
		if err != nil {
			return GoCompilerInputClosure{}, fmt.Errorf("resolve Go package directory %s: %w", pkg.ImportPath, err)
		}
		packagesDetails[pkg.ImportPath] = GoCompilerInputPackage{ImportPath: pkg.ImportPath, Standard: pkg.Standard, Directory: filepath.Clean(packageDir), ResolvedDirectory: resolveExistingSymlinkPath(packageDir), EmbedPatterns: sortedUnique(pkg.EmbedPatterns)}
		for _, name := range compilerPackageFiles(pkg) {
			actual, logical, err := compilerInputPath(root, pkg, name, overlays)
			if err != nil {
				return GoCompilerInputClosure{}, err
			}
			data, err := readFile(actual)
			if err != nil {
				return GoCompilerInputClosure{}, fmt.Errorf("read selected compiler input %s: %w", logical, err)
			}
			sum := sha256.Sum256(data)
			digest := hex.EncodeToString(sum[:])
			files[logical] = digest
			abs, err := filepath.Abs(actual)
			if err != nil {
				return GoCompilerInputClosure{}, fmt.Errorf("resolve compiler input %s: %w", logical, err)
			}
			localReplacement := pkg.Module != nil && pkg.Module.Replace != nil && pkg.Module.Replace.Version == ""
			fileDetails[logical] = GoCompilerInputFile{LogicalName: logical, SourcePath: filepath.Clean(abs), ResolvedPath: resolveExistingSymlinkPath(abs), Digest: digest, Standard: pkg.Standard, LocalReplacement: localReplacement}
		}
		if err := collectModuleAuthorities(pkg.Module, authorities, readFile); err != nil {
			return GoCompilerInputClosure{}, err
		}
	}
	if err := addGoToolchainInputs(command, compilerSettings, files, fileDetails, authorities, readFile); err != nil {
		return GoCompilerInputClosure{}, err
	}
	if launcher := strings.TrimSpace(options.GoCommandAuthorityPath); launcher != "" {
		if err := addGoCommandLauncherAuthority(launcher, authorities, readFile); err != nil {
			return GoCompilerInputClosure{}, err
		}
	}
	if options.IncludeRuntimeHomeAuthority {
		contractPath := filepath.Join(root, ".vrooli", "repo-contract.json")
		contract, err := repocontract.LoadDefault(root)
		if err != nil {
			return GoCompilerInputClosure{}, fmt.Errorf("resolve runtime-home authority: %w", err)
		}
		snapshot, err := contract.RuntimeHomeSnapshot()
		if err != nil {
			return GoCompilerInputClosure{}, fmt.Errorf("resolve runtime-home snapshot: %w", err)
		}
		sum := sha256.Sum256(snapshot)
		absolute, err := filepath.Abs(contractPath)
		if err != nil {
			return GoCompilerInputClosure{}, fmt.Errorf("resolve repo contract path: %w", err)
		}
		authorities["vrooli-runtime\x00runtime-home-snapshot"] = GoCompilerInputAuthority{Module: "vrooli-runtime", Kind: "runtime-home-snapshot", Path: filepath.Clean(absolute), ResolvedPath: resolveExistingSymlinkPath(absolute), Digest: hex.EncodeToString(sum[:])}
	}
	if compilerSettings["CGO_ENABLED"] == "1" {
		knownCompilerPaths := make(map[string]bool, len(fileDetails)*2)
		for _, input := range fileDetails {
			knownCompilerPaths[filepath.Clean(input.SourcePath)] = true
			knownCompilerPaths[filepath.Clean(input.ResolvedPath)] = true
		}
		nativeFiles, nativeAuthorities, nativeIncludeRoots, err := nativeCompilerInputs(ctx, root, command, environment, options.ExactEnvironment, compilerSettings, options.BuildFlags, selectedPackages, overlays, knownCompilerPaths)
		if err != nil {
			return GoCompilerInputClosure{}, fmt.Errorf("resolve cgo compiler input closure: %w", err)
		}
		for name, file := range nativeFiles {
			files[name] = file.Digest
			fileDetails[name] = file
		}
		closureNativeLinkRoots = orderedNativeLinkRoots(nativeFiles)
		for key, authority := range nativeAuthorities {
			authorities[key] = authority
		}
		closureNativeIncludeRoots = nativeIncludeRoots
	}
	if modFile != "" {
		logicalModFile, err := canonicalAuthorityPath(root, modFile)
		if err != nil {
			return GoCompilerInputClosure{}, err
		}
		if err := hashModuleAuthorityFile("main-module", "invocation-modfile:"+logicalModFile, modFile, authorities, readFile); err != nil {
			return GoCompilerInputClosure{}, err
		}
		modSum := strings.TrimSuffix(modFile, filepath.Ext(modFile)) + ".sum"
		logicalModSum, err := canonicalAuthorityPath(root, modSum)
		if err != nil {
			return GoCompilerInputClosure{}, err
		}
		if err := hashModuleAuthorityFile("main-module", "invocation-modsum:"+logicalModSum, modSum, authorities, readFile); err != nil {
			return GoCompilerInputClosure{}, err
		}
	}
	if len(packages) == 0 || len(files) == 0 {
		return GoCompilerInputClosure{}, fmt.Errorf("Go compiler package closure for %s contains no compiler inputs", target)
	}
	for name := range packages {
		manifest.Packages = append(manifest.Packages, name)
	}
	sort.Strings(manifest.Packages)
	for name, digest := range files {
		manifest.Files = append(manifest.Files, closureFile{Name: name, Digest: digest})
	}
	sort.Slice(manifest.Files, func(i, j int) bool { return manifest.Files[i].Name < manifest.Files[j].Name })
	for _, authority := range authorities {
		manifest.Authorities = append(manifest.Authorities, closureAuthority{Module: authority.Module, Kind: authority.Kind, Digest: authority.Digest})
	}
	sort.Slice(manifest.Authorities, func(i, j int) bool {
		if manifest.Authorities[i].Module != manifest.Authorities[j].Module {
			return manifest.Authorities[i].Module < manifest.Authorities[j].Module
		}
		return manifest.Authorities[i].Kind < manifest.Authorities[j].Kind
	})
	authorityBytes, err := json.Marshal(manifest.Authorities)
	if err != nil {
		return GoCompilerInputClosure{}, fmt.Errorf("encode Go module authority closure: %w", err)
	}
	authoritySum := sha256.Sum256(authorityBytes)
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return GoCompilerInputClosure{}, fmt.Errorf("encode Go compiler package closure: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return GoCompilerInputClosure{
		Fingerprint:          hex.EncodeToString(sum[:]),
		Targets:              append([]string(nil), manifest.Packages...),
		Files:                append([]string(nil), manifestFileNames(manifest.Files)...),
		ResolvedFiles:        sortedCompilerFiles(fileDetails),
		Packages:             sortedCompilerPackages(packagesDetails),
		NativeIncludeRoots:   append([]string(nil), closureNativeIncludeRoots...),
		NativeLinkRoots:      append([]string(nil), closureNativeLinkRoots...),
		Authorities:          sortedCompilerAuthorities(authorities),
		Overlays:             effectiveOverlays,
		OverlayDescriptors:   overlayDescriptors,
		AuthorityFingerprint: hex.EncodeToString(authoritySum[:]),
		FileCount:            len(manifest.Files),
	}, nil
}

func orderedNativeLinkRoots(files map[string]GoCompilerInputFile) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		if strings.Contains(name, "/link/") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var roots []string
	for _, name := range names {
		root := filepath.Dir(files[name].SourcePath)
		if root != "." && !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	return roots
}
