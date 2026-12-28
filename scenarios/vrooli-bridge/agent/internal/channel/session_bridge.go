package channel

// This file is the node-side implementation of the session.Frame transport.
// It intentionally uses argv-shaped exec (no shell command string) and keeps
// the process handle behind the channel package. The control plane authenticates
// the request before it reaches this file; the agent authenticates every
// response with its existing node proof.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty/v2"
	"github.com/vrooli/api-core/bridgemedia"
	"github.com/vrooli/platform-go/nodestate"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"
	sessionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/session"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/proto"
	"vrooli-bridge/agent/internal/limit"

	"connectrpc.com/connect"
)

type nodeSession struct {
	id           string
	leaseID      string
	leaseEpoch   uint64
	desktop      bool
	media        bool
	mediaStarted bool
	adapter      DesktopAdapter
	binding      *sessionv1.Binding
	outputSeq    uint64
	maxFrame     uint32
	cmd          *exec.Cmd
	stdin        io.WriteCloser
	reader       io.Reader
	mediaStream  io.ReadCloser
	terminal     *os.File
	ctx          context.Context
	cancel       context.CancelFunc
	mu           sync.Mutex
	// release ends the hold of the limit on this session.
	release func()
}

const sessionReportRetryWindow = 2 * time.Minute

func (c *Client) handleSessionFrame(envelope *sharedv1.SessionFrame) {
	if envelope == nil || envelope.GetSessionId() == "" || envelope.GetFrame() == nil {
		return
	}
	id := envelope.GetSessionId()
	frame := envelope.GetFrame()
	switch payload := frame.Payload.(type) {
	case *sessionv1.Frame_Open:
		c.openNodeSession(id, payload.Open)
	case *sessionv1.Frame_Data:
		c.writeNodeSession(id, payload.Data)
	case *sessionv1.Frame_Resize:
		c.resizeNodeSession(id, payload.Resize)
	case *sessionv1.Frame_Close:
		c.closeNodeSession(id, payload.Close.GetReason())
	case *sessionv1.Frame_Revoke:
		if payload.Revoke == nil {
			return
		}
		c.mu.Lock()
		s := c.sessions[id]
		c.mu.Unlock()
		if s != nil && s.leaseID == payload.Revoke.GetLeaseId() && s.leaseEpoch == payload.Revoke.GetLeaseEpoch() {
			c.closeNodeSession(id, payload.Revoke.GetReason())
		}
	}
}

func (c *Client) openNodeSession(id string, open *sessionv1.Open) {
	if open == nil {
		return
	}
	// A terminal, a phone at this computer and its screen can do anything.
	needs := limit.Always(nodestate.LevelFull)
	if open.GetBinding().GetTransport() == "desktop" {
		needs = c.desktopNeeds()
	}
	end := func(why error) {
		_ = c.reportSessionFrame(id, &sessionv1.Frame{Payload: &sessionv1.Frame_Close{Close: &sessionv1.Close{Code: "limited", Reason: why.Error()}}})
	}
	release, err := c.limit.Hold(needs, func(why error) { end(why); c.closeNodeSession(id, "limited") })
	if err != nil {
		end(err)
		return
	}
	defer func() {
		c.mu.Lock()
		s := c.sessions[id]
		if s != nil && s.release == nil {
			s.release, release = release, nil
		}
		c.mu.Unlock()
		if release != nil {
			release()
		}
	}()
	if binding := open.GetBinding(); binding != nil && binding.GetTransport() == "desktop" {
		// The PTY session is a terminal transport. Desktop bindings use the
		// explicit Device Control owner adapter, never a shell masquerading as
		// desktop access.
		c.mu.Lock()
		_, alreadyOpen := c.sessions[id]
		adapter := c.desktopAdapter
		c.mu.Unlock()
		if alreadyOpen {
			return
		}
		if adapter == nil {
			_ = c.reportSessionFrame(id, &sessionv1.Frame{Payload: &sessionv1.Frame_Close{Close: &sessionv1.Close{Code: "desktop_transport_unavailable", Reason: "node agent has no desktop owner adapter"}}})
			return
		}
		s := &nodeSession{id: id, leaseID: binding.GetLeaseId(), leaseEpoch: binding.GetLeaseEpoch(), desktop: true, adapter: adapter, binding: binding, maxFrame: boundedSessionFrame(open.GetMaxFrameBytes())}
		c.mu.Lock()
		if c.sessions == nil {
			c.sessions = make(map[string]*nodeSession)
		}
		c.sessions[id] = s
		c.mu.Unlock()
		return
	}
	if binding := open.GetBinding(); binding != nil && binding.GetTransport() == "device-media" {
		// Device media is a typed byte stream. It starts only after the
		// authenticated control plane sends its open command, never from a
		// shell or caller-supplied command line at Bridge open time.
		c.mu.Lock()
		_, alreadyOpen := c.sessions[id]
		adapter := c.deviceMediaAdapter
		c.mu.Unlock()
		if alreadyOpen {
			return
		}
		if adapter == nil {
			_ = c.reportSessionFrame(id, &sessionv1.Frame{Payload: &sessionv1.Frame_Close{Close: &sessionv1.Close{Code: "device_media_unavailable", Reason: "node agent has no device media adapter"}}})
			return
		}
		ctx, cancel := context.WithCancel(c.baseCtxOrBackground())
		s := &nodeSession{
			id: id, leaseID: binding.GetLeaseId(), leaseEpoch: binding.GetLeaseEpoch(),
			media: true, binding: binding, maxFrame: boundedSessionFrame(open.GetMaxFrameBytes()),
			ctx: ctx, cancel: cancel,
		}
		c.mu.Lock()
		if c.sessions == nil {
			c.sessions = make(map[string]*nodeSession)
		}
		c.sessions[id] = s
		c.mu.Unlock()
		return
	}
	// A browser reconnect re-attaches to the existing Bridge session. Keep the
	// original PTY alive instead of replacing it, so input and scrollback retain
	// their session identity while the control-plane transport is repaired.
	c.mu.Lock()
	_, alreadyOpen := c.sessions[id]
	c.mu.Unlock()
	if alreadyOpen {
		return
	}
	shell := interactiveShell(open.GetShell())
	if shell == "" {
		_ = c.reportSessionFrame(id, &sessionv1.Frame{Payload: &sessionv1.Frame_Close{Close: &sessionv1.Close{Reason: "shell_not_allowed"}}})
		return
	}
	c.closeNodeSession(id, "replaced")
	ctx, cancel := context.WithCancel(c.baseCtxOrBackground())
	cmd := exec.CommandContext(ctx, shell) // #nosec G204 -- interactiveShell allowlists the executable; no user-supplied argv or shell string reaches exec.
	cmd.Env = terminalSessionEnv(interactiveCommandEnv(c.cfg.VrooliBin, os.Environ()))
	if dir := strings.TrimSpace(open.GetWorkingDir()); dir != "" {
		cmd.Dir = filepath.Clean(dir)
	}
	terminal, ptyErr := pty.StartWithSize(cmd, &pty.Winsize{Cols: 80, Rows: 24})
	if ptyErr != nil {
		c.logger.Printf("channel: session %q native pty start failed: %v; using pipe fallback", id, ptyErr)
		// pty.StartWithSize may have partially initialized the command before
		// returning an error. Do not reuse that Cmd: StdinPipe/StdoutPipe can
		// then report a misleading "already started" error and leave a blank
		// remote session. Recreate the command and start the bounded pipe
		// fallback from a clean process state.
		fallbackShell := shell
		if runtime.GOOS != "windows" {
			// /bin/sh is the POSIX baseline and avoids repeating a shell
			// implementation that just failed under the host's PTY layer.
			fallbackShell = "/bin/sh"
		}
		cmd = exec.CommandContext(ctx, fallbackShell, interactiveShellArgs()...) // #nosec G204 -- fallbackShell is a fixed platform shell or the previously validated shell.
		cmd.Env = terminalSessionEnv(interactiveCommandEnv(c.cfg.VrooliBin, os.Environ()))
		if dir := strings.TrimSpace(open.GetWorkingDir()); dir != "" {
			cmd.Dir = filepath.Clean(dir)
		}
	}
	var stdin io.WriteCloser
	var reader io.Reader
	if ptyErr == nil {
		stdin, reader = terminal, terminal
	} else {
		// Windows and other unsupported targets retain a bounded pipe fallback.
		// The session contract stays identical, but resize is rejected instead
		// of being silently claimed to work.
		var err error
		stdin, err = cmd.StdinPipe()
		if err != nil {
			c.logger.Printf("channel: session %q pipe stdin setup failed: %v", id, err)
			cancel()
			return
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			c.logger.Printf("channel: session %q pipe stdout setup failed: %v", id, err)
			_ = stdin.Close()
			cancel()
			return
		}
		cmd.Stderr = cmd.Stdout
		if err := cmd.Start(); err != nil {
			c.logger.Printf("channel: session %q pipe start failed: %v", id, err)
			_ = stdin.Close()
			cancel()
			return
		}
		reader = stdout
	}
	s := &nodeSession{id: id, leaseID: open.GetBinding().GetLeaseId(), leaseEpoch: open.GetBinding().GetLeaseEpoch(), cmd: cmd, stdin: stdin, reader: reader, terminal: terminal, cancel: cancel, maxFrame: boundedSessionFrame(open.GetMaxFrameBytes())}
	c.mu.Lock()
	if c.sessions == nil {
		c.sessions = make(map[string]*nodeSession)
	}
	c.sessions[id] = s
	c.mu.Unlock()
	go func() {
		buf := make([]byte, 32*1024)
		var seq uint64
		for {
			n, readErr := s.reader.Read(buf)
			if n > 0 {
				data := append([]byte(nil), buf[:n]...)
				frame := &sessionv1.Frame{Payload: &sessionv1.Frame_Data{Data: &sessionv1.Data{Sequence: seq, Data: data}}}
				if err := c.reportSessionFrameWithRetry(id, frame); err != nil {
					c.logger.Printf("channel: session %q output report failed: %v", id, err)
					break
				}
				seq++
			}
			if readErr != nil {
				break
			}
		}
		_ = cmd.Wait()
		_ = c.reportSessionFrame(id, &sessionv1.Frame{Payload: &sessionv1.Frame_Close{Close: &sessionv1.Close{Reason: "process_exit"}}})
		c.closeNodeSession(id, "process_exit")
	}()
}

// reportSessionFrameWithRetry keeps the PTY alive across a transient control
// plane/channel outage. Retrying the same sequence is safe because the Bridge
// manager treats an already-recorded identical frame as an idempotent replay.
// A bounded grace window still tears down a genuinely lost session rather than
// leaving a process orphaned forever.
func (c *Client) reportSessionFrameWithRetry(id string, frame *sessionv1.Frame) error {
	ctx, cancel := context.WithTimeout(c.baseCtxOrBackground(), sessionReportRetryWindow)
	defer cancel()
	backoff := 250 * time.Millisecond
	for {
		if err := c.reportSessionFrameContext(ctx, id, frame); err == nil {
			return nil
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				return fmt.Errorf("session frame report grace expired: %w", ctx.Err())
			}
			return ctx.Err()
		case <-timer.C:
		}
		if backoff < 5*time.Second {
			backoff *= 2
			if backoff > 5*time.Second {
				backoff = 5 * time.Second
			}
		}
	}
}

func (c *Client) resizeNodeSession(id string, resize *sessionv1.Resize) {
	if resize == nil || resize.GetColumns() == 0 || resize.GetRows() == 0 {
		return
	}
	c.mu.Lock()
	s := c.sessions[id]
	c.mu.Unlock()
	if s == nil || s.terminal == nil {
		return
	}
	cols, colsOK := ptyDimension(resize.GetColumns())
	rows, rowsOK := ptyDimension(resize.GetRows())
	if !colsOK || !rowsOK {
		c.logger.Printf("channel: session %q resize rejected: dimensions exceed PTY limit", id)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := pty.Setsize(s.terminal, &pty.Winsize{Cols: cols, Rows: rows}); err != nil {
		c.logger.Printf("channel: session %q resize failed: %v", id, err)
	}
}

func ptyDimension(value uint32) (uint16, bool) {
	if value == 0 || value > 65535 {
		return 0, false
	}
	return uint16(value), true // #nosec G115 -- the explicit upper bound is the uint16 maximum.
}

func (c *Client) writeNodeSession(id string, data *sessionv1.Data) {
	c.mu.Lock()
	s := c.sessions[id]
	c.mu.Unlock()
	if s == nil || data == nil || len(data.GetData()) == 0 {
		return
	}
	if s.desktop {
		s.mu.Lock()
		defer s.mu.Unlock()
		c.executeDesktopCommand(s, data)
		return
	}
	if s.media {
		c.startNodeDeviceMedia(id, s, data)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.stdin.Write(data.GetData())
}

func (c *Client) startNodeDeviceMedia(id string, s *nodeSession, data *sessionv1.Data) {
	s.mu.Lock()
	if s.mediaStarted {
		s.mu.Unlock()
		return
	}
	s.mediaStarted = true
	ctx := s.ctx
	s.mu.Unlock()

	var open bridgemedia.Open
	invalid := json.Unmarshal(data.GetData(), &open) != nil ||
		strings.TrimSpace(open.DeviceID) == "" || strings.TrimSpace(open.Actor) == "" ||
		strings.TrimSpace(open.LeaseToken) == "" || (strings.TrimSpace(open.Mode) != "frames" && strings.TrimSpace(open.Mode) != "h264")
	if invalid {
		c.failNodeDeviceMedia(id, "device_media_invalid", "device media open command is invalid")
		return
	}
	adapter := c.deviceMediaAdapter
	if adapter == nil {
		c.failNodeDeviceMedia(id, "device_media_unavailable", "node agent has no device media adapter")
		return
	}
	stream, err := adapter.Open(ctx, &open)
	if err != nil {
		c.failNodeDeviceMedia(id, "device_media_unavailable", boundedDesktopError(err))
		return
	}
	s.mu.Lock()
	if s.ctx != nil && s.ctx.Err() != nil {
		s.mu.Unlock()
		_ = stream.Close()
		return
	}
	s.mediaStream = stream
	s.reader = stream
	s.mu.Unlock()
	go c.streamNodeMediaOutput(id, s, stream)
}

func (c *Client) failNodeDeviceMedia(id, code, reason string) {
	reason = boundedDesktopError(errors.New(reason))
	_ = c.reportSessionFrame(id, &sessionv1.Frame{Payload: &sessionv1.Frame_Close{Close: &sessionv1.Close{Code: code, Reason: reason}}})
	c.closeNodeSession(id, reason)
}

func (c *Client) streamNodeMediaOutput(id string, s *nodeSession, stream io.Reader) {
	defer c.closeNodeSession(id, "device media stream ended")
	chunk := int(s.maxFrame)
	if chunk <= 0 || chunk > 32*1024 {
		chunk = 32 * 1024
	}
	buf := make([]byte, chunk)
	digest := sha256.New()
	var sequence uint64
	for {
		n, readErr := stream.Read(buf)
		if n > 0 {
			data := append([]byte(nil), buf[:n]...)
			_, _ = digest.Write(data)
			frame := &sessionv1.Frame{Payload: &sessionv1.Frame_Data{Data: &sessionv1.Data{Sequence: sequence, Data: data}}}
			if err := c.reportSessionFrame(id, frame); err != nil {
				return
			}
			sequence++
		}
		if readErr != nil {
			break
		}
	}
	evidenceID := "device-media:" + id
	if len(evidenceID) > 255 {
		evidenceID = evidenceID[:255]
	}
	_ = c.reportSessionFrame(id, &sessionv1.Frame{Payload: &sessionv1.Frame_Evidence{Evidence: &sessionv1.Evidence{
		EvidenceId: evidenceID, Kind: "device-media-stream",
		Digest: hex.EncodeToString(digest.Sum(nil)), RemoteCommandId: remoteCommandID(s.binding, "stream"),
	}}})
	_ = c.reportSessionFrame(id, &sessionv1.Frame{Payload: &sessionv1.Frame_Close{Close: &sessionv1.Close{Code: "process_exit", Reason: "device media stream ended"}}})
}

func boundedSessionFrame(value uint32) uint32 {
	if value == 0 {
		return 64 * 1024
	}
	if value > 1<<20 {
		return 1 << 20
	}
	return value
}

func (c *Client) executeDesktopCommand(s *nodeSession, data *sessionv1.Data) {
	result := &sessionv1.DesktopResult{CommandId: data.GetCommandId(), RemoteCommandId: remoteCommandID(s.binding, data.GetCommandId())}
	var command sessionv1.DesktopCommand
	if data.GetCommandId() == "" {
		result.Error = "desktop command id is required"
	} else if err := (proto.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(data.GetData(), &command); err != nil {
		result.Error = "desktop command is malformed"
	} else if command.GetCommandId() != data.GetCommandId() {
		result.Error = "desktop command id does not match session frame"
	} else {
		ctx, cancel := context.WithTimeout(c.baseCtxOrBackground(), 40*time.Second)
		response, err := s.adapter.Execute(ctx, s.binding, &command)
		cancel()
		if response != nil {
			result = response
			if result.RemoteCommandId == "" {
				result.RemoteCommandId = remoteCommandID(s.binding, command.GetCommandId())
			}
		}
		if err != nil {
			result.Error = boundedDesktopError(err)
		}
	}
	raw, err := proto.Marshal(result)
	if err != nil {
		return
	}
	if uint32(len(raw)) > s.maxFrame {
		result.Observation = nil
		result.Error = "desktop result exceeds negotiated frame limit"
		raw, err = proto.Marshal(result)
		if err != nil || uint32(len(raw)) > s.maxFrame {
			return
		}
	}
	digest := sha256.Sum256(raw)
	_ = c.reportSessionFrame(s.id, &sessionv1.Frame{Payload: &sessionv1.Frame_Evidence{Evidence: &sessionv1.Evidence{CommandId: data.GetCommandId(), RemoteCommandId: result.GetRemoteCommandId(), EvidenceId: desktopEvidenceID(result.GetRemoteCommandId()), Kind: "desktop-result", Digest: hex.EncodeToString(digest[:])}}})
	output := &sessionv1.Data{Sequence: s.outputSeq, Data: raw, CommandId: data.GetCommandId()}
	s.outputSeq++
	frame := &sessionv1.Frame{Payload: &sessionv1.Frame_Data{Data: output}}
	if strings.TrimSpace(c.cfg.ControlPlaneURL) == "" {
		// In-process fixtures have no node-facing Presence endpoint. Production
		// paired agents retain the reconnect-safe retry window below.
		_ = c.reportSessionFrame(s.id, frame)
		return
	}
	_ = c.reportSessionFrameWithRetry(s.id, frame)
}

func boundedDesktopError(err error) string {
	if err == nil {
		return ""
	}
	message := err.Error()
	if len(message) > 512 {
		return message[:512]
	}
	return message
}

func desktopEvidenceID(remoteCommandID string) string {
	id := "desktop:" + remoteCommandID
	if len(id) > 255 {
		return id[:255]
	}
	return id
}

func (c *Client) closeNodeSession(id, _ string) {
	c.mu.Lock()
	s := c.sessions[id]
	delete(c.sessions, id)
	c.mu.Unlock()
	if s == nil {
		return
	}
	if s.release != nil {
		s.release()
	}
	if s.desktop {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.adapter.Stop(ctx, s.binding)
		cancel()
		return
	}
	if s.media {
		s.mu.Lock()
		stream := s.mediaStream
		s.mu.Unlock()
		if stream != nil {
			_ = stream.Close()
		}
		if s.cancel != nil {
			s.cancel()
		}
		return
	}
	s.cancel()
	_ = s.stdin.Close()
	_ = s.cmd.Process.Kill()
}

func (c *Client) reportSessionFrame(id string, frame *sessionv1.Frame) error {
	return c.reportSessionFrameContext(c.baseCtxOrBackground(), id, frame)
}

func (c *Client) reportSessionFrameContext(ctx context.Context, id string, frame *sessionv1.Frame) error {
	if c.rpc == nil {
		return errors.New("presence RPC is not configured")
	}
	req := connect.NewRequest(&presencev1.ReportSessionFrameRequest{Frame: &sharedv1.SessionFrame{SessionId: id, Frame: frame}})
	if c.cred != nil {
		for k, v := range c.cred.Headers(c.cfg.NodeID, c.now().UTC()) {
			req.Header().Set(k, v)
		}
	}
	_, err := c.rpc.ReportSessionFrame(ctx, req)
	return err
}

func allowedInteractiveShell(shell string) bool {
	return interactiveShell(shell) != ""
}

func interactiveShell(shell string) string {
	shell = strings.TrimSpace(shell)
	if shell == "" {
		if runtime.GOOS == "windows" {
			shell = os.Getenv("COMSPEC")
		} else {
			shell = os.Getenv("SHELL")
		}
		// A service account can inherit a stale or non-existent SHELL value
		// (for example, a macOS image without /bin/zsh). Remote sessions must
		// still get a usable host-owned shell, so validate the default and fall
		// back through the platform's conventional locations.
		if !shellExecutable(shell) {
			for _, candidate := range defaultInteractiveShells() {
				if shellExecutable(candidate) {
					shell = candidate
					break
				}
			}
		}
	}
	shell = filepath.Clean(shell)
	base := filepath.Base(shell)
	switch base {
	case "sh", "bash", "zsh", "fish", "cmd.exe", "powershell.exe", "pwsh.exe":
		return shell
	default:
		return ""
	}
}

func shellExecutable(shell string) bool {
	shell = strings.TrimSpace(shell)
	if shell == "" {
		return false
	}
	if filepath.IsAbs(shell) {
		info, err := os.Stat(shell)
		return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
	}
	_, err := exec.LookPath(shell)
	return err == nil
}

func defaultInteractiveShells() []string {
	if runtime.GOOS == "windows" {
		return []string{"C:\\Windows\\System32\\cmd.exe", "C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe"}
	}
	return []string{"/bin/sh", "/bin/bash", "/usr/bin/sh", "/usr/bin/bash"}
}

func interactiveShellArgs() []string {
	if runtime.GOOS == "windows" {
		return []string{"/Q"}
	}
	// A pipe is not a terminal. POSIX shells otherwise exit immediately
	// instead of accepting the session's stdin stream.
	return []string{"-i"}
}

// terminalSessionEnv describes the terminal the remote shell is really talking
// to: the operator's browser runs xterm.js. A service-managed agent (launchd,
// systemd) inherits no TERM, so the shell fell back to a capability-less
// terminal whose line editor cannot move the cursor left — a backspace was
// redrawn as trailing spaces instead of erasing. An explicit TERM (other than
// "dumb") and any locale the host already set are kept.
func terminalSessionEnv(base []string) []string {
	env := append([]string(nil), base...)
	value := func(key string) (string, int) {
		for i, entry := range env {
			if v, ok := strings.CutPrefix(entry, key+"="); ok {
				return v, i
			}
		}
		return "", -1
	}
	if term, index := value("TERM"); strings.TrimSpace(term) == "" || term == "dumb" {
		if index >= 0 {
			env[index] = "TERM=xterm-256color"
		} else {
			env = append(env, "TERM=xterm-256color")
		}
	}
	if _, index := value("COLORTERM"); index < 0 {
		env = append(env, "COLORTERM=truecolor")
	}
	lang, _ := value("LANG")
	all, _ := value("LC_ALL")
	ctype, _ := value("LC_CTYPE")
	if lang == "" && all == "" && ctype == "" {
		env = append(env, "LANG=en_US.UTF-8")
	}
	return env
}

func interactiveCommandEnv(vrooliBin string, base []string) []string {
	env := append([]string(nil), base...)
	bin := strings.TrimSpace(vrooliBin)
	if bin == "" || !filepath.IsAbs(bin) {
		return env
	}
	dir := filepath.Dir(bin)
	if dir == "." || dir == string(filepath.Separator) {
		return env
	}

	pathValue := ""
	pathIndex := -1
	for i, value := range env {
		if strings.HasPrefix(value, "PATH=") {
			pathIndex = i
			pathValue = strings.TrimPrefix(value, "PATH=")
			break
		}
	}
	entries := strings.Split(pathValue, string(os.PathListSeparator))
	for _, entry := range entries {
		if entry == dir {
			return env
		}
	}
	pathValue = dir + string(os.PathListSeparator) + pathValue
	pathEntry := "PATH=" + pathValue
	if pathIndex >= 0 {
		env[pathIndex] = pathEntry
	} else {
		env = append(env, pathEntry)
	}
	return env
}
