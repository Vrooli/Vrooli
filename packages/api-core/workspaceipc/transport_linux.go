//go:build linux

package workspaceipc

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/localprincipal"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/repo-contract-go/cliinvoke"
)

type connectionKey struct{}

type connection struct {
	socket *net.UnixConn
	once   sync.Once
	err    error
}

// serveProvider exposes only handler on a private socket in the serving variant.
// The caller must be the kernel peer that owns its registered API listener.
func serveProvider(ctx context.Context, provider, caller string, handler http.Handler) (func(), error) {
	path, err := socketPath(provider)
	if err != nil {
		return nil, err
	}
	return serveSocket(ctx, path, caller, handler)
}

func servePair(ctx context.Context, provider, caller string, handler http.Handler) (func(), error) {
	path, err := pairPath(provider, caller)
	if err != nil {
		return nil, err
	}
	return serveSocket(ctx, path, caller, handler)
}

func serveSocket(ctx context.Context, path, caller string, handler http.Handler) (func(), error) {
	if err := removeStaleSocket(path); err != nil {
		return nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = listener.Close()
		return nil, err
	}

	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    32 << 10,
		ConnContext: func(ctx context.Context, conn net.Conn) context.Context {
			socket, _ := conn.(*net.UnixConn)
			return context.WithValue(ctx, connectionKey{}, &connection{socket: socket})
		},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peer, _ := r.Context().Value(connectionKey{}).(*connection)
			if peer == nil || peer.socket == nil || r.Host != "workspace-provider.local" {
				http.Error(w, "Private workspace caller required", http.StatusForbidden)
				return
			}
			peer.once.Do(func() { peer.err = verifyPeer(r.Context(), peer.socket, caller) })
			if peer.err != nil {
				http.Error(w, "Private workspace caller required", http.StatusForbidden)
				return
			}
			handler.ServeHTTP(w, r)
		}),
	}
	shutdown := sync.OnceFunc(func() {
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(deadline); err != nil {
			_ = server.Close()
		}
	})
	stop := context.AfterFunc(ctx, shutdown)
	go func() { _ = server.Serve(listener) }()
	return func() {
		stop()
		_ = listener.Close()
		shutdown()
	}, nil
}

func dialProvider(ctx context.Context, provider string) (net.Conn, error) {
	path, err := socketPath(provider)
	if err != nil {
		return nil, err
	}
	return dialSocket(ctx, path, provider)
}

func dialPair(ctx context.Context, provider, caller string) (net.Conn, error) {
	path, err := pairPath(provider, caller)
	if err != nil {
		return nil, err
	}
	return dialSocket(ctx, path, provider)
}

func dialSocket(ctx context.Context, path, provider string) (net.Conn, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	socket := conn.(*net.UnixConn)
	if err := verifyPeer(ctx, socket, provider); err != nil {
		_ = socket.Close()
		return nil, err
	}
	return socket, nil
}

func socketPath(provider string) (string, error) {
	if provider == "" {
		return "", errUnavailable
	}
	return runtimeSocketPath(scenarioInstance(provider))
}

func pairPath(provider, caller string) (string, error) {
	if provider == "" || caller == "" || strings.ContainsAny(provider+caller, "\x00@") {
		return "", errUnavailable
	}
	return runtimeSocketPath(scenarioInstance(provider) + "\x00" + caller)
}

func runtimeSocketPath(key string) (string, error) {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = filepath.Join("/run/user", strconv.Itoa(os.Geteuid()))
	}
	if !filepath.IsAbs(base) {
		return "", errUnavailable
	}
	for _, dir := range []string{base, filepath.Join(base, "vrooli-workspace")} {
		if dir != base {
			if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return "", err
			}
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return "", err
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || !info.IsDir() || info.Mode().Perm() != 0700 || stat.Uid != uint32(os.Geteuid()) {
			return "", errUnavailable
		}
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(base, "vrooli-workspace", hex.EncodeToString(sum[:12])+".sock"), nil
}

func removeStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return errUnavailable
	}
	conn, err := net.DialTimeout("unix", path, 250*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return fmt.Errorf("%w: socket is already listening", errUnavailable)
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return err
	}
	return os.Remove(path)
}

func scenarioInstance(scenario string) string {
	if variant := cliutil.OwnVariant(); variant != "" && variant != "live" {
		return scenario + "@" + variant
	}
	return scenario
}

func verifyPeer(ctx context.Context, socket *net.UnixConn, scenario string) error {
	principal, err := localprincipal.Peer(socket)
	if err != nil || principal != localprincipal.UnixUID(uint32(os.Geteuid())) {
		return errUnavailable
	}
	pid, err := localprincipal.PeerPID(socket)
	if err != nil || pid == 0 {
		return errUnavailable
	}
	port, err := discovery.ResolveScenarioPortDefault(ctx, scenarioInstance(scenario))
	if err != nil {
		return fmt.Errorf("%w: resolve %s API port: %v", errUnavailable, scenario, err)
	}
	if !ownsLocalListener(pid, port) {
		return fmt.Errorf("%w: peer does not own the %s API listener", errUnavailable, scenario)
	}
	if err := verifyRegisteredProcess(ctx, pid, scenario); err != nil {
		return fmt.Errorf("%w: %s process did not match lifecycle registration: %v", errUnavailable, scenario, err)
	}
	return nil
}

func verifyRegisteredProcess(ctx context.Context, pid uint32, scenario string) error {
	data, err := os.ReadFile(filepath.Join("/proc", strconv.FormatUint(uint64(pid), 10), "environ"))
	if err != nil {
		return err
	}
	instance := ""
	for entry := range strings.SplitSeq(string(data), "\x00") {
		if value, ok := strings.CutPrefix(entry, "VROOLI_RUNTIME_INSTANCE_ID="); ok {
			instance = value
			break
		}
	}
	if !strings.HasPrefix(instance, "inst-") || strings.ContainsAny(instance, "/\\") || len(instance) > 128 {
		return errors.New("unrecognized lifecycle instance")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	home, _ := os.UserHomeDir()
	binary, err := cliinvoke.Resolve(cliinvoke.ResolveOptions{UserHome: home})
	if err != nil {
		return err
	}
	result := cliinvoke.Run(ctx, cliinvoke.Invocation{
		Binary: binary,
		Args:   []string{"runtime", "instance", "inspect", instance, "--json"},
	})
	if err := result.Error(); err != nil {
		return err
	}
	var record struct {
		Instance  string `json:"instance_id"`
		Scenario  string `json:"scenario"`
		Variant   string `json:"variant"`
		Status    string `json:"status"`
		Complete  bool   `json:"process_ref_observation_complete"`
		Processes []struct {
			PID    uint32 `json:"pid"`
			Status string `json:"recorded_status"`
			State  string `json:"process_state"`
		} `json:"process_refs"`
	}
	if err := json.Unmarshal(result.Stdout, &record); err != nil {
		return err
	}
	variant := cliutil.OwnVariant()
	if variant == "" {
		variant = "live"
	}
	if record.Instance == instance && record.Scenario == scenario && record.Variant == variant &&
		record.Status == "running" && record.Complete {
		for _, process := range record.Processes {
			if process.PID == pid && process.Status == "running" && process.State == "present" {
				return nil
			}
		}
	}
	return errors.New("live peer process missing from instance")
}

func ownsLocalListener(pid uint32, port int) bool {
	sockets := listeningSockets(port)
	if len(sockets) == 0 {
		return false
	}
	dir := filepath.Join("/proc", strconv.FormatUint(uint64(pid), 10), "fd")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		link, err := os.Readlink(filepath.Join(dir, entry.Name()))
		if err == nil && sockets[link] {
			return true
		}
	}
	return false
}

// The local discovery route addresses IPv4 loopback. Linux also reports
// dual-stack listeners and IPv4-mapped loopback in tcp6.
func listeningSockets(port int) map[string]bool {
	sockets := make(map[string]bool)
	accepted := map[string]bool{
		"00000000": true, "0100007F": true,
		"00000000000000000000000000000000": true,
		"0000000000000000FFFF00000100007F": true,
	}
	hexPort := fmt.Sprintf("%04X", port)
	for _, name := range []string{"tcp", "tcp6"} {
		file, err := os.Open(filepath.Join("/proc/net", name))
		if err != nil {
			continue
		}
		rows := bufio.NewScanner(file)
		for rows.Scan() {
			fields := strings.Fields(rows.Text())
			if len(fields) < 10 || fields[3] != "0A" {
				continue
			}
			address, socketPort, _ := strings.Cut(fields[1], ":")
			if socketPort == hexPort && accepted[address] && fields[9] != "0" {
				sockets["socket:["+fields[9]+"]"] = true
			}
		}
		_ = file.Close()
	}
	return sockets
}
