package ssh

// Host-key trust semantics are owned by packages/ssh-core so Bridge and
// scenario-to-cloud cannot drift.

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	sshcore "github.com/vrooli/ssh-core"
	gossh "golang.org/x/crypto/ssh"
)

func newTOFUHostKeyCallback(host string, port int, path string) (gossh.HostKeyCallback, error) {
	return sshcore.NewTOFUHostKeyCallback(host, port, path)
}

func pinnedHostKeyAlgorithms(host string, port int, path string) []string {
	return sshcore.PinnedHostKeyAlgorithms(host, port, path)
}

func hostKeyAlgorithmsForType(keyType string) []string {
	return sshcore.HostKeyAlgorithmsForType(keyType)
}

func ensureKnownHostsFile(path string) error { return sshcore.EnsureKnownHostsFile(path) }

func hostFingerprint(path, host string, port int) string {
	return sshcore.HostFingerprint(path, host, port)
}

// ForgetHost removes the host key pinned for an address and port, so that the
// next connection pins anew. It is for a computer that is gone or was reviewed:
// a provider gives the same address to the next server. Port 0 means the port
// is not known, and every pin of the address goes.
func (s *Service) ForgetHost(host string, port int) error {
	if host = strings.TrimSpace(host); host == "" {
		return errors.New("forget host key: host is required")
	}
	path := s.knownHostsPath()
	ports := map[int]bool{port: true}
	if port == 0 {
		raw, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("forget host key: %w", err)
		}
		ports = pinnedPorts(string(raw), host)
	}
	for port := range ports {
		if err := sshcore.ForgetHostKey(path, host, port); err != nil {
			return fmt.Errorf("forget host key: %w", err)
		}
	}
	return nil
}

func pinnedPorts(knownHosts, host string) map[int]bool {
	ports := map[int]bool{}
	for line := range strings.Lines(knownHosts) {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		for token := range strings.SplitSeq(fields[0], ",") {
			name, port := token, sshcore.DefaultPort
			if h, p, err := net.SplitHostPort(token); err == nil {
				if n, err := strconv.Atoi(p); err == nil {
					name, port = h, n
				}
			}
			if strings.EqualFold(name, host) {
				ports[port] = true
			}
		}
	}
	return ports
}
