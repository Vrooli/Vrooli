// Package whispercpu runs isolated CPU measurements of the installed native
// resource. It never starts, probes, reconfigures or stops the shared service.
package whispercpu

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/resources/activitynetwork"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

type CPUWorker struct {
	Client  *activityedge.WhisperInferenceClient
	Owner   activityedge.WhisperInferenceOwner
	Startup time.Duration
}

// RunCPU re-executes a JSON-producing command in a fresh network and PID
// namespace. Only the inner invocation starts a worker or runs the callback.
// The namespace's init process reaps all children, even on early exit.
func RunCPU(ctx context.Context, artifact string, capture func(CPUWorker) (any, error)) (any, error) {
	const marker = "WHISPER_ISOLATED_CPU"
	if os.Getenv(marker) != "" {
		if err := checkNamespace(); err != nil {
			return nil, err
		}
		return runWorker(ctx, artifact, capture)
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("/tmp", "whisper-cpu-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	helpers := filepath.Join(tmp, "helpers")
	if err = activitynetwork.PrepareSingleIDMapHelpers(helpers, os.Getuid(), os.Getgid()); err != nil {
		return nil, err
	}
	args := []string{"--state-dir", filepath.Join(tmp, "namespace"), "--subid-source=static", "--net=none", "--pidns", "--reaper=true", "--", self}
	cmd := exec.CommandContext(ctx, "rootlesskit", append(args, os.Args[1:]...)...)
	cmd.Env = []string{
		marker + "=1", "PATH=" + helpers + ":" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"), "VROOLI_ROOT=" + os.Getenv("VROOLI_ROOT"), "VROOLI_SOURCE_ROOT=" + os.Getenv("VROOLI_SOURCE_ROOT"), "XDG_DATA_HOME=" + os.Getenv("XDG_DATA_HOME"),
		"TMPDIR=" + tmp, "GOMAXPROCS=2",
	}
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("isolated CPU measurement: %w", err)
	}
	return json.RawMessage(data), nil
}

func checkNamespace() error {
	init, err := os.Readlink("/proc/1/exe")
	mapping, readErr := os.ReadFile("/proc/self/uid_map")
	interfaces, netErr := net.Interfaces()
	ids := strings.Fields(string(mapping))
	if err != nil || filepath.Base(init) != "rootlesskit" || readErr != nil || len(ids) != 3 || ids[0] != "0" || ids[1] == "0" || ids[2] != "1" || os.Geteuid() != 0 ||
		netErr != nil || len(interfaces) != 1 || interfaces[0].Flags&net.FlagLoopback == 0 {
		return errors.New("isolated CPU measurement needs a private RootlessKit PID namespace with loopback only")
	}
	return nil
}

type cpuLaunch struct {
	executable     string
	args, env      []string
	model, runtime string
}

// Select only installed bytes matching a platform entry and data artifact
// in resource.json. The same tree can run on Vulkan or with --no-gpu.
func installedCPU(ctx context.Context, name string) (cpuLaunch, error) {
	var out cpuLaunch
	var spec struct {
		Managed struct {
			Arguments   []string
			Artifact    struct{ Version string }
			Acquisition binaryfetch.Acquisition
			Data        []struct {
				Name, Path  string
				Acquisition binaryfetch.Acquisition
			} `json:"data_artifacts"`
		} `json:"managed_service"`
		Acceleration struct{ CPU struct{ Arguments []string } }
	}
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return out, err
	}
	manifest, err := os.ReadFile(filepath.Join(root, "resources", "whisper", "resource.json"))
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(manifest, &spec); err != nil {
		return out, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return out, err
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(home, ".local", "share")
	}
	var model string
	for _, a := range spec.Managed.Data {
		if a.Name == name && len(a.Acquisition.Targets) == 1 {
			model = filepath.Join(data, "vrooli", "resources", "whisper", a.Path)
			out.model = a.Acquisition.Targets[0].SHA256
		}
	}
	if out.model == "" || !filepath.IsAbs(model) {
		return out, fmt.Errorf("unavailable local Whisper artifact %q", name)
	}
	if err := binaryfetch.VerifyArtifactContext(ctx, model, "file", out.model); err != nil {
		return out, err
	}
	dir := filepath.Join(home, ".vrooli", "artifacts", "whisper", spec.Managed.Artifact.Version, "whisper_linux_"+runtime.GOARCH)
	digest, err := binaryfetch.TreeDigestContext(ctx, dir)
	if err != nil {
		return out, err
	}
	for _, target := range spec.Managed.Acquisition.Targets {
		if !target.IsDir() || target.When["os"] != "linux" || target.When["arch"] != runtime.GOARCH || digest != target.ArtifactSHA256 {
			continue
		}
		out.executable = filepath.Join(dir, target.BinPath)
		out.runtime = digest
		out.env = []string{"VK_DRIVER_FILES=/dev/null", "CUDA_VISIBLE_DEVICES="}
		if ld := target.RuntimeEnv["LD_LIBRARY_PATH"]; ld != "" {
			out.env = append(out.env, "LD_LIBRARY_PATH="+strings.ReplaceAll(ld, "${RESOURCE_ARTIFACT_DIR}", dir))
		}
		break
	}
	if out.executable == "" {
		return out, errors.New("installed Whisper runtime does not match a declared platform digest")
	}
	for _, arg := range append(spec.Managed.Arguments, spec.Acceleration.CPU.Arguments...) {
		switch arg {
		case "${WHISPER_MODEL_PATH}":
			arg = model
		case "${RESOURCE_PORT_UPSTREAM}":
			arg = "18090"
		}
		out.args = append(out.args, arg)
	}
	if !slices.Contains(out.args, "--no-gpu") {
		return out, errors.New("no explicit CPU launch in Whisper manifest")
	}
	return out, nil
}

// The worker, bridge and control socket are owned solely by this invocation.
// The usual edge and its response fence issue the inference ordinals. No
// inference (including silence) is issued to establish readiness.
func runWorker(ctx context.Context, name string, capture func(CPUWorker) (any, error)) (any, error) {
	launch, err := installedCPU(ctx, name)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "worker-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	start := time.Now()
	native := exec.CommandContext(ctx, launch.executable, launch.args...)
	native.Env = launch.env
	native.Dir = dir
	if err = native.Start(); err != nil {
		return nil, err
	}
	defer stop(native)
	socket := filepath.Join(dir, "bridge.sock")
	bridge := exec.CommandContext(ctx, "resource-whisper", "upstream-bridge", "--socket", socket, "--upstream", "127.0.0.1:18090", "--peer-pid", strconv.Itoa(os.Getpid()))
	bridge.Stderr = os.Stderr
	if err = bridge.Start(); err != nil {
		return nil, err
	}
	defer stop(bridge)
	owner := activityedge.WhisperInferenceOwner{ModelArtifact: name, ModelSHA256: launch.model, RuntimeSHA256: launch.runtime, Port: 18090}
	var nonce [32]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	owner.Generation = fmt.Sprintf("%x", nonce)
	if owner.Owner, err = cliutil.ObserveProcessBinding(os.Getpid()); err != nil {
		return nil, err
	}
	owner.Edge = owner.Owner
	if owner.Bridge, err = cliutil.ObserveProcessBinding(bridge.Process.Pid); err != nil {
		return nil, err
	}
	if owner.Worker, err = cliutil.ObserveProcessBinding(native.Process.Pid); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, activityedge.WhisperInferenceOwnerFile)
	if err = activityedge.WriteWhisperInferenceOwner(path, owner); err != nil {
		return nil, err
	}
	h, err := activityedge.ForResource("whisper")
	if err != nil {
		return nil, err
	}
	// This offline CPU launch has no host accelerator claim, wake path,
	// controller enrollment or publicly reachable listener.
	h.Wake, h.Ledger, h.Stdout, h.Stderr = nil, nil, io.Discard, io.Discard
	h.GetEnv = func(key string) string {
		if key == activityedge.WhisperInferenceOwnerEnv {
			return path
		}
		return ""
	}
	signals := make(chan os.Signal, 1)
	h.SignalCh = signals
	done := make(chan error, 1)
	control := filepath.Join(dir, "activity-edge.control.sock")
	go func() {
		done <- h.Run([]string{"--listen", "127.0.0.1:0", "--upstream", "unix://" + socket, "--control-socket", control})
	}()
	ready, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return nil, fmt.Errorf("private activity edge stopped: %v", err)
		case <-ready.Done():
			signals <- syscall.SIGTERM
			<-done
			return nil, fmt.Errorf("isolated worker readiness: %w", ready.Err())
		case <-ticker.C:
			if _, err = os.Stat(socket); err != nil || owner.VerifyListener() != nil {
				continue
			}
			if ok, err := activityedge.ControlSocketSupportsWhisperInference(ready, control, owner.Edge); err != nil || !ok {
				continue
			}
			defer func() { signals <- syscall.SIGTERM; <-done }()
			cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", owner.Worker.PID))
			if err != nil || !slices.Equal(strings.Split(strings.TrimSuffix(string(cmdline), "\x00"), "\x00"), native.Args) {
				return nil, errors.New("native Whisper process does not match CPU launch")
			}
			return capture(CPUWorker{Client: activityedge.NewWhisperInferenceClient(dir), Owner: owner, Startup: time.Since(start)})
		}
	}
}

func stop(c *exec.Cmd) {
	_ = c.Process.Kill()
	_ = c.Wait()
}
