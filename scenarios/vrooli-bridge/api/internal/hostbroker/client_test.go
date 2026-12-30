package hostbroker

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAdmissionRequestIsPinnedToBridgePolicy(t *testing.T) {
	req := AdmissionRequest("bridge.ufw.allow", "r-1", "192.168.1.176")
	if req.Version != "v1" || req.Subject.Scenario != "vrooli-bridge" || req.Subject.Port != 18767 || req.Subject.CandidateIP != "192.168.1.176" {
		t.Fatalf("request=%+v", req)
	}
}

// fakeBroker serves one or more private in-process Unix sockets. The short
// explicit temp directory keeps the socket path below the kernel limit even
// when the repository lives under a long checkout path.
func fakeBroker(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "hb-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "b.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				handle(conn)
			}()
		}
	}()
	return socket
}

func reply(t *testing.T, conn net.Conn) (Request, bool) {
	t.Helper()
	var req Request
	if err := json.NewDecoder(conn).Decode(&req); err != nil {
		return Request{}, false
	}
	return req, true
}

func waitCall(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("broker call remained blocked")
		return nil
	}
}

func waitSignal(t *testing.T, signal <-chan struct{}, message string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatal(message)
	}
}

func TestSocketClientReturnsMatchingBrokerResult(t *testing.T) {
	received := make(chan Request, 1)
	socket := fakeBroker(t, func(conn net.Conn) {
		req, ok := reply(t, conn)
		if !ok {
			return
		}
		received <- req
		_ = json.NewEncoder(conn).Encode(Result{
			Version: protocolVersion, RequestID: req.RequestID, Action: req.Action,
			Status: "changed", Changed: true, Evidence: Evidence{Available: true, Active: true, RuleFound: true, Managed: true},
		})
	})
	req := AdmissionRequest("bridge.ufw.allow", "r-valid", "192.168.1.176")
	got, err := SocketClient{SocketPath: socket, Timeout: time.Minute}.Call(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "changed" || !got.Changed || !got.Evidence.Managed {
		t.Fatalf("result=%+v", got)
	}
	select {
	case sent := <-received:
		if sent != req {
			t.Fatalf("sent=%+v want=%+v", sent, req)
		}
	case <-time.After(time.Second):
		t.Fatal("broker did not receive request")
	}
}

func TestSocketClientPreservesMatchingFailedResult(t *testing.T) {
	socket := fakeBroker(t, func(conn net.Conn) {
		req, ok := reply(t, conn)
		if !ok {
			return
		}
		_ = json.NewEncoder(conn).Encode(Result{
			Version: protocolVersion, RequestID: req.RequestID, Action: req.Action,
			Status: "failed", Code: "bridge_candidate_not_admitted",
		})
	})
	got, err := SocketClient{SocketPath: socket, Timeout: time.Minute}.Call(context.Background(), AdmissionRequest("bridge.ufw.allow", "r-failed", "192.168.1.176"))
	if err != nil {
		t.Fatalf("matching broker failure became transport error: %v", err)
	}
	if got.Status != "failed" || got.Code != "bridge_candidate_not_admitted" {
		t.Fatalf("result=%+v", got)
	}
}

func TestSocketClientRejectsResponseIdentityMismatch(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Result)
	}{
		{name: "version", mutate: func(r *Result) { r.Version = "v2" }},
		{name: "request id", mutate: func(r *Result) { r.RequestID = "other-request" }},
		{name: "missing request id", mutate: func(r *Result) { r.RequestID = "" }},
		{name: "action", mutate: func(r *Result) { r.Action = "bridge.ufw.revoke" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			socket := fakeBroker(t, func(conn net.Conn) {
				req, ok := reply(t, conn)
				if !ok {
					return
				}
				result := Result{Version: protocolVersion, RequestID: req.RequestID, Action: req.Action, Status: "completed"}
				tc.mutate(&result)
				_ = json.NewEncoder(conn).Encode(result)
			})
			got, err := SocketClient{SocketPath: socket, Timeout: time.Minute}.Call(context.Background(), AdmissionRequest("bridge.ufw.allow", "r-mismatch", "192.168.1.176"))
			if err == nil {
				t.Fatalf("accepted mismatched receipt: %+v", got)
			}
			if got.Status != "" || got.RequestID != "" || got.Action != "" {
				t.Fatalf("mismatched receipt leaked into result: %+v", got)
			}
		})
	}
}

func TestSocketClientTimesOutStalledReply(t *testing.T) {
	entered := make(chan struct{})
	serverDone := make(chan struct{})
	socket := fakeBroker(t, func(conn net.Conn) {
		if _, ok := reply(t, conn); !ok {
			return
		}
		close(entered)
		var buf [1]byte
		_, _ = conn.Read(buf[:])
		close(serverDone)
	})
	done := make(chan error, 1)
	go func() {
		_, err := SocketClient{SocketPath: socket, Timeout: 60 * time.Millisecond}.Call(context.Background(), AdmissionRequest("bridge.ufw.allow", "r-stalled", "192.168.1.176"))
		done <- err
	}()
	waitSignal(t, entered, "broker did not receive request")
	err := waitCall(t, done)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v, want deadline exceeded", err)
	}
	waitSignal(t, serverDone, "stalled helper connection did not close")
}

func TestSocketClientAlreadyConnectedCancellationUnblocks(t *testing.T) {
	entered := make(chan struct{})
	serverDone := make(chan struct{})
	socket := fakeBroker(t, func(conn net.Conn) {
		if _, ok := reply(t, conn); !ok {
			return
		}
		close(entered)
		var buf [1]byte
		_, _ = conn.Read(buf[:])
		close(serverDone)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := SocketClient{SocketPath: socket, Timeout: time.Minute}.Call(ctx, AdmissionRequest("bridge.ufw.allow", "r-cancel", "192.168.1.176"))
		done <- err
	}()
	waitSignal(t, entered, "broker did not receive request")
	cancel()
	err := waitCall(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want context canceled", err)
	}
	waitSignal(t, serverDone, "canceled helper connection did not close")
}

func TestSocketClientRespectsEarlierContextDeadline(t *testing.T) {
	entered := make(chan struct{})
	serverDone := make(chan struct{})
	socket := fakeBroker(t, func(conn net.Conn) {
		if _, ok := reply(t, conn); !ok {
			return
		}
		close(entered)
		var buf [1]byte
		_, _ = conn.Read(buf[:])
		close(serverDone)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := SocketClient{SocketPath: socket, Timeout: time.Hour}.Call(ctx, AdmissionRequest("bridge.ufw.allow", "r-deadline", "192.168.1.176"))
		done <- err
	}()
	waitSignal(t, entered, "broker did not receive request")
	err := waitCall(t, done)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v, want earlier deadline exceeded", err)
	}
	waitSignal(t, serverDone, "deadline helper connection did not close")
}
