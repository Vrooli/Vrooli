package resources

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

// A database opens its port before it takes connections. A start is not done
// until the declared readiness check is answered by the database itself.
func TestStartWaitsWhileTheDatabaseSaysItIsStartingUp(t *testing.T) {
	controller, manifest, _ := postgresOnAPrivateComputer(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	const startingFor = 2 * time.Second
	ready := time.Now().Add(startingFor)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				var length uint32
				if binary.Read(conn, binary.BigEndian, &length) != nil || length < 4 {
					return
				}
				if _, err := io.CopyN(io.Discard, conn, int64(length-4)); err != nil {
					return
				}
				// AuthenticationCleartextPassword, or the error a server
				// gives while it starts up.
				kind, body := byte('R'), []byte{0, 0, 0, 3}
				if time.Now().Before(ready) {
					kind, body = 'E', []byte("SFATAL\x00C57P03\x00Mthe database system is starting up\x00\x00")
				}
				reply := binary.BigEndian.AppendUint32([]byte{kind}, uint32(4+len(body)))
				_, _ = conn.Write(append(reply, body...))
			}()
		}
	}()
	port := listener.Addr().(*net.TCPAddr).Port
	manifest.Ports[0].Host = port
	for i := range manifest.HealthChecks {
		manifest.HealthChecks[i].Target = listener.Addr().String()
	}

	if err := waitForManagedServiceHealth(t.Context(), controller, manifest); err != nil {
		t.Fatal(err)
	}
	if time.Now().Before(ready) {
		t.Fatal("start was done while the database still said it was starting up")
	}
}
