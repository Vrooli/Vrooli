package nodestate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

const MaxAgentBuildBytes = 64 << 20

// AgentDigest reads the executable without buffering it in memory.
func AgentDigest(path string) ([32]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return [32]byte{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, MaxAgentBuildBytes+1))
	if err != nil || n <= 0 || n > MaxAgentBuildBytes {
		return [32]byte{}, errors.New("cannot fingerprint the agent build")
	}
	return [32]byte(h.Sum(nil)), nil
}

// CaptureExecutable records the image at startup, once. A subsequent app
// exchange must not make a still-running older process report the new hash.
func (w *Writer) CaptureExecutable() error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	digest, err := AgentDigest(path)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.agentSHA256 = hex.EncodeToString(digest[:])
	return nil
}

// AgentUpdateProof authorizes this binary for one challenge from the paired
// login. Both sides obtain the node and SHA-256 independently. Signatures from
// an ordinary desktop connection or a previous update are never accepted.
func AgentUpdateProof(node string, build, challenge [32]byte) []byte {
	proof := append([]byte("vrooli/paired-agent-update/v1\x00"+node+"\x00"), build[:]...)
	return append(proof, challenge[:]...)
}

// AgentUpdateState is the terminal receipt over the verified SSH stream.
// Only successful installs carry an additional 32-byte SHA-256. The wire
// never contains native command output, environment or login details.
type AgentUpdateState byte

const (
	AgentUpdated AgentUpdateState = iota + 1
	AgentCurrent
	AgentInvalidPairing
	AgentUnmanagedApp
	AgentUnmanagedService
	AgentRestartDenied
	AgentStagingFailed
	AgentUpdateBusy
	AgentRolledBack
	AgentRollbackUnconfirmed
	AgentUnexpectedProcess
	AgentStateUnavailable
	AgentSwapFailed
)
