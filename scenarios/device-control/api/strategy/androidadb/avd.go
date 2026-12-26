package androidadb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const avdIdentityPrefix = "emulator-avd-"

type avdObservation struct {
	identity, name, version string
}

// ADB presents emulator-<port> as a serial. The console provides the profile
// path, and Android provides an installation ID that changes when its data is
// wiped. Hash both so copied profiles and fresh installs have distinct owners.
func observeAVD(ctx context.Context, runner Runner, fields []string) (avdObservation, string, bool) {
	if len(fields) < 2 || fields[1] != "device" || !strings.HasPrefix(fields[0], "emulator-") {
		return avdObservation{}, "", false
	}
	guest := runnerGuest(runner)
	if guest != nil && fields[0] != guest.serial {
		return avdObservation{}, "", false
	}
	var transport string
	for _, field := range fields[2:] {
		if value, ok := strings.CutPrefix(field, "transport_id:"); ok {
			if number, err := strconv.ParseUint(value, 10, 64); err == nil && number != 0 {
				transport = value
			}
			break
		}
	}
	if transport == "" {
		return avdObservation{}, "", false
	}
	// The console command selects its loopback socket by serial. Guest commands
	// select the ADB connection by its transport ID.
	pathOutput, err := runner.Run(ctx, "adb", "-s", fields[0], "emu", "avd", "path")
	if err != nil {
		return avdObservation{}, "", false
	}
	path, status, ok := strings.Cut(strings.TrimSpace(string(pathOutput)), "\n")
	path = strings.TrimSuffix(path, "\r")
	if !ok || strings.TrimSpace(status) != "OK" || !filepath.IsAbs(path) {
		return avdObservation{}, "", false
	}
	properties, err := runner.Run(ctx, "adb", "-t", transport, "shell", "getprop ro.boot.qemu.avd_name; getprop ro.build.version.release; settings --user 0 get secure android_id")
	if err != nil {
		return avdObservation{}, "", false
	}
	values := strings.Split(strings.TrimSpace(string(properties)), "\n")
	if len(values) != 3 {
		return avdObservation{}, "", false
	}
	name, version, installation := strings.TrimSpace(values[0]), strings.TrimSpace(values[1]), strings.TrimSpace(values[2])
	if id, err := strconv.ParseUint(installation, 16, 64); name == "" || err != nil || id == 0 {
		return avdObservation{}, "", false
	}
	digest := sha256.Sum256([]byte(filepath.Clean(path) + "\x00" + strings.ToLower(installation)))
	identity := avdIdentityPrefix + hex.EncodeToString(digest[:16])
	if guest != nil && !guest.bind(name, path, identity, transport) {
		return avdObservation{}, "", false
	}
	return avdObservation{identity: identity, name: name, version: version}, transport, true
}

func runnerGuest(r Runner) *guestConnection {
	command, _ := r.(commandRunner)
	return command.guest
}

// avdRunner verifies the durable identity before selecting a live transport.
// adb -t pins commands to a connection so replacement at the same console port
// cannot inherit work selected for the previous connection.
type avdRunner struct {
	Runner
	identity        string
	pinnedTransport string
}

func (r avdRunner) transport(ctx context.Context) (string, error) {
	if r.pinnedTransport != "" {
		return r.pinnedTransport, nil
	}
	if guest := runnerGuest(r.Runner); guest != nil {
		bound := guest.bound.Load()
		if bound == nil || bound.identity != r.identity {
			return "", fmt.Errorf("temporary Android guest identity is not verified")
		}
		return bound.transport, nil
	}
	out, err := r.Runner.Run(ctx, "adb", "devices", "-l")
	if err != nil {
		return "", fmt.Errorf("list AVD transports: %w", err)
	}
	var matched string
	for _, line := range strings.Split(string(out), "\n") {
		avd, transport, ok := observeAVD(ctx, r.Runner, strings.Fields(line))
		if ok && avd.identity == r.identity {
			if matched != "" {
				return "", fmt.Errorf("Android emulator identity matched multiple transports")
			}
			matched = transport
		}
	}
	if matched == "" {
		return "", fmt.Errorf("Android emulator identity is offline or unverified")
	}
	return matched, nil
}

func (r avdRunner) stream(ctx context.Context, name string, args ...string) (*exec.Cmd, error) {
	selected, err := r.selectArgs(ctx, name, args)
	if err != nil {
		return nil, err
	}
	runner, ok := r.Runner.(streamingRunner)
	if !ok {
		return nil, ErrWorkspaceLiveCaptureUnavailable
	}
	return runner.stream(ctx, name, selected...)
}

func (r avdRunner) selectArgs(ctx context.Context, name string, args []string) ([]string, error) {
	if name != "adb" || len(args) < 3 || args[0] != "-s" || args[1] != r.identity {
		return nil, fmt.Errorf("Android emulator requires a device-scoped ADB command")
	}
	transport, err := r.transport(ctx)
	if err != nil {
		return nil, err
	}
	return append([]string{"-t", transport}, args[2:]...), nil
}

func (r avdRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	selected, err := r.selectArgs(ctx, name, args)
	if err != nil {
		return nil, err
	}
	return r.Runner.Run(ctx, name, selected...)
}

func (r avdRunner) RunBounded(ctx context.Context, name string, maxBytes int, args ...string) ([]byte, error) {
	selected, err := r.selectArgs(ctx, name, args)
	if err != nil {
		return nil, err
	}
	if bounded, ok := r.Runner.(boundedRunner); ok {
		return bounded.RunBounded(ctx, name, maxBytes, selected...)
	}
	out, err := r.Runner.Run(ctx, name, selected...)
	if len(out) > maxBytes {
		return nil, fmt.Errorf("command output exceeded configured limit")
	}
	return out, err
}

func (r avdRunner) Start(name string, args ...string) (Process, error) {
	runner, ok := r.Runner.(ProcessRunner)
	if !ok {
		return nil, fmt.Errorf("Android emulator requires a process-capable runner")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	selected, err := r.selectArgs(ctx, name, args)
	if err != nil {
		return nil, err
	}
	return runner.Start(name, selected...)
}

func (r avdRunner) createReverseTCP(ctx context.Context, selector string, devicePort, hostPort int) error {
	if selector != r.identity {
		return fmt.Errorf("reverse TCP requires the selected Android emulator identity")
	}
	runner, ok := r.Runner.(interface {
		createReverseTCPOnTransport(context.Context, string, int, int) error
	})
	if !ok {
		return fmt.Errorf("reverse TCP requires the owner protocol client")
	}
	transport, err := r.transport(ctx)
	if err != nil {
		return err
	}
	return runner.createReverseTCPOnTransport(ctx, "host:transport-id:"+transport, devicePort, hostPort)
}
