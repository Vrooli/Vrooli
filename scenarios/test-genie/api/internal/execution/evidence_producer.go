package execution

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"test-genie/internal/artifactreader"
	"test-genie/internal/orchestrator"
	"test-genie/internal/orchestrator/phases"
	"test-genie/internal/packageinspection"
	sharedartifacts "test-genie/internal/shared/artifacts"
	"test-genie/internal/sourcebundle"

	"github.com/google/uuid"
	"github.com/vrooli/envkit-go"
	repocontract "github.com/vrooli/repo-contract-go"
)

// EvidenceProducerCommand is copied from a validated descriptor by the
// validation broker. It is never decoded from caller argv or environment.
type EvidenceProducerCommand struct {
	Provider, Name                   string
	Argv                             []string
	WorkingDirectory, OutputRoot     string
	Timeout                          time.Duration
	MaximumOutputBytes               int64
	MutatesLifecycle                 bool
	DescriptorDigest, SourceIdentity string
	S2DArtifact                      *S2DArtifactInput
	CloudTargetVerification          map[string]string
}

// S2DArtifactInput is copied only from the frozen, admitted validation intent.
type S2DArtifactInput struct {
	ObjectID, Digest    string
	SourceReleaseDigest string
	Qualification       artifactreader.QualificationIdentity
}

type CandidateSourceBundleReader interface {
	Materialize(context.Context, string, string, string) (sourcebundle.SourceIdentity, error)
}

type CandidateSourceDependencyInstaller interface {
	Install(context.Context, string, string) error
}

type CandidateArtifactReader interface {
	Read(context.Context, string, string, artifactreader.QualificationIdentity, io.Writer) error
}

const maximumCandidateArtifactBytes = int64(4 << 30)

type candidateArtifactLimitWriter struct {
	w io.Writer
	n int64
}

func (w *candidateArtifactLimitWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > maximumCandidateArtifactBytes-w.n {
		return 0, errors.New("S2D candidate artifact exceeds the 4 GiB staging limit")
	}
	n, err := w.w.Write(p)
	w.n += int64(n)
	return n, err
}

type boundedLog struct {
	mu             sync.Mutex
	w              io.Writer
	limit, written int64
	truncated      bool
}

func (w *boundedLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	original := len(p)
	remaining := w.limit - w.written
	if remaining > 0 {
		part := p
		if int64(len(part)) > remaining {
			part = part[:remaining]
		}
		n, err := w.w.Write(part)
		w.written += int64(n)
		if err != nil {
			return n, err
		}
		if n != len(part) {
			return n, io.ErrShortWrite
		}
	}
	if int64(original) > remaining {
		w.truncated = true
	}
	return original, nil
}

type producerLogMetadata struct {
	Provider            string    `json:"provider"`
	Producer            string    `json:"producer"`
	RunID               string    `json:"runId"`
	IntentDigest        string    `json:"intentDigest"`
	DescriptorDigest    string    `json:"descriptorDigest"`
	SourceIdentity      string    `json:"sourceIdentity"`
	TimeoutMilliseconds int64     `json:"timeoutMilliseconds"`
	BytesWritten        int64     `json:"bytesWritten"`
	Truncated           bool      `json:"truncated"`
	ExitCode            int       `json:"exitCode"`
	CompletedAt         time.Time `json:"completedAt"`
}

func (s *SuiteExecutionService) runEvidenceProducer(ctx context.Context, input SuiteExecutionInput) (result *orchestrator.SuiteExecutionResult, runErr error) {
	command := input.EvidenceProducer
	if command == nil || len(command.Argv) == 0 || command.Timeout <= 0 || command.MaximumOutputBytes <= 0 {
		return nil, errors.New("pinned evidence producer command is incomplete")
	}
	if runtime.GOOS != "linux" {
		return nil, errors.New("evidence producer containment is supported only on Linux")
	}
	ctx, cancel := context.WithTimeout(ctx, command.Timeout)
	defer cancel()
	if err := preflightBubblewrap(ctx); err != nil {
		return nil, fmt.Errorf("evidence producer containment unavailable: %w", err)
	}
	if input.ArtifactRoot == "" || input.Request.RunID == "" {
		return nil, errors.New("evidence producer run artifact identity is missing")
	}
	var artifactPath string
	var sourceTree string
	var fixtures qualificationFixtures
	defer func() {
		if sourceTree != "" {
			if err := os.RemoveAll(sourceTree); err != nil {
				runErr = errors.Join(runErr, fmt.Errorf("remove staged S2C qualification source: %w", err))
			}
		}
		if artifactPath == "" {
			return
		}
		if err := os.Remove(artifactPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			runErr = errors.Join(runErr, fmt.Errorf("remove staged S2D candidate artifact: %w", err))
		}
	}()
	producerWorkingDirectory := command.WorkingDirectory
	if command.S2DArtifact != nil {
		if s.artifactReader == nil {
			return nil, errors.New("S2D candidate artifact reader is unavailable")
		}
		qualified := command.S2DArtifact.Qualification
		pkg := qualified.Package
		if err := pkg.Validate(qualified.Target); err != nil {
			return nil, err
		}
		if pkg.SizeBytes > maximumCandidateArtifactBytes || pkg.ObjectID != command.S2DArtifact.ObjectID || pkg.ArtifactDigest != command.S2DArtifact.Digest || pkg.SourceReleaseDigest != command.S2DArtifact.SourceReleaseDigest {
			return nil, errors.New("the admitted qualification differs from its retained package")
		}
		scenario := qualified.Scenario
		if !validScenarioName(scenario) {
			return nil, errors.New("S2D candidate artifact has an invalid scenario identity")
		}
		if strings.TrimSpace(command.S2DArtifact.SourceReleaseDigest) == "" || s.sourceBundleReader == nil {
			return nil, errors.New("candidate artifact production requires the admitted S2C source release and verified source bundle reader")
		}
		var err error
		sourceTree, err = os.MkdirTemp("", "test-genie-source-*")
		if err != nil {
			return nil, fmt.Errorf("create private candidate source tree: %w", err)
		}
		identity, sourceErr := s.sourceBundleReader.Materialize(ctx, command.S2DArtifact.SourceReleaseDigest, command.S2DArtifact.Qualification.CandidateCommit, sourceTree)
		if sourceErr != nil {
			return nil, fmt.Errorf("materialize admitted S2C source release: %w", sourceErr)
		}
		if identity.ReleaseDigest != command.S2DArtifact.SourceReleaseDigest || identity.Commit != command.S2DArtifact.Qualification.CandidateCommit || identity.Dirty || identity.Snapshot == "" || !validHexDigest(identity.ContentManifestSHA256) {
			return nil, errors.New("materialized S2C source identity differs from the admitted qualification")
		}
		if pkg.Platform == "windows" {
			if command.Provider != scenario || command.Name != packageinspection.Producer || command.MutatesLifecycle {
				return nil, errors.New("unsupported Windows package producer")
			}
			if err := packageinspection.CheckSource(sourceTree, scenario, command.DescriptorDigest, command.Argv); err != nil {
				return nil, err
			}
		} else {
			if s.sourceDependencyInstaller == nil {
				return nil, errors.New("candidate source dependency installer is unavailable")
			}
			if err := s.sourceDependencyInstaller.Install(ctx, sourceTree, scenario); err != nil {
				return nil, fmt.Errorf("install locked candidate UI dependencies from the offline cache: %w", err)
			}
			fixtures, err = prepareQualificationInputs(ctx, sourceTree, scenario, command.Name, identity.Commit)
			if err != nil {
				return nil, fmt.Errorf("prepare pinned qualification inputs: %w", err)
			}
		}
		producerWorkingDirectory = filepath.Join(sourceTree, "scenarios", scenario)
		fixtures.artifact = command.S2DArtifact
		fixtures.desktopPackage = pkg.Format != "tar.gz" && command.Name == "journey-qualification"
		if !fixtures.portableInspection() {
			if err := prepareProducerCaches(producerWorkingDirectory); err != nil {
				return nil, fmt.Errorf("prepare private candidate build caches: %w", err)
			}
		}
		f, err := os.CreateTemp("", "test-genie-s2d-artifact-*")
		if err != nil {
			return nil, fmt.Errorf("create candidate artifact staging file: %w", err)
		}
		artifactPath = f.Name()
		if err = f.Chmod(0o600); err == nil {
			err = s.artifactReader.Read(ctx, command.S2DArtifact.ObjectID, command.S2DArtifact.Digest, command.S2DArtifact.Qualification, &candidateArtifactLimitWriter{w: f})
		}
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			var retrieveErr error
			if err != nil {
				retrieveErr = fmt.Errorf("retrieve admitted S2D candidate artifact: %w", err)
			}
			return nil, errors.Join(retrieveErr, closeErr)
		}
	}
	started := time.Now().UTC()
	artifactDir := sharedartifacts.RunDir(input.ArtifactRoot, input.Request.RunID)
	logDir := filepath.Join(artifactDir, "evidence-producer")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, fmt.Errorf("create producer artifact directory: %w", err)
	}
	logPath := filepath.Join(logDir, "output.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	logLimit := command.MaximumOutputBytes
	if logLimit > 1<<20 {
		logLimit = 1 << 20
	}
	bounded := &boundedLog{w: logFile, limit: logLimit}
	working, err := filepath.EvalSymlinks(producerWorkingDirectory)
	if err != nil || working != producerWorkingDirectory {
		return nil, errors.Join(errors.New("producer working directory changed after admission"), logFile.Close())
	}
	containerWorking := working
	if sourceTree != "" {
		relativeWorking, err := filepath.Rel(sourceTree, working)
		if err != nil || relativeWorking == ".." || strings.HasPrefix(relativeWorking, ".."+string(filepath.Separator)) {
			return nil, errors.Join(errors.New("provider working directory escaped the verified source tree"), logFile.Close())
		}
		containerWorking = filepath.ToSlash(filepath.Join("/dev/shm/tg-source", relativeWorking))
	}
	cmd, ready, release, finishGate, closePipes, stdoutDone, gateErr := containedProducerCommandWithEnv(ctx, containerWorking, command.MaximumOutputBytes, command.Argv, bounded, command.CloudTargetVerification, fixtures, artifactPath, sourceTree)
	if gateErr != nil {
		return nil, errors.Join(gateErr, logFile.Close())
	}
	cmd.Stderr = bounded
	if err = cmd.Start(); err == nil {
		var outputHandle *os.File
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case gate := <-ready:
			gateErr = gate.err
			if gateErr != nil {
				err = gateErr
			} else {
				childPID, pidErr := containedHostChildPID(cmd.Process.Pid)
				if pidErr != nil {
					err = pidErr
				} else {
					outputHandle, err = os.Open(fmt.Sprintf("/proc/%d/root/dev/shm/tg-output", childPID))
				}
				if err == nil {
					err = release()
				}
			}
		}
		if err != nil {
			_ = cmd.Process.Kill()
		}
		finishGate()
		// StdoutPipe must drain before Wait closes it. Cancellation kills the
		// namespace owner, so failure paths also reach EOF before reaping.
		stdoutErr := <-stdoutDone
		if stdoutErr != nil {
			_ = cmd.Process.Kill()
		}
		err = errors.Join(err, stdoutErr, cmd.Wait())
		if outputHandle != nil {
			// A failing or timed-out producer can still leave useful bounded
			// diagnostics. Preserve them under the run's evidence directory; the
			// terminal error and metadata continue to mark them as incomplete.
			err = errors.Join(err, publishProducerOutput(outputHandle, filepath.Join(logDir, "output"), command.MaximumOutputBytes))
			err = errors.Join(err, outputHandle.Close())
		}
	} else {
		finishGate()
		closePipes()
		<-stdoutDone
	}
	if err == nil && fixtures.portableInspection() {
		// A clean command exit with missing or unrelated bytes is a failed
		// measurement. Preserve log diagnostics and surface failure upstream.
		err = verifyPackageOutput(filepath.Join(logDir, "output"), fixtures.artifact.Qualification)
	}
	closeErr := logFile.Close()
	exitCode := 0
	if err != nil {
		exitCode = -1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
	}
	meta := producerLogMetadata{Provider: command.Provider, Producer: command.Name, RunID: input.Request.RunID, IntentDigest: input.Request.EvidenceProductionIntentDigest, DescriptorDigest: command.DescriptorDigest, SourceIdentity: command.SourceIdentity, TimeoutMilliseconds: command.Timeout.Milliseconds(), BytesWritten: bounded.written, Truncated: bounded.truncated, ExitCode: exitCode, CompletedAt: time.Now().UTC()}
	metaBytes, metaErr := json.Marshal(meta)
	if metaErr == nil {
		metaErr = os.WriteFile(filepath.Join(logDir, "metadata.json"), metaBytes, 0o600)
	}
	err = errors.Join(err, closeErr, metaErr)
	if err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("producer command stopped: %w", ctx.Err())
		}
		s.recordTerminalOutcome(context.Background(), input, started, classifyTerminalError(ctx, err))
		return nil, err
	}
	completed := time.Now().UTC()
	result = &orchestrator.SuiteExecutionResult{RunID: input.Request.RunID, ScenarioName: input.Request.ScenarioName, ArtifactDir: artifactDir, RequestedAt: input.Request.RequestedAt, StartedAt: started, CompletedAt: completed, Success: true, Verdict: "PRODUCER_COMPLETED", FailureReason: "", RequestedPhases: []string{}, PlannedPhases: []string{}}
	if s.executions == nil {
		return nil, errors.New("suite execution repository is not configured")
	}
	if err := s.executions.Create(ctx, &SuiteExecutionRecord{ID: uuid.New(), RunID: result.RunID, ScenarioName: result.ScenarioName, Success: true, RequestedAt: result.RequestedAt, StartedAt: started, CompletedAt: completed, Phases: []phases.ExecutionResult{}, PreparationStages: []orchestrator.PreparationStage{}}); err != nil {
		return nil, err
	}
	return result, nil
}

func verifyPackageOutput(dir string, q deliveryramp.ArtifactQualification) error {
	expected, err := deliveryramp.WindowsPackageReport(q)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != packageinspection.ReportName || !entries[0].Type().IsRegular() {
		return errors.New("missing unique retained Windows inspection report")
	}
	observed, err := os.ReadFile(filepath.Join(dir, packageinspection.ReportName))
	if err != nil || !bytes.Equal(expected, observed) {
		return errors.New("output did not measure the admitted Windows package")
	}
	return nil
}

type producerReady struct {
	err error
}

func containedHostChildPID(ownerPID int) (int, error) {
	if runtime.GOOS != "linux" {
		return 0, errors.New("evidence producer process inspection is supported only on Linux")
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", ownerPID, ownerPID))
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) != 1 {
		return 0, fmt.Errorf("expected exactly one contained producer child after readiness, got %d", len(fields))
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil || pid <= 0 {
		return 0, errors.New("contained producer child pid is invalid")
	}
	ownerNS, err := os.Stat(fmt.Sprintf("/proc/%d/ns/pid", ownerPID))
	if err != nil {
		return 0, fmt.Errorf("verify containment owner pid namespace: %w", err)
	}
	childNS, err := os.Stat(fmt.Sprintf("/proc/%d/ns/pid", pid))
	if err != nil {
		return 0, fmt.Errorf("verify producer child pid namespace: %w", err)
	}
	if os.SameFile(ownerNS, childNS) {
		return 0, errors.New("producer child is not in a verified private pid namespace")
	}
	return pid, nil
}

func containedProducerCommand(ctx context.Context, working string, outputLimit int64, argv []string, output io.Writer, artifactPath ...string) (*exec.Cmd, <-chan producerReady, func() error, func(), func(), <-chan error, error) {
	return containedProducerCommandWithEnv(ctx, working, outputLimit, argv, output, nil, qualificationFixtures{}, artifactPath...)
}

func containedProducerCommandWithEnv(ctx context.Context, working string, outputLimit int64, argv []string, output io.Writer, targetEnv map[string]string, fixtures qualificationFixtures, artifactPath ...string) (*exec.Cmd, <-chan producerReady, func() error, func(), func(), <-chan error, error) {
	if runtime.GOOS != "linux" {
		return nil, nil, nil, nil, nil, nil, errors.New("evidence producer containment is supported only on Linux")
	}
	ready := make(chan producerReady, 1)
	stdoutGate := make(chan struct{})
	scratchMount, outputMount := "/dev/shm/tg-scratch", "/dev/shm/tg-output"
	path := trustedProducerPath()
	moduleCache := trustedGoModuleCache()
	args := []string{"--die-with-parent", "--unshare-pid", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--dir", scratchMount, "--size", fixtures.scratchLimit(), "--tmpfs", scratchMount, "--dir", outputMount, "--size", strconv.FormatInt(outputLimit, 10), "--tmpfs", outputMount, "--clearenv", "--setenv", "PATH", path, "--setenv", "HOME", scratchMount, "--setenv", "TMPDIR", scratchMount, "--setenv", "GOCACHE", scratchMount + "/go-build", "--setenv", "GOPROXY", "off", "--setenv", "GOTOOLCHAIN", "local"}
	args = append(args, fixtures.sandbox(scratchMount)...)
	if len(artifactPath) > 0 && artifactPath[0] != "" {
		mount, err := fixtures.artifactMount(artifactPath[0])
		if err != nil {
			return nil, nil, nil, nil, nil, nil, err
		}
		args = append(args, mount...)
	}
	if len(artifactPath) > 1 && artifactPath[1] != "" {
		const mountPath = "/dev/shm/tg-source"
		args = append(args, "--dir", mountPath, "--ro-bind", artifactPath[1], mountPath)
		if !fixtures.portableInspection() {
			for _, cache := range producerCacheTargets(working) {
				args = append(args, "--size", "16777216", "--tmpfs", cache)
			}
		}
	}
	if fixtures.desktopPackage {
		// Xvfb requires a writable private /tmp for its socket and lock.
		args = append(args, "--unshare-net", "--size", "134217728", "--tmpfs", "/tmp", "--chmod", "1777", "/tmp")
	}
	for _, name := range []string{"TG_DEPLOYMENT_ID", "TG_TARGET_KEY", "TG_HTTPS_ORIGIN", "TG_EXPECTED_S2C_RELEASE_DIGEST", "TG_EXPECTED_DEPLOYED_BUNDLE_SHA256"} {
		if value := targetEnv[name]; value != "" {
			args = append(args, "--setenv", name, value)
		}
	}
	if moduleCache != "" {
		args = append(args, "--setenv", "GOMODCACHE", moduleCache)
	}
	args = append(args, "--chdir", working, "--", "/bin/sh", "-c", "printf 'TG_OWNER_READY\\n'; IFS= read -r gate; [ \"$gate\" = go ] || exit 125; exec \"$@\"", "tg-owner-gate")
	args = append(args, argv...)
	cmd := exec.CommandContext(ctx, "bwrap", args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, nil, nil, nil, nil, nil, err
	}
	stdoutDone := make(chan error, 1)
	go func() {
		reader := bufio.NewReader(stdout)
		line, e := reader.ReadString('\n')
		if e == nil && line != "TG_OWNER_READY\n" {
			e = errors.New("producer readiness handshake invalid")
		}
		ready <- producerReady{err: e}
		<-stdoutGate
		if e == nil {
			_, e = io.Copy(output, reader)
		}
		stdoutDone <- e
	}()
	release := func() error {
		_, e := io.WriteString(stdin, "go\n")
		if e == nil {
			e = stdin.Close()
		}
		close(stdoutGate)
		return e
	}
	finish := func() {
		_ = stdin.Close()
		select {
		case <-stdoutGate:
		default:
			close(stdoutGate)
		}
	}
	closePipes := func() { _ = stdin.Close(); _ = stdout.Close() }
	return cmd, ready, release, finish, closePipes, stdoutDone, nil
}

func trustedGoModuleCache() string {
	cmd := exec.Command("go", "env", "GOMODCACHE")
	cmd.Env = envkit.Toolchain(envkit.Env(os.Environ()), envkit.ToolchainOptions{})
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func publishProducerOutput(root *os.File, destination string, limit int64) error {
	if runtime.GOOS != "linux" {
		return errors.New("evidence producer output publication is supported only on Linux")
	}
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	tmp := destination + ".partial"
	_ = os.RemoveAll(tmp)
	if err := os.Mkdir(tmp, 0o700); err != nil {
		return err
	}
	type item struct {
		src, dst string
		info     os.FileInfo
	}
	queue := []item{{src: "", dst: tmp}}
	var total int64
	entries := 0
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		dir, err := producerOutputFDPath(root.Fd(), cur.src)
		if err != nil {
			_ = os.RemoveAll(tmp)
			return err
		}
		directory, err := os.Open(dir)
		if err != nil {
			_ = os.RemoveAll(tmp)
			return err
		}
		for {
			children, readErr := directory.ReadDir(1)
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				err = readErr
				break
			}
			child := children[0]
			entries++
			if entries > 4096 {
				err = errors.New("producer output exceeds 4096 entries")
				break
			}
			src := filepath.Join(cur.src, child.Name())
			dst := filepath.Join(cur.dst, child.Name())
			var info os.FileInfo
			info, err = os.Lstat(filepath.Join(dir, child.Name()))
			if err != nil {
				break
			}
			switch {
			case info.Mode().IsDir():
				if err = os.Mkdir(dst, 0o700); err == nil {
					queue = append(queue, item{src: src, dst: dst})
				}
			case info.Mode().IsRegular():
				total += info.Size()
				if total > limit {
					err = errors.New("producer output exceeds declared byte limit")
					break
				}
				var in *os.File
				in, err = os.Open(filepath.Join(dir, child.Name()))
				if err == nil {
					var out *os.File
					out, err = os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
					if err == nil {
						_, err = io.CopyN(out, in, info.Size())
						err = errors.Join(err, out.Close())
					}
					err = errors.Join(err, in.Close())
				}
			default:
				err = errors.New("producer output contains unsupported file type or link")
			}
			if err != nil {
				break
			}
		}
		closeErr := directory.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.RemoveAll(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, destination); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	return nil
}

// trustedProducerPath derives runtime discovery from the service owner's
// process environment and Vrooli's installed tool directory. Request data is
// never allowed to modify this path.
func trustedProducerPath() string {
	entries := filepath.SplitList(os.Getenv("PATH"))
	if home, err := os.UserHomeDir(); err == nil {
		if bin, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyBin); err == nil {
			entries = append(entries, bin)
		}
	}
	return strings.Join(entries, string(os.PathListSeparator))
}

func preflightBubblewrap(ctx context.Context) error {
	if runtime.GOOS != "linux" {
		return errors.New("evidence producer containment is supported only on Linux")
	}
	probe := exec.CommandContext(ctx, "bwrap", "--die-with-parent", "--unshare-pid", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--", "/bin/true")
	output, err := probe.CombinedOutput()
	if err != nil {
		return fmt.Errorf("bubblewrap PID namespace probe failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func validHexDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// CheckEvidenceProducerContainment fails closed when the whole-tree Linux
// backend cannot create its PID namespace. Call it during broker admission.
func CheckEvidenceProducerContainment(ctx context.Context) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("evidence producer containment is supported only on Linux")
	}
	return preflightBubblewrap(ctx)
}
