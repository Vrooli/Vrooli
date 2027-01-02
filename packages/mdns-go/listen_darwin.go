//go:build darwin

package mdns

import (
	"context"
	"fmt"
	"net"
	"syscall"
	"time"

	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
	"golang.org/x/sys/unix"
)

// macOS allows a second mDNS listener to share port 5353 with mDNSResponder
// only when both SO_REUSEADDR and SO_REUSEPORT are set. Without these the
// browse can fail with EADDRINUSE or silently miss multicast responses.
func listenMulticast(iface *net.Interface) (packetConn, error) {
	v4, v4Err := listenMulticastIPv4(iface)
	v6, v6Err := listenMulticastIPv6(iface)
	if v4 == nil && v6 == nil {
		return nil, fmt.Errorf("IPv4 multicast: %v; IPv6 multicast: %v", v4Err, v6Err)
	}
	return newDualPacketConn(v4, v6), nil
}

func darwinMulticastConfig() net.ListenConfig {
	return net.ListenConfig{Control: func(_ string, _ string, raw syscall.RawConn) error {
		var controlErr error
		if err := raw.Control(func(fd uintptr) {
			fileDescriptor := int(fd)
			if err := unix.SetsockoptInt(fileDescriptor, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
				controlErr = err
				return
			}
			if err := unix.SetsockoptInt(fileDescriptor, unix.SOL_SOCKET, unix.SO_REUSEPORT, 1); err != nil {
				controlErr = err
			}
		}); err != nil {
			return err
		}
		return controlErr
	}}
}

func listenMulticastIPv4(iface *net.Interface) (packetConn, error) {
	config := darwinMulticastConfig()
	packet, err := config.ListenPacket(context.Background(), "udp4", ":5353")
	if err != nil {
		packet, err = config.ListenPacket(context.Background(), "udp4", ":0")
		if err != nil {
			return nil, err
		}
	}
	conn := ipv4.NewPacketConn(packet)
	if err := conn.JoinGroup(iface, &net.UDPAddr{IP: net.ParseIP(MulticastIPv4)}); err != nil {
		_ = packet.Close()
		return nil, err
	}
	if err := conn.SetMulticastInterface(iface); err != nil {
		_ = packet.Close()
		return nil, err
	}
	return &multicastPacketConn{conn: conn}, nil
}

type multicastIPv6PacketConn struct{ conn *ipv6.PacketConn }

func listenMulticastIPv6(iface *net.Interface) (packetConn, error) {
	config := darwinMulticastConfig()
	packet, err := config.ListenPacket(context.Background(), "udp6", ":5353")
	if err != nil {
		packet, err = config.ListenPacket(context.Background(), "udp6", ":0")
		if err != nil {
			return nil, err
		}
	}
	conn := ipv6.NewPacketConn(packet)
	if err := conn.JoinGroup(iface, &net.UDPAddr{IP: net.ParseIP(MulticastIPv6), Port: MulticastPort}); err != nil {
		_ = packet.Close()
		return nil, err
	}
	if err := conn.SetMulticastInterface(iface); err != nil {
		_ = packet.Close()
		return nil, err
	}
	return &multicastIPv6PacketConn{conn: conn}, nil
}

type multicastPacketConn struct{ conn *ipv4.PacketConn }

func (c *multicastPacketConn) ReadFrom(payload []byte) (int, net.Addr, error) {
	n, _, addr, err := c.conn.ReadFrom(payload)
	return n, addr, err
}

func (c *multicastPacketConn) WriteTo(payload []byte, addr net.Addr) (int, error) {
	return c.conn.WriteTo(payload, nil, addr)
}

func (c *multicastPacketConn) SetReadDeadline(deadline time.Time) error {
	return c.conn.SetReadDeadline(deadline)
}

func (c *multicastPacketConn) Close() error { return c.conn.Close() }

func (c *multicastIPv6PacketConn) ReadFrom(payload []byte) (int, net.Addr, error) {
	n, _, addr, err := c.conn.ReadFrom(payload)
	return n, addr, err
}

func (c *multicastIPv6PacketConn) WriteTo(payload []byte, addr net.Addr) (int, error) {
	return c.conn.WriteTo(payload, nil, addr)
}

func (c *multicastIPv6PacketConn) SetReadDeadline(deadline time.Time) error {
	return c.conn.SetReadDeadline(deadline)
}

func (c *multicastIPv6PacketConn) Close() error { return c.conn.Close() }
