package apppackage

import (
	"context"
	"crypto/rand"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/wintrust"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"golang.org/x/sys/windows"
)

type sandboxInput struct {
	Entry     component.Entry `json:"entry"`
	Challenge int             `json:"challenge"`
	Canary    string          `json:"unshared_name"`
}

// A release worker uses a prepared, operator-selected host. Never discover
// the launcher on PATH or activate an OS feature in the background.
func (r StartRequest) tryWindowsDesktop(ctx context.Context, input string) error {
	if r.evidence == nil || r.sandboxCLI == "" {
		return errors.New("use vrooli-app-check --stage <folder> --windows-sandbox <absolute path to wsb.exe> on a prepared Windows 11 release worker")
	}
	version := windows.RtlGetVersion()
	cli := r.sandboxCLI
	locked, err := openSandboxClient(ctx, cli)
	if err != nil {
		return err
	}
	defer locked.Close()
	cliDigest, err := binaryfetch.DigestReaderContext(ctx, locked)
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	probe := filepath.Join(input, guestProgram)
	if err := copyChecker(self, probe); err != nil {
		return err
	}
	probeDigest, err := binaryfetch.FileDigestContext(ctx, probe)
	if err != nil {
		return err
	}
	var fresh [2]byte
	_, _ = rand.Read(fresh[:])
	spec := sandboxInput{Entry: r.Entry, Challenge: 0x4000 | int(binary.LittleEndian.Uint16(fresh[:])&0x3fff), Canary: "unshared-" + rand.Text()}
	// Inert sentinel outside the mapping. Never use real credentials.
	if err := os.WriteFile(filepath.Join(filepath.Dir(input), spec.Canary), []byte("private worker fixture"), 0600); err != nil {
		return err
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(input, guestReceipt), raw, 0600); err != nil {
		return err
	}
	configuration, err := sandboxPolicy(input)
	if err != nil {
		return err
	}
	id := sessionID()
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	run := func(ctx context.Context, args ...string) (int, string, error) {
		cmd := exec.CommandContext(ctx, cli, args...)
		cmd.Dir = system
		cmd.Env = []string{"PATH=" + system}
		for _, name := range []string{"SystemRoot", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "PROGRAMDATA", "TEMP", "TMP"} {
			if v := os.Getenv(name); v != "" {
				cmd.Env = append(cmd.Env, name+"="+v)
			}
		}
		cmd.WaitDelay = 3 * time.Second
		// The launcher reports a session ID for start and a JSON exit code
		// for exec. Keep both bounded and out of the package receipt.
		out := limitedBuffer{limit: 4096}
		if args[0] == "start" || args[0] == "exec" {
			cmd.Stdout = &out
		}
		err := cmd.Run()
		if ctx.Err() != nil {
			return -1, "", ctx.Err()
		}
		if out.overflow {
			return -1, "", errors.New("Windows Sandbox response exceeded its limit")
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), "", nil
		}
		return 0, out.builder.String(), err
	}
	if err := runSandbox(ctx, run, id, configuration, spec.Challenge); err != nil {
		return err
	}
	*r.evidence = component.WindowsIsolation{HostBuild: version.BuildNumber, CheckerSHA256: probeDigest, SandboxSHA256: cliDigest,
		ConfigurationSHA256: opaqueDigest(configuration), SessionSHA256: opaqueDigest(id)}
	return nil
}

func copyChecker(source, dest string) error {
	from, err := os.Open(source)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	return errors.Join(err, to.Close())
}

func sandboxHostFacts() (build uint32, nativeX64, known bool) {
	build = windows.RtlGetVersion().BuildNumber
	var process, native uint16
	if err := windows.IsWow64Process2(windows.CurrentProcess(), &process, &native); err != nil {
		return build, false, false
	}
	return build, process == 0 && native == pe.IMAGE_FILE_MACHINE_AMD64, true
}

func requireNativeSandboxHost() error {
	build, nativeX64, known := sandboxHostFacts()
	if build < 26100 {
		return errors.New("a prepared Windows 11 24H2 or later release worker is required")
	}
	if !known || !nativeX64 {
		return errors.New("an x64 Windows worker running the native checker is required")
	}
	return nil
}

func openSandboxClient(ctx context.Context, path string) (*os.File, error) {
	if err := requireNativeSandboxHost(); err != nil {
		return nil, err
	}
	return wintrust.OpenSandboxLauncher(ctx, path)
}

func (w *workerIdentity) inspectNative(ctx context.Context, cli string) error {
	w.HostBuild = windows.RtlGetVersion().BuildNumber
	file, err := openSandboxClient(ctx, cli)
	if err != nil {
		return err
	}
	defer file.Close()
	w.SandboxSHA256, err = binaryfetch.DigestReaderContext(ctx, file)
	return err
}
