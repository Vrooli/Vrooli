package forge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/worker"
)

func runWorkersPublishRuntime(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers publish-runtime", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	python := fs.String("python", "python3", "Python interpreter to describe")
	archive := fs.String("archive", "", "Relocatable runtime archive (.tar.gz) to publish")
	pythonInArchive := fs.String("python-in-archive", "bin/python3", "Interpreter path inside the archive")
	out := fs.String("out", "runtime-bundle.json", "Bundle JSON output path")
	platform := fs.String("platform", "", "Target platform (default: current OS/ARCH)")
	rootFlag := fs.String("root", "", "Coordinator data root used to publish the archive")
	asJSON := fs.Bool("json", false, "Emit JSON")
	var packages, engines, envFlags multiFlag
	fs.Var(&packages, "package", "Repeatable package pin name=version")
	fs.Var(&engines, "engine", "Repeatable engine pin name=version")
	fs.Var(&envFlags, "env", "Repeatable environment setting KEY=VALUE")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("workers publish-runtime accepts no positional arguments")
	}
	version, err := pythonVersion(*python)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*platform) == "" {
		*platform = runtimePlatform()
	}
	executable := *python
	if strings.TrimSpace(*archive) != "" {
		executable = strings.TrimSpace(*pythonInArchive)
	}
	bundle := worker.RuntimeBundle{
		Platform: *platform,
		Python:   worker.RuntimePython{Version: version, Executable: executable},
	}
	for _, value := range packages {
		name, version, err := splitNameVersion(value)
		if err != nil {
			return fmt.Errorf("--package: %w", err)
		}
		bundle.Packages = append(bundle.Packages, worker.RuntimePackage{Name: name, Version: version})
	}
	for _, value := range engines {
		name, version, err := splitNameVersion(value)
		if err != nil {
			return fmt.Errorf("--engine: %w", err)
		}
		bundle.Engines = append(bundle.Engines, worker.RuntimeEngine{Name: name, Version: version})
	}
	if len(envFlags) > 0 {
		bundle.Env = map[string]string{}
		for _, value := range envFlags {
			key, val, err := splitNameVersion(value)
			if err != nil {
				return fmt.Errorf("--env: %w", err)
			}
			bundle.Env[key] = val
		}
	}
	if strings.TrimSpace(*archive) != "" {
		info, err := os.Stat(*archive)
		if err != nil {
			return fmt.Errorf("runtime archive: %w", err)
		}
		if info.IsDir() {
			return errors.New("--archive must be a file")
		}
		digest, err := sha256File(*archive)
		if err != nil {
			return err
		}
		bundle.Archive = &modelvariant.FilePin{Path: *archive, SHA256: digest, Bytes: info.Size()}
		if strings.TrimSpace(*rootFlag) != "" {
			root, err := resolveRoot(deps, *rootFlag)
			if err != nil {
				return err
			}
			handle, err := os.Open(*archive) // #nosec G304 -- operator-provided archive path.
			if err != nil {
				return err
			}
			_, publishErr := worker.PutBlob(root, digest, info.Size(), handle)
			_ = handle.Close()
			if publishErr != nil {
				return fmt.Errorf("publish runtime archive: %w", publishErr)
			}
		} else if _, err := fmt.Fprintln(deps.Stderr, "warning: archive was not published; pass --root or publish it separately"); err != nil {
			return err
		}
	}
	bundle, err = worker.BuildRuntimeBundle(bundle, deps.Now())
	if err != nil {
		return err
	}
	catalogPath := ""
	if strings.TrimSpace(*rootFlag) != "" {
		root, err := resolveRoot(deps, *rootFlag)
		if err != nil {
			return err
		}
		catalogPath, err = worker.SaveRuntimeBundle(root, bundle)
		if err != nil {
			return err
		}
	}
	if err := writeJSONFile(*out, bundle); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, bundle)
	}
	_, err = fmt.Fprintf(deps.Stdout, "runtime bundle %s\npython: %s\narchive: %s\ncatalog: %s\nwrote: %s\n", bundle.SHA256, bundle.Python.Version, archiveLabel(bundle.Archive), emptyDash(catalogPath), *out)
	return err
}

func runWorkersRuntimes(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers runtimes", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("workers runtimes accepts no positional arguments")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	bundles, err := worker.ListRuntimeBundles(root)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"runtimes": bundles, "catalog": worker.RuntimeCatalogDir(root)})
	}
	if len(bundles) == 0 {
		_, err = fmt.Fprintf(deps.Stdout, "no runtime bundles in %s\n", worker.RuntimeCatalogDir(root))
		return err
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%-14s %-10s %-16s %-26s %-26s %s\n", "DIGEST", "PYTHON", "PLATFORM", "PACKAGES", "ENGINES", "CREATED"); err != nil {
		return err
	}
	for _, bundle := range bundles {
		packages := make([]string, 0, len(bundle.Packages))
		for _, pkg := range bundle.Packages {
			packages = append(packages, pkg.Name+"="+pkg.Version)
		}
		engines := make([]string, 0, len(bundle.Engines))
		for _, engine := range bundle.Engines {
			engines = append(engines, engine.Name+"="+engine.Version)
		}
		if _, err := fmt.Fprintf(deps.Stdout, "%-14s %-10s %-16s %-26s %-26s %s\n", shortDigest(bundle.SHA256), bundle.Python.Version, bundle.Platform, strings.Join(packages, ","), strings.Join(engines, ","), bundle.CreatedAt.Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return nil
}

func runWorkersVerifyRuntime(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers verify-runtime", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	bundlePath := fs.String("bundle", "", "Runtime bundle JSON path")
	runtimeRoot := fs.String("runtime-root", "", "Materialization root (default: <root>/runtime)")
	coordinator := fs.String("coordinator", "", "Coordinator URL; omit to fetch from the local transfer store")
	token := fs.String("token", "", "Coordinator bearer token")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*bundlePath) == "" {
		return errors.New("--bundle is required and positional arguments are not accepted")
	}
	bundle, err := loadRuntimeBundle(*bundlePath)
	if err != nil {
		return err
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*runtimeRoot) != "" && !filepath.IsAbs(*runtimeRoot) {
		return errors.New("--runtime-root must be an absolute path")
	}
	target := *runtimeRoot
	if strings.TrimSpace(target) == "" {
		target = filepath.Join(root, "runtime")
	}
	var fetcher worker.ToolFetcher = localRuntimeFetcher{root: root}
	if strings.TrimSpace(*coordinator) != "" {
		client, err := worker.NewClient(*coordinator, *token)
		if err != nil {
			return err
		}
		fetcher = client
	}
	receipt, err := worker.MaterializeRuntime(context.Background(), fetcher, bundle, target)
	if err != nil {
		return err
	}
	if err := writeJSONFile(filepath.Join(target, "runtime-receipt.json"), receipt); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, receipt)
	}
	_, err = fmt.Fprintf(deps.Stdout, "runtime %s ready at %s\npython: %s\ninterpreter: %s\nengines: %s\n", receipt.SourceSHA256, receipt.Root, receipt.ProbedPython, receipt.Interpreter, strings.Join(receipt.Engines, ", "))
	return err
}

type localRuntimeFetcher struct{ root string }

func (f localRuntimeFetcher) FetchTool(_ context.Context, sha string, _ int64, dest string) error {
	return worker.ExportBlob(f.root, sha, dest)
}

func loadRuntimeBundle(path string) (worker.RuntimeBundle, error) {
	body, err := os.ReadFile(path) // #nosec G304 -- operator-provided bundle path.
	if err != nil {
		return worker.RuntimeBundle{}, fmt.Errorf("read runtime bundle: %w", err)
	}
	var bundle worker.RuntimeBundle
	if err := json.Unmarshal(body, &bundle); err != nil {
		return worker.RuntimeBundle{}, fmt.Errorf("decode runtime bundle: %w", err)
	}
	if err := worker.ValidateRuntimeBundle(bundle); err != nil {
		return worker.RuntimeBundle{}, err
	}
	return bundle, nil
}

func pythonVersion(executable string) (string, error) {
	// #nosec G204 -- operator-provided interpreter; the argv is fixed.
	command := exec.Command(executable, "-c", "import sys; print(sys.version.split()[0])")
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("probe python %q: %w", executable, err)
	}
	version := strings.TrimSpace(string(output))
	if version == "" {
		return "", fmt.Errorf("probe python %q returned an empty version", executable)
	}
	return version, nil
}

func splitNameVersion(value string) (string, string, error) {
	name, version, ok := strings.Cut(strings.TrimSpace(value), "=")
	name = strings.TrimSpace(name)
	version = strings.TrimSpace(version)
	if !ok || name == "" || version == "" {
		return "", "", fmt.Errorf("expected name=version, got %q", value)
	}
	return name, version, nil
}

func sha256File(path string) (string, error) {
	handle, err := os.Open(path) // #nosec G304 -- operator-provided archive path.
	if err != nil {
		return "", err
	}
	defer handle.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, handle); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func archiveLabel(pin *modelvariant.FilePin) string {
	if pin == nil {
		return "(host interpreter)"
	}
	return fmt.Sprintf("%s (%d bytes, sha256 %s)", pin.Path, pin.Bytes, pin.SHA256)
}

func runtimePlatform() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}

// mergeCommandEnv overlays a runtime environment onto os.Environ without
// duplicating keys. Later entries win in exec, but keeping one value per key
// makes the child environment easier to inspect.
func mergeCommandEnv(environ []string, overrides map[string]string) []string {
	if len(overrides) == 0 {
		return environ
	}
	seen := make(map[string]bool, len(overrides))
	out := make([]string, 0, len(environ)+len(overrides))
	for _, entry := range environ {
		key, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, replace := overrides[key]; replace {
				if seen[key] {
					continue
				}
				out = append(out, key+"="+overrides[key])
				seen[key] = true
				continue
			}
		}
		out = append(out, entry)
	}
	for key, value := range overrides {
		if !seen[key] {
			out = append(out, key+"="+value)
		}
	}
	return out
}

func runtimeLabel(digest string) string {
	if strings.TrimSpace(digest) == "" {
		return "(none)"
	}
	return shortDigest(digest)
}

func runWorkersOutbox(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers outbox", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("workers outbox accepts no positional arguments")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	entries, err := worker.ListOutbox(root)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"outbox": entries, "dir": worker.OutboxDir(root)})
	}
	if len(entries) == 0 {
		_, err = fmt.Fprintf(deps.Stdout, "no pending results in %s\n", worker.OutboxDir(root))
		return err
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-10s %-9s %-8s %-20s %s\n", "JOB", "STATE", "ARTIFACTS", "ATTEMPTS", "LAST ATTEMPT", "LAST ERROR"); err != nil {
		return err
	}
	for _, entry := range entries {
		lastAttempt := "never"
		if entry.LastAttemptAt != nil {
			lastAttempt = entry.LastAttemptAt.Format(time.RFC3339)
		}
		if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-10s %-9d %-8d %-20s %s\n", entry.JobID, entry.Upload.State, len(entry.Artifacts), entry.Attempts, lastAttempt, entry.LastError); err != nil {
			return err
		}
	}
	return nil
}

func runWorkersFlushOutbox(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers flush-outbox", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	coordinator := fs.String("coordinator", "", "Coordinator URL")
	token := fs.String("token", "", "Coordinator bearer token")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*coordinator) == "" || strings.TrimSpace(*token) == "" {
		return errors.New("--coordinator and --token are required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	client, err := worker.NewClient(*coordinator, *token)
	if err != nil {
		return err
	}
	report, flushErr := worker.FlushOutbox(context.Background(), client, root, client.BaseURL)
	if *asJSON {
		if err := writeJSON(deps.Stdout, report); err != nil {
			return err
		}
		return flushErr
	}
	if _, err := fmt.Fprintf(deps.Stdout, "flushed: %d\nskipped: %d\npending: %d\n", report.Flushed, report.Skipped, report.Pending); err != nil {
		return err
	}
	for _, message := range report.Errors {
		if _, err := fmt.Fprintf(deps.Stderr, "pending: %s\n", message); err != nil {
			return err
		}
	}
	return flushErr
}
