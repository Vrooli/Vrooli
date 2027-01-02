package network

import (
	"context"
	"net"
	"net/netip"
	"os"
	"runtime"
	"testing"
)

func TestConnectionsShowBothEndsAndTheirOwner(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("this system does not say who is connected")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	client, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server := <-accepted
	defer server.Close()

	connections, err := Connections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	from, to := netip.MustParseAddrPort(client.LocalAddr().String()), netip.MustParseAddrPort(client.RemoteAddr().String())
	var ends int
	for _, connection := range connections {
		if (connection.Local == from && connection.Remote == to) || (connection.Local == to && connection.Remote == from) {
			ends++
			if connection.PID != os.Getpid() {
				t.Errorf("owner of %v = %d, want this process %d", connection, connection.PID, os.Getpid())
			}
		}
	}
	if ends != 2 {
		t.Fatalf("saw %d ends of a connection inside this computer, want 2", ends)
	}
}

func TestParseWhatMacOSPrints(t *testing.T) {
	connections := parseNetstatEstablished(`Active Internet connections (including servers)
Proto Recv-Q Send-Q  Local Address          Foreign Address        (state)
tcp4       0      0  127.0.0.1.8080         127.0.0.1.52114        ESTABLISHED
tcp6       0      0  ::1.8080               ::1.52115              ESTABLISHED
tcp6       0      0  fe80::1%lo0.8080       fe80::1%lo0.5           ESTABLISHED
tcp4       0      0  127.0.0.1.8080         *.*                    LISTEN
tcp4       0      0  127.0.0.1.8080         127.0.0.1.52116        TIME_WAIT
`)
	if len(connections) != 3 || connections[0].Remote != netip.MustParseAddrPort("127.0.0.1:52114") || connections[1].Local != netip.MustParseAddrPort("[::1]:8080") {
		t.Fatalf("connections = %v", connections)
	}
	owners := parseLsofEstablished("p42\nf7\nn127.0.0.1:52114->127.0.0.1:8080\np43\nf9\nn[::1]:52115->[::1]:8080\nn*:8080\n")
	if len(owners) != 2 || owners[[2]string{"127.0.0.1:52114", "127.0.0.1:8080"}] != 42 || owners[[2]string{"[::1]:52115", "[::1]:8080"}] != 43 {
		t.Fatalf("owners = %v", owners)
	}
}
