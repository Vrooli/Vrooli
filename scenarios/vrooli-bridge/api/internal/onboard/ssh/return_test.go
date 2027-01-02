package ssh

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sshcore "github.com/vrooli/ssh-core"
	gossh "golang.org/x/crypto/ssh"
)

// A real OpenSSH server run by this user: the port, the watch that frees it and
// the refusals are its behaviour, which a stand-in would only imitate.
func openSSHServer(t *testing.T, service *Service, extra string) DesktopPeer {
	t.Helper()
	const sshd = "/usr/sbin/sshd"
	if _, err := os.Stat(sshd); err != nil {
		t.Skip("no OpenSSH server on this computer")
	}
	dir := t.TempDir()
	keygen := func(path string) gossh.PublicKey {
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", path).CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen: %v: %s", err, out)
		}
		raw, err := os.ReadFile(path + ".pub")
		if err != nil {
			t.Fatal(err)
		}
		key, _, _, _, err := gossh.ParseAuthorizedKey(raw)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	host := keygen(filepath.Join(dir, "host"))
	client := keygen(filepath.Join(service.StateDir(), "return-test"))
	port := freePort(t)
	config := filepath.Join(dir, "sshd_config")
	lines := []string{
		"Port " + strconv.Itoa(port), "ListenAddress 127.0.0.1", "HostKey " + filepath.Join(dir, "host"),
		"AuthorizedKeysFile " + filepath.Join(service.StateDir(), "return-test.pub"),
		"StrictModes no", "UsePAM no", "PasswordAuthentication no", "PidFile " + filepath.Join(dir, "pid"), extra,
	}
	if err := os.WriteFile(config, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := exec.Command(sshd, "-D", "-e", "-f", config)
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Process.Kill(); _ = server.Wait() })
	waitFor(t, "sshd", func() bool {
		c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			_ = c.Close()
		}
		return err == nil
	})
	pinHost(t, service, port, host)
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	return DesktopPeer{Host: "127.0.0.1", Port: port, User: me.Username, ClientKeyRef: "ssh-key://return-test",
		ClientFingerprint: gossh.FingerprintSHA256(client), HostFingerprint: gossh.FingerprintSHA256(host)}
}

func pinHost(t *testing.T, service *Service, port int, key gossh.PublicKey) {
	t.Helper()
	check, err := sshcore.NewTOFUHostKeyCallback("127.0.0.1", port, service.KnownHostsPath())
	if err != nil {
		t.Fatal(err)
	}
	address := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: port}
	if err := check(net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), address, key); err != nil {
		t.Fatal(err)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func quickBeat(t *testing.T) {
	beat, silence := returnBeat, returnSilence
	returnBeat, returnSilence = 500*time.Millisecond, 3*time.Second
	t.Cleanup(func() { returnBeat, returnSilence = beat, silence })
}

func TestTheWayBackCarriesRequestsAndOnlyOneMayHoldIt(t *testing.T) {
	quickBeat(t)
	service := NewService(t.TempDir())
	peer := openSSHServer(t, service, "")
	port := freePort(t)

	listener, err := service.ListenOnServer(t.Context(), peer, port)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("home")) }))
	}()
	get := func() string {
		res, err := http.Get("http://127.0.0.1:" + strconv.Itoa(port))
		if err != nil {
			return err.Error()
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return string(body)
	}
	if got := get(); got != "home" {
		t.Fatalf("through the server's loopback: %q", got)
	}
	// Still there after more than the server waits for a beat.
	time.Sleep(returnSilence + 2*time.Second)
	if got := get(); got != "home" {
		t.Fatalf("after a quiet while: %q", got)
	}
	if _, err := service.ListenOnServer(t.Context(), peer, port); !errors.Is(err, ErrReturnPortTaken) {
		t.Fatalf("a second holder: %v", err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the port to be free again", func() bool {
		next, err := service.ListenOnServer(t.Context(), peer, port)
		if err != nil {
			return false
		}
		_ = next.Close()
		return true
	})
}

// A dropped line delivers nothing, not even the close. The server must free the
// port by itself, or the way back could not be opened again for hours.
func TestTheServerFreesThePortAfterALostLine(t *testing.T) {
	quickBeat(t)
	service := NewService(t.TempDir())
	peer := openSSHServer(t, service, "")
	port := freePort(t)

	var lost atomic.Bool
	line, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = line.Close() })
	go func() {
		for {
			near, err := line.Accept()
			if err != nil {
				return
			}
			far, err := net.Dial("tcp", net.JoinHostPort(peer.Host, strconv.Itoa(peer.Port)))
			if err != nil {
				_ = near.Close()
				continue
			}
			t.Cleanup(func() { _ = near.Close(); _ = far.Close() })
			pump := func(to, from net.Conn) {
				buffer := make([]byte, 32<<10)
				for {
					n, err := from.Read(buffer)
					if err != nil {
						return
					}
					if !lost.Load() {
						_, _ = to.Write(buffer[:n])
					}
				}
			}
			go pump(far, near)
			go pump(near, far)
		}
	}()
	through := peer
	through.Port = line.Addr().(*net.TCPAddr).Port
	host, err := os.ReadFile(service.KnownHostsPath())
	if err != nil {
		t.Fatal(err)
	}
	_, _, key, _, _, err := gossh.ParseKnownHosts(host)
	if err != nil {
		t.Fatal(err)
	}
	pinHost(t, service, through.Port, key)

	listener, err := service.ListenOnServer(t.Context(), through, port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	lost.Store(true)

	gone := make(chan error, 1)
	go func() { _, err := listener.Accept(); gone <- err }()
	select {
	case <-gone:
	case <-time.After(10 * time.Second):
		t.Fatal("this side did not notice the lost line")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	waitFor(t, "the server to free the port", func() bool {
		next, err := service.ListenOnServer(ctx, peer, port)
		if err != nil {
			return false
		}
		_ = next.Close()
		return true
	})
}

func TestTheWayBackIsNeverOpenedToTheServersNetwork(t *testing.T) {
	quickBeat(t)
	service := NewService(t.TempDir())
	peer := openSSHServer(t, service, "GatewayPorts yes")
	listener, err := service.ListenOnServer(t.Context(), peer, freePort(t))
	if err == nil {
		_ = listener.Close()
		t.Fatal("a server that opens forwards to its network was accepted")
	}
	if !strings.Contains(err.Error(), "only to itself") {
		t.Fatalf("got %v", err)
	}
}

func TestTheWayBackNeedsTheKeyAndHostOnRecord(t *testing.T) {
	service := NewService(t.TempDir())
	peer := openSSHServer(t, service, "")
	for name, change := range map[string]func(*DesktopPeer){
		"another host key":   func(p *DesktopPeer) { p.HostFingerprint = "SHA256:other" },
		"another client key": func(p *DesktopPeer) { p.ClientFingerprint = "SHA256:other" },
	} {
		wrong := peer
		change(&wrong)
		if listener, err := service.ListenOnServer(t.Context(), wrong, freePort(t)); err == nil {
			_ = listener.Close()
			t.Errorf("%s was accepted", name)
		}
	}
}
