package execution

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	verificationassets "github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	"test-genie/internal/orchestrator/providerdescriptor"
	"test-genie/internal/packageinspection"
)

type qualificationFixtures struct {
	artifact                                         *S2DArtifactInput
	goBuild, desktopPackage                          bool
	minioBinary, playwrightHome, verificationRuntime string
}

func (f qualificationFixtures) portableInspection() bool {
	return f.artifact != nil && f.artifact.Qualification.Package != nil && f.artifact.Qualification.Package.Platform == "windows"
}

func (f qualificationFixtures) scratchLimit() string {
	// Bound the Go build cache, linker scratch and isolated MinIO data together.
	if f.goBuild || f.minioBinary != "" || f.desktopPackage {
		return "8589934592"
	}
	return "536870912"
}

func (f qualificationFixtures) sandbox(home string) []string {
	var args []string
	if f.goBuild {
		args = append(args, "--setenv", "GOWORK", "off", "--setenv", "GOMAXPROCS", "2",
			"--setenv", "VROOLI_ROOT", "/dev/shm/tg-source", "--setenv", "VROOLI_SOURCE_ROOT", "/dev/shm/tg-source")
	}
	if f.minioBinary != "" {
		dir := filepath.Join(home, ".vrooli", "artifacts", "minio", filepath.Base(filepath.Dir(f.minioBinary)))
		args = append(args, "--dir", dir, "--ro-bind", f.minioBinary, filepath.Join(dir, filepath.Base(f.minioBinary)))
	}
	if f.verificationRuntime != "" {
		dir := verificationassets.CacheRootAt(filepath.Join(home, ".cache"))
		args = append(args, "--dir", dir, "--ro-bind", f.verificationRuntime, dir)
	}
	if f.playwrightHome != "" {
		args = append(args, "--setenv", "PYTHONUSERBASE", filepath.Join(f.playwrightHome, ".local"), "--setenv", "PLAYWRIGHT_BROWSERS_PATH", filepath.Join(f.playwrightHome, ".cache", "ms-playwright"))
	}
	return args
}

var fullCommit = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")
var fixturePeer = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

// Read the test dependencies from the verified bundle, never caller paths or
// the operator's checkout. Only the S2C-admitted commit can supply peer inputs.
// The resulting private tree is discarded and never published to a target.
func prepareQualificationInputs(ctx context.Context, tree, scenario, producer, commit string) (qualificationFixtures, error) {
	var fixtures qualificationFixtures
	root, err := os.OpenRoot(tree)
	if err != nil {
		return fixtures, err
	}
	defer root.Close()
	data, err := root.ReadFile(filepath.Join("scenarios", scenario, ".vrooli", "test-genie.json"))
	if errors.Is(err, os.ErrNotExist) {
		return fixtures, nil
	}
	if err != nil {
		return fixtures, err
	}
	var descriptor providerdescriptor.Descriptor
	if err := json.Unmarshal(data, &descriptor); err != nil {
		return fixtures, err
	}
	inputs := descriptor.EvidenceProducers[producer].QualificationInputs
	if inputs == nil {
		return fixtures, nil
	}
	if descriptor.Scenario != scenario || !fullCommit.MatchString(commit) {
		return fixtures, errors.New("expected the verified scenario and full commit for qualification inputs")
	}
	patterns, err := qualificationPaths(*inputs, scenario)
	if err != nil {
		return fixtures, err
	}
	if len(patterns) > 0 {
		repo, err := repocontract.ResolveRepoRoot()
		if err != nil {
			return fixtures, err
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		args := append([]string{"--no-replace-objects", "-C", repo, "archive", "--format=tar", commit, "--"}, patterns...)
		command := exec.CommandContext(ctx, "git", args...)
		command.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_ALLOW_PROTOCOL=file", "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
		reader, err := command.StdoutPipe()
		if err != nil {
			return fixtures, err
		}
		if err := command.Start(); err != nil {
			return fixtures, err
		}
		extractErr := extractQualificationInputs(root, reader, *inputs, scenario, commit)
		if extractErr == nil {
			// Consume the trailing tar block padding before waiting on the pipe writer.
			_, extractErr = io.Copy(io.Discard, io.LimitReader(reader, 10240))
		}
		if extractErr != nil {
			cancel()
		}
		if waitErr := command.Wait(); waitErr != nil || extractErr != nil {
			return fixtures, fmt.Errorf("read test inputs at the pinned release commit %s: %w", commit, errors.Join(extractErr, waitErr))
		}
	}
	fixtures.goBuild = len(inputs.GoPeers) > 0
	if inputs.Playwright && slices.Contains(inputs.GoPeers, verificationassets.OwnerScenario) {
		fixtures.verificationRuntime, err = qualificationVerificationRuntime()
		if err != nil {
			return fixtures, err
		}
	}
	if inputs.MinIO || inputs.Playwright {
		home, err := os.UserHomeDir()
		if err != nil {
			return fixtures, err
		}
		if inputs.Playwright {
			fixtures.playwrightHome = home
		}
		if inputs.MinIO {
			fixtures.minioBinary, err = qualificationMinIO(root, home)
			if err != nil {
				return fixtures, err
			}
		}
	}
	return fixtures, nil
}

// Device Control verifies the same pin again in the candidate process. Expose
// only its reviewed payload, never neighboring caches, profiles or grants.
func qualificationVerificationRuntime() (string, error) {
	dir, err := verificationassets.CacheRoot()
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir || !filepath.IsAbs(dir) {
		return "", errors.New("Device Control's pinned verification runtime must be installed in its own cache directory without symbolic links")
	}
	if _, err = verificationassets.Verify(dir); err != nil {
		return "", fmt.Errorf("verify Device Control's pinned browser runtime: %w", err)
	}
	return dir, nil
}

func qualificationMinIO(root *os.Root, home string) (string, error) {
	raw, err := root.ReadFile("resources/minio/resource.json")
	if err != nil {
		return "", err
	}
	var resource struct {
		Managed struct{ Artifact struct{ Version string } } `json:"managed_service"`
	}
	if err := json.Unmarshal(raw, &resource); err != nil {
		return "", err
	}
	version := resource.Managed.Artifact.Version
	if !strings.HasPrefix(version, "RELEASE.") || filepath.Base(version) != version {
		return "", errors.New("invalid pinned MinIO release")
	}
	// The consumer verifies this binary against the resource-owned SHA before launch.
	binary := filepath.Join(home, ".vrooli", "artifacts", "minio", version, "minio_linux_amd64")
	if info, err := os.Lstat(binary); err != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
		return "", fmt.Errorf("staged MinIO %s executable is unavailable for the isolated delivery check", version)
	}
	return binary, nil
}

func qualificationPaths(input providerdescriptor.QualificationInputs, scenario string) ([]string, error) {
	var paths []string
	if len(input.GoPeers) > 32 {
		return nil, errors.New("too many qualification peers")
	}
	for _, peer := range input.GoPeers {
		if peer == scenario || !fixturePeer.MatchString(peer) {
			return nil, errors.New("invalid qualification peer")
		}
		paths = append(paths, "scenarios/"+peer)
	}
	if input.ScanScenarioCode {
		paths = append(paths, "scenarios/*/api/*", "scenarios/*/cli/*", "scenarios/*/.vrooli/monetization.json")
	}
	if input.SupplierPolicies {
		paths = append(paths, "resources/*/model-policy.json", "resources/provider-rule-proposals.json")
	}
	if input.MinIO {
		paths = append(paths, "resources/minio/resource.json")
	}
	return paths, nil
}

func qualificationInputAllowed(name, scenario string, input providerdescriptor.QualificationInputs) bool {
	parts := strings.Split(name, "/")
	if len(parts) < 2 {
		return false
	}
	if parts[0] == "resources" {
		return input.MinIO && name == "resources/minio/resource.json" || input.SupplierPolicies && (name == "resources/provider-rule-proposals.json" || len(parts) == 3 && parts[2] == "model-policy.json")
	}
	if parts[0] != "scenarios" || len(parts) < 4 || parts[1] == scenario || !fixturePeer.MatchString(parts[1]) {
		return false
	}
	// The AI feature registry is rebuilt from every scenario declaration.
	if input.ScanScenarioCode && len(parts) == 4 && parts[2] == ".vrooli" && parts[3] == "monetization.json" {
		return true
	}
	for _, part := range parts[2:] {
		if strings.HasPrefix(part, ".") || part == "node_modules" || part == "dist" || part == "coverage" {
			return false
		}
	}
	if input.ScanScenarioCode && (parts[2] == "api" || parts[2] == "cli") && slices.Contains([]string{".go", ".js", ".ts", ".tsx", ".py", ".sh"}, path.Ext(name)) {
		return true
	}
	if !slices.Contains(input.GoPeers, parts[1]) || slices.Contains([]string{"secrets.json", "credentials.json"}, path.Base(name)) {
		return false
	}
	// Peer packages can embed schemas, test offers and local browser probes.
	if slices.Contains([]string{".go", ".cjs", ".version"}, path.Ext(name)) {
		return true
	}
	return parts[2] == "api" && (slices.Contains([]string{"go.mod", "go.sum"}, path.Base(name)) || slices.Contains([]string{".json", ".sql", ".yaml", ".html", ".txt", ".md"}, path.Ext(name)))
}

func extractQualificationInputs(root *os.Root, reader io.Reader, input providerdescriptor.QualificationInputs, scenario, commit string) error {
	stream := &io.LimitedReader{R: reader, N: 4 << 30}
	archive := tar.NewReader(stream)
	header, err := archive.Next()
	if err != nil || header.Typeflag != tar.TypeXGlobalHeader || header.PAXRecords["comment"] != commit {
		return errors.New("test input archive does not identify the admitted release commit")
	}
	var staged int64
	for count := 0; count < 200000; count++ {
		h, err := archive.Next()
		if err == io.EOF && stream.N > 0 {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if !filepath.IsLocal(h.Name) || path.Clean(h.Name) != h.Name {
			return errors.New("unsafe test input archive path")
		}
		if !qualificationInputAllowed(h.Name, scenario, input) {
			continue
		}
		staged += h.Size
		if h.Size > 32<<20 || staged > 1<<30 {
			return errors.New("qualification inputs exceed staging bounds")
		}
		if err := root.MkdirAll(path.Dir(h.Name), 0700); err != nil {
			return err
		}
		file, err := root.OpenFile(h.Name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		} // S2C materialized bytes always take precedence.
		if err != nil {
			return err
		}
		_, copyErr := io.CopyN(file, archive, h.Size)
		if err := errors.Join(copyErr, file.Close()); err != nil {
			return err
		}
	}
	return errors.New("too many qualification input files")
}

// artifactMount uses the admitted release coordinate. These Linux-side
// checks can inspect a Windows file, never attest to a native installation.
func (f qualificationFixtures) artifactMount(path string) ([]string, error) {
	input := f.artifact
	if input == nil || input.Qualification.Package == nil || path == "" {
		return nil, errors.New("an admitted package is required for the candidate mount")
	}
	p := input.Qualification.Package
	if err := p.Validate(input.Qualification.Target); err != nil {
		return nil, err
	}
	if p.SourceReleaseDigest != input.SourceReleaseDigest || p.ArtifactDigest != input.Digest || p.ObjectID != input.ObjectID {
		return nil, errors.New("the staged artifact differs from the admitted package")
	}
	var mount string
	switch p.Format {
	case "nsis":
		mount = "/dev/shm/tg-next.exe"
	case "appimage":
		mount = "/dev/shm/tg-next.AppImage"
	case "tar.gz":
		mount = "/dev/shm/tg-next.tar.gz"
	default:
		return nil, errors.New("unsupported qualification artifact")
	}
	args := []string{"--ro-bind", path, mount,
		"--setenv", "TG_CANDIDATE_ARTIFACT", mount,
		"--setenv", "TG_CANDIDATE_SHA256", p.ArtifactDigest,
		"--setenv", "TG_CANDIDATE_SIZE_BYTES", strconv.FormatInt(p.SizeBytes, 10),
		"--setenv", "TG_CANDIDATE_PLATFORM", p.Platform,
		"--setenv", "TG_CANDIDATE_ARCHITECTURE", p.Architecture,
		"--setenv", "TG_CANDIDATE_FORMAT", p.Format,
		"--setenv", "TG_CANDIDATE_TARGET", input.Qualification.Target}
	if p.Platform == "windows" {
		coordinate, err := json.Marshal(input.Qualification)
		if err != nil {
			return nil, err
		}
		args = append(args, "--setenv", packageinspection.QualificationEnv, string(coordinate))
	} else {
		// Pinned Linux producers use this historical variable for both AppImages
		// and cloud bundles. The actual mount extension preserves the format.
		args = append(args, "--setenv", "J10_NEXT_APPIMAGE", mount)
	}
	return args, nil
}
