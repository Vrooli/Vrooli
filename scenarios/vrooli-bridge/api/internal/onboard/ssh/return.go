package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	sshcore "github.com/vrooli/ssh-core"
	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// A computer that cannot reach Bridge reaches it through the connection Bridge
// opens to it: the server listens on its own loopback and what connects there
// arrives here. Nothing listens here and no credential goes there.

const (
	// ReturnPort is where a server reaches Bridge on its own loopback.
	ReturnPort = 47767

	// The server's SSH process holds the port until it learns that its Bridge is
	// gone, which after a lost line can take hours. This ends it once the beat
	// stops, so the next connection finds the port free.
	returnWatch = `exec bash -c 'while read -r -t %d; do :; done; kill "$PPID"'`
)

// Variables so that a test can lose a line without waiting a minute.
var (
	returnBeat    = 10 * time.Second
	returnSilence = 45 * time.Second
)

// ErrReturnPortTaken means the server already listens there, usually for the
// moment after a lost line.
var ErrReturnPortTaken = errors.New("the server does not open the way back: the port is still in use there, or its SSH service does not allow forwarding")

// ReturnListener accepts what connects to the port on the server.
type ReturnListener struct {
	net.Listener
	client *gossh.Client
	stop   context.CancelFunc
}

// Origin is the server's address, as this computer sees it.
func (l *ReturnListener) Origin() string {
	host, _, err := net.SplitHostPort(l.client.RemoteAddr().String())
	if err != nil {
		return l.client.RemoteAddr().String()
	}
	return host
}

// Close ends the way back and the connection that carries it.
func (l *ReturnListener) Close() error {
	_ = l.Listener.Close() // tells the server, while the line still stands
	l.stop()
	if err := l.client.Close(); !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

// ListenOnServer opens the way back over one verified connection to an enrolled
// computer: its pinned host key and Bridge's own key for it, nothing else.
// Accept fails once the connection is gone.
func (s *Service) ListenOnServer(ctx context.Context, p DesktopPeer, port int) (*ReturnListener, error) {
	client, err := s.dialPinned(ctx, p)
	if err != nil {
		return nil, err
	}
	inner, err := client.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("%w: %v", ErrReturnPortTaken, err)
	}
	ctx, stop := context.WithCancel(ctx)
	l := &ReturnListener{Listener: inner, client: client, stop: stop}
	if err := loopbackOnly(client, port); err != nil {
		_ = l.Close()
		return nil, err
	}
	if err := keepReturn(ctx, client); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

// dialPinned connects with exactly the identity and host key on record. It never
// learns a key: that is first touch's work.
func (s *Service) dialPinned(ctx context.Context, p DesktopPeer) (*gossh.Client, error) {
	name, ok := strings.CutPrefix(p.ClientKeyRef, "ssh-key://")
	if !ok || name == "" || ValidateKeyFilename(name) != nil || p.User == "" || p.Host == "" || p.Port < 1 || p.Port > 65535 {
		return nil, errors.New("a verified user, host and Bridge key are required")
	}
	known := s.KnownHostsPath()
	if p.HostFingerprint == "" || sshcore.HostFingerprint(known, p.Host, p.Port) != p.HostFingerprint {
		return nil, errors.New("the server's host key no longer matches")
	}
	private, err := os.ReadFile(filepath.Join(s.StateDir(), name))
	if err != nil {
		return nil, fmt.Errorf("read the Bridge key: %w", err)
	}
	signer, err := gossh.ParsePrivateKey(private)
	if err != nil {
		return nil, fmt.Errorf("read the Bridge key: %w", err)
	}
	if gossh.FingerprintSHA256(signer.PublicKey()) != p.ClientFingerprint {
		return nil, errors.New("the Bridge key for this server has changed")
	}
	verify, err := knownhosts.New(known)
	if err != nil {
		return nil, fmt.Errorf("load known hosts: %w", err)
	}
	address := net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	dialer := net.Dialer{Timeout: 15 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	link, channels, requests, err := gossh.NewClientConn(conn, address, &gossh.ClientConfig{
		User: p.User, Auth: []gossh.AuthMethod{gossh.PublicKeys(signer)}, HostKeyCallback: verify,
		HostKeyAlgorithms: sshcore.PinnedHostKeyAlgorithms(p.Host, p.Port, known),
	})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return gossh.NewClient(link, channels, requests), nil
}

// loopbackOnly reads the server's own socket table. An SSH service set to
// GatewayPorts would open the way back to everyone, which is refused.
func loopbackOnly(client *gossh.Client, port int) error {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	table, err := session.Output("cat /proc/net/tcp /proc/net/tcp6")
	if err != nil {
		return fmt.Errorf("check what the server opened: %w", err)
	}
	return checkLoopbackListener(string(table), port)
}

func checkLoopbackListener(table string, port int) error {
	suffix := fmt.Sprintf(":%04X", port)
	found := false
	for line := range strings.Lines(table) {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[3] != "0A" || !strings.HasSuffix(fields[1], suffix) {
			continue
		}
		switch strings.TrimSuffix(fields[1], suffix) {
		case "0100007F", "00000000000000000000000001000000":
			found = true
		default:
			return errors.New("the server would open the way back to its network, not only to itself (GatewayPorts in its SSH settings)")
		}
	}
	if !found {
		return errors.New("the server does not show the way back among its open ports")
	}
	return nil
}

// keepReturn ends the connection when the server stops answering, and lets the
// server end it when this side does.
func keepReturn(ctx context.Context, client *gossh.Client) error {
	session, err := client.NewSession()
	if err != nil {
		return err
	}
	beat, err := session.StdinPipe()
	if err != nil {
		return err
	}
	if err := session.Start(fmt.Sprintf(returnWatch, int(returnSilence/time.Second))); err != nil {
		return err
	}
	var once sync.Once
	end := func() { once.Do(func() { _ = client.Close() }) }
	go func() {
		_ = session.Wait() // the watch ended: the way back cannot be trusted
		end()
	}()
	go func() {
		defer end()
		tick := time.NewTicker(returnBeat)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if !answers(client, beat) {
					return
				}
			}
		}
	}()
	return nil
}

func answers(client *gossh.Client, beat io.Writer) bool {
	done := make(chan error, 1)
	go func() {
		_, err := io.WriteString(beat, "\n")
		if err == nil {
			_, _, err = client.SendRequest("keepalive@openssh.com", true, nil)
		}
		done <- err
	}()
	select {
	case err := <-done:
		return err == nil
	case <-time.After(2 * returnBeat):
		return false
	}
}
