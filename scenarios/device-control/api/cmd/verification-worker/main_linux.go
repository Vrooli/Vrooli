// Command verification-worker serves a private, single-slot checkout worker.
// It has no normal Device Control startup, interactive tools or UI entrypoint.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/vrooli/scenarios/compute-manager/workloads"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"golang.org/x/sys/unix"
)

func main() {
	unix.Umask(0o077)
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	if err := run(ctx, cancel); err != nil {
		fmt.Fprintln(os.Stderr, err)
		cancel()
		os.Exit(2)
	}
}

func run(ctx context.Context, cancel context.CancelFunc) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe == "/app/"+executable && len(os.Args) == 2 && os.Args[1] == "serve-isolated" {
		return serve(ctx)
	}
	root := filepath.Dir(exe)
	health := flag.String("deployment-health", "", "absolute supervised path to a current Scenario to Cloud deployment health observation")
	live := flag.String("live-capacity", "", "absolute supervised path to the current Scenario to Cloud rental and enrollment review")
	notices := flag.String("oscap-results", "", "OpenSCAP Ubuntu security notice XML measured on the selected target")
	inspect := flag.Bool("inspect-host", false, "measure the enrolled host without starting a listener")
	security := flag.String("check-security", "", "check builder security evidence for this worker without starting it")
	prepareOnly := flag.Bool("prepare", false, "emit canonical bytes for the external deployment authority")
	key := flag.String("public-key", "", "trusted deployment authority public key outside the release")
	signer := flag.String("key-id", "", "approved signer identity")
	digest := flag.String("sha256", "", "independently approved deployment manifest SHA-256")
	storage := flag.String("state", "", "absolute, private state directory dedicated to this worker")
	port := flag.Int("port", 0, "private IPv4 loopback port, zero selects an ephemeral port")
	flag.Parse()
	if filepath.Base(exe) != executable || flag.NArg() != 0 || *port < 0 || *port > 65535 {
		return errors.New("use the packaged verification-worker and its documented flags")
	}
	if *inspect {
		if *prepareOnly || *security != "" {
			return errors.New("choose only one review operation")
		}
		return inspectHost(*health, *notices)
	}
	if *security != "" {
		if *prepareOnly {
			return errors.New("choose --check-security or --prepare")
		}
		return checkSecurity(root, *security)
	}
	l, manifest, err := prepare(root)
	if err != nil {
		return err
	}
	if *prepareOnly {
		_, err = os.Stdout.Write(manifest)
		return err
	}
	if err := approve(root, *key, *signer, *digest, manifest); err != nil {
		return err
	}
	if strings.HasPrefix(filepath.Clean(*live), root+"/") {
		return errors.New("current capacity must come from outside the signed release")
	}
	if err := supervise(ctx, cancel, *health, *live, l); err != nil {
		return err
	}
	state, err := privateState(*storage, *digest)
	if err != nil {
		return err
	}
	defer state.Close()
	approved := hosts{}
	for _, origin := range l.Origins {
		approved[strings.TrimPrefix(origin, "https://")+":443"] = contract.HTTPSPin{}
	}
	return launchIsolated(ctx, root, filepath.Join(state.Name(), *digest), *port, l, approved.connect, "/etc/ssl/certs/ca-certificates.crt")
}

// A dedicated worker cannot outlive the supervisor that admitted it.
// Stdin is exclusively the liveness pipe. It carries no commands or keys.
func watchSupervisor(pipe *os.File, cancel context.CancelFunc) error {
	stat, err := pipe.Stat()
	if err != nil || stat.Mode()&os.ModeNamedPipe == 0 {
		return errors.New("worker requires an open supervisor pipe on stdin")
	}
	fd := []unix.PollFd{{Fd: int32(pipe.Fd()), Events: unix.POLLIN}}
	if n, err := unix.Poll(fd, 0); err != nil || n != 0 {
		return errors.New("supervisor pipe closed or received unexpected data")
	}
	go func() {
		var signal [1]byte
		_, _ = pipe.Read(signal[:])
		cancel()
	}()
	return nil
}

// Refuse unbounded or root launches. The reviewed workload owns the CPU
// and memory limits. This command never changes any host cgroup policy.
func checkLimits() error {
	nnp, err := unix.PrctlRetInt(unix.PR_GET_NO_NEW_PRIVS, 0, 0, 0, 0)
	if err != nil || nnp != 1 || os.Geteuid() == 0 {
		return errors.New("use an unprivileged service with NoNewPrivileges")
	}
	group, err := os.ReadFile("/proc/self/cgroup")
	name, ok := strings.CutPrefix(strings.TrimSpace(string(group)), "0::/")
	if err != nil || !ok || !filepath.IsLocal(name) {
		return errors.New("dedicated cgroup v2 limits are required")
	}
	control := func(nameOfFile string) string {
		b, _ := os.ReadFile(filepath.Join("/sys/fs/cgroup", name, nameOfFile))
		return strings.TrimSpace(string(b))
	}
	w := workloads.Verification()
	mem, _ := strconv.ParseUint(control("memory.max"), 10, 64)
	pids, _ := strconv.ParseUint(control("pids.max"), 10, 32)
	var quota, period uint64
	n, err := fmt.Sscan(control("cpu.max"), &quota, &period)
	if err != nil || n != 2 || quota == 0 || period == 0 || quota > uint64(w.CpuMillis)*period/1000 ||
		mem == 0 || mem > uint64(w.MemoryMib)<<20 || control("memory.swap.max") != "0" || pids == 0 || pids > 384 {
		return errors.New("dedicated worker requires bounded CPU, memory, tasks and disabled swap")
	}
	return nil
}

// The launcher already requires zero swap for the worker cgroup. Allow
// volatile tmpfs, or a separate, non-executable cryptsetup mapping. The
// supervisor owns the ephemeral key lifecycle and detaches after exit.
func protectedDevice(root *os.File) (uint64, error) {
	var stat unix.Stat_t
	var fs unix.Statfs_t
	fd := int(root.Fd())
	const flags = unix.ST_NODEV | unix.ST_NOSUID
	if unix.Fstat(fd, &stat) == nil && unix.Fstatfs(fd, &fs) == nil && fs.Flags&flags == flags {
		if fs.Type == unix.TMPFS_MAGIC {
			return stat.Dev, nil
		}
		if fs.Type == unix.EXT4_SUPER_MAGIC && fs.Flags&unix.ST_NOEXEC != 0 {
			path := fmt.Sprintf("/sys/dev/block/%d:%d/dm/uuid", unix.Major(stat.Dev), unix.Minor(stat.Dev))
			id, err := os.ReadFile(path)
			if err == nil && strings.HasPrefix(string(id), "CRYPT-PLAIN-") {
				return stat.Dev, nil
			}
		}
	}
	return 0, errors.New("private worker state requires nosuid,nodev tmpfs or a noexec cryptsetup scratch volume")
}

func privateState(root, digest string) (*os.File, error) {
	check := func(info os.FileInfo) bool {
		return info.IsDir() && info.Mode().Perm() == 0o700 && info.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
	}
	real, err := filepath.EvalSymlinks(root)
	initial, statErr := os.Lstat(root)
	if err != nil || !filepath.IsAbs(root) || real != root || statErr != nil || !check(initial) || !contract.ValidOwner(digest) {
		return nil, errors.New("state requires an owned, unlinked mode-0700 directory")
	}
	// Lock the entire state root before opening an approval subdirectory.
	// A different release cannot run alongside or inherit this database.
	lock, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	held := false
	defer func() {
		if !held {
			_ = lock.Close()
		}
	}()
	if unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return nil, errors.New("verification state in use")
	}
	if current, err := lock.Stat(); err != nil || !check(current) || !os.SameFile(initial, current) {
		return nil, errors.New("state directory changed during admission")
	}
	dev, err := protectedDevice(lock)
	if err != nil {
		return nil, err
	}
	prior, err := lock.ReadDir(2)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(prior) > 1 || (len(prior) == 1 && prior[0].Name() != digest) {
		return nil, errors.New("use an empty state directory or the original approved lease")
	}
	dir := filepath.Join(root, digest)
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !check(info) || info.Sys().(*syscall.Stat_t).Dev != dev {
		return nil, errors.New("unsafe verification state directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !privateFile(info) || info.Sys().(*syscall.Stat_t).Dev != dev || (entry.Name() != "checks.sqlite" && entry.Name() != "checks.sqlite-journal") {
			return nil, errors.New("unexpected file in private verification state")
		}
	}
	held = true
	return lock, nil
}

func privateFile(info os.FileInfo) bool {
	return info.Mode().IsRegular() && info.Mode().Perm()&0o077 == 0 &&
		info.Sys().(*syscall.Stat_t).Nlink == 1 && info.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}

func launchIsolated(ctx context.Context, root, state string, port int, l launch, connect connector, ca string) error {
	server, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return err
	}
	ingress, err := server.File()
	_ = server.Close()
	if err != nil {
		return err
	}
	defer ingress.Close()
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	client := os.NewFile(uintptr(pair[1]), "egress")
	defer client.Close()
	host, err := unixConn(os.NewFile(uintptr(pair[0]), "approved-origins"))
	if err != nil {
		return err
	}
	defer host.Close()
	settings, err := json.Marshal(l)
	if err != nil {
		return err
	}
	lifetime, stop := context.WithDeadline(ctx, l.Review.LeaseEndsAt)
	defer stop()
	go relay(lifetime, host, connect)
	// Only the mounted release assets, native dependencies and one fresh
	// private state root enter the namespace. Nested Chromium has a second,
	// narrower namespace without the state, ingress or egress descriptors.
	cmd := exec.CommandContext(lifetime, "/usr/bin/bwrap",
		"--unshare-all", "--unshare-user", "--die-with-parent", "--new-session", "--cap-drop", "ALL",
		"--ro-bind", filepath.Join(root, executable), "/app/"+executable,
		"--ro-bind", filepath.Join(root, assetDir), "/app/"+assetDir,
		"--ro-bind", "/usr/bin/bwrap", "/usr/bin/bwrap", "--ro-bind", "/usr/bin/prlimit", "/usr/bin/prlimit",
		"--ro-bind", "/usr/lib", "/usr/lib", "--ro-bind-try", "/usr/lib64", "/usr/lib64",
		"--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--ro-bind", "/etc/fonts", "/etc/fonts", "--ro-bind", "/usr/share/fonts", "/usr/share/fonts",
		"--ro-bind-try", "/usr/share/fontconfig", "/usr/share/fontconfig",
		"--ro-bind", ca, "/etc/ssl/certs/ca-certificates.crt",
		"--bind", state, "/state", "--proc", "/proc", "--dev", "/dev",
		"--size", "67108864", "--tmpfs", "/tmp", "--remount-ro", "/", "--chdir", "/tmp",
		"--clearenv", "--setenv", "HOME", "/tmp", "--setenv", "PATH", "/usr/bin", "--setenv", "GOMAXPROCS", "2",
		"--", "/app/"+executable, "serve-isolated")
	cmd.ExtraFiles = []*os.File{ingress, client}
	cmd.Env = []string{"PATH=/usr/bin"}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(settings), os.Stdout, os.Stderr
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = ingress.Close()
	_ = client.Close()
	if err := cmd.Wait(); err != nil && lifetime.Err() == nil {
		return err
	}
	return nil
}
