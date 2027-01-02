package lifecycle

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/shell"
)

// stampArtifactFreshness computes and writes the recorded manifest for an
// artifact. Called after a successful setup build and opportunistically on a
// bootstrap-fresh verdict.
func (r *Runner) stampArtifactFreshness(art artifactFreshness) error {
	manifest, err := cliutil.ComputeFreshnessManifest(art.Spec, art.CheckType, art.KeyInputs, r.runtimeDeps().now().UnixNano())
	if err != nil {
		return err
	}
	recordEnvSwitches(art, &manifest)
	return cliutil.WriteFreshnessManifest(art.ManifestPath, manifest)
}

func (r *Runner) stagedFreshnessManifest(artifact artifactFreshness, deps hostProbeDeps) ([]byte, error) {
	var manifest cliutil.FreshnessManifest
	var err error
	if deps.computeFreshnessManifest != nil {
		manifest, err = deps.computeFreshnessManifest(artifact, r.runtimeDeps().now().UnixNano())
	} else {
		manifest, err = cliutil.ComputeFreshnessManifest(artifact.Spec, artifact.CheckType, artifact.KeyInputs, r.runtimeDeps().now().UnixNano())
	}
	if err != nil {
		return nil, err
	}
	recordEnvSwitches(artifact, &manifest)
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

func writeStagedFreshnessManifest(path string, data []byte, deps hostProbeDeps) error {
	if deps.writeFreshnessManifest != nil {
		return deps.writeFreshnessManifest(path, data)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func freshnessReason(target string, verdict cliutil.FreshnessVerdict) string {
	if verdict.File != "" {
		return fmt.Sprintf("%s stale (%s): %s", target, verdict.Reason, verdict.File)
	}
	return fmt.Sprintf("%s stale (%s)", target, verdict.Reason)
}

// relUnder renders target as a slash path relative to base, falling back to the
// cleaned absolute target when no relative form exists (e.g. different volume).
func relUnder(base, target string) string {
	return relUnderWith(base, target, filepath.Rel)
}

func relUnderWith(base, target string, relativePath func(string, string) (string, error)) string {
	if relativePath == nil {
		relativePath = filepath.Rel
	}
	if rel, err := relativePath(base, target); err == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(filepath.Clean(target))
}

// uiBuildKeyInputs builds the non-file keyed inputs for a UI bundle: NODE_ENV
// (Vite emits different output for dev vs prod), the host Node major version
// when resolvable (esbuild/Vite output can differ across Node majors), and the
// perf-build channel. The node_major key is omitted when node is absent
// (omit-on-unknown).
//
// build_mode is keyed because the profile channel emits a materially different
// bundle from byte-identical sources — react-dom aliased to the profiling
// build, identifier names kept through minification. Without it, a scenario
// already built in the default channel reads as fresh when the profile channel
// is requested, the rebuild is skipped, and the served bundle carries no
// instrumentation. performance-health then correctly reports the capture as
// unavailable, which looks like a broken browser rather than a skipped build.
func uiBuildKeyInputs(deps hostProbeDeps) map[string]string {
	keyInputs := map[string]string{}
	if value := strings.TrimSpace(deps.getenv("NODE_ENV")); value != "" {
		keyInputs["node_env"] = value
	}
	if deps.nodeVersion != nil {
		if version := strings.TrimSpace(deps.nodeVersion()); version != "" {
			key := "node_major"
			if deps.nodeVersionExact {
				key = "node_version"
			}
			keyInputs[key] = version
		}
	}
	if mode := NormalizeBuildMode(deps.getenv(BuildModeEnvVar)); mode != "" {
		keyInputs["build_mode"] = mode
	}
	return keyInputs
}

func pythonBuildKeyInputs(deps hostProbeDeps) map[string]string {
	keys := map[string]string{}
	if deps.pythonVersion != nil {
		if value := strings.TrimSpace(deps.pythonVersion()); value != "" {
			keys["python_version"] = value
		}
	}
	if deps.uvVersion != nil {
		if value := strings.TrimSpace(deps.uvVersion()); value != "" {
			keys["uv_version"] = value
		}
	}
	return keys
}

// defaultGoEnv resolves the requested `go env` determinants to their effective
// It runs `go env -json` once, caches the full map, then returns only the
// requested keys that have a non-empty value. When go is unavailable the cache is
// an empty map, so every key is omitted (omit-on-unknown). This is the resolved
// build environment — `go env` reports the value the toolchain will actually use
// (defaults + overrides), which is what determines the compiled output, unlike a
// raw os.Getenv that is blank when a default would still apply.
func defaultGoEnvCached(cache *hostProbeCache, keys ...string) map[string]string {
	if cache == nil {
		cache = &hostProbeCache{}
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if !cache.goEnvOK {
		cache.goEnv = map[string]string{}
		goBin, err := lifecycleGoDriver(exec.LookPath)
		if err != nil {
			cache.goEnvOK = true
		} else {
			out, err := shell.NewCommand(goBin, "env", "-json").Output()
			if err == nil {
				var parsed map[string]string
				if json.Unmarshal(out, &parsed) == nil {
					cache.goEnv = parsed
				}
			}
			cache.goEnvOK = true
		}
	}
	resolved := map[string]string{}
	for _, k := range keys {
		if v := strings.TrimSpace(cache.goEnv[k]); v != "" {
			resolved[k] = v
		}
	}
	return resolved
}

// defaultNodeVersion returns the host Node.js major version (e.g. "20"), cached
// once per process. Empty when node is absent or its output is unparseable
// (omit-on-unknown), in which case the node_major key is dropped.
func defaultNodeVersionCached(cache *hostProbeCache) string {
	if cache == nil {
		cache = &hostProbeCache{}
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if !cache.nodeVersionOK {
		nodeBin, err := exec.LookPath("node")
		if err != nil {
			cache.nodeVersionOK = true
		} else {
			if out, versionErr := shell.NewCommand(nodeBin, "--version").Output(); versionErr == nil {
				cache.nodeVersion = nodeMajor(string(out))
			}
			cache.nodeVersionOK = true
		}
	}
	return cache.nodeVersion
}

func defaultPythonVersion() string {
	python, err := exec.LookPath("python")
	if err != nil {
		python, err = exec.LookPath("python3")
		if err != nil {
			return ""
		}
	}
	out, err := shell.NewCommand(python, "--version").CombinedOutput()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func defaultUVVersion() string {
	uv, err := exec.LookPath("uv")
	if err != nil {
		return ""
	}
	out, err := shell.NewCommand(uv, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// nodeMajor extracts the major component from a `node --version` string such as
// "v20.11.0" → "20". Returns "" when no leading numeric major is present.
func nodeMajor(raw string) string {
	v := strings.TrimSpace(raw)
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexByte(v, '.'); i >= 0 {
		v = v[:i]
	}
	v = strings.TrimSpace(v)
	for _, r := range v {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return v
}

// goEnvDeterminants is the curated allowlist of output-determining `go env`
// vars folded into the binaries digest. Each entry changes the compiled bytes:
// GOOS/GOARCH (and sub-arch GOAMD64/GOARM) select the target; CGO_ENABLED changes
// linkage; GOFLAGS/GOEXPERIMENT alter codegen toolchain-wide. Volatile/irrelevant
// vars are deliberately absent — keying them would manufacture false positives.
var goEnvDeterminants = []string{
	"GOOS", "GOARCH", "CGO_ENABLED", "GOFLAGS", "GOEXPERIMENT", "GOAMD64", "GOARM", "GOARM64", "GO386", "GOMIPS", "GOMIPS64", "GORISCV64", "GOWASM", "GOENV", "GOWORK", "GOTOOLCHAIN", "GO_EXTLINK_ENABLED", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_FFLAGS", "CGO_LDFLAGS", "CC", "CXX", "PKG_CONFIG", "GOPROXY", "GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GOSUMDB", "GOINSECURE",
}

// goBuildKeyInputs builds the non-file keyed inputs for a Go binary target: the
// resolved build environment (curated `go env` determinants + toolchain version)
// plus the build-command flags (-tags/-ldflags/-trimpath) parsed from the
// scenario's setup `go build` step. Every value is output-determining; an
// unresolvable determinant is omitted, never defaulted, so the change can only
// close false negatives, never widen the false-positive surface. Keys are the
// lower-snake contract names (goos, goarch, cgo_enabled, …).
func goBuildKeyInputs(deps hostProbeDeps, buildCmd string) map[string]string {
	keyInputs := map[string]string{}
	if deps.goEnv != nil {
		for k, v := range deps.goEnv(goEnvDeterminants...) {
			if strings.EqualFold(k, "GOFLAGS") {
				v = normalizeGoFlags(v)
			}
			if val := strings.TrimSpace(v); val != "" {
				keyInputs[strings.ToLower(k)] = val
			}
		}
	}
	if tc := hostGoToolchain(deps); tc != "" {
		keyInputs["toolchain"] = tc
	}
	for k, v := range parseBuildCommandFlags(buildCmd) {
		keyInputs[k] = v
	}
	return keyInputs
}

// normalizeGoFlags removes flags that affect only Go's execution strategy,
// not the bytes emitted by the compiler. The lifecycle adds -p for bounded
// concurrency during setup, while a read-only freshness query may not inherit
// that process-local setting; including it would make every artifact appear
// stale when the worker width changes.
func normalizeGoFlags(raw string) string {
	tokens := tokenizeCommand(raw)
	filtered := make([]string, 0, len(tokens))
	for index := 0; index < len(tokens); index++ {
		token := tokens[index]
		if token == "-p" || token == "--p" {
			if index+1 < len(tokens) {
				index++
			}
			continue
		}
		if strings.HasPrefix(token, "-p=") || strings.HasPrefix(token, "--p=") {
			continue
		}
		filtered = append(filtered, token)
	}
	return strings.Join(filtered, " ")
}

// parseBuildCommandFlags extracts the output-determining flags from a `go build`
// command line: -tags, -ldflags, -trimpath (both `-flag value` and `-flag=value`
// forms, quote-aware). Tag lists are normalized (split on comma/space, sorted,
// comma-joined) so ordering noise never flaps the digest. A flag is keyed only
// when present with a non-empty value; on any parse ambiguity the flag is omitted
// (omit-on-unknown). Returns an empty map for a command with no recognized flags.
//
//nolint:gocyclo // build flag parsing accepts the supported command spellings and quoting forms.
func parseBuildCommandFlags(buildCmd string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(buildCmd) == "" {
		return out
	}
	tokens := tokenizeCommand(buildCmd)
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		value := func(inline string) (string, bool) {
			if inline != "" {
				return inline, true
			}
			if i+1 < len(tokens) {
				i++
				return tokens[i], true
			}
			return "", false
		}
		switch {
		case tok == "-trimpath" || tok == "--trimpath":
			out["trimpath"] = freshnessTrue
		case strings.HasPrefix(tok, "-trimpath="):
			if v := strings.TrimSpace(strings.TrimPrefix(tok, "-trimpath=")); v != "" {
				out["trimpath"] = v
			}
		case tok == "-tags" || tok == "--tags":
			if v, ok := value(""); ok {
				if nv := normalizeTagList(v); nv != "" {
					out["build_tags"] = nv
				}
			}
		case strings.HasPrefix(tok, "-tags="):
			if nv := normalizeTagList(strings.TrimPrefix(tok, "-tags=")); nv != "" {
				out["build_tags"] = nv
			}
		case tok == "-ldflags" || tok == "--ldflags":
			if v, ok := value(""); ok {
				if tv := strings.TrimSpace(v); tv != "" {
					out["ldflags"] = tv
				}
			}
		case strings.HasPrefix(tok, "-ldflags="):
			if tv := strings.TrimSpace(strings.TrimPrefix(tok, "-ldflags=")); tv != "" {
				out["ldflags"] = tv
			}
		}
	}
	return out
}

// normalizeTagList canonicalizes a Go build-tag list so "b,a" and "a b" hash
// identically: split on comma/whitespace, drop empties, sort, comma-join.
func normalizeTagList(raw string) string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	})
	if len(fields) == 0 {
		return ""
	}
	slices.Sort(fields)
	return strings.Join(fields, ",")
}

// tokenizeCommand splits a command line into tokens, honoring single and double
// quotes so a quoted flag value (e.g. -ldflags "-s -w") stays one token. It is
// deliberately minimal — no variable/glob expansion — because it only needs to
// recognize the -tags/-ldflags/-trimpath shape; anything it cannot cleanly split
// degrades to omitting the flag key.
func tokenizeCommand(cmd string) []string {
	var tokens []string
	var cur strings.Builder
	var quote rune
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range cmd {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t' || r == '\n':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return tokens
}

// hostGoToolchain returns the host Go toolchain version string (e.g.
// "go version go1.25.0 linux/amd64"), best-effort and cached for the process.
// Empty when the go tool is unavailable, in which case the key is simply omitted
// from the digest (no false staleness). This is the toolchain that builds
// scenarios, so an upgrade flips the key and forces a rebuild of byte-identical
// sources — closing the most common false-negative.
func hostGoToolchain(deps hostProbeDeps) string {
	cache := deps.cache
	if cache == nil {
		cache = &hostProbeCache{}
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.goToolchainOK {
		return cache.goToolchain
	}
	cache.goToolchainOK = true
	goBin, err := lifecycleGoDriver(deps.lookPath)
	if err != nil {
		return ""
	}
	out, err := shell.NewCommand(goBin, "version").Output()
	if err != nil {
		return ""
	}
	cache.goToolchain = strings.TrimSpace(string(out))
	return cache.goToolchain
}

// isRunnableArtifact reports whether the stat'd path is a usable build artifact
// for the given check type. For "binaries" it must be a runnable compiled
// artifact per the OS artifact-recognition seam (exec bit on Unix, executable
// extension on Windows); other artifacts (e.g. a ui-bundle index.html) need only
// be a regular file. Decision logic carries no runtime.GOOS branch: the per-OS
// rule lives in the recognize seam, and an unavailable probe (Known:false)
// degrades to "assume runnable" so a probe gap never falsely condemns a built
// artifact as missing.
func isRunnableArtifact(checkType, path string, info os.FileInfo, recognize func(string, os.FileInfo) artifactEvidence) bool {
	if info == nil {
		return false
	}
	switch checkType {
	case "binaries":
		ev := recognize(path, info)
		if !ev.Known {
			return true // probe unavailable: assume runnable (degrade to reuse)
		}
		return ev.Runnable
	default:
		return !info.IsDir()
	}
}

// Generated files are installed relative to the exported package, which
// can be a subtree of its owner (for example proto/gen/typescript). Use the
// same import closure for installation checks and build fingerprints.
func generatedConsumerFiles(repoRoot, uiDir, name, root string, deps hostProbeDeps) ([]string, bool) {
	inputs, ok := generatedPackageFreshnessInputsContext(context.Background(), repoRoot, filepath.Join(uiDir, "src"), name, root, deps)
	if !ok {
		return nil, false
	}
	files := make([]string, 0, len(inputs)+1)
	for _, input := range inputs {
		absolute := resolveCheckPath(repoRoot, input)
		relative, err := filepath.Rel(root, absolute)
		if err != nil || !filepath.IsLocal(relative) || !pathUnderRoot(root, absolute) {
			return nil, false
		}
		files = append(files, relative)
	}
	return append(files, "package.json"), true
}

// Fingerprint both copies. Changes to unconsumed generated outputs should
// not invalidate every application that uses a shared generator.
func generatedPackageConsumerDigest(repoRoot, uiDir string, dependency sharedPackageDependency, deps hostProbeDeps) (string, bool) {
	if strings.TrimSpace(dependency.ConsumerRoot) == "" {
		return "", false
	}
	h := sha256.New()
	roots := []string{dependency.ConsumerRoot, filepath.Join(uiDir, freshnessNodeModules, filepath.FromSlash(dependency.Name))}
	for index, root := range roots {
		files, ok := generatedConsumerFiles(repoRoot, uiDir, dependency.Name, root, deps)
		if !ok {
			if index == 0 {
				return "", false
			}
			fmt.Fprintln(h, "installed:unresolved")
			files = []string{"package.json"}
		}
		for _, relative := range files {
			data, err := deps.read(filepath.Join(root, relative))
			if err != nil {
				fmt.Fprintf(h, "%d:%s:error:%v\n", index, relative, err)
				continue
			}
			fmt.Fprintf(h, "%d:%s:%x\n", index, filepath.ToSlash(relative), sha256.Sum256(data))
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), true
}
