package control

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appstorage"
)

const (
	maxCDPDiscoveryProcesses = 4096
	maxCDPDiscoveryCmdline   = 64 << 10
	maxDevToolsActivePort    = 4 << 10
)

type discoveredCDPCandidate struct {
	endpoint string
	modified time.Time
}

// discoverLocalCDPEndpoint discovers a loopback CDP endpoint for a browser
// running on this host with remote debugging enabled. Running processes on
// Linux are matched against the declared known-app executable catalog (so a
// custom --user-data-dir still resolves through its DevToolsActivePort file),
// and declared storage roots are scanned for DevToolsActivePort as the
// cross-platform fallback. It never invokes CDP and never exposes a remote
// endpoint; a browser without remote debugging stays undiscovered.
func discoverLocalCDPEndpoint() (string, bool) {
	resolver, err := appstorage.LoadResolver(os.Getenv("DEVICE_CONTROL_APP_STORAGE_CATALOG"))
	if err != nil {
		// The catalog error is surfaced by the storage-catalog endpoint; local
		// browser discovery simply fails closed rather than guessing an overlay.
		return "", false
	}
	candidates := discoverLocalCDPFromProcesses(resolver)
	for _, candidate := range discoverLocalCDPFromProfiles(resolver) {
		candidates = append(candidates, candidate)
	}
	if len(candidates) == 0 {
		return "", false
	}
	index := map[string]discoveredCDPCandidate{}
	for _, candidate := range candidates {
		if current, found := index[candidate.endpoint]; !found || candidate.modified.After(current.modified) {
			index[candidate.endpoint] = candidate
		}
	}
	ordered := make([]discoveredCDPCandidate, 0, len(index))
	for _, candidate := range index {
		ordered = append(ordered, candidate)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].modified.Equal(ordered[j].modified) {
			return ordered[i].endpoint < ordered[j].endpoint
		}
		return ordered[i].modified.After(ordered[j].modified)
	})
	return ordered[0].endpoint, true
}

// discoverLocalCDPFromProfiles scans the declared storage roots for a browser
// profile's DevToolsActivePort file. This works on every supported host OS and
// is also the path a browser launched with a declared default profile uses.
func discoverLocalCDPFromProfiles(resolver appstorage.Resolver) []discoveredCDPCandidate {
	var candidates []discoveredCDPCandidate
	for _, directory := range resolver.AllLocations(runtime.GOOS) {
		if candidate, ok := readDevToolsActivePort(directory); ok {
			candidates = append(candidates, candidate)
		}
	}
	return candidates
}

// discoverLocalCDPFromProcesses inspects a bounded number of local process
// command lines on Linux. A matching known-app executable with
// --remote-debugging-port=N yields a loopback endpoint directly; port 0 resolves
// through the process's --user-data-dir or declared profile DevToolsActivePort.
func discoverLocalCDPFromProcesses(resolver appstorage.Resolver) []discoveredCDPCandidate {
	if runtime.GOOS != "linux" {
		return nil
	}
	return discoverLocalCDPFromProcessRoot("/proc", resolver)
}

// discoverLocalCDPFromProcessRoot is the bounded process scan over one proc
// filesystem. A caller only passes /proc in production; the parameter keeps
// the scan testable on a synthetic proc tree without relying on a live browser.
func discoverLocalCDPFromProcessRoot(procRoot string, resolver appstorage.Resolver) []discoveredCDPCandidate {
	executables := map[string]bool{}
	for _, app := range resolver.Catalog() {
		for _, executable := range app.Executables {
			if name := normalizeExecutable(executable); name != "" {
				executables[name] = true
			}
		}
	}
	if len(executables) == 0 {
		return nil
	}
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}
	var candidates []discoveredCDPCandidate
	checked := 0
	for _, entry := range entries {
		if checked >= maxCDPDiscoveryProcesses {
			break
		}
		if !entry.IsDir() || !numericProcessID(entry.Name()) {
			continue
		}
		checked++
		cmdlinePath := filepath.Join(procRoot, entry.Name(), "cmdline")
		data, ok := readBoundedRegular(cmdlinePath, maxCDPDiscoveryCmdline)
		if !ok {
			continue
		}
		args := splitCommandLine(data)
		if len(args) == 0 || !executables[normalizeExecutable(args[0])] {
			continue
		}
		port, userDataDir, hasFlag, child := remoteDebuggingArgs(args)
		if child || !hasFlag {
			continue
		}
		modified := time.Time{}
		if info, statErr := os.Stat(cmdlinePath); statErr == nil {
			modified = info.ModTime()
		}
		if port > 0 {
			candidates = append(candidates, discoveredCDPCandidate{endpoint: fmt.Sprintf("http://127.0.0.1:%d", port), modified: modified})
			continue
		}
		if userDataDir != "" {
			if candidate, ok := readDevToolsActivePort(userDataDir); ok {
				candidates = append(candidates, candidate)
			}
			continue
		}
		for _, candidate := range discoverLocalCDPFromProfiles(resolver) {
			candidates = append(candidates, candidate)
		}
	}
	return candidates
}

func numericProcessID(name string) bool {
	if name == "" {
		return false
	}
	for _, char := range name {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func splitCommandLine(data []byte) []string {
	trimmed := strings.TrimRight(string(data), "\x00")
	if trimmed == "" {
		return nil
	}
	args := strings.Split(trimmed, "\x00")
	// Chromium rewrites its process title to one space-separated string on
	// some hosts, so /proc/<pid>/cmdline can contain a single NUL-terminated
	// argument instead of NUL-separated argv entries. Recover the flags in that
	// case; normal processes keep their exact argv (including spaced paths).
	if len(args) == 1 && strings.ContainsAny(args[0], " \t") {
		return strings.Fields(args[0])
	}
	return args
}

func normalizeExecutable(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	base := filepath.Base(value)
	base = strings.TrimSuffix(strings.ToLower(base), ".exe")
	return base
}

// remoteDebuggingArgs reads Chromium's remote-debugging flags from one command
// line. A child process (--type=renderer/gpu/...) is not a browser session and
// is skipped so its flags cannot spoof the owning browser.
func remoteDebuggingArgs(args []string) (port int, userDataDir string, hasFlag, child bool) {
	for _, arg := range args[1:] {
		arg = strings.TrimSpace(arg)
		switch {
		case strings.HasPrefix(arg, "--type="):
			return 0, "", false, true
		case strings.HasPrefix(arg, "--remote-debugging-port="):
			hasFlag = true
			value := strings.TrimPrefix(arg, "--remote-debugging-port=")
			parsed, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || parsed < 0 || parsed > 65535 {
				return 0, "", false, false
			}
			port = parsed
		case arg == "--remote-debugging-port":
			hasFlag = true
		case strings.HasPrefix(arg, "--user-data-dir="):
			value := strings.TrimSpace(strings.TrimPrefix(arg, "--user-data-dir="))
			if value != "" {
				userDataDir = value
			}
		}
	}
	return port, userDataDir, hasFlag, false
}

func readDevToolsActivePort(directory string) (discoveredCDPCandidate, bool) {
	if strings.TrimSpace(directory) == "" {
		return discoveredCDPCandidate{}, false
	}
	path := filepath.Join(directory, "DevToolsActivePort")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxDevToolsActivePort {
		return discoveredCDPCandidate{}, false
	}
	data, ok := readBoundedRegular(path, maxDevToolsActivePort)
	if !ok {
		return discoveredCDPCandidate{}, false
	}
	line := strings.SplitN(string(data), "\n", 2)[0]
	port, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || port < 1 || port > 65535 {
		return discoveredCDPCandidate{}, false
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d", port)
	if _, err := loopbackCDPEndpoint(endpoint); err != nil {
		return discoveredCDPCandidate{}, false
	}
	return discoveredCDPCandidate{endpoint: endpoint, modified: info.ModTime()}, true
}

// readBoundedRegular reads one non-symlink regular file with a strict byte cap.
func readBoundedRegular(path string, limit int64) ([]byte, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	if info.Size() < 0 || info.Size() > limit {
		return nil, false
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, false
	}
	return data, true
}
