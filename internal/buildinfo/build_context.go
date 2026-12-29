package buildinfo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	corestorage "github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/internal/values"
)

const BuildReceiptVersion = 8

// GoOverlayEntry describes one Go build overlay mapping. Paths are interpreted
// relative to the build root unless they are absolute.
type GoOverlayEntry struct {
	ReplacedPath    string `json:"replaced_path"`
	ReplacementPath string `json:"replacement_path"`
	Deleted         bool   `json:"deleted,omitempty"`
}

// GoBuildContext binds compiler configuration to the exact Go package closure
// selected by the invocation. The legacy source digest remains separate and
// byte-compatible for `.fp` readers.
type GoBuildContext struct {
	Target                    string   `json:"target"`
	GOOS                      string   `json:"goos"`
	GOARCH                    string   `json:"goarch"`
	CGOEnabled                string   `json:"cgo_enabled"`
	GoVersion                 string   `json:"go_version"`
	BuildFlagsDigest          string   `json:"build_flags_digest"`
	GoEnvironmentDigest       string   `json:"go_environment_digest"`
	OverlayDigest             string   `json:"overlay_digest"`
	ModuleAuthorityDigest     string   `json:"module_authority_digest"`
	RuntimeHomeSnapshotDigest string   `json:"runtime_home_snapshot_digest,omitempty"`
	CompilerInputsFingerprint string   `json:"compiler_inputs_fingerprint"`
	CompilerInputTargets      []string `json:"compiler_input_targets"`
	CompilerInputFileCount    int      `json:"compiler_input_file_count"`
}

// ExecutableBuildReceipt is the versioned build identity for one executable.
// SourceFingerprint remains the established `.fp` source identity. The context
// separately records the exact selected package inputs and invocation policy.
type ExecutableBuildReceipt struct {
	Version            int            `json:"version"`
	Executable         string         `json:"executable"`
	SourceFingerprint  string         `json:"source_fingerprint"`
	Context            GoBuildContext `json:"context"`
	ContextFingerprint string         `json:"context_fingerprint"`
}

// GoBuildContextOptions contains the inputs that affect one compiler
// invocation. Environment values are resolved by the selected Go toolchain so
// unset GOOS/GOARCH/CGO values use Go's actual defaults.
type GoBuildContextOptions struct {
	Context                context.Context
	Root                   string
	GoCommand              string
	GoCommandAuthorityPath string
	Environment            []string
	// ExactEnvironment makes Environment the complete child environment instead
	// of merging it with the caller process environment.
	ExactEnvironment            bool
	IncludeRuntimeHomeAuthority bool
	Target                      string
	BuildFlags                  []string
	Overlays                    []GoOverlayEntry
}

// ResolveGoBuildContext resolves effective Go settings and the selected Go
// package closure. The broader legacy source digest is computed separately
// when writing `.fp` for old readers.
func ResolveGoBuildContext(options GoBuildContextOptions) (GoBuildContext, error) {
	context, _, err := ResolveGoBuildContextAndClosure(options)
	return context, err
}

// ResolveGoBuildContextAndClosure resolves the build identity and returns the
// exact compiler closure used to construct it. Callers that capture an
// immutable build snapshot can reuse this closure instead of running go list a
// second time.
func ResolveGoBuildContextAndClosure(options GoBuildContextOptions) (GoBuildContext, GoCompilerInputClosure, error) {
	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return GoBuildContext{}, GoCompilerInputClosure{}, err
	}
	root := strings.TrimSpace(options.Root)
	if root == "" {
		return GoBuildContext{}, GoCompilerInputClosure{}, errors.New("Go build context root is required")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return GoBuildContext{}, GoCompilerInputClosure{}, fmt.Errorf("resolve Go build context root: %w", err)
	}
	invocation, err := normalizeGoToolchainInvocation(options.GoCommand, options.Environment, options.ExactEnvironment, options.GoCommandAuthorityPath)
	if err != nil {
		return GoBuildContext{}, GoCompilerInputClosure{}, fmt.Errorf("resolve Go compiler launcher: %w", err)
	}
	command := invocation.Command
	options.GoCommandAuthorityPath = invocation.AuthorityPath
	options.Environment = invocation.Environment
	options.ExactEnvironment = true
	settings, err := effectiveGoSettings(ctx, root, command, options.Environment, true)
	if err != nil {
		return GoBuildContext{}, GoCompilerInputClosure{}, err
	}
	settings["GOMAXPROCS"] = explicitEnvironmentValue(options.Environment, options.ExactEnvironment, "GOMAXPROCS")
	goos, goarch, cgo, version := settings["GOOS"], settings["GOARCH"], settings["CGO_ENABLED"], settings["GOVERSION"]
	if goos == "" || goarch == "" || (cgo != "0" && cgo != "1") || version == "" {
		return GoBuildContext{}, GoCompilerInputClosure{}, fmt.Errorf("Go toolchain returned incomplete build settings (GOOS=%q GOARCH=%q CGO_ENABLED=%q GOVERSION=%q)", goos, goarch, cgo, version)
	}
	target := strings.TrimSpace(options.Target)
	if target == "" {
		return GoBuildContext{}, GoCompilerInputClosure{}, errors.New("Go build context target is required")
	}
	if target == "./cmd/vrooli" && !options.IncludeRuntimeHomeAuthority {
		return GoBuildContext{}, GoCompilerInputClosure{}, errors.New("root CLI compiler context requires runtime-home snapshot authority")
	}
	closure, err := ResolveGoCompilerInputClosure(GoCompilerInputOptions{
		Context:                     ctx,
		Root:                        root,
		GoCommand:                   command,
		GoCommandAuthorityPath:      options.GoCommandAuthorityPath,
		Environment:                 options.Environment,
		ExactEnvironment:            options.ExactEnvironment,
		IncludeRuntimeHomeAuthority: options.IncludeRuntimeHomeAuthority,
		EffectiveGoSettings:         settings,
		Target:                      target,
		BuildFlags:                  options.BuildFlags,
		Overlays:                    options.Overlays,
	})
	if err != nil {
		return GoBuildContext{}, GoCompilerInputClosure{}, err
	}
	flagsDigest, err := digestJSON(options.BuildFlags)
	if err != nil {
		return GoBuildContext{}, GoCompilerInputClosure{}, fmt.Errorf("fingerprint Go build flags: %w", err)
	}
	effectiveEnvironment := canonicalGoEnvironmentSettings(settings)
	for _, key := range []string{"LD_LIBRARY_PATH", "DYLD_LIBRARY_PATH"} {
		effectiveEnvironment[key] = canonicalToolchainLibraryPath(explicitEnvironmentValue(options.Environment, true, key), settings["GOROOT"])
	}
	envDigest, err := digestJSON(effectiveEnvironment)
	if err != nil {
		return GoBuildContext{}, GoCompilerInputClosure{}, fmt.Errorf("fingerprint effective Go environment: %w", err)
	}
	overlayDigest, err := digestOverlays(root, closure.Overlays)
	if err != nil {
		return GoBuildContext{}, GoCompilerInputClosure{}, err
	}
	moduleDigest, err := digestModuleAuthority(root, settings["GOWORK"])
	if err != nil {
		return GoBuildContext{}, GoCompilerInputClosure{}, err
	}
	moduleDigest, err = digestJSON(struct {
		RootAndWorkspace string `json:"root_and_workspace"`
		ResolvedClosure  string `json:"resolved_closure"`
	}{RootAndWorkspace: moduleDigest, ResolvedClosure: closure.AuthorityFingerprint})
	if err != nil {
		return GoBuildContext{}, GoCompilerInputClosure{}, fmt.Errorf("fingerprint resolved module authority: %w", err)
	}
	var runtimeHomeDigest string
	for _, authority := range closure.Authorities {
		if authority.Kind == "runtime-home-snapshot" {
			runtimeHomeDigest = authority.Digest
			break
		}
	}
	if options.IncludeRuntimeHomeAuthority && !isSHA256(runtimeHomeDigest) {
		return GoBuildContext{}, GoCompilerInputClosure{}, errors.New("root CLI compiler context did not resolve its runtime-home snapshot authority")
	}
	return GoBuildContext{
		Target:                    target,
		GOOS:                      goos,
		GOARCH:                    goarch,
		CGOEnabled:                cgo,
		GoVersion:                 version,
		BuildFlagsDigest:          flagsDigest,
		GoEnvironmentDigest:       envDigest,
		OverlayDigest:             overlayDigest,
		ModuleAuthorityDigest:     moduleDigest,
		RuntimeHomeSnapshotDigest: runtimeHomeDigest,
		CompilerInputsFingerprint: closure.Fingerprint,
		CompilerInputTargets:      closure.Targets,
		CompilerInputFileCount:    closure.FileCount,
	}, closure, nil
}

var ephemeralGoBuildDirFlag = regexp.MustCompile(`-ffile-prefix-map=[^ ]*/go-build[0-9]+=/tmp/go-build`)

func canonicalGoEnvironmentSettings(settings map[string]string) map[string]string {
	canonical := make(map[string]string, len(settings))
	for key, value := range settings {
		if key == "GOGCCFLAGS" {
			value = ephemeralGoBuildDirFlag.ReplaceAllString(value, "-ffile-prefix-map=<go-build-temp>=/tmp/go-build")
		} else if key == "GOMODCACHE" {
			// Cache location is an implementation detail. The selected module
			// contents and module authority are bound by the compiler closure.
			value = "<captured-module-cache>"
		} else if key == "GOROOT" {
			value = "<captured-goroot>"
		} else if key == "GOTOOLDIR" {
			value = "<captured-goroot-tools>"
		} else if key == "GOENV" {
			if value == "off" || value == "" {
				value = "off"
			} else {
				value = "<selected-goenv>"
			}
		}
		canonical[key] = value
	}
	return canonical
}

func canonicalToolchainLibraryPath(value, goRoot string) string {
	parts := filepath.SplitList(value)
	for index, part := range parts {
		if !filepath.IsAbs(part) || !pathWithinRoot(goRoot, part) {
			continue
		}
		relative, err := filepath.Rel(goRoot, part)
		if err == nil {
			parts[index] = filepath.Join("<captured-goroot>", relative)
		}
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

// Fingerprint returns the deterministic context digest. Build flags retain
// order because Go flag order can affect the effective invocation.
func (c GoBuildContext) Fingerprint() (string, error) {
	if strings.TrimSpace(c.Target) == "" || c.GOOS == "" || c.GOARCH == "" ||
		(c.CGOEnabled != "0" && c.CGOEnabled != "1") || c.GoVersion == "" ||
		!isSHA256(c.BuildFlagsDigest) || !isSHA256(c.GoEnvironmentDigest) ||
		!isSHA256(c.OverlayDigest) || !isSHA256(c.ModuleAuthorityDigest) ||
		!isSHA256(c.CompilerInputsFingerprint) || len(c.CompilerInputTargets) == 0 || c.CompilerInputFileCount <= 0 {
		return "", errors.New("incomplete Go build context")
	}
	encoded, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func effectiveGoSettings(ctx context.Context, root, command string, environment []string, exact ...bool) (map[string]string, error) {
	keys := []string{
		"GOOS", "GOARCH", "CGO_ENABLED", "GOVERSION", "GOROOT", "GOTOOLDIR", "GOMODCACHE", "GOFLAGS", "GOENV", "GOWORK", "GOTOOLCHAIN", "GOEXPERIMENT",
		"GOAMD64", "GOARM", "GOARM64", "GO386", "GOMIPS", "GOMIPS64", "GOPPC64", "GORISCV64",
		"CC", "CXX", "GOGCCFLAGS", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS", "PKG_CONFIG", "SDKROOT",
		"GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GOSUMDB", "GOINSECURE",
	}
	args := append([]string{"env", "-json"}, keys...)
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Dir = root
	cmd.Env = compilerEnvironment(environment, len(exact) > 0 && exact[0])
	output, err := cmd.Output()
	if err != nil {
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, fmt.Errorf("resolve Go compiler settings: %w", contextErr)
		}
		return nil, fmt.Errorf("resolve Go compiler settings: %w", err)
	}
	var settings map[string]string
	if err := json.Unmarshal(output, &settings); err != nil {
		return nil, fmt.Errorf("decode Go compiler settings: %w", err)
	}
	return settings, nil
}

// PinGoEnvironmentConfig copies the selected persistent GOENV file and
// redirects the environment to that immutable copy. Callers must use the
// returned environment for both compiler-context resolution and compilation.
// The caller owns and removes directory after both operations finish.
func PinGoEnvironmentConfig(ctx context.Context, root, command, directory string, environment []string) ([]string, error) {
	pinned, err := PinGoEnvironment(ctx, root, command, directory, environment)
	if err != nil {
		return nil, err
	}
	return pinned.Environment, nil
}

// PinnedGoEnvironment carries the effective settings queried from the captured
// GOENV, including workspace discovery for the directory used to pin it.
type PinnedGoEnvironment struct {
	Environment   []string
	Settings      map[string]string
	root, command string
	original      []string
	config        goConfigIdentity
}

type goConfigIdentity struct {
	path   string
	exists bool
	digest [sha256.Size]byte
}

func (c goConfigIdentity) String() string {
	if c.path == "" || c.path == "off" {
		return "disabled"
	}
	if !c.exists {
		return c.path + " (missing)"
	}
	return fmt.Sprintf("%s (%x)", c.path, c.digest)
}

func readGoConfig(ctx context.Context, root, command string, environment []string) (goConfigIdentity, []byte, error) {
	cmd := exec.CommandContext(ctx, command, "env", "GOENV")
	cmd.Dir = root
	cmd.Env = environment
	output, err := cmd.Output()
	if err != nil {
		if contextErr := ctx.Err(); contextErr != nil {
			return goConfigIdentity{}, nil, fmt.Errorf("resolve Go configuration path: %w", contextErr)
		}
		return goConfigIdentity{}, nil, fmt.Errorf("resolve Go configuration path: %w", err)
	}
	path := strings.TrimSpace(string(output))
	config := goConfigIdentity{path: path}
	if path == "" || path == "off" {
		return config, nil, nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	config.path = filepath.Clean(path)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return config, nil, nil
	}
	if err != nil {
		return config, nil, fmt.Errorf("read Go configuration %s: %w", path, err)
	}
	config.digest = sha256.Sum256(data)
	config.exists = true
	return config, data, nil
}

// VerifyConfig compares the live persistent configuration with the very bytes
// copied to the compiler, including whether a previously missing file appeared.
func (p *PinnedGoEnvironment) VerifyConfig(ctx context.Context) error {
	current, _, err := readGoConfig(ctx, p.root, p.command, p.original)
	if err != nil {
		return err
	}
	if current != p.config {
		return fmt.Errorf("persistent Go configuration changed during compilation (%s -> %s)", p.config, current)
	}
	return nil
}

// PinGoEnvironment also exposes the settings resolved while pinning GOENV.
// The caller owns the directory until compilation and verification finish.
func PinGoEnvironment(ctx context.Context, root, command, directory string, environment []string) (*PinnedGoEnvironment, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, fmt.Errorf("prepare pinned Go configuration directory: %w", err)
	}
	original := compilerEnvironment(environment, false)
	config, data, err := readGoConfig(ctx, root, command, original)
	if err != nil {
		return nil, err
	}
	pinnedPath := "off"
	if config.exists {
		file, createErr := os.CreateTemp(directory, "go-env-*")
		if createErr != nil {
			return nil, fmt.Errorf("create pinned Go configuration: %w", createErr)
		}
		pinnedPath = file.Name()
		if _, err := file.Write(data); err != nil {
			_ = file.Close()
			_ = os.Remove(pinnedPath)
			return nil, fmt.Errorf("write pinned Go configuration: %w", err)
		}
		if err := file.Sync(); err != nil {
			_ = file.Close()
			_ = os.Remove(pinnedPath)
			return nil, fmt.Errorf("sync pinned Go configuration: %w", err)
		}
		if err := file.Close(); err != nil {
			_ = os.Remove(pinnedPath)
			return nil, fmt.Errorf("close pinned Go configuration: %w", err)
		}
	}
	pinnedEnvironment := values.SetEnv(environment, "GOENV", pinnedPath)
	// The process auditor cannot prove the order of a freshly written GOENV
	// and the following go env probe within Linux boot-time precision. Expose
	// the same helper explicitly before even the first probe. Preserve process
	// overrides and leave unmediated configurations unmediated.
	cache := corestorage.ResolveGoSettings(func(key string) string {
		return explicitEnvironmentValue(pinnedEnvironment, true, key)
	}, corestorage.GoDirs{})
	if cache.Program != "" && !cache.ProgramFromEnv {
		pinnedEnvironment = values.SetEnv(pinnedEnvironment, "GOCACHEPROG", cache.Program)
	}
	settings, err := effectiveGoSettings(ctx, root, command, pinnedEnvironment, true)
	if err != nil {
		return nil, fmt.Errorf("resolve pinned Go module settings: %w", err)
	}
	for _, key := range []string{"GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GOSUMDB", "GOINSECURE"} {
		if value := settings[key]; value != "" {
			pinnedEnvironment = values.SetEnv(pinnedEnvironment, key, value)
		}
	}
	return &PinnedGoEnvironment{
		Environment: pinnedEnvironment, Settings: settings,
		root: root, command: command, original: original, config: config,
	}, nil
}

func mergeEnvironment(base, overlay []string) []string {
	values := make(map[string]string, len(base)+len(overlay))
	for _, item := range append(slices.Clone(base), overlay...) {
		key, value, ok := strings.Cut(item, "=")
		if ok && key != "" {
			values[key] = value
		}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, key+"="+values[key])
	}
	return result
}

func digestJSON(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func digestOverlays(root string, overlays []GoOverlayEntry) (string, error) {
	entries := slices.Clone(overlays)
	sort.Slice(entries, func(i, j int) bool { return entries[i].ReplacedPath < entries[j].ReplacedPath })
	hasher := sha256.New()
	for _, entry := range entries {
		if strings.TrimSpace(entry.ReplacedPath) == "" || (!entry.Deleted && strings.TrimSpace(entry.ReplacementPath) == "") {
			return "", errors.New("Go overlay entries require replaced and replacement paths unless deleted")
		}
		if entry.Deleted {
			fmt.Fprintf(hasher, "%s|deleted\n", canonicalBuildPath(root, entry.ReplacedPath))
			continue
		}
		replacement := entry.ReplacementPath
		if !filepath.IsAbs(replacement) {
			replacement = filepath.Join(root, replacement)
		}
		data, err := os.ReadFile(replacement)
		if err != nil {
			return "", fmt.Errorf("read Go overlay replacement %s: %w", entry.ReplacementPath, err)
		}
		fmt.Fprintf(hasher, "%s|%s|%x\n", canonicalBuildPath(root, entry.ReplacedPath), canonicalBuildPath(root, entry.ReplacementPath), sha256.Sum256(data))
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func digestModuleAuthority(root, workspace string) (string, error) {
	hasher := sha256.New()
	for _, input := range []struct{ label, path string }{
		{label: "go.mod", path: filepath.Join(root, "go.mod")},
		{label: "go.sum", path: filepath.Join(root, "go.sum")},
	} {
		if err := hashOptionalAuthorityFile(hasher, input.label, input.path); err != nil {
			return "", err
		}
	}
	workspace = strings.TrimSpace(workspace)
	if workspace != "" && workspace != "off" {
		if err := hashOptionalAuthorityFile(hasher, "go.work", workspace); err != nil {
			return "", err
		}
		if err := hashOptionalAuthorityFile(hasher, "go.work.sum", workspace+".sum"); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func hashOptionalAuthorityFile(hasher interface{ Write([]byte) (int, error) }, label, path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(hasher, "%s|absent\n", label)
		return nil
	}
	if err != nil {
		return fmt.Errorf("read module authority %s: %w", label, err)
	}
	sum := sha256.Sum256(data)
	fmt.Fprintf(hasher, "%s|%x\n", label, sum)
	return nil
}

func canonicalBuildPath(root, path string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	if relative, err := filepath.Rel(root, path); err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(relative)
	}
	return filepath.ToSlash(filepath.Clean(path))
}

func isSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
