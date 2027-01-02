package sshadapter

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/api-core/storage"
	sshcore "github.com/vrooli/ssh-core"
	gossh "golang.org/x/crypto/ssh"
)

// KnownHostsFile is the scenario-owned trust store every SSH invocation
// (command and session) reads and extends on first use.
func KnownHostsFile() string {
	stateDir := os.Getenv("VROOLI_STATE_DIR")
	if stateDir == "" {
		stateDir = filepath.Join(storage.AppDataDir("scenario-to-cloud", "data"), "ssh")
	}
	return filepath.Join(stateDir, "known_hosts")
}

// NewTOFUHostKeyCallback is the trust-on-first-use policy from
// packages/ssh-core over the scenario's known_hosts store.
func NewTOFUHostKeyCallback(host string, port int) (gossh.HostKeyCallback, error) {
	path := KnownHostsFile()
	if err := ensureKnownHostsStore(path); err != nil {
		return nil, err
	}
	return sshcore.NewTOFUHostKeyCallback(host, port, path)
}

func ensureKnownHostsStore(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create cloud SSH trust directory: %w", err)
	}
	if err := sshcore.EnsureKnownHostsFile(path); err != nil {
		return fmt.Errorf("initialize cloud SSH known_hosts: %w", err)
	}
	return nil
}
