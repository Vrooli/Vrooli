package androidsdk

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/platform-go/substrate"
)

var (
	errAVDUnknown         = errors.New("configured Android virtual device not found")
	errAVDBusy            = errors.New("another Android emulator lifecycle operation is in progress")
	avdNamePattern        = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,79}$`)
	emulatorSerialPattern = regexp.MustCompile(`^emulator-[0-9]{4}$`)
)

type avdProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	path string
}

type avdReady struct {
	Profile string `json:"profile"`
	Serial  string `json:"serial"`
	// Plan is the machine-derived launch decision this boot used. It travels
	// with the receipt so a caller can record why these flags were chosen. It is
	// a pointer so avdReady stays comparable for a reused-emulator check.
	Plan *substrate.LaunchPlan `json:"plan,omitempty"`
}

// ExitCode is part of the lifecycle CLI contract. Internal diagnostics remain
// on stderr and need not be parsed by callers.
func ExitCode(err error) int {
	switch {
	case errors.Is(err, errAVDUnknown):
		return 3
	case errors.Is(err, errAVDBusy):
		return 4
	default:
		return 1
	}
}

func runAVD(ctx context.Context, verb string, args []string) error {
	flags := flag.NewFlagSet(verb, flag.ContinueOnError)
	jsonOutput := flags.Bool("json", false, "write a JSON result")
	timeout := 180 * time.Second
	if verb == "avd-start" {
		flags.DurationVar(&timeout, "timeout", timeout, "maximum time to wait for emulator boot")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || timeout <= 0 || timeout > 5*time.Minute {
		return errors.New("invalid emulator lifecycle arguments")
	}
	layout, err := currentLayout()
	if err != nil {
		return err
	}
	if verb != "avd-stop" {
		if ready, reason := guestSubstrateReady(); !ready {
			return fmt.Errorf("Android guest substrate unavailable: %s", reason)
		}
	}
	if verb == "avd-list" {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		profiles, err := layout.avdProfiles(ctx)
		if err != nil {
			return err
		}
		if *jsonOutput {
			return json.NewEncoder(os.Stdout).Encode(struct {
				Emulators []avdProfile `json:"emulators"`
			}{profiles})
		}
		for _, profile := range profiles {
			fmt.Println(profile.ID)
		}
		return nil
	}

	name := os.Getenv("AVD_NAME")
	if (name != "" || verb == "avd-start") && !avdNamePattern.MatchString(name) {
		return errAVDUnknown
	}
	runtimeDir, err := layout.avdRuntimeDir()
	if err != nil {
		return err
	}
	unlock, err := lockAVD(filepath.Join(runtimeDir, "lifecycle.lock"))
	if err != nil {
		return err
	}
	defer unlock()

	if verb == "avd-stop" {
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		if _, err := avdADBServerPort(); err != nil {
			return err
		}
		return layout.stopAVD(ctx, name)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ready, err := layout.startAVD(ctx, runtimeDir, name)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(os.Stdout).Encode(ready)
	}
	fmt.Println("avd ready:", ready.Profile, ready.Serial)
	return nil
}

func (layout sdkLayout) emulatorPath() string {
	return filepath.Join(layout.SDKRoot, "emulator", executable("emulator"))
}

func (layout sdkLayout) avdProfiles(ctx context.Context) ([]avdProfile, error) {
	output, err := layout.sdkOutput(ctx, filepath.Join(layout.CmdlineTools, "bin", executable("avdmanager")), "list", "avd")
	if err != nil {
		return nil, err
	}
	// Valid entries include the resolved data path. Broken entries are
	// reported separately and must not appear in the start picker.
	profiles := make([]avdProfile, 0)
	var name string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "could not be loaded") {
			break
		}
		if value, ok := strings.CutPrefix(line, "Name:"); ok {
			name = strings.TrimSpace(value)
		}
		if value, ok := strings.CutPrefix(line, "Path:"); ok {
			path := strings.TrimSpace(value)
			if avdNamePattern.MatchString(name) && filepath.IsAbs(path) {
				profiles = append(profiles, avdProfile{ID: name, Name: name, path: filepath.Clean(path)})
			}
			name = ""
		}
	}
	slices.SortFunc(profiles, func(a, b avdProfile) int { return strings.Compare(a.ID, b.ID) })
	return profiles, nil
}

func (layout sdkLayout) avdRuntimeDir() (string, error) {
	directory := filepath.Join(layout.Root, "avd")
	if avdHome := os.Getenv("ANDROID_AVD_HOME"); avdHome != "" {
		directory = filepath.Join(avdHome, ".vrooli-runtime")
	}
	return directory, os.MkdirAll(directory, 0o700)
}

func (layout sdkLayout) sdkOutput(ctx context.Context, path string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = sdkEnvironment(layout)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("%s %s: %s: %w", filepath.Base(path), strings.Join(args, " "), strings.TrimSpace(string(exit.Stderr)), err)
		}
		return "", err
	}
	return string(out), nil
}

func (layout sdkLayout) adb(ctx context.Context, args ...string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return layout.sdkOutput(probeCtx, filepath.Join(layout.PlatformTools, executable("adb")), args...)
}

func (layout sdkLayout) runningAVDs(ctx context.Context) ([]avdReady, error) {
	devices, err := layout.adb(ctx, "devices")
	if err != nil {
		return nil, err
	}
	running := make([]avdReady, 0)
	for _, line := range strings.Split(devices, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && emulatorSerialPattern.MatchString(fields[0]) {
			name, err := layout.avdAt(ctx, fields[0])
			if err == nil {
				running = append(running, avdReady{Profile: name, Serial: fields[0]})
			}
		}
	}
	return running, ctx.Err()
}

func (layout sdkLayout) avdAt(ctx context.Context, serial string) (string, error) {
	name, err := layout.avdConsoleValue(ctx, serial, "name")
	if err != nil || !avdNamePattern.MatchString(name) {
		return "", fmt.Errorf("could not verify emulator identity at %s", serial)
	}
	return name, nil
}

func (layout sdkLayout) avdConsoleValue(ctx context.Context, serial, field string) (string, error) {
	result, err := layout.adb(ctx, "-s", serial, "emu", "avd", field)
	if err != nil {
		return "", err
	}
	value, status, found := strings.Cut(strings.TrimSpace(result), "\n")
	if !found || strings.TrimSpace(status) != "OK" {
		return "", fmt.Errorf("ADB did not verify emulator %s at %s", field, serial)
	}
	return strings.TrimSuffix(value, "\r"), nil
}

func sameAVDPath(loaded, configured string) bool {
	if !filepath.IsAbs(loaded) || !filepath.IsAbs(configured) {
		return false
	}
	if filepath.Clean(loaded) == filepath.Clean(configured) {
		return true
	}
	left, leftErr := os.Stat(loaded)
	right, rightErr := os.Stat(configured)
	return leftErr == nil && rightErr == nil && os.SameFile(left, right)
}

func (layout sdkLayout) stopAVD(ctx context.Context, name string) error {
	running, err := layout.runningAVDs(ctx)
	if err != nil {
		return err
	}
	selector := os.Getenv("ANDROID_SERIAL")
	var matching []avdReady
	for _, avd := range running {
		if (name == "" || avd.Profile == name) && (name != "" || selector == "" || avd.Serial == selector) {
			matching = append(matching, avd)
		}
	}
	if len(matching) != 1 {
		return fmt.Errorf("expected one matching running emulator, found %d; select one with AVD_NAME", len(matching))
	}
	selected := matching[0]
	actual, err := layout.avdAt(ctx, selected.Serial)
	if err != nil || actual != selected.Profile {
		return errors.New("emulator identity changed before stop")
	}
	if name != "" {
		profile, err := layout.configuredAVD(ctx, name)
		if err != nil {
			return err
		}
		path, err := layout.avdConsoleValue(ctx, selected.Serial, "path")
		if err != nil || !sameAVDPath(path, profile.path) {
			return errors.New("running emulator does not belong to the configured profile")
		}
	}
	_, err = layout.adb(ctx, "-s", selected.Serial, "emu", "kill")
	return err
}

func (layout sdkLayout) configuredAVD(ctx context.Context, name string) (avdProfile, error) {
	profiles, err := layout.avdProfiles(ctx)
	if err != nil {
		return avdProfile{}, err
	}
	index := slices.IndexFunc(profiles, func(profile avdProfile) bool { return profile.ID == name })
	if index < 0 {
		return avdProfile{}, errAVDUnknown
	}
	if index+1 < len(profiles) && profiles[index+1].ID == name {
		return avdProfile{}, fmt.Errorf("more than one configured profile is named %s", name)
	}
	return profiles[index], nil
}

func (layout sdkLayout) startAVD(ctx context.Context, runtimeDir, name string) (avdReady, error) {
	profile, err := layout.configuredAVD(ctx, name)
	if err != nil {
		return avdReady{}, err
	}
	serverPort, err := avdADBServerPort()
	if err != nil {
		return avdReady{}, err
	}
	running, err := layout.runningAVDs(ctx)
	if err != nil {
		return avdReady{}, err
	}
	var serial string
	for _, avd := range running {
		if avd.Profile == name {
			if serial != "" {
				return avdReady{}, fmt.Errorf("multiple running emulators match %s", name)
			}
			serial = avd.Serial
		}
	}
	if serial != "" {
		return layout.awaitAVD(ctx, profile, serial, nil)
	}
	ready, _, err := layout.launchAVD(ctx, runtimeDir, profile, serverPort, false)
	return ready, err
}

type avdProcess struct {
	process  *os.Process
	exited   <-chan struct{}
	stopTree func()
}

func newAVDProcess(process *os.Process, exited <-chan struct{}, owned bool) (*avdProcess, error) {
	p := &avdProcess{process: process, exited: exited}
	if owned {
		stopTree, err := attachProcessTree(process)
		if err != nil {
			return nil, err
		}
		p.stopTree = stopTree
	}
	return p, nil
}

func (p *avdProcess) stop() {
	if p == nil {
		return
	}
	if p.stopTree != nil {
		p.stopTree()
		p.stopTree = nil
	}
	_ = p.process.Kill()
	<-p.exited
}

// envPositiveInt reads a positive integer override, returning 0 (meaning
// "derive from the machine") for an empty or invalid value rather than failing.
func envPositiveInt(name string) int {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return 0
	}
	number, err := strconv.Atoi(value)
	if err != nil || number <= 0 {
		return 0
	}
	return number
}

func (layout sdkLayout) launchAVD(ctx context.Context, runtimeDir string, profile avdProfile, serverPort string, owned bool) (avdReady, *avdProcess, error) {
	name := profile.ID
	port, releasePort, err := reserveAVDPort(runtimeDir, layout.AVDHome != "")
	if err != nil {
		return avdReady{}, nil, err
	}
	defer releasePort()
	serial := fmt.Sprintf("emulator-%d", port)
	logDir := runtimeDir
	if layout.AVDHome != "" {
		logDir = layout.AVDHome
	}
	logPath := filepath.Join(logDir, name+".log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return avdReady{}, nil, err
	}
	defer logFile.Close()
	// The guest is a headless, hardware-accelerated Android runtime. Its launch
	// is derived from the machine profile rather than hard-coded: the software
	// renderer (correct for a headless guest with no host GPU surface), the
	// hardware accelerator the machine actually offers, and a core/memory budget
	// scaled to this host. An operator can force any field through the
	// ANDROID_EMULATOR_* overrides.
	plan := guestLaunchPlan()
	args := []string{
		"-avd", name, "-port", strconv.Itoa(port), "-no-snapshot", "-no-audio", "-no-boot-anim",
		"-gpu", string(plan.GPU), "-accel", string(plan.Accel), "-cores", strconv.Itoa(plan.Cores), "-memory", strconv.Itoa(plan.MemoryMB),
	}
	if plan.Headless {
		args = append(args, "-no-window")
	}
	cmd := exec.Command(layout.emulatorPath(), args...)
	cmd.Env = append(sdkEnvironment(layout), "ANDROID_ADB_SERVER_PORT="+serverPort)
	cmd.SysProcAttr = androidSDKDetachedProcessAttrs()
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := ctx.Err(); err != nil {
		return avdReady{}, nil, err
	}
	if err := cmd.Start(); err != nil {
		return avdReady{}, nil, fmt.Errorf("start %s: %w", name, err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	process, err := newAVDProcess(cmd.Process, exited, owned)
	if err != nil {
		_ = cmd.Process.Kill()
		<-exited
		return avdReady{}, nil, fmt.Errorf("own %s process tree: %w", name, err)
	}
	ready, err := layout.awaitAVD(ctx, profile, serial, exited)
	if err != nil {
		// Kill only the process tree we launched. A reused console port must
		// not let a failed boot stop a different emulator.
		process.stop()
		return avdReady{}, nil, fmt.Errorf("%w (see %s)", err, logPath)
	}
	ready.Plan = &plan
	return ready, process, nil
}

// guestLaunchPlan derives the launch decision from this host's guest substrate
// and machine profile. The emulator itself supports KVM, WHPX and HVF, so the
// plan never hard-codes a Linux accelerator.
func guestLaunchPlan() substrate.LaunchPlan {
	return substrate.PlanLaunch(substrate.GuestKind(), substrate.CurrentMachine(), substrate.LaunchOptions{
		Headless: true,
		Accel:    substrate.AccelMode(strings.TrimSpace(os.Getenv("ANDROID_EMULATOR_ACCEL"))),
		GPU:      substrate.GPUMode(strings.TrimSpace(os.Getenv("ANDROID_EMULATOR_GPU"))),
		Cores:    envPositiveInt("ANDROID_EMULATOR_CORES"),
		MemoryMB: envPositiveInt("ANDROID_EMULATOR_MEMORY_MB"),
	})
}

func (layout sdkLayout) awaitAVD(ctx context.Context, profile avdProfile, serial string, exited <-chan struct{}) (avdReady, error) {
	name := profile.ID
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		boot, bootErr := layout.adb(ctx, "-s", serial, "shell", "getprop", "sys.boot_completed")
		if bootErr == nil && strings.TrimSpace(boot) == "1" {
			actual, identityErr := layout.avdAt(ctx, serial)
			if identityErr == nil && actual != name {
				return avdReady{}, fmt.Errorf("%s belongs to a different virtual device", serial)
			}
			path, pathErr := layout.avdConsoleValue(ctx, serial, "path")
			if pathErr == nil && !sameAVDPath(path, profile.path) {
				return avdReady{}, fmt.Errorf("%s has a different configured virtual-device path", serial)
			}
			if identityErr == nil && pathErr == nil && ctx.Err() == nil {
				select {
				case <-exited:
					return avdReady{}, fmt.Errorf("emulator %s exited during startup", name)
				default:
					return avdReady{Profile: name, Serial: serial}, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return avdReady{}, fmt.Errorf("waiting for emulator %s to boot: %w", name, ctx.Err())
		case <-exited:
			return avdReady{}, fmt.Errorf("emulator %s exited during startup", name)
		case <-tick.C:
		}
	}
}

// Hold only the selected port pair between the availability check and
// verified startup. A clean guest has no shared profile state to lock, so
// another guest can boot independently without racing for the same port.
func reserveAVDPort(runtimeDir string, isolated bool) (int, func(), error) {
	first, last := 5554, 5584
	if isolated {
		// Keep the guest outside the default ADB server's auto-scan range.
		first, last = 5586, 5680
	} else if exact := os.Getenv("ANDROID_EMULATOR_CONSOLE_PORT"); exact != "" {
		port, err := strconv.Atoi(exact)
		if err != nil || port%2 != 0 || port < 5554 || port > 5680 {
			return 0, nil, errors.New("ANDROID_EMULATOR_CONSOLE_PORT must be an even Android emulator port (5554–5680)")
		}
		first, last = port, port
	}
	for port := first; port <= last; port += 2 {
		release, err := lockAVD(filepath.Join(runtimeDir, fmt.Sprintf("console-%d.lock", port)))
		if errors.Is(err, errAVDBusy) {
			continue
		}
		if err != nil {
			return 0, nil, err
		}
		console, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			release()
			continue
		}
		transport, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port+1))
		_ = console.Close()
		if err == nil {
			_ = transport.Close()
			return port, release, nil
		}
		release()
	}
	return 0, nil, errors.New("no free Android emulator port pair")
}

func avdADBServerPort() (string, error) {
	port := os.Getenv("ANDROID_ADB_SERVER_PORT")
	host := os.Getenv("ANDROID_ADB_SERVER_ADDRESS")
	if socket := os.Getenv("ADB_SERVER_SOCKET"); socket != "" {
		if !strings.HasPrefix(socket, "tcp:") {
			return "", errors.New("AVD launch requires a local TCP ADB server")
		}
		var err error
		host, port, err = net.SplitHostPort(strings.TrimPrefix(socket, "tcp:"))
		if err != nil {
			return "", fmt.Errorf("invalid local ADB server socket: %w", err)
		}
	}
	if host != "" && host != "127.0.0.1" && host != "localhost" {
		return "", errors.New("AVD launch requires a loopback ADB server")
	}
	if port == "" {
		return "5037", nil
	}
	number, err := strconv.Atoi(port)
	if err != nil || number <= 0 || number > 65535 {
		return "", errors.New("invalid local ADB server port")
	}
	if number != 5037 {
		conn, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", port), time.Second)
		if err != nil {
			return "", errors.New("configured private ADB server is not running")
		}
		_ = conn.Close()
	}
	return port, nil
}
