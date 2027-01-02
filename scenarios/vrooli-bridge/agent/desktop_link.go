package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/vrooli/platform-go/nodestate"

	"vrooli-bridge/agent/internal/cpverify"
	"vrooli-bridge/agent/internal/platform"
)

const linkSocket = "desktop-link.sock"

// The paired user service stays the only node agent. A managed link changes
// its HTTP transport only. Signed commands, desktop permissions and the local
// companion remain identical to the direct connection.
type desktopTransport struct {
	conn  atomic.Pointer[http.ClientConn]
	login atomic.Bool
}

func (d *desktopTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if cc := d.conn.Load(); cc != nil {
		// Never replay a request after an ambiguous disconnect.
		return cc.RoundTrip(req)
	}
	return http.DefaultTransport.RoundTrip(req)
}

func (d *desktopTransport) listen(ctx context.Context, dir, node string, verifier *cpverify.Verifier, logger *log.Logger) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || verifier == nil || node == "" {
		return errors.New("a private paired state directory is required")
	}
	path := filepath.Join(dir, linkSocket)
	if f, err := os.Lstat(path); err == nil && f.Mode()&os.ModeSocket != 0 {
		if existing, err := net.DialTimeout("unix", path, time.Second); err == nil {
			existing.Close()
			return errors.New("desktop link is already owned")
		} else if errors.Is(err, syscall.ECONNREFUSED) {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	context.AfterFunc(ctx, func() {
		l.Close()
		if cc := d.conn.Swap(nil); cc != nil {
			cc.Close()
		}
	})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			if err = d.attach(ctx, c, node, verifier); err != nil {
				c.Close()
				if ctx.Err() == nil {
					logger.Printf("desktop link declined: %v", err)
				}
			}
		}
	}()
	return nil
}

func (d *desktopTransport) attach(ctx context.Context, c net.Conn, node string, v *cpverify.Verifier) error {
	if err := c.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	var challenge [32]byte
	if _, err := rand.Read(challenge[:]); err != nil {
		return err
	}
	if _, err := c.Write(challenge[:]); err != nil {
		return err
	}
	var signature [ed25519.SignatureSize]byte
	if _, err := io.ReadFull(c, signature[:]); err != nil {
		return err
	}
	for _, purpose := range [...]nodestate.MacLoginPurpose{nodestate.MacCheck, nodestate.MacOpen, nodestate.MacReview} {
		if v.VerifyMacLogin(node, challenge, signature[:], purpose) {
			go d.macLogin(ctx, c, purpose, appleSharing())
			return nil
		}
	}
	if d.conn.Load() != nil {
		return errors.New("a managed link is already active")
	}
	if !v.VerifyDesktopLink(node, challenge, signature[:]) {
		return errors.New("controller does not match the paired node")
	}
	if err := c.SetDeadline(time.Time{}); err != nil {
		return err
	}
	// The authenticated SSH stream carries a single HTTP/2 connection. No
	// listener on a network interface, proxy, URL substitution or port forward.
	var protocols http.Protocols
	protocols.SetUnencryptedHTTP2(true)
	tr := &http.Transport{Protocols: &protocols, DialContext: func(context.Context, string, string) (net.Conn, error) { return c, nil }}
	cc, err := tr.NewClientConn(ctx, "http", "bridge:80")
	if err != nil {
		return fmt.Errorf("open managed desktop link: %w", err)
	}
	d.conn.Store(cc)
	cc.SetStateHook(func(cc *http.ClientConn) {
		if cc.Err() != nil {
			d.conn.CompareAndSwap(cc, nil)
		}
	})
	if ctx.Err() != nil {
		d.conn.CompareAndSwap(cc, nil)
		cc.Close()
		return ctx.Err()
	}
	return nil
}

// Invoked under the paired account by the machine owner. The only endpoint
// is its already running desktop-enabled service. No caller-provided paths.
func desktopLink(ctx context.Context) error {
	if os.Geteuid() == 0 {
		return errors.New("the paired desktop user is required")
	}
	dir, err := platform.StateDir()
	if err != nil {
		return err
	}
	c, err := net.DialTimeout("unix", filepath.Join(dir, linkSocket), 5*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	done := make(chan error, 2)
	go func() { _, err := io.Copy(c, os.Stdin); done <- err }()
	go func() { _, err := io.Copy(os.Stdout, c); done <- err }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-done:
		return err
	}
}
