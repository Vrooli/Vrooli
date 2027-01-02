package network

import (
	"encoding/binary"
	"time"

	"golang.org/x/sys/unix"
)

// Ask the kernel for TCP_LISTEN only. Reading the full procfs tables
// also walks established and closing connections on every status query.
// On restricted hosts, partial dumps or unavailable families the caller
// discards the entire result and captures both families via procfs.
func diagnosticListenerPorts() (map[int][]SnapshotListener, bool) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, unix.NETLINK_SOCK_DIAG)
	if err != nil {
		return nil, false
	}
	defer unix.Close(fd)
	timeout := unix.NsecToTimeval(int64(250 * time.Millisecond))
	if unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &timeout) != nil {
		return nil, false
	}
	ports := make(map[int][]SnapshotListener)
	var buf [32768]byte
	for _, family := range []byte{unix.AF_INET, unix.AF_INET6} {
		// Linux UAPI inet_diag_req_v2, wildcard socket ID, one sequence per family.
		var msg [unix.NLMSG_HDRLEN + 56]byte
		binary.NativeEndian.PutUint32(msg[:], uint32(len(msg)))
		binary.NativeEndian.PutUint16(msg[4:], unix.SOCK_DIAG_BY_FAMILY)
		binary.NativeEndian.PutUint16(msg[6:], unix.NLM_F_REQUEST|unix.NLM_F_DUMP)
		binary.NativeEndian.PutUint32(msg[8:], uint32(family))
		req := msg[unix.NLMSG_HDRLEN:]
		req[0], req[1] = family, unix.IPPROTO_TCP
		binary.NativeEndian.PutUint32(req[4:], 1<<tcpListenState)
		if unix.Sendto(fd, msg[:], 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}) != nil {
			return nil, false
		}
		for {
			n, _, flags, from, err := unix.Recvmsg(fd, buf[:], nil, 0)
			sender, ok := from.(*unix.SockaddrNetlink)
			if err != nil || !ok || sender.Pid != 0 || flags&unix.MSG_TRUNC != 0 {
				return nil, false
			}
			done, valid := readListenerDump(buf[:n], family, ports)
			if !valid {
				return nil, false
			}
			if done {
				break
			}
		}
	}
	return ports, true
}

const tcpListenState = 10

// Only an explicit successful NLMSG_DONE completes a multipart dump. Errors,
// interruption and malformed messages must never produce negative evidence.
func readListenerDump(data []byte, family byte, ports map[int][]SnapshotListener) (done, valid bool) {
	for len(data) >= unix.NLMSG_HDRLEN {
		n := int(binary.NativeEndian.Uint32(data))
		if n < unix.NLMSG_HDRLEN || n > len(data) || n%unix.NLMSG_ALIGNTO != 0 ||
			binary.NativeEndian.Uint32(data[8:]) != uint32(family) ||
			binary.NativeEndian.Uint16(data[6:])&unix.NLM_F_DUMP_INTR != 0 {
			return false, false
		}
		body := data[unix.NLMSG_HDRLEN:n]
		switch binary.NativeEndian.Uint16(data[4:]) {
		case unix.NLMSG_DONE:
			return true, n == len(data) && len(body) >= 4 && binary.NativeEndian.Uint32(body) == 0
		case unix.SOCK_DIAG_BY_FAMILY:
			// inet_diag_msg starts with family, state, timer, retrans, then
			// inet_diag_sockid with the source port in network byte order.
			if len(body) < 72 || body[0] != family || body[1] != tcpListenState {
				return false, false
			}
			ports[int(binary.BigEndian.Uint16(body[4:]))] = nil
		default:
			return false, false
		}
		data = data[n:]
		if len(data) == 0 {
			return false, true
		}
	}
	return false, false
}
