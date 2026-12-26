//go:build rehearsal && linux

package rehearsal

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"compute-manager/internal/provider/rentable"
)

// The rehearsal runs in a box made by bubblewrap: no network but its own
// loopback, an empty home, no environment, and no process that outlives it.
// Real providers and the live ~/.vrooli are not refused there, they are absent.
const (
	inside = "REHEARSAL_INSIDE"
	// realHome is where the person's own files would be, if the box leaked.
	realHome = "REHEARSAL_REAL_HOME"
	box      = "/rehearsal"
	bin      = box + "/bin"
	leftover = "compute-manager-rehearsal-"
	// prebuilt names a folder with every program in it, to skip building them.
	prebuilt = "REHEARSAL_PROGRAMS"
	// pictures names a folder for a picture of every page a story failed on.
	pictures = "REHEARSAL_PICTURES"
	// runs is who runs the rehearsal, until its box has been set up.
	runs = "REHEARSAL_RUNS_AS"
	// cloudflare is where api.cloudflare.com and every name server is in here.
	cloudflare = "127.0.0.53"
	// homeAddress is this computer's address in the network at home.
	homeAddress = "192.168.1.20"
	// withCourier is Compute Manager as it is once Bridge can carry a finished
	// program. The one people get refuses to rent for a task until then.
	withCourier = "compute-manager-api-courier"
	// hold is there while memory is short, and says why.
	hold = box + "/drive/hold"
)

// parts are the folders of this repository the programs read. All of them are
// read-only in the box.
var parts = []string{"go.mod", "cli/manifest.json", ".vrooli/repo-contract.json", ".vrooli/schemas", "packages", "scenarios/compute-manager", "scenarios/system-monitor", "scenarios/vrooli-bridge", "scenarios/scenario-authenticator", "scenarios/data-backup-manager", "scenarios/agent-manager", "scenarios/treasury", "scenarios/tunnel-manager", "resources/kopia"}

// system is what programs need from the computer. A missing one is left out.
var system = []string{"/usr", "/opt", "/etc/passwd", "/etc/group", "/etc/nsswitch.conf", "/etc/ld.so.cache", "/etc/ld.so.conf", "/etc/ld.so.conf.d", "/etc/alternatives", "/etc/fonts", "/etc/ssl/certs", "/etc/localtime", "/etc/mime.types"}

// programs are built from this tree before the box closes.
var programs = map[string]struct{ dir, pkg, tags string }{
	"compute-manager-api": {dir: "scenarios/compute-manager/api", pkg: "."},
	// The same program, with a way to bring System Monitor to a rental.
	withCourier:                  {dir: "scenarios/compute-manager/api", pkg: ".", tags: "rehearsal"},
	"compute-manager":            {dir: "scenarios/compute-manager/cli", pkg: "."},
	"watcher":                    {dir: "scenarios/compute-manager/api", pkg: "./cmd/watcher"},
	"pretend-provider":           {dir: "scenarios/compute-manager/api", pkg: "./cmd/pretend-provider"},
	"scenario-authenticator-api": {dir: "scenarios/scenario-authenticator/api", pkg: "."},
	"system-monitor-api":         {dir: "scenarios/system-monitor/api", pkg: "."},
	// Its test binary is one computer's queue process when it is told a home.
	"queue":                   {dir: "scenarios/system-monitor/api", pkg: "./internal/tasks"},
	"vrooli-bridge-api":       {dir: "scenarios/vrooli-bridge/api", pkg: "."},
	"vrooli-bridge-agent":     {dir: "scenarios/vrooli-bridge/agent", pkg: "."},
	"agent-manager-api":       {dir: "scenarios/agent-manager/api", pkg: "."},
	"treasury-api":            {dir: "scenarios/treasury/api", pkg: "."},
	"data-backup-manager-api": {dir: "scenarios/data-backup-manager/api", pkg: "."},
	"tunnel-manager-api":      {dir: "scenarios/tunnel-manager/api", pkg: "."},
	"resource-kopia":          {dir: "resources/kopia/cli", pkg: "."},
}

// pages are the apps a story opens in a browser, and the folder each is built in.
var pages = map[string]string{"compute-manager": "ui", "system-monitor": "ui-monitor"}

func TestMain(m *testing.M) {
	if stand := standIns[filepath.Base(os.Args[0])]; stand != nil {
		os.Exit(stand(os.Args[1:]))
	}
	if as := os.Getenv(runs); as != "" {
		code, err := settle(as)
		if err != nil {
			log.Fatalf("rehearsal: set up the box: %v", err)
		}
		os.Exit(code)
	}
	if os.Getenv(inside) != "" {
		if err := onlyPretend(); err != nil {
			log.Fatalf("rehearsal: refused to start: %v", err)
		}
		code := m.Run()
		sayWhatWasLeftOut()
		sayWhatFailed()
		os.Exit(code)
	}
	code, err := enter()
	if err != nil {
		log.Fatalf("rehearsal: %v", err)
	}
	os.Exit(code)
}

// settle lets programs in here use the ports of websites and name servers, as
// a rented server's own do, and then goes on as the ordinary person. Only the
// box's own network has this setting.
func settle(as string) (int, error) {
	if err := os.WriteFile("/proc/sys/net/ipv4/ip_unprivileged_port_start", []byte("53"), 0); err != nil {
		return 0, err
	}
	// A stranger's way to a published address leads over the internet, never
	// to this computer's own addresses, so the box pretends to be both ends.
	// Another device at home reaches this computer by the third.
	for _, address := range []string{publicResolver, edgeAddress, homeAddress} {
		if said, err := exec.Command("/usr/sbin/ip", "addr", "add", address+"/32", "dev", "lo").CombinedOutput(); err != nil {
			return 0, fmt.Errorf("add %s: %w: %s", address, err, said)
		}
	}
	user, group, _ := strings.Cut(as, ":")
	uid, err := strconv.Atoi(user)
	if err != nil {
		return 0, err
	}
	gid, err := strconv.Atoi(group)
	if err != nil {
		return 0, err
	}
	run := exec.Command(os.Args[0], os.Args[1:]...)
	run.Env = slices.DeleteFunc(os.Environ(), func(set string) bool { return strings.HasPrefix(set, runs+"=") })
	run.Stdout, run.Stderr = os.Stdout, os.Stderr
	run.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: uid, HostID: 0, Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: gid, HostID: 0, Size: 1}},
	}
	err = run.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return max(exit.ExitCode(), 1), nil
	}
	return 0, err
}

// onlyPretend stops the rehearsal if anything real is in reach.
func onlyPretend() error {
	var found []error
	cards, err := net.Interfaces()
	if err != nil {
		return err
	}
	for _, card := range cards {
		if card.Flags&net.FlagLoopback == 0 {
			found = append(found, fmt.Errorf("a network: %s", card.Name))
		}
	}
	// This address is for examples only, and connecting UDP sends nothing.
	if line, err := net.Dial("udp", "192.0.2.1:9"); err == nil {
		line.Close()
		found = append(found, errors.New("a way out to the internet"))
	}
	for _, path := range []string{filepath.Join(os.Getenv(realHome), ".vrooli"), filepath.Join(os.Getenv(realHome), ".config"), "/run/user"} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			found = append(found, fmt.Errorf("the person's own %s", path))
		}
	}
	for _, set := range os.Environ() {
		if name, _, _ := strings.Cut(set, "="); !slices.Contains(environment, name) {
			found = append(found, fmt.Errorf("the environment variable %s", name))
		}
	}
	return errors.Join(found...)
}

// environment is everything the box is told.
// Every test program marks what it starts with the last one, its process
// number, so a test can end nothing else.
var environment = []string{inside, realHome, "HOME", "PATH", "PWD", "LANG", "TZ", "VROOLI_ROOT", "VROOLI_STARTED_BY_TEST", pictures}

// everyProviderIsPretend fails when a provider was added to the catalogue and
// has no stand-in, because its adapter would keep its real address.
func everyProviderIsPretend(urls map[string]string) error {
	for _, row := range rentable.All() {
		at, _, err := net.SplitHostPort(strings.SplitN(strings.TrimPrefix(urls[row.ID], "http://"), "/", 2)[0])
		if ip := net.ParseIP(at); err != nil || ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("%s has no pretend address", row.ID)
		}
	}
	return nil
}

// enter builds the programs, runs this same binary in the box, and removes
// what it built.
func enter() (int, error) {
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return 0, errors.New("needs bubblewrap (bwrap), so that nothing real is in reach")
	}
	root, err := filepath.Abs("../../../..")
	if err != nil {
		return 0, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return 0, err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ctx, orphaned := context.WithCancel(ctx)
	defer orphaned()
	go func(parent int) {
		for ; os.Getppid() == parent; time.Sleep(time.Second) {
		}
		orphaned() // go test was killed.
	}(os.Getppid())

	sweep()
	built := os.Getenv(prebuilt)
	if built == "" {
		if built, err = os.MkdirTemp("", leftover+strconv.Itoa(os.Getpid())+"-"); err != nil {
			return 0, err
		}
		defer os.RemoveAll(built)
		began := time.Now()
		for name, p := range programs {
			how := []string{"build", "-buildvcs=false"}
			if name == "queue" {
				how = []string{"test", "-c", "-buildvcs=false"}
			}
			build := exec.CommandContext(ctx, "go", append(how, "-tags", p.tags, "-o", filepath.Join(built, name), p.pkg)...)
			build.Dir = filepath.Join(root, p.dir)
			if out, err := build.CombinedOutput(); err != nil {
				return 0, fmt.Errorf("build %s: %w\n%s", name, err, out)
			}
		}
		for app, folder := range pages {
			build := exec.CommandContext(ctx, "node", "node_modules/vite/bin/vite.js", "build", "--logLevel", "error", "--outDir", filepath.Join(built, folder))
			build.Dir = filepath.Join(root, "scenarios", app, "ui")
			if out, err := build.CombinedOutput(); err != nil {
				return 0, fmt.Errorf("build the pages of %s: %w\n%s", app, err, out)
			}
		}
		log.Printf("rehearsal: built %d programs in %s", len(programs), time.Since(began).Round(time.Second))
	}
	self, err := os.Executable()
	if err != nil {
		return 0, err
	}

	args := []string{"--die-with-parent", "--unshare-net", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--unshare-user", "--uid", "0", "--gid", "0", "--cap-add", "CAP_NET_ADMIN", "--cap-add", "CAP_SETFCAP", "--clearenv",
		"--proc", "/proc", "--bind", "/proc/sys", "/proc/sys", "--dev", "/dev", "--tmpfs", "/tmp", "--dir", box + "/home",
		"--symlink", "usr/bin", "/bin", "--symlink", "usr/sbin", "/sbin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64"}
	for _, path := range system {
		args = append(args, "--ro-bind-try", path, path)
	}
	args = append(args, "--ro-bind", built, bin, "--ro-bind", self, box+"/rehearsal")
	// The node on the path may be a script. Only the program itself goes in.
	node, err := exec.Command("node", "-p", "process.execPath").Output()
	if err != nil {
		return 1, fmt.Errorf("the app's pages are served by node: %w", err)
	}
	args = append(args, "--ro-bind", strings.TrimSpace(string(node)), box+"/node")
	// Data Backup Manager keeps copies with kopia, which is not built here. It
	// may be missing, and then no copy is kept.
	if kopia, err := exec.LookPath("kopia"); err == nil {
		args = append(args, "--ro-bind", kopia, box+"/kopia")
	}
	// Backups go to a drive, and a folder in memory is not one.
	drive, err := os.MkdirTemp("", leftover+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(drive)
	args = append(args, "--bind", drive, box+"/drive")
	most := watchMemory(ctx, ownMemory(), filepath.Join(drive, filepath.Base(hold)))
	for _, part := range parts {
		args = append(args, "--ro-bind", filepath.Join(root, part), filepath.Join(root, part))
	}
	for app, folder := range pages {
		args = append(args, "--ro-bind", filepath.Join(built, folder), filepath.Join(root, "scenarios", app, "ui/dist"))
	}
	// Names lead to what is in here, also Cloudflare's.
	given := filepath.Join(drive, "etc")
	if err := os.Mkdir(given, 0o700); err != nil {
		return 0, err
	}
	for name, lines := range map[string]string{
		"hosts":       "127.0.0.1 localhost\n" + cloudflare + " api.cloudflare.com\n",
		"resolv.conf": "nameserver " + cloudflare + "\noptions timeout:1 attempts:1\n",
	} {
		if err := os.WriteFile(filepath.Join(given, name), []byte(lines), 0o600); err != nil {
			return 0, err
		}
		args = append(args, "--ro-bind", filepath.Join(given, name), "/etc/"+name)
	}
	// The computers in here are not busy because this one is. A program reads
	// how busy its computer is from these files.
	calm := filepath.Join(built, "calm")
	if err := os.WriteFile(calm, []byte("some avg10=0.00 avg60=0.00 avg300=0.00 total=0\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n"), 0o600); err != nil {
		return 0, err
	}
	for _, what := range []string{"cpu", "io", "memory"} {
		args = append(args, "--ro-bind-try", calm, "/proc/pressure/"+what)
	}
	// Programs know this repository by these folders.
	for _, name := range []string{"templates", "resources", "cmd", "internal"} {
		args = append(args, "--dir", filepath.Join(root, name))
	}
	if folder := os.Getenv(pictures); folder != "" {
		args = append(args, "--bind", folder, box+"/pictures", "--setenv", pictures, box+"/pictures")
	}
	here, err := os.Getwd()
	if err != nil {
		return 0, err
	}
	args = append(args, "--setenv", inside, "1", "--setenv", realHome, home, "--setenv", runs, fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), "--setenv", "HOME", box+"/home", "--setenv", "PATH", "/usr/bin:/bin",
		"--setenv", "LANG", "C.UTF-8", "--setenv", "VROOLI_ROOT", root, "--chdir", here, box+"/rehearsal")
	run := exec.CommandContext(ctx, bwrap, append(args, os.Args[1:]...)...)
	run.Stdin, run.Stdout, run.Stderr = nil, os.Stdout, os.Stderr
	err = run.Run()
	log.Printf("rehearsal: %s", most())
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return max(exit.ExitCode(), 1), nil
	}
	return 0, err
}

// sweep removes what a killed rehearsal built. Its processes ended with it.
func sweep() {
	old, _ := filepath.Glob(filepath.Join(os.TempDir(), leftover+"*"))
	for _, dir := range old {
		id, _, _ := strings.Cut(strings.TrimPrefix(filepath.Base(dir), leftover), "-")
		if pid, err := strconv.Atoi(id); err == nil && syscall.Kill(pid, 0) != nil {
			os.RemoveAll(dir)
		}
	}
}
