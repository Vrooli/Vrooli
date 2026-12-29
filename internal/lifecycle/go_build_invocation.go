package lifecycle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/values"
)

// goBuildInvocation is the immutable build context shared by Go build execution,
// package-closure resolution, and the closure cache. Env is the exact environment
// passed to the build process. BuildArgv is the fully selected builder command
// with placeholders expanded for this target.
type goBuildInvocation struct {
	SourceIdentity string
	MultiOutput    bool
	Dir            string
	Package        string
	Target         string
	BuildArgv      []string
	Env            []string
}

func (i goBuildInvocation) normalized() goBuildInvocation {
	i.Dir = filepath.Clean(i.Dir)
	i.Package = strings.TrimSpace(i.Package)
	if i.Package == "" {
		i.Package = "."
	}
	i.Target = filepath.Clean(strings.TrimSpace(i.Target))
	i.BuildArgv = append([]string(nil), i.BuildArgv...)
	i.Env = sortedEnvironment(i.Env)
	return i
}

func sortedEnvironment(env []string) []string {
	out := append([]string(nil), env...)
	slices.SortFunc(out, func(a, b string) int {
		ak, _, _ := strings.Cut(a, "=")
		bk, _, _ := strings.Cut(b, "=")
		return strings.Compare(ak, bk)
	})
	return out
}

// Core units and interactive shells can put the same Go installations in
// opposite orders. Prefer the managed launcher when it is on the host PATH.
// Use the same driver for go env, version, package selection and snapshotting.
func lifecycleGoDriver(lookPath func(string) (string, error)) (string, error) {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if home, err := config.HomeDir(); err == nil {
		bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin)
		if err == nil && slices.Contains(filepath.SplitList(os.Getenv("PATH")), bin) {
			if managed, err := lookPath(filepath.Join(bin, "go")); err == nil {
				return managed, nil
			}
		}
	}
	return lookPath("go")
}

// A manifest PATH affects child tools such as CC and pkg-config. It cannot
// replace the Go driver selected by the lifecycle process.
func goDriverForInvocation(invocation goBuildInvocation, lookPath func(string) (string, error)) (string, error) {
	if len(invocation.BuildArgv) == 0 || strings.TrimSpace(invocation.BuildArgv[0]) == "" {
		return "", errors.New("Go build invocation has no driver command")
	}
	command := invocation.BuildArgv[0]
	if command == "go" {
		return lifecycleGoDriver(lookPath)
	}
	if filepath.IsAbs(command) || strings.ContainsRune(command, filepath.Separator) {
		return filepath.Clean(command), nil
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	return lookPath(command)
}

// goListArgv preserves the actual Go build flags and replaces only the command,
// output destination, and package expression. This keeps build selection (tags,
// overlays, modfile, cgo mode and toolchain flags) identical to the target.
func (i goBuildInvocation) goListArgv(goBin string) ([]string, error) {
	i = i.normalized()
	flags, err := i.goCompilerBuildFlags()
	if err != nil {
		return nil, err
	}
	args := []string{goBin, "list", "-deps", "-compiled", "-json"}
	if !slices.Contains(flags, "-buildvcs=false") {
		args = append(args, "-buildvcs=false")
	}
	args = append(args, flags...)
	args = append(args, i.Package)
	return args, nil
}

// goCompilerBuildFlags converts the concrete build command into flags shared
// by go build and the package-closure resolver, removing only output and the
// single package operand.
func (i goBuildInvocation) goCompilerBuildFlags() ([]string, error) {
	i = i.normalized()
	if len(i.BuildArgv) < 2 || filepath.Base(i.BuildArgv[0]) != "go" || i.BuildArgv[1] != "build" {
		return nil, fmt.Errorf("invalid Go build argv for target %q", i.Target)
	}
	flags := make([]string, 0, len(i.BuildArgv)-3)
	packageSeen := false
	for index := 2; index < len(i.BuildArgv); index++ {
		arg := i.BuildArgv[index]
		if arg == "-o" {
			if index+1 >= len(i.BuildArgv) {
				return nil, fmt.Errorf("Go build target %q has -o without a value", i.Target)
			}
			index++
			continue
		}
		if strings.HasPrefix(arg, "-o=") {
			continue
		}
		if !strings.HasPrefix(arg, "-") && (arg == i.Package || arg == "{entry}") {
			if packageSeen {
				return nil, fmt.Errorf("Go build target %q has multiple package operands", i.Target)
			}
			packageSeen = true
			continue
		}
		flags = append(flags, arg)
	}
	return flags, nil
}

// The search path determines which inputs must be inspected again. Only the
// selected tools and their content (in the compiler closure) affect the stamp.
func (i goBuildInvocation) closureCacheIdentity(driver, fingerprint string) string {
	key := fingerprint + "\x00" + driver + "\x00" + values.EnvValue(i.Env, "PATH")
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

func (i goBuildInvocation) cacheIdentity() string {
	i = i.normalized()
	h := sha256.New()
	fmt.Fprintf(h, "dir:%s\npackage:%s\ntarget:%s\n", i.Dir, i.Package, i.Target)
	for index := 0; index < len(i.BuildArgv); index++ {
		arg := i.BuildArgv[index]
		if arg == "-o" {
			index++
			continue
		}
		if strings.HasPrefix(arg, "-o=") {
			continue
		}
		fmt.Fprintf(h, "arg:%s\n", arg)
	}
	for _, entry := range i.Env {
		key, value, ok := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		if ok && key != "PATH" && goInvocationEnvironmentKey(key) {
			if key == "GOFLAGS" {
				value = normalizeGoFlags(value)
			}
			fmt.Fprintf(h, "env:%s=%s\n", key, value)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func goBuildInvocationFingerprint(invocation goBuildInvocation, deps hostProbeDeps) string {
	h := sha256.New()
	fmt.Fprintf(h, "invocation:%s\n", invocation.cacheIdentity())
	keys := goBuildKeyInputs(deps, strings.Join(invocation.BuildArgv, " "))
	names := make([]string, 0, len(keys))
	for name := range keys {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		fmt.Fprintf(h, "resolved:%s=%s\n", name, keys[name])
	}
	if goenv := strings.TrimSpace(keys["goenv"]); goenv != "" && goenv != "off" {
		if data, err := deps.read(goenv); err == nil {
			fmt.Fprintf(h, "goenv-file:%x\n", sha256.Sum256(data))
		} else {
			fmt.Fprintf(h, "goenv-file-error:%v\n", err)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

type goOverlayInputs struct {
	OverlayFile  string
	Replacements map[string]string
}

func (i goBuildInvocation) overlayInputs(readFile func(string) ([]byte, error)) (goOverlayInputs, error) {
	i = i.normalized()
	if readFile == nil {
		readFile = os.ReadFile
	}
	flags := []string{}
	for _, entry := range i.Env {
		key, value, ok := strings.Cut(entry, "=")
		if ok && key == "GOFLAGS" {
			flags = append(flags, tokenizeCommand(value)...)
		}
	}
	if len(i.BuildArgv) > 2 {
		// Explicit command-line flags override GOFLAGS values.
		flags = append(flags, i.BuildArgv[2:]...)
	}
	var overlayPath string
	for index := 0; index < len(flags); index++ {
		flag := flags[index]
		if flag == "-overlay" {
			if index+1 >= len(flags) {
				return goOverlayInputs{}, fmt.Errorf("Go build invocation has -overlay without a path")
			}
			index++
			overlayPath = flags[index]
		} else if strings.HasPrefix(flag, "-overlay=") {
			overlayPath = strings.TrimPrefix(flag, "-overlay=")
		}
	}
	if strings.TrimSpace(overlayPath) == "" {
		return goOverlayInputs{}, nil
	}
	if !filepath.IsAbs(overlayPath) {
		overlayPath = filepath.Join(i.Dir, overlayPath)
	}
	data, err := readFile(overlayPath)
	if err != nil {
		return goOverlayInputs{}, fmt.Errorf("read Go overlay %s: %w", overlayPath, err)
	}
	var overlay struct {
		Replace map[string]string `json:"Replace"`
	}
	if err := json.Unmarshal(data, &overlay); err != nil {
		return goOverlayInputs{}, fmt.Errorf("decode Go overlay %s: %w", overlayPath, err)
	}
	replacements := make(map[string]string, len(overlay.Replace))
	for original, replacement := range overlay.Replace {
		if !filepath.IsAbs(original) {
			original = filepath.Join(i.Dir, original)
		}
		if strings.TrimSpace(replacement) == "" {
			replacements[canonicalGoSourcePath(i.Dir, original)] = ""
			continue
		}
		if !filepath.IsAbs(replacement) {
			replacement = filepath.Join(i.Dir, replacement)
		}
		replacements[canonicalGoSourcePath(i.Dir, original)] = canonicalGoSourcePath(i.Dir, replacement)
	}
	return goOverlayInputs{OverlayFile: canonicalGoSourcePath(i.Dir, overlayPath), Replacements: replacements}, nil
}

func goInvocationEnvironmentKey(key string) bool {
	switch key {
	case "GOOS", "GOARCH", "CGO_ENABLED", "GOFLAGS", "GOEXPERIMENT", "GOAMD64", "GOARM", "GOARM64", "GO386", "GOMIPS", "GOMIPS64", "GORISCV64", "GOWASM", "GOWORK", "GOENV", "GOTOOLCHAIN", "GO_EXTLINK_ENABLED", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_FFLAGS", "CGO_LDFLAGS", "CC", "CXX", "PKG_CONFIG", "GOROOT", "GOPATH", "GOMODCACHE", "GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GOSUMDB", "GOINSECURE", "PATH":
		return true
	default:
		return false
	}
}

func componentGoBuildInvocation(repoRoot string, item scenario.Scenario, component scenario.Component, target componentBuildTarget, output string, buildEnv map[string]string) (goBuildInvocation, error) {
	argv, err := goModuleBuildArgvForItem(repoRoot, item)
	if err != nil {
		return goBuildInvocation{}, err
	}
	var embedded string
	var linker []string
	if symbol := strings.TrimSpace(component.Build.SourceIdentitySymbol); symbol != "" {
		identity, identityErr := scenarioBuildIdentity(item)
		if identityErr != nil {
			return goBuildInvocation{}, fmt.Errorf("compute source identity: %w", identityErr)
		}
		embedded = identity
		linker = append(linker, "-X "+symbol+"="+identity)
	}
	// The same binary can later serve from a retained tree, detached from
	// this checkout. Bind the repository's runtime directories now, in the
	// invocation shared by the freshness check and the actual Go compiler.
	declaration := filepath.Join(item.SourcePath(), ".vrooli", "runtime-release.json")
	if _, err := os.Stat(declaration); err == nil {
		home, err := repocontract.RuntimeHomeBuildFlag(repoRoot)
		if err != nil {
			return goBuildInvocation{}, fmt.Errorf("prepare runtime home for retainable component: %w", err)
		}
		linker = append(linker, home)
	} else if !errors.Is(err, os.ErrNotExist) {
		return goBuildInvocation{}, fmt.Errorf("inspect runtime release declaration: %w", err)
	}
	if len(linker) > 0 {
		argv = withGoBuildFlags(argv, []string{"-ldflags", strings.Join(linker, " ")})
	}
	if len(target.Tags) > 0 {
		argv = withGoBuildFlags(argv, []string{"-tags", strings.Join(target.Tags, ",")})
	}
	replacer := strings.NewReplacer("{output}", output, "{entry}", target.Entry)
	for index := range argv {
		argv[index] = replacer.Replace(argv[index])
	}
	overrides := make(map[string]string, len(buildEnv)+2)
	// Keep compiler configuration aligned with pinning without inheriting
	// the caller's GOENV in unrelated runtime processes.
	if selected, ok := os.LookupEnv("GOENV"); ok {
		overrides["GOENV"] = selected
	}
	maps.Copy(overrides, buildEnv)
	maps.Copy(overrides, builderRegistry[component.Build.Kind].Environment)
	return goBuildInvocation{
		SourceIdentity: embedded, MultiOutput: len(component.Build.Outputs) > 0, Dir: resolveCheckPath(item.SourcePath(), component.Build.Dir),
		Package:   target.Entry,
		Target:    target.Output,
		BuildArgv: argv,
		Env:       lifecycleStepEnvFrom(os.Environ(), phasesSetup, overrides),
	}, nil
}
