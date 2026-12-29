package apppackage

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	repocontract "github.com/vrooli/repo-contract-go"
)

// trial is an app that is tried, and all that it may see of this computer.
type trial struct {
	home, root, tree string
	// node is the folder of this computer that Node is lent from, if it is.
	node string
}

// Present a normal home inside the sandbox. A temporary path would trigger
// durable-storage checks. A fixed account name could hide the builder's CLI
// or the Node runtime when that account is also the builder.
func (t trial) userHome() string { return filepath.Join("/home", filepath.Base(t.home)) }

// Both the empty checkout and the unpacked app are children of the trial home.
func (t trial) inside(folder string) string {
	return filepath.Join(t.userHome(), filepath.Base(folder))
}

// program starts the app, says how that went, and stops it when it is told to.
// The command to try and the app and its folder are its arguments.
const program = `"$0" scenario start "$1" --path "$2" >"$HOME/start.log" 2>&1 3>&-; echo $? >&3
read -r go; exec "$0" scenario stop "$1" >"$HOME/stop.log" 2>&1 3>&-`

// closedOff tries an app away from the builder's files, running services and
// desktop session. Its home and temporary storage are private. The entire
// process tree ends with this call, even if the caller is killed.
func (r StartRequest) closedOff(ctx context.Context, t trial) error {
	if runtime.GOOS != "linux" {
		return errors.New("on macOS and Windows Vrooli cannot yet keep an app away from your keys while it is tried, so it is not started here; make the package for Linux on a Linux computer, the one for this system has to wait")
	}
	sandbox, err := exec.LookPath("bwrap")
	if err != nil {
		return errors.New("to try an app without giving it the keys of this computer, bubblewrap is needed; install that first")
	}
	args, err := t.walls(r.Binary, r.Root)
	if err != nil {
		return err
	}
	env, err := privateEnv(t.userHome(), t.inside(t.root), t.root)
	if err != nil {
		return err
	}
	starting, done := context.WithTimeout(ctx, startLimit+stopLimit)
	defer done()
	command := exec.CommandContext(starting, sandbox, append(args, "/bin/sh", "-c", program, r.Binary, r.App.Slug, t.inside(t.tree))...)
	command.Env = env
	said, says, err := os.Pipe()
	if err != nil {
		return err
	}
	defer said.Close()
	command.ExtraFiles = []*os.File{says}
	stop, err := command.StdinPipe()
	if err != nil {
		return errors.Join(err, says.Close())
	}
	var complaint strings.Builder
	command.Stderr = &complaint
	if err := command.Start(); err != nil {
		_ = says.Close()
		_ = stop.Close()
		return err
	}
	_ = says.Close()
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(said).ReadString('\n')
		answer <- strings.TrimSpace(line)
	}()
	var startErr error
	var noAnswer bool
	limited, cancel := context.WithTimeout(starting, startLimit)
	defer cancel()
	select {
	case code := <-answer:
		switch code {
		case "0":
			startErr = r.running(limited, t.home, t.said("start.log"))
		case "":
			noAnswer = true
		default:
			startErr = fmt.Errorf("start: %s", t.said("start.log"))
		}
	case <-limited.Done():
		// The sandbox ends, and whatever runs in it.
		done()
		startErr = fmt.Errorf("start took too long: %s", t.said("start.log"))
	}
	_ = stop.Close()
	// Wait joins the goroutine copying stderr before we read its buffer.
	waitErr := command.Wait()
	if noAnswer {
		return fmt.Errorf("the trial did not begin: %s", strings.TrimSpace(complaint.String()))
	}
	if waitErr != nil && startErr == nil {
		return fmt.Errorf("stop: %s", t.said("stop.log"))
	}
	return startErr
}

// Start from an empty filesystem. A read-only mount of the host or source tree
// still makes private files readable, including ones outside the caller's HOME.
func (t trial) walls(binary, shared string) ([]string, error) {
	contract, err := repocontract.LoadDefault(t.root)
	if err != nil {
		return nil, err
	}
	bin, err := contract.RuntimeHomeEntry(t.userHome(), repocontract.HomeKeyBin)
	if err != nil {
		return nil, err
	}
	hosts := filepath.Join(t.home, "hosts")
	if err := os.WriteFile(hosts, []byte("127.0.0.1 localhost\n::1 localhost\n"), 0o600); err != nil {
		return nil, err
	}
	args := []string{
		"--die-with-parent", "--new-session", "--unshare-pid", "--unshare-net", "--unshare-ipc",
		"--dev", "/dev", "--proc", "/proc", "--dir", "/tmp", "--dir", "/run",
		"--ro-bind", "/bin/sh", "/bin/sh", "--ro-bind", hosts, "/etc/hosts",
		"--ro-bind", binary, binary, "--bind", t.home, t.userHome(), "--dir", t.userHome() + "/tmp",
	}
	// Native binaries and Node need the loader and shared libraries. A package
	// has to bring everything else it runs, including its own page server.
	for _, path := range []string{"/lib", "/lib64", "/usr/lib", "/usr/lib64", "/etc/ld.so.cache", "/usr/share/zoneinfo", "/etc/localtime"} {
		args = append(args, "--ro-bind-try", path, path)
	}
	// EmptyVrooli links the shared sources. Satisfy only the markers used for
	// root discovery, with empty directories in place of the source trees.
	markers := contract.RootMarkers()
	for _, name := range markers.RequiredDirs {
		args = append(args, "--dir", filepath.Join(shared, name))
	}
	for _, name := range markers.RequiredFiles {
		path := filepath.Join(shared, name)
		args = append(args, "--ro-bind-try", path, path)
	}
	if t.node != "" {
		real, err := filepath.EvalSymlinks(t.node)
		if err != nil {
			return nil, err
		}
		args = append(args, "--ro-bind", real, t.node)
	}
	// Only what Vrooli brings is found by its name. What this computer has besides
	// would hide what a person's computer lacks.
	return append(args, "--remount-ro", "/", "--setenv", "PATH", bin.AbsPath, "--setenv", "TMPDIR", t.userHome()+"/tmp", "--unsetenv", "GOENV", "--chdir", t.inside(t.root)), nil
}

// said is the end of what a step wrote down.
func (t trial) said(name string) string {
	root, err := os.OpenRoot(t.home)
	if err != nil {
		return ""
	}
	defer root.Close()
	// A trial controls its log path. Replacing the file with a pipe must
	// never block the caller after a timeout.
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ""
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	const limit = 2000
	output, _ := io.ReadAll(io.NewSectionReader(file, max(0, info.Size()-limit), limit))
	return strings.TrimSpace(string(output))
}
