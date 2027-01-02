package androidsdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/platform-go/substrate"
)

// A session always boots a fresh guest. Its parent owns the stdin pipe. Even
// if that parent crashes, EOF terminates only this child and retires its AVD.
func runAVDSession(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	check := len(args) == 2 && args[0] == "--check" && args[1] == "--json"
	if !check && (len(args) != 1 || args[0] != "--json") {
		return errors.New("use avd-session --json with an open control pipe")
	}
	// The host requirement is the shared substrate model's decision, not an
	// operating-system switch: the host must define a guest substrate and the
	// probe must find its hypervisor present. A runtime that is not implemented
	// for that substrate yet fails closed here with its own reason, so
	// availability never overstates the launch.
	if reason := guestSubstrateUnavailable(); reason != "" {
		if check {
			return reportSessionAvailability(out, reason)
		}
		return fmt.Errorf("the Android guest requires a hardware virtualisation substrate: %s", reason)
	}
	if reason := guestRuntimeUnavailable(); reason != "" {
		if check {
			return reportSessionAvailability(out, reason)
		}
		return fmt.Errorf("the Android guest runtime is not implemented on this host yet: %s", reason)
	}
	layout, err := currentLayout()
	if err != nil {
		return err
	}
	plan, err := installPlan()
	if err != nil {
		return err
	}
	if check {
		return reportSessionAvailability(out, layout.sessionUnavailable(plan.SystemImage))
	}
	drain, err := ownGuestChildren()
	if err != nil {
		return err
	}
	return layout.avdSession(ctx, plan.SystemImage, in, out, startGuestADB, drain)
}

// guestRuntimeUnavailable reports whether this host's guest substrate has an
// implemented isolated runtime. Linux KVM, Windows WHPX and macOS HVF all use
// the same Android emulator session path now; only an unknown substrate lacks
// a runtime.
func guestRuntimeUnavailable() string {
	switch substrate.GuestKind() {
	case substrate.LinuxKVM, substrate.WindowsWHPX, substrate.MacOSHVF:
		return ""
	default:
		return "android_guest_runtime_unimplemented"
	}
}

// guestSubstrateUnavailable reports why this host cannot host an isolated
// guest, or "" when the substrate prerequisite is met. The platform set and the
// host mapping come from the shared substrate model, so this resource never
// repeats an operating-system switch.
func guestSubstrateUnavailable() string {
	kind, present := substrate.GuestOnHost()
	switch {
	case kind == "":
		return "android_host_substrate_unavailable"
	case present:
		return ""
	}
	switch kind {
	case substrate.LinuxKVM:
		return "android_kvm_unavailable"
	case substrate.WindowsWHPX:
		return "android_whpx_unavailable"
	case substrate.MacOSHVF:
		return "android_hvf_unavailable"
	default:
		return "android_host_substrate_unavailable"
	}
}

// Inspect only the tools and image required by a fresh local session. Never
// enumerate operator profiles, start ADB or create a profile for inventory.
func reportSessionAvailability(out io.Writer, reason string) error {
	return json.NewEncoder(out).Encode(struct {
		Available bool   `json:"available"`
		Reason    string `json:"reason,omitempty"`
	}{reason == "", reason})
}

func (layout sdkLayout) hasSessionImage(image string) bool {
	imageDir := filepath.Join(layout.SDKRoot, strings.ReplaceAll(image, ";", string(filepath.Separator)))
	info, err := os.Stat(filepath.Join(imageDir, "system.img"))
	return err == nil && info.Mode().IsRegular()
}

func (layout sdkLayout) sessionUnavailable(image string) string {
	if !layout.hasSessionImage(image) {
		return "android_image_unavailable"
	}
	for _, path := range []string{
		filepath.Join(layout.PlatformTools, executable("adb")),
		filepath.Join(layout.CmdlineTools, "bin", executable("avdmanager")),
		filepath.Join(layout.SDKRoot, "emulator", executable("emulator")),
	} {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return "android_sdk_unavailable"
		}
	}
	if _, err := os.Stat(filepath.Join(layout.JDKRoot, "bin", executable("java"))); err != nil {
		if _, err := exec.LookPath("java"); err != nil {
			return "android_sdk_unavailable"
		}
	}
	return ""
}

func (layout sdkLayout) avdSession(ctx context.Context, image string, in io.Reader, out io.Writer, startADB func(context.Context, sdkLayout) (*guestADB, error), drain func() error) (result error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		// This is a lifetime handle, never a command channel.
		var b [1]byte
		_, _ = in.Read(b[:])
		cancel()
	}()
	if !layout.hasSessionImage(image) {
		return errors.New("the local Android SDK system image is not installed")
	}
	runtimeDir, err := layout.avdRuntimeDir()
	if err != nil {
		return err
	}
	// Do not inherit or enumerate existing profiles. Create under an empty
	// private directory and never pass --force to avdmanager.
	home, err := os.MkdirTemp("", "agent-avd-")
	if err != nil {
		return err
	}
	defer func() {
		// launchAVD and the ADB owner have reaped their direct children first.
		result = errors.Join(result, drain(), os.RemoveAll(home))
	}()
	layout.AVDHome = home
	name := filepath.Base(home)
	profile := avdProfile{ID: name, Name: name, path: filepath.Join(home, name+".avd")}
	boot, finish := context.WithTimeout(ctx, 2*time.Minute)
	defer finish()
	if err := runSDKToolInput(boot, layout, "no\n", filepath.Join(layout.CmdlineTools, "bin", executable("avdmanager")), "create", "avd", "--name", name, "--package", image, "--path", profile.path); err != nil {
		return err
	}
	server, err := startADB(boot, layout)
	if err != nil {
		return err
	}
	defer server.stop()
	layout.SessionPort = server.port
	ready, process, err := layout.launchAVD(boot, runtimeDir, profile, server.port, true)
	finish()
	if err != nil {
		return err
	}
	defer process.stop()
	receipt := struct {
		avdReady
		ServerPort string `json:"server_port"`
		Home       string `json:"home"`
	}{ready, server.port, home}
	if err := json.NewEncoder(out).Encode(receipt); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return nil
	case <-server.exited:
		return errors.New("private ADB server exited")
	case <-process.exited:
		return errors.New("isolated Android emulator exited")
	}
}

type guestADB struct {
	port   string
	stop   func()
	exited <-chan struct{}
}

// Run the server in the foreground. Holding its process handle means a port
// collision or later reuse can never kill another ADB server.
func startGuestADB(ctx context.Context, layout sdkLayout) (*guestADB, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	if err := listener.Close(); err != nil {
		return nil, err
	}
	address := "127.0.0.1:" + port
	cmd := exec.Command(filepath.Join(layout.PlatformTools, executable("adb")), "-L", "tcp:"+port, "--one-device", "no-usb-"+filepath.Base(layout.AVDHome), "server", "nodaemon")
	cmd.Env = sdkEnvironment(layout)
	cmd.SysProcAttr = androidSDKDetachedProcessAttrs()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	process, err := newAVDProcess(cmd.Process, exited, true)
	if err != nil {
		_ = cmd.Process.Kill()
		<-exited
		return nil, err
	}
	deadline, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-deadline.Done():
			process.stop()
			return nil, deadline.Err()
		case <-exited:
			return nil, errors.New("private ADB server failed to start")
		case <-tick.C:
			if c, err := net.DialTimeout("tcp4", address, time.Second); err == nil {
				_ = c.Close()
				return &guestADB{port: port, stop: func() { process.stop() }, exited: exited}, nil
			}
		}
	}
}
