package network

import (
	"encoding/binary"
	"net"
	"testing"

	"golang.org/x/sys/unix"
)

func TestListenerDumpRequiresCompleteKernelResponse(t *testing.T) {
	message := func(kind uint16, size int) []byte {
		data := make([]byte, unix.NLMSG_HDRLEN+size)
		binary.NativeEndian.PutUint32(data, uint32(len(data)))
		binary.NativeEndian.PutUint16(data[4:], kind)
		binary.NativeEndian.PutUint32(data[8:], unix.AF_INET6)
		return data
	}
	row := message(unix.SOCK_DIAG_BY_FAMILY, 72)
	body := row[unix.NLMSG_HDRLEN:]
	body[0], body[1] = unix.AF_INET6, tcpListenState
	binary.BigEndian.PutUint16(body[4:], 4110)
	ports := make(map[int][]SnapshotListener)
	if done, valid := readListenerDump(row, unix.AF_INET6, ports); done || !valid {
		t.Fatal("a row is not a completed dump")
	}
	if _, ok := ports[4110]; !ok {
		t.Fatalf("wrong listener port: %v", ports)
	}
	end := message(unix.NLMSG_DONE, 4)
	if done, valid := readListenerDump(end, unix.AF_INET6, ports); !done || !valid {
		t.Fatal("missing final success")
	}
	interrupted := message(unix.NLMSG_DONE, 4)
	binary.NativeEndian.PutUint16(interrupted[6:], unix.NLM_F_DUMP_INTR)
	failed := message(unix.NLMSG_DONE, 4)
	failed[unix.NLMSG_HDRLEN] = 1
	for _, data := range [][]byte{nil, row[:len(row)-1], interrupted, failed, message(unix.NLMSG_ERROR, 4), message(unix.SOCK_DIAG_BY_FAMILY, 12), append(end, 1)} {
		if _, valid := readListenerDump(data, unix.AF_INET6, ports); valid {
			t.Fatalf("accepted incomplete or failed reply %x", data)
		}
	}
	if _, valid := readListenerDump(row, unix.AF_INET, ports); valid {
		t.Fatal("accepted a different sequence")
	}
}

func TestListenerSnapshotReportsRealSocket(t *testing.T) {
	for _, address := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(address, func(t *testing.T) {
			ln, err := net.Listen("tcp", address)
			if err != nil {
				t.Skip(err)
			}
			defer ln.Close()
			port := ln.Addr().(*net.TCPAddr).Port
			snapshot := CaptureTCPListenerPorts()
			if !snapshot.Listening(port).Listening {
				t.Fatalf("missing listener %d via %s: %s", port, snapshot.Tool, snapshot.Reason)
			}
			t.Logf("port %d observed via %s", port, snapshot.Tool)
		})
	}
}

func BenchmarkListenerEvidence(b *testing.B) {
	b.Run("procfs", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if !captureProcListenerSnapshot(CaptureOptions{}).Known {
				b.Skip("procfs unavailable")
			}
		}
	})
	b.Run("ports", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if !CaptureTCPListenerPorts().Known {
				b.Fatal("unknown listener evidence")
			}
		}
	})
}
