package wayland

import (
	"bufio"
	"context"
	"io"
	"os/exec"
	"sync"
	"time"

	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

// SessionProbe retains only the control-plane process, never a cached
// authorization decision. Every check requests fresh host evidence.
type SessionProbe struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	input  io.WriteCloser
	output io.ReadCloser
	reader *bufio.Reader
}

func (p *SessionProbe) Check(ctx context.Context) (*cliv1.CliDesktopSessionFacts, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if p.cmd == nil {
		cmd := exec.Command("vrooli", "host", "desktop-session", "--session-id", "active-user", "--wayland-user-peer", "--stdio", "--json")
		cmd.Stderr = io.Discard
		input, err := cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			_ = input.Close()
			return nil, err
		}
		if err := cmd.Start(); err != nil {
			_ = input.Close()
			_ = output.Close()
			return nil, err
		}
		p.cmd, p.input, p.output, p.reader = cmd, input, output, bufio.NewReaderSize(output, 16*1024)
	}
	input, reader := p.input, p.reader
	type result struct {
		body []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		if n, err := io.WriteString(input, "check\n"); err != nil || n != len("check\n") {
			done <- result{err: ErrUnavailable}
			return
		}
		line, err := reader.ReadSlice('\n')
		if err != nil {
			done <- result{err: err}
			return
		}
		done <- result{body: append([]byte(nil), line...)}
	}()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case result := <-done:
		if result.err != nil {
			p.stop()
			return nil, ErrUnavailable
		}
		var facts cliv1.CliDesktopSessionFacts
		if protojson.Unmarshal(result.body, &facts) != nil {
			p.stop()
			return nil, ErrUnavailable
		}
		return &facts, nil
	case <-ctx.Done():
		p.stop()
		<-done
		return nil, ctx.Err()
	case <-timer.C:
		p.stop()
		<-done
		return nil, ErrUnavailable
	}
}

func (p *SessionProbe) stop() {
	if p.cmd == nil {
		return
	}
	_ = p.cmd.Process.Kill()
	_ = p.input.Close()
	_ = p.output.Close()
	_ = p.cmd.Wait()
	p.cmd, p.input, p.output, p.reader = nil, nil, nil, nil
}
func (p *SessionProbe) Close() { p.mu.Lock(); defer p.mu.Unlock(); p.stop() }

func VerifySession(f *cliv1.CliDesktopSessionFacts, sessionID string, peerPID int, uid uint32, now time.Time) error {
	if f == nil {
		return ErrUnavailable
	}
	observed, err := time.Parse(time.RFC3339Nano, f.ObservedAt)
	if err != nil || observed.After(now) || now.Sub(observed) > 2*time.Second || !f.Matched || f.SessionId != sessionID || f.PeerPid <= 0 || (peerPID > 0 && f.PeerPid != int64(peerPID)) || f.Uid != uid || f.PeerUid != uid || f.Type != "wayland" || !f.Active || f.Locked || f.Remote {
		return ErrUnavailable
	}
	return nil
}
