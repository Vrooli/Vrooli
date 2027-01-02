package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/envkit-go"

	"github.com/vrooli/cli-core/cliutil"
)

type stringListFlag []string

func (f *stringListFlag) String() string {
	return strings.Join(*f, ",")
}

func (f *stringListFlag) Set(value string) error {
	*f = append(*f, value)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	moduleRoot := flag.String("module", ".", "path to the Go module directory")
	manifestSource := flag.String("manifest", "", "path to the source manifest that should be installed beside the binary")
	output := flag.String("output", "", "explicit output path for the built binary")
	installDir := flag.String("install-dir", "", "directory where the binary should be installed")
	name := flag.String("name", "", "binary name (defaults to module directory name)")
	contextRoot := flag.String("context-root", "", "path to the freshness context root (defaults to module root)")
	force := flag.Bool("force", true, "overwrite existing binary when present")
	quiet := flag.Bool("quiet", false, "suppress successful install notices")
	var freshnessInputs stringListFlag
	flag.Var(&freshnessInputs, "freshness-input", "declared freshness input relative to the context root (repeatable)")
	flag.Parse()

	if *output == "" && *installDir == "" {
		*installDir = defaultInstallDir()
	}

	modulePath, err := filepath.Abs(*moduleRoot)
	if err != nil {
		return fmt.Errorf("resolve module root: %w", err)
	}
	sourceModulePath := modulePath
	buildModulePath := modulePath
	buildTarget := "."
	if _, err := os.Stat(filepath.Join(modulePath, "go.mod")); err != nil {
		var findErr error
		buildModulePath, findErr = findGoModuleRoot(modulePath)
		if findErr != nil {
			return fmt.Errorf("module root must contain go.mod: %w", err)
		}
		relative, relErr := filepath.Rel(buildModulePath, modulePath)
		if relErr != nil {
			return fmt.Errorf("resolve module package path: %w", relErr)
		}
		buildTarget = "./" + filepath.ToSlash(relative)
	}
	manifestPath, err := resolveManifestPath(*manifestSource)
	if err != nil {
		return err
	}

	dst, err := determineDestination(sourceModulePath, *output, *installDir, *name)
	if err != nil {
		return err
	}

	if !*force {
		if _, err := os.Stat(dst); err == nil {
			return fmt.Errorf("target already exists: %s (use --force to overwrite)", dst)
		}
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("prepare install directory: %w", err)
	}

	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("Go toolchain is required: %w", err)
	}

	binaryName := *name
	if binaryName == "" {
		binaryName = filepath.Base(modulePath)
	}
	spec, err := buildFreshnessSpec(sourceModulePath, *contextRoot, []string(freshnessInputs), binaryName)
	if err != nil {
		return fmt.Errorf("build freshness spec: %w", err)
	}
	// Compute the digest and its stat-cache manifest together.  The previous
	// path hashed the full source set here and the Vrooli CLI-install manager
	// hashed it again on every `vrooli scenario ...` invocation.  Persisting
	// this manifest makes steady-state checks stat-based and re-hashes only
	// changed inputs while preserving the same digest/stale-check contract.
	freshnessManifest, err := cliutil.ComputeFreshnessManifest(spec, "cli", nil, time.Now().UnixNano())
	if err != nil {
		return fmt.Errorf("compute freshness manifest: %w", err)
	}
	sourceRoot := filepath.ToSlash(sourceModulePath)
	// Bake the freshness-input list into cliapp.BakedFreshnessInputs so the
	// runtime stale-checker uses the same input set the install-time
	// fingerprint was computed from. Without this bake, a CLI whose
	// manifest declares custom freshness inputs (e.g. additional docs/
	// or README entries) would have the installer compute fingerprint
	// over N inputs while the runtime stale-checker computed over only
	// the package's hardcoded default M — guaranteeing a mismatch and
	// triggering a rebuild loop on every invocation.
	tmpFile, err := os.CreateTemp(filepath.Dir(dst), "cli-build-*")
	if err != nil {
		return fmt.Errorf("create temporary binary: %w", err)
	}
	tmpPath := tmpFile.Name()
	tmpFile.Close()
	defer os.Remove(tmpPath)

	var fingerprint, timestamp string
	stableBuild := false
	for attempt := 0; attempt < 2; attempt++ {
		fingerprint = freshnessManifest.Digest
		timestamp = time.Now().UTC().Format(time.RFC3339)
		flags, err := linkerAssignments(
			"main.buildFingerprint="+fingerprint,
			"main.buildTimestamp="+timestamp,
			"main.buildSourceRoot="+sourceRoot,
			"github.com/vrooli/cli-core/cliapp.BakedFreshnessInputs="+strings.Join(spec.Inputs, ","),
		)
		if err != nil {
			return err
		}

		// The stamps below say what was built. Go's own would come from whatever
		// .git lies above the source, and a broken one there stops the build.
		cmd := exec.Command("go", "build", "-buildvcs=false", "-ldflags", flags, "-o", tmpPath, buildTarget)
		cmd.Dir = buildModulePath
		cmd.Env = envkit.Toolchain(envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, nil), envkit.ToolchainOptions{})
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			// Include modulePath in the error so the caller (and the
			// operator scanning a stack of CLI installs) can tell which
			// module failed without having to bisect or grep.
			return fmt.Errorf("go build failed in %s: %w", modulePath, err)
		}

		verdict, err := cliutil.EvaluateFreshness(spec, freshnessManifest, nil)
		if err != nil {
			return fmt.Errorf("verify source after CLI build: %w", err)
		}
		if !verdict.Stale {
			stableBuild = true
			break
		}
		if attempt == 1 {
			return fmt.Errorf("CLI source changed during both bounded build attempts; retry when the workspace is stable")
		}
		freshnessManifest, err = cliutil.ComputeFreshnessManifest(spec, "cli", nil, time.Now().UnixNano())
		if err != nil {
			return fmt.Errorf("refresh source manifest after workspace edit: %w", err)
		}
	}
	if !stableBuild {
		return fmt.Errorf("CLI source did not stabilize during bounded build attempts")
	}

	freshnessManifest.ImageSHA256, err = cliutil.ImageSHA256(tmpPath)
	if err != nil {
		return fmt.Errorf("hash staged CLI: %w", err)
	}
	if err := replaceBinary(tmpPath, dst); err != nil {
		return fmt.Errorf("install binary: %w", err)
	}
	if manifestPath != "" {
		if err := installManifest(manifestPath, cliutil.InstalledManifestPath(dst)); err != nil {
			return fmt.Errorf("install manifest: %w", err)
		}
	}
	if err := writeInstallMetadata(dst, installMetadata{
		BinaryName:  binaryName,
		ModulePath:  sourceRoot,
		Fingerprint: fingerprint,
		InstalledAt: timestamp,
	}); err != nil {
		return fmt.Errorf("write install metadata: %w", err)
	}
	if err := cliutil.WriteFreshnessManifest(cliutil.FreshnessManifestPath(dst), freshnessManifest); err != nil {
		return fmt.Errorf("write freshness manifest: %w", err)
	}

	// Install/replace notices are diagnostics, not program output — route them to
	// stderr so a scenario CLI's `--json` stdout stays parseable on the FIRST call
	// after a source change triggers a rebuild+reinstall (mirrors stalechecker.go).
	if !*quiet {
		fmt.Fprintf(os.Stderr, "✅ installed CLI to %s\n", dst)
		ensurePathHint(dst)
		ensureShellRefreshHint()
	}
	return nil
}

func findGoModuleRoot(start string) (string, error) {
	dir := filepath.Clean(start)
	for {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", os.ErrNotExist
		}
		dir = parent
	}
}

type installMetadata struct {
	BinaryName  string `json:"binary_name"`
	ModulePath  string `json:"module_path"`
	Fingerprint string `json:"fingerprint"`
	InstalledAt string `json:"installed_at,omitempty"`
}

func buildFreshnessSpec(modulePath, contextRoot string, inputs []string, binaryName string) (cliutil.FreshnessSpec, error) {
	modulePath = strings.TrimSpace(modulePath)
	if modulePath == "" {
		return cliutil.FreshnessSpec{}, errors.New("module path must not be empty")
	}
	absModulePath, err := filepath.Abs(filepath.Clean(modulePath))
	if err != nil {
		return cliutil.FreshnessSpec{}, fmt.Errorf("resolve module path: %w", err)
	}
	modulePath = absModulePath

	if strings.TrimSpace(contextRoot) == "" {
		contextRoot = modulePath
	} else {
		absContextRoot, err := filepath.Abs(filepath.Clean(strings.TrimSpace(contextRoot)))
		if err != nil {
			return cliutil.FreshnessSpec{}, fmt.Errorf("resolve context root: %w", err)
		}
		contextRoot = absContextRoot
	}

	// Expansion is idempotent, so inputs a caller already expanded (the
	// canonical specs, a StaleChecker auto-rebuild) are unchanged, and the
	// baked list matches what the runtime checker derives.
	return cliutil.WithGoReplaceFreshnessInputs(cliutil.FreshnessSpec{
		SourceRoot:  modulePath,
		ContextRoot: contextRoot,
		Inputs:      append([]string(nil), inputs...),
		SkipFiles:   []string{cliutil.InstalledExecutableName(binaryName)},
	}), nil
}

func determineDestination(modulePath, explicitOutput, installDir, name string) (string, error) {
	if explicitOutput != "" {
		return filepath.Abs(explicitOutput)
	}

	if installDir == "" {
		return "", errors.New("install directory is required when --output is not set")
	}

	dir := installDir
	if !filepath.IsAbs(dir) {
		absDir, err := filepath.Abs(dir)
		if err != nil {
			return "", fmt.Errorf("resolve install directory: %w", err)
		}
		dir = absDir
	}

	binaryName := name
	if binaryName == "" {
		binaryName = filepath.Base(modulePath)
	}
	if binaryName == "" {
		return "", errors.New("failed to infer binary name")
	}

	return filepath.Join(dir, cliutil.InstalledExecutableName(binaryName)), nil
}

func defaultInstallDir() string {
	if runtime.GOOS == "windows" {
		if dir := os.Getenv("USERPROFILE"); dir != "" {
			return filepath.Join(dir, "bin")
		}
		if dir, err := os.UserHomeDir(); err == nil && dir != "" {
			return filepath.Join(dir, "bin")
		}
		return "."
	}
	if dir := os.Getenv("HOME"); dir != "" {
		return filepath.Join(dir, ".local", "bin")
	}
	if dir, err := os.UserHomeDir(); err == nil && dir != "" {
		return filepath.Join(dir, ".local", "bin")
	}
	return "."
}

// replaceBinary atomically and durably replaces dst with the file at src.
//
// Why fsync explicitly rather than relying on rename(2) alone:
//
//	On Linux ext4 with the default data=ordered journal mode, rename(2) is
//	atomic for the directory entry but says NOTHING about when the source
//	file's data blocks reach disk. The metadata commit (which makes the
//	rename visible after a crash) can land in the journal before the data
//	blocks are flushed. If power is cut in that window, dst ends up with
//	valid metadata — correct size, exec bit, mtime — but ZERO-FILLED
//	contents. The kernel refuses to exec it ("Exec format error") even
//	though `ls` and `stat` look fine. We were burned by exactly this on
//	2026-05-07: an in-flight install left ~/.vrooli/bin/vrooli as 10 MB of
//	nulls, and the orphaned `cli-build-*` zero-byte files in that directory
//	show this had been silently happening to scenario installs too.
//
// Crash-safe sequence:
//  1. fsync(src) — force the freshly-built binary's data blocks to stable
//     storage BEFORE we hand it dst's name. Without this step, step 2 is
//     racing the writeback path.
//  2. rename(src, dst) — atomic within a single filesystem. dst points at
//     either the old inode (if we crash before this commits) or the fully
//     fsynced new inode, never a partial state.
//  3. fsync(parent_dir) — persist the directory-entry change itself, so a
//     crash after rename(2) can't roll the entry back to the previous
//     inode (or, on a brand-new dst, leave it dangling).
//
// Together these guarantee that after any crash, dst either still exists
// as the previous-good binary or is the fully-written new binary — never
// the zero-filled stub that broke us today.
func replaceBinary(src, dst string) error {
	if err := os.Chmod(src, 0o755); err != nil {
		return fmt.Errorf("set executable mode before install: %w", err)
	}
	if err := fsyncPath(src); err != nil {
		return fmt.Errorf("fsync new binary before rename: %w", err)
	}
	_ = preserveRootBinaryFallback(dst)
	return publishFile(src, dst)
}

// A busy or inaccessible destination must survive a failed replacement.
// Never unlink a working installation to make a second rename succeed.
func publishFile(src, dst string) error {
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("publish %q (previous file retained): %w", dst, err)
	}
	if runtime.GOOS != "windows" {
		if err := fsyncPath(filepath.Dir(dst)); err != nil {
			return fmt.Errorf("published %q but directory sync failed: %w", dst, err)
		}
	}
	return nil
}

// preserveRootBinaryFallback retains the prior root control-plane binary
// outside ~/.vrooli/bin. cli-core is a nested module, so this small installer
// helper intentionally mirrors the parent module's recovery behavior without
// coupling the modules' dependency graphs.
func preserveRootBinaryFallback(executable string) error {
	base := filepath.Base(filepath.Clean(executable))
	switch base {
	case "vrooli", "vrooli.exe", "vrooli-api", "vrooli-api.exe":
	default:
		return nil
	}
	info, err := os.Stat(executable)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	fallbackDir := filepath.Join(filepath.Dir(filepath.Dir(executable)), "libexec")
	if err := os.MkdirAll(fallbackDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(fallbackDir, "."+base+".previous-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	in, openErr := os.Open(executable)
	if openErr != nil {
		_ = tmp.Close()
		return openErr
	}
	_, copyErr := io.Copy(tmp, in)
	closeInErr := in.Close()
	if copyErr == nil {
		copyErr = closeInErr
	}
	if copyErr != nil {
		_ = tmp.Close()
		return copyErr
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, filepath.Join(fallbackDir, base+".previous"))
}

// Windows FlushFileBuffers needs a writable handle. Directory sync is Unix-only.
func fsyncPath(path string) error {
	flags := os.O_RDONLY
	if runtime.GOOS == "windows" {
		flags = os.O_WRONLY
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func resolveManifestPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve manifest path: %w", err)
	}
	if info, err := os.Stat(absPath); err != nil {
		return "", fmt.Errorf("manifest source must exist: %w", err)
	} else if info.IsDir() {
		return "", fmt.Errorf("manifest source must be a file: %s", absPath)
	}
	return absPath, nil
}

func installManifest(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("prepare manifest directory: %w", err)
	}
	return writeSidecar(dst, func(f *os.File) error { return copyFileContents(src, f) })
}

// Replace sidecars in one step so competing readers never parse a truncated record.
func writeSidecar(dst string, write func(*os.File) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".cli-record-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = write(tmp); err == nil && runtime.GOOS != "windows" {
		err = tmp.Chmod(0644)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return publishFile(tmp.Name(), dst)
}

func copyFileContents(src string, dst *os.File) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open manifest source: %w", err)
	}
	defer in.Close()
	if _, err := io.Copy(dst, in); err != nil {
		return fmt.Errorf("copy manifest source: %w", err)
	}
	return nil
}

func writeInstallMetadata(binaryPath string, meta installMetadata) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeSidecar(cliutil.InstalledBuildMetadataPath(binaryPath), func(f *os.File) error { _, err := f.Write(data); return err })
}

func ensurePathHint(binaryPath string) {
	installDir := filepath.Dir(binaryPath)
	pathEnv := os.Getenv("PATH")
	if strings.Contains(pathEnv, installDir) {
		return
	}

	if runtime.GOOS == "windows" {
		fmt.Fprintf(os.Stderr, "⚠️  Add to PATH (PowerShell): $Env:Path = \"%s;$Env:Path\"\n", installDir)
		return
	}

	fmt.Fprintf(os.Stderr, "⚠️  Add to PATH: export PATH=\"%s:$PATH\"\n", installDir)
}

func ensureShellRefreshHint() {
	if runtime.GOOS == "windows" {
		fmt.Fprintln(os.Stderr, "ℹ️  If you are replacing an existing CLI command, open a new shell so command lookup refreshes.")
		return
	}
	fmt.Fprintln(os.Stderr, "ℹ️  If you are replacing an existing CLI command in this shell, run: hash -r")
}

// Go parses -ldflags using cmd/internal/quoted.Split. Only quotes surrounding
// an entire token count, and backslashes are literal even inside quotes.
func linkerAssignments(assignments ...string) (string, error) {
	var flags []string
	for _, assignment := range assignments {
		if strings.ContainsAny(assignment, " \t\r\n") {
			switch {
			case !strings.Contains(assignment, "'"):
				assignment = "'" + assignment + "'"
			case !strings.Contains(assignment, `"`):
				assignment = `"` + assignment + `"`
			default:
				key, _, _ := strings.Cut(assignment, "=")
				return "", fmt.Errorf("cannot encode %s for Go -ldflags: whitespace combined with both quote styles", key)
			}
		}
		flags = append(flags, "-X", assignment)
	}
	return strings.Join(flags, " "), nil
}
