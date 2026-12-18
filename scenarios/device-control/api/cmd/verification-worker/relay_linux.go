package main

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"golang.org/x/sys/unix"
)

// The host supplies only connected TCP descriptors. The isolated API has no
// route, resolver or public proxy. The nested browser receives no descriptors.
func unixConn(f *os.File) (*net.UnixConn, error) {
	conn, err := net.FileConn(f)
	_ = f.Close()
	if err != nil {
		return nil, err
	}
	u, ok := conn.(*net.UnixConn)
	if !ok {
		_ = conn.Close()
		return nil, errors.New("unexpected broker descriptor")
	}
	return u, nil
}

type hosts map[string]contract.HTTPSPin

func (h hosts) connect(ctx context.Context, authority string) (*os.File, error) {
	pin, ok := h[authority]
	if !ok {
		return nil, contract.ErrPrivate
	}
	destination, err := pin.Destination(authority)
	if err != nil {
		pin, err = contract.ResolveHTTPSPin(ctx, strings.TrimSuffix(authority, ":443"))
		if err != nil {
			return nil, err
		}
		destination, err = pin.Destination(authority)
		if err != nil {
			return nil, err
		}
		// Keep a single validated address for the rest of the lease.
		h[authority] = pin
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", destination)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return conn.(*net.TCPConn).File()
}

type connector func(context.Context, string) (*os.File, error)

func relay(ctx context.Context, control *net.UnixConn, connect connector) {
	defer control.Close()
	var raw [512]byte
	for {
		n, err := control.Read(raw[:])
		if err != nil || n == len(raw) {
			return
		}
		limit, cancel := context.WithTimeout(ctx, 4*time.Second)
		file, err := connect(limit, string(raw[:n]))
		cancel()
		if err != nil {
			if _, err := control.Write([]byte{0}); err != nil {
				return
			}
			continue
		}
		_, _, err = control.WriteMsgUnix([]byte{1}, unix.UnixRights(int(file.Fd())), nil)
		_ = file.Close()
		if err != nil {
			return
		}
	}
}

type channel struct {
	mu   sync.Mutex
	conn *net.UnixConn
}

func (c *channel) dial(ctx context.Context, network, authority string) (net.Conn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if network != "tcp" || ctx.Err() != nil {
		return nil, contract.ErrPrivate
	}
	// Close a failed channel so that a late descriptor can never serve
	// another destination. Communicate one request per sequenced packet.
	if err := c.conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return nil, err
	}
	if _, err := c.conn.Write([]byte(authority)); err != nil {
		_ = c.conn.Close()
		return nil, err
	}
	var status [1]byte
	control := make([]byte, unix.CmsgSpace(4))
	_, size, _, _, err := c.conn.ReadMsgUnix(status[:], control)
	if err != nil {
		_ = c.conn.Close()
		return nil, err
	}
	if status[0] != 1 {
		return nil, contract.ErrPrivate
	}
	msg, err := unix.ParseSocketControlMessage(control[:size])
	if err != nil || len(msg) != 1 {
		return nil, contract.ErrPrivate
	}
	fds, err := unix.ParseUnixRights(&msg[0])
	if err != nil || len(fds) != 1 {
		return nil, contract.ErrPrivate
	}
	f := os.NewFile(uintptr(fds[0]), "approved-https")
	defer f.Close()
	return net.FileConn(f)
}
