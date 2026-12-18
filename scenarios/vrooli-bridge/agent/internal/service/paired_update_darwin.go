package service

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/platform-go/nodestate"
	"golang.org/x/sys/unix"

	"vrooli-bridge/agent/internal/cpverify"
)

// UpdatePairedAgent runs from the controller-built staging file, never as
// root. No path, account, service, or command can be supplied by the caller.
func UpdatePairedAgent(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGHUP)
	defer stop()
	var challenge [32]byte
	if _, err := rand.Read(challenge[:]); err != nil {
		return err
	}
	if _, err := out.Write(challenge[:]); err != nil {
		return err
	}
	approved := make(chan []byte, 1)
	go func() {
		signature := make([]byte, ed25519.SignatureSize)
		if _, err := io.ReadFull(in, signature); err != nil {
			signature = nil
		}
		approved <- signature
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(20 * time.Second):
		return errors.New("paired update approval expired")
	case signature := <-approved:
		result := applyPairedUpdate(ctx, challenge, signature)
		_, err := out.Write(result.receipt())
		return err
	}
}

func applyPairedUpdate(ctx context.Context, challenge [32]byte, signature []byte) updateResult {
	if len(signature) != ed25519.SignatureSize || os.Getuid() == 0 || os.Geteuid() != os.Getuid() {
		return failed(nodestate.AgentInvalidPairing)
	}
	account, err := user.Current()
	if err != nil || account.Uid != strconv.Itoa(os.Getuid()) || !filepath.IsAbs(account.HomeDir) || account.Username == "" {
		return failed(nodestate.AgentInvalidPairing)
	}
	dir := nodestate.DefaultStateDir("darwin", account.HomeDir, func(string) string { return "" })
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return failed(nodestate.AgentInvalidPairing)
	}
	identity, err := os.Open(nodestate.NodeIDPath(dir))
	if err != nil {
		return failed(nodestate.AgentInvalidPairing)
	}
	defer identity.Close()
	if err := unix.Flock(int(identity.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return failed(nodestate.AgentUpdateBusy)
	}
	id, err := io.ReadAll(io.LimitReader(identity, 512))
	if err != nil || len(id) >= 512 {
		return failed(nodestate.AgentInvalidPairing)
	}
	node := strings.TrimSpace(string(id))
	self, err := os.Executable()
	if err != nil {
		return failed(nodestate.AgentStagingFailed)
	}
	build, err := os.ReadFile(self)
	if err != nil || len(build) == 0 || len(build) > nodestate.MaxAgentBuildBytes {
		return failed(nodestate.AgentStagingFailed)
	}
	key, err := cpverify.Load(nodestate.ControlPlaneKeyPath(dir))
	if err != nil || !key.VerifyAgentUpdate(node, sha256.Sum256(build), challenge, signature) {
		return failed(nodestate.AgentInvalidPairing)
	}
	job := pairedUpdate{
		user: account.Username, uid: account.Uid, state: dir, node: node,
		app:      filepath.Join(account.HomeDir, "Applications", nodestate.BridgeAppName),
		runner:   execRunner{},
		exchange: func(a, b string) error { return unix.RenamexNp(a, b, unix.RENAME_SWAP) },
	}
	// Follow the installed namespace. A GUI login appearing since setup
	// must never move ownership away from an existing LaunchDaemon.
	agent := Definition{Name: nodestate.AgentServiceName}
	label := LaunchdLabel(agent.Name)
	job.plist = launchdSystemPath(agent)
	job.target = "system/" + label
	if _, err := os.Lstat(job.plist); errors.Is(err, os.ErrNotExist) {
		job.plist = filepath.Join(account.HomeDir, "Library", "LaunchAgents", label+".plist")
		job.target = "gui/" + account.Uid + "/" + label
	}
	return job.install(ctx, build)
}
